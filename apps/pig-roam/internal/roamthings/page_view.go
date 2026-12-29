package roamthings

import (
	"net/url"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

// The page host decision engine (`usePageView`, `decide`, `followed`, `useWayUp`):
// decides what the page shows or what canonical address replaces the current one.
// Upstream: apps/p4/src/things/page-view.ts.

// Face represents the face selector in an address: none, view, app, or settings.
type Face struct {
	Kind string // "none" | "view" | "app" | "settings"
	View string // Kind == "view"
	App  string // Kind == "app"
}

// FaceNone returns a Face naming no explicit choice.
func FaceNone() Face { return Face{Kind: "none"} }

// FaceSettings returns a Face naming the Settings face.
func FaceSettings() Face { return Face{Kind: "settings"} }

// FaceView returns a Face naming a specific view ID.
func FaceView(view string) Face { return Face{Kind: "view", View: view} }

// FaceApp returns a Face naming a specific app view ID.
func FaceApp(app string) Face { return Face{Kind: "app", App: app} }

// RegisteredAppView is one app's metadata read by PageView and ViewHost.
type RegisteredAppView struct {
	App      string
	Settings []string // optional Settings piece within the app (nil means app has no Settings piece)
}

// RegisteredApps is the set of apps registered on the page.
type RegisteredApps struct {
	Ordered []RegisteredAppView
	ByID    map[string]RegisteredAppView
}

// AppPick is the result of pickHomeApp / pickApp.
type AppPick struct {
	Kind string // "loading" | "none" | "app"
	App  RegisteredAppView
	Root *string // nil when no OpensWith run reaches target
	Apps *RegisteredApps
}

// ViewPick is the result of view-order resolution when no app draws.
type ViewPick struct {
	Kind string // "loading" | "denied" | "settings" | "none" | "view"
	View string
	Area string // "main" | "page"
}

// PageRoute is a parsed address route handled by DecidePageView.
type PageRoute struct {
	Kind   string   // "me" | "unknown" | "home" | "target"
	Path   []string // workspace IDs in the address (Kind == "target")
	Target Target   // Kind == "target"
	Face   Face     // Kind == "target"
	App    *Face    // Kind == "home" (optional ?app=)
	Piece  []string
	Stray  bool
}

// PageContent describes what renders a target when no app draws it.
type PageContent struct {
	Kind  string // "view" | "settings" | "none"
	View  string
	Piece []string
}

// PageShown is the resolved page screen rendered by PageView.
type PageShown struct {
	Kind    string // "me" | "unknown" | "loading" | "denied" | "nothing" | "app" | "target"
	Refused bool   // Kind == "denied"
	App     *RegisteredAppView
	Choice  Face
	Root    *string
	Apps    *RegisteredApps
	Target  *Target
	Path    []things.PathRow
	End     *string
	Focus   *Target
	Piece   []string
	Face    Face
	Area    string // "main" | "page"
	Content *PageContent
}

// PageDecision is the output of DecidePageView: show a PageShown, replace the address, or wait.
type PageDecision struct {
	Kind  string // "shown" | "replace" | "wait"
	Shown PageShown
	Path  string // Kind == "replace"
}

// HomePath builds the canonical URL path for home with optional piece and ?app= choice.
func HomePath(piece []string, app Face) string {
	base := "/"
	if len(piece) > 0 {
		segs := make([]string, len(piece))
		for i, p := range piece {
			segs[i] = url.PathEscape(p)
		}
		base = "/" + strings.Join(segs, "/")
	}
	if app.Kind == "app" && app.App != "" {
		return base + "?app=" + url.QueryEscape(app.App)
	}
	return base
}

// TargetPath builds the canonical URL path for target at workspace IDs `ids` with face and optional piece.
func TargetPath(ids []string, target Target, face Face, piece ...string) string {
	var segs []string
	for _, id := range ids {
		segs = append(segs, "w", url.PathEscape(id))
	}
	switch target.Kind {
	case "thing":
		segs = append(segs, "t", url.PathEscape(target.Thing))
	case "person":
		segs = append(segs, "p", url.PathEscape(target.Person))
	case "group":
		segs = append(segs, "g", url.PathEscape(target.Group))
	}
	if face.Kind == "settings" {
		segs = append(segs, "settings")
	} else {
		for _, p := range piece {
			segs = append(segs, url.PathEscape(p))
		}
	}
	base := "/" + strings.Join(segs, "/")
	switch face.Kind {
	case "app":
		if face.App != "" {
			return base + "?app=" + url.QueryEscape(face.App)
		}
	case "view":
		if face.View != "" {
			return base + "?view=" + url.QueryEscape(face.View)
		}
	}
	return base
}

// DecidePageView implements the pure decision function of apps/p4/src/things/page-view.ts.
func DecidePageView(
	route PageRoute,
	rows PathRows,
	real bool,
	follows bool,
	apps *RegisteredApps,
	app AppPick,
	pick ViewPick,
) PageDecision {
	switch route.Kind {
	case "me":
		return PageDecision{Kind: "shown", Shown: PageShown{Kind: "me"}}
	case "unknown":
		return PageDecision{Kind: "shown", Shown: PageShown{Kind: "unknown"}}
	case "home":
		return decideFromHome(route, app)
	case "target":
		if rows.Kind == "loading" {
			return PageDecision{Kind: "wait"}
		}
		if rows.Kind == "denied" {
			return PageDecision{Kind: "shown", Shown: PageShown{Kind: "denied", Refused: false}}
		}
		if !real {
			if follows {
				return decideFollowed(route, rows.Rows, apps)
			}
			return PageDecision{Kind: "shown", Shown: PageShown{Kind: "denied", Refused: false}}
		}
		if route.Face.Kind == "settings" {
			if app.Kind == "loading" {
				return PageDecision{Kind: "wait"}
			}
			if app.Kind == "app" && app.App.Settings != nil {
				choice := FaceApp(app.App.App)
				return PageDecision{
					Kind: "replace",
					Path: TargetPath(route.Path, route.Target, choice, app.App.Settings...),
				}
			}
			return decideSettingsFace(route, rows.Rows, rows.End, pick)
		}
		switch app.Kind {
		case "loading":
			return PageDecision{Kind: "wait"}
		case "app":
			return decideFromApp(route, rows.Rows, rows.End, app)
		default:
			return decideFromPick(route, rows.Rows, rows.End, pick)
		}
	default:
		return PageDecision{Kind: "shown", Shown: PageShown{Kind: "unknown"}}
	}
}

func decideFromHome(route PageRoute, app AppPick) PageDecision {
	switch app.Kind {
	case "loading":
		return PageDecision{Kind: "wait"}
	case "none":
		return PageDecision{Kind: "shown", Shown: PageShown{Kind: "nothing"}}
	case "app":
		if route.App == nil || route.App.App != app.App.App {
			return PageDecision{Kind: "replace", Path: HomePath(route.Piece, FaceApp(app.App.App))}
		}
		a := app.App
		return PageDecision{
			Kind: "shown",
			Shown: PageShown{
				Kind:   "app",
				App:    &a,
				Choice: *route.App,
				Root:   nil,
				Apps:   app.Apps,
				Target: nil,
				Path:   nil,
				End:    nil,
				Focus:  nil,
				Piece:  route.Piece,
			},
		}
	default:
		return PageDecision{Kind: "wait"}
	}
}

func decideFromApp(route PageRoute, path []things.PathRow, end *string, app AppPick) PageDecision {
	choice := route.Face
	if choice.Kind != "app" || choice.App != app.App.App {
		return PageDecision{
			Kind: "replace",
			Path: TargetPath(route.Path, route.Target, FaceApp(app.App.App), route.Piece...),
		}
	}
	start := route.Target.Kind == "workspace" && app.Root != nil && route.Target.Workspace == *app.Root
	var focus *Target
	if !start {
		t := route.Target
		focus = &t
	}
	a := app.App
	t := route.Target
	return PageDecision{
		Kind: "shown",
		Shown: PageShown{
			Kind:   "app",
			App:    &a,
			Choice: choice,
			Root:   app.Root,
			Apps:   app.Apps,
			Target: &t,
			Path:   path,
			End:    end,
			Focus:  focus,
			Piece:  route.Piece,
		},
	}
}

func decideSettingsFace(route PageRoute, path []things.PathRow, end *string, pick ViewPick) PageDecision {
	if len(route.Piece) > 0 || route.Stray {
		return PageDecision{Kind: "replace", Path: TargetPath(route.Path, route.Target, FaceSettings())}
	}
	switch pick.Kind {
	case "loading":
		return PageDecision{Kind: "wait"}
	case "denied":
		return PageDecision{Kind: "shown", Shown: PageShown{Kind: "denied", Refused: false}}
	default:
		t := route.Target
		return PageDecision{
			Kind: "shown",
			Shown: PageShown{
				Kind:    "target",
				Target:  &t,
				Path:    path,
				End:     end,
				Face:    FaceSettings(),
				Area:    "main",
				Content: &PageContent{Kind: "settings"},
			},
		}
	}
}

func decideFromPick(route PageRoute, path []things.PathRow, end *string, pick ViewPick) PageDecision {
	switch pick.Kind {
	case "loading":
		return PageDecision{Kind: "wait"}
	case "denied":
		return PageDecision{Kind: "shown", Shown: PageShown{Kind: "denied", Refused: false}}
	case "settings":
		return PageDecision{Kind: "replace", Path: TargetPath(route.Path, route.Target, FaceSettings())}
	case "none":
		t := route.Target
		return PageDecision{
			Kind: "shown",
			Shown: PageShown{
				Kind:    "target",
				Target:  &t,
				Path:    path,
				End:     end,
				Face:    FaceNone(),
				Area:    "main",
				Content: &PageContent{Kind: "none"},
			},
		}
	case "view":
		if route.Face.Kind != "view" || route.Face.View != pick.View {
			return PageDecision{
				Kind: "replace",
				Path: TargetPath(route.Path, route.Target, FaceView(pick.View), route.Piece...),
			}
		}
		t := route.Target
		area := pick.Area
		if area == "" {
			area = "main"
		}
		return PageDecision{
			Kind: "shown",
			Shown: PageShown{
				Kind:    "target",
				Target:  &t,
				Path:    path,
				End:     end,
				Face:    FaceView(pick.View),
				Area:    area,
				Content: &PageContent{Kind: "view", View: pick.View, Piece: route.Piece},
			},
		}
	default:
		return PageDecision{Kind: "wait"}
	}
}

func decideFollowed(route PageRoute, rows []things.PathRow, apps *RegisteredApps) PageDecision {
	if apps == nil {
		return PageDecision{Kind: "wait"}
	}
	ids := make([]string, len(rows))
	for i, r := range rows {
		ids[i] = r.Workspace
	}
	if route.Face.Kind == "app" {
		if _, ok := apps.ByID[route.Face.App]; !ok {
			return PageDecision{Kind: "replace", Path: TargetPath(ids, route.Target, FaceNone())}
		}
	}
	return PageDecision{Kind: "replace", Path: TargetPath(ids, route.Target, route.Face, route.Piece...)}
}

// WayUpStartIndex computes the initial path index tried by useWayUp when a previously shown target
// disappears: parent (`len(path)-2`) for a workspace, or its own workspace (`len(path)-1`) for a
// thing, person, or group.
func WayUpStartIndex(route PageRoute) int {
	if route.Kind != "target" {
		return -1
	}
	if route.Target.Kind == "workspace" {
		return len(route.Path) - 2
	}
	return len(route.Path) - 1
}

// WayUpReplace builds the replacement address when workspace rows at an ancestor are ready,
// preserving the route's ?app= if any.
func WayUpReplace(route PageRoute, rows []things.PathRow) string {
	ids := make([]string, len(rows))
	for i, r := range rows {
		ids[i] = r.Workspace
	}
	ws := ids[len(ids)-1]
	face := FaceNone()
	if route.Face.Kind == "app" {
		face = route.Face
	}
	return TargetPath(ids, Target{Kind: "workspace", Workspace: ws}, face)
}
