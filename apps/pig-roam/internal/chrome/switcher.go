package chrome

import (
	"net/url"
	"strings"

	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// The app switcher's entries (target §21 "The chrome"): every listed app
// (`appView`'s `listed`), in plugin order, named by its title. Each entry
// carries its address: the current path with `?app=` (with no path, as on a
// denied or loading page or at home, home with `?app=`). The trigger names only
// an app: the one drawing the page by its title, Home at home with no app, else
// "Apps" (a page no app draws, or an app whose plugin just left the registry).
//
// Upstream: apps/p4/plugins/chrome/switcher.ts (with route URL builders from
// src/api/v1/web/route.ts).

// TargetKind names what a Target refers to.
type TargetKind string

const (
	TargetWorkspace TargetKind = "workspace"
	TargetThing     TargetKind = "thing"
	TargetPerson    TargetKind = "person"
	TargetGroup     TargetKind = "group"
)

// Target identifies a workspace, thing, person, or group on a path.
type Target struct {
	Kind      TargetKind
	Workspace string
	Thing     string
	Person    string
	Group     string
}

// PathRow is one workspace segment along a page's path.
type PathRow struct {
	Workspace string
	Name      string
}

// FaceKind names the face in which a target is opened.
type FaceKind string

const (
	FaceNone     FaceKind = "none"
	FaceApp      FaceKind = "app"
	FaceView     FaceKind = "view"
	FaceSettings FaceKind = "settings"
)

// Face is the query/face choice of a route (`?app=`, `?view=`, settings, or none).
type Face struct {
	Kind FaceKind
	App  string
	View string
}

// RegisteredApp describes an app registered in the page's Apps registry.
type RegisteredApp struct {
	App    string
	Title  contracts.MessageData
	Listed bool
}

// RegisteredApps is an ordered registry of apps in plugin order.
type RegisteredApps struct {
	// Order preserves plugin registration order.
	Order []RegisteredApp
	// ByID indexes Order by app ID.
	ByID map[string]RegisteredApp
}

// NewRegisteredApps constructs a RegisteredApps preserving plugin order.
func NewRegisteredApps(apps ...RegisteredApp) *RegisteredApps {
	out := &RegisteredApps{
		Order: make([]RegisteredApp, 0, len(apps)),
		ByID:  make(map[string]RegisteredApp, len(apps)),
	}
	for _, a := range apps {
		if _, exists := out.ByID[a.App]; exists {
			continue
		}
		out.Order = append(out.Order, a)
		out.ByID[a.App] = a
	}
	return out
}

// PageKind classifies what the page currently shows (`PageShown.kind`).
type PageKind string

const (
	PageMe      PageKind = "me"
	PageUnknown PageKind = "unknown"
	PageLoading PageKind = "loading"
	PageDenied  PageKind = "denied"
	PageNothing PageKind = "nothing"
	PageApp     PageKind = "app"
	PageTarget  PageKind = "target"
)

// PageShown is what the page currently displays (upstream `PageShown`).
type PageShown struct {
	Kind    PageKind
	Refused bool
	App     *RegisteredApp
	Target  *Target
	Path    []PathRow
	End     string
	Piece   []string
	Face    Face
}

// SwitcherEntry is one entry in the switcher: an app and the path choosing it goes to.
type SwitcherEntry struct {
	App  RegisteredApp
	Path string
}

// Switcher is the switcher of a page: its trigger text and its entries.
type Switcher struct {
	Current string
	Entries []SwitcherEntry
}

// MessageRenderer renders a contracts.MessageData to localized text.
type MessageRenderer func(contracts.MessageData) string

// BuildSwitcher computes the switcher's trigger text and entries for page.
// If lang is nil, English is used. If renderText is nil, surfaces.RenderMessage
// with lang is used (falling back to the message key if not registered).
// Upstream: `useSwitcher` in apps/p4/plugins/chrome/switcher.ts.
func BuildSwitcher(page PageShown, apps *RegisteredApps, lang *surfaces.Language, renderText MessageRenderer) Switcher {
	tr := Messages.In(lang)
	appsLabel, _ := tr.T(MsgApps)
	homeLabel, _ := tr.T(MsgHome)
	if renderText == nil {
		renderText = func(msg contracts.MessageData) string {
			return surfaces.RenderMessage(msg, lang)
		}
	}
	// An app whose plugin left (an uninstall) is gone from the registry, its texts
	// with it, before the page host draws what comes in its place: named as no app until then.
	gone := page.Kind == PageApp && page.App != nil && apps != nil
	if gone {
		_, present := apps.ByID[page.App.App]
		gone = !present
	}
	var current string
	if gone {
		current = appsLabel
	} else {
		current = currentOf(page, homeLabel, appsLabel, renderText)
	}
	return Switcher{
		Current: current,
		Entries: SwitcherEntries(page, apps),
	}
}

// SwitcherEntries computes the listed app entries at page in plugin order.
// Upstream: `useSwitcherEntries` / `entriesOf` in apps/p4/plugins/chrome/switcher.ts.
func SwitcherEntries(page PageShown, apps *RegisteredApps) []SwitcherEntry {
	if apps == nil {
		return nil
	}
	var path []PathRow
	var target *Target
	if page.Kind == PageApp || page.Kind == PageTarget {
		path = page.Path
		target = page.Target
	}
	return entriesOf(apps, path, target)
}

func entriesOf(apps *RegisteredApps, path []PathRow, target *Target) []SwitcherEntry {
	ids := make([]string, len(path))
	for i, row := range path {
		ids[i] = row.Workspace
	}
	entries := make([]SwitcherEntry, 0, len(apps.Order))
	for _, app := range apps.Order {
		// An app not listed is reached another way.
		if !app.Listed {
			continue
		}
		choice := Face{Kind: FaceApp, App: app.App}
		var dest string
		if target == nil {
			dest = HomePath(nil, choice)
		} else {
			dest = TargetPath(ids, *target, choice, nil)
		}
		entries = append(entries, SwitcherEntry{App: app, Path: dest})
	}
	return entries
}

func currentOf(page PageShown, home string, apps string, renderText MessageRenderer) string {
	switch page.Kind {
	case PageApp:
		if page.App != nil {
			return renderText(page.App.Title)
		}
		return apps
	case PageNothing:
		return home
	default:
		return apps
	}
}

// HomePath builds the address of home drawn by face (none: "/") with piece.
// Upstream: `homePath` in src/api/v1/web/route.ts.
func HomePath(piece []string, face Face) string {
	p := "/"
	if len(piece) > 0 {
		segs := make([]string, 0, len(piece)+1)
		segs = append(segs, "-")
		segs = append(segs, piece...)
		p = pathOf(segs)
	}
	return withChoice(p, face)
}

// TargetPath builds the address of target at workspace path in face with piece.
// Upstream: `targetPath` in src/api/v1/web/route.ts.
func TargetPath(path []string, target Target, face Face, piece []string) string {
	segs := make([]string, 0, 1+len(path)+4+len(piece))
	segs = append(segs, "w")
	segs = append(segs, path...)
	segs = append(segs, targetSegments(target)...)
	if face.Kind == FaceSettings {
		segs = append(segs, "settings")
	}
	if len(piece) > 0 {
		segs = append(segs, "-")
		segs = append(segs, piece...)
	}
	return withChoice(pathOf(segs), face)
}

func targetSegments(target Target) []string {
	switch target.Kind {
	case TargetWorkspace:
		return nil
	case TargetThing:
		return []string{"t", target.Thing}
	case TargetPerson:
		return []string{"p", target.Person}
	case TargetGroup:
		return []string{"g", target.Group}
	default:
		return nil
	}
}

func withChoice(p string, face Face) string {
	switch face.Kind {
	case FaceApp:
		return p + "?app=" + face.App
	case FaceView:
		return p + "?view=" + face.View
	default:
		return p
	}
}

func pathOf(segments []string) string {
	encoded := make([]string, len(segments))
	for i, seg := range segments {
		encoded[i] = encodeSegment(seg)
	}
	return "/" + strings.Join(encoded, "/")
}

// encodeSegment matches JS `encodeURIComponent(segment).replaceAll("%3A", ":")`.
func encodeSegment(seg string) string {
	// url.PathEscape leaves ':' unescaped as well, and leaves some sub-delims
	// unescaped; to match encodeURIComponent accurately, escape RFC 3986 except
	// unreserved + !'()* and keep ':'.
	var b strings.Builder
	for i := 0; i < len(seg); i++ {
		c := seg[i]
		if (c >= 'A' && c <= 'Z') ||
			(c >= 'a' && c <= 'z') ||
			(c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.' || c == '!' ||
			c == '~' || c == '*' || c == '\'' || c == '(' || c == ')' ||
			c == ':' {
			b.WriteByte(c)
		} else {
			b.WriteString(url.QueryEscape(string([]byte{c})))
		}
	}
	// Note: url.QueryEscape turns space into '+', whereas encodeURIComponent uses %20.
	return strings.ReplaceAll(b.String(), "+", "%20")
}
