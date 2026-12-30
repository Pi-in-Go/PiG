package roamthings

import (
	"context"
	"sync"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

// The view host (`ViewHost`, `PageHost`): resolves target paths, cancels superseded or
// left-entry pending opens, tracks in-place refusals per screen, and computes target addresses.
// Upstream: apps/p4/src/things/view-host.ts.

// ViewHost opens another target in an optional face.
type ViewHost interface {
	OpenTarget(target Target, face ...Face)
}

// ShownPage captures what PageHost navigates from on one screen.
type ShownPage struct {
	Path   []things.PathRow
	App    *PageShown // non-nil when Kind == "app"
	Screen string
}

// ShownOf extracts ShownPage from PageShown and screen ID.
func ShownOf(page PageShown, screen string) ShownPage {
	switch page.Kind {
	case "app":
		cp := page
		return ShownPage{Path: page.Path, App: &cp, Screen: screen}
	case "target":
		return ShownPage{Path: page.Path, App: nil, Screen: screen}
	default:
		return ShownPage{Path: nil, App: nil, Screen: screen}
	}
}

// OpeningKind distinguishes opening in a face (keeping drawing app where appropriate)
// from leaving for a workspace's own address (`openWorkspace`).
type Opening struct {
	Kind string // "face" | "leave"
	Face Face
}

// AppOfMoveFunc resolves which app a workspace move goes to from a drawing app.
type AppOfMoveFunc func(current Face, path []things.PathRow, apps *RegisteredApps) Face

// AddressOf computes target's canonical address at path for opening from drawing app (if any).
func AddressOf(target Target, path []things.PathRow, opening Opening, app *PageShown, appOfMove AppOfMoveFunc) string {
	ids := make([]string, len(path))
	for i, r := range path {
		ids[i] = r.Workspace
	}
	if opening.Kind == "face" && opening.Face.Kind == "settings" {
		if target.Kind != "workspace" && target.Kind != "thing" {
			return TargetPath(ids, target, FaceNone())
		}
		if app == nil || app.App == nil || app.App.Settings == nil {
			return TargetPath(ids, target, FaceSettings())
		}
		return TargetPath(ids, target, app.Choice, app.App.Settings...)
	}
	return TargetPath(ids, target, FaceOf(target, path, opening, app, appOfMove))
}

// FaceOf computes the non-settings face for opening target from drawing app (if any).
func FaceOf(target Target, path []things.PathRow, opening Opening, drawing *PageShown, appOfMove AppOfMoveFunc) Face {
	if opening.Kind == "leave" {
		return FaceNone()
	}
	face := opening.Face
	switch face.Kind {
	case "settings":
		return FaceNone()
	case "app":
		return face
	case "view", "none":
		if drawing == nil || drawing.App == nil {
			return face
		}
		to := drawing.Choice
		if target.Kind == "workspace" && appOfMove != nil {
			to = appOfMove(drawing.Choice, path, drawing.Apps)
		}
		if face.Kind == "view" && to.App != drawing.App.App {
			return face
		}
		return to
	default:
		return FaceNone()
	}
}

// PageHostPathLocator asynchronously resolves a target's path rows (nil/empty means denied).
type PageHostPathLocator func(ctx context.Context, target Target) ([]things.PathRow, error)

// PageHost implements the page's default ViewHost: fast-path prefix navigation,
// single-pending-open cancellation, refusal tracking per screen, and listener notifications.
type PageHost struct {
	mu        sync.Mutex
	shown     ShownPage
	pending   context.CancelFunc
	refused   string
	listeners map[int]func()
	nextSub   int

	locate    PageHostPathLocator
	navigate  func(address string)
	appOfMove AppOfMoveFunc
	onError   func(msg string, err error)
}

// NewPageHost creates a PageHost wired to locate, navigate, optional appOfMove, and error reporter.
func NewPageHost(
	locate PageHostPathLocator,
	navigate func(address string),
	appOfMove AppOfMoveFunc,
	onError func(msg string, err error),
) *PageHost {
	return &PageHost{
		listeners: make(map[int]func()),
		locate:    locate,
		navigate:  navigate,
		appOfMove: appOfMove,
		onError:   onError,
	}
}

// Show updates what the page currently shows, cancelling pending opens on screen change,
// clearing refusals on screen change, and notifying subscribers when the drawing app changes.
func (h *PageHost) Show(shown ShownPage) {
	h.mu.Lock()
	if shown.Screen != h.shown.Screen {
		h.cancelLocked()
	}
	prevApp := ""
	if h.shown.App != nil && h.shown.App.App != nil {
		prevApp = h.shown.App.App.App
	}
	nextApp := ""
	if shown.App != nil && shown.App.App != nil {
		nextApp = shown.App.App.App
	}
	h.shown = shown
	notify := false
	if h.refused != "" && h.refused != shown.Screen {
		h.refused = ""
		notify = true
	} else if prevApp != nextApp {
		notify = true
	}
	h.mu.Unlock()
	if notify {
		h.tell()
	}
}

// DrawingApp returns the app ID currently drawing the page, or "".
func (h *PageHost) DrawingApp() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.shown.App != nil && h.shown.App.App != nil {
		return h.shown.App.App.App
	}
	return ""
}

// RefusedOn returns the screen ID on which a denied open is currently showing "Not available".
func (h *PageHost) RefusedOn() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.refused
}

// Subscribe registers a callback invoked on refusal or drawing-app changes and returns an unsubscribe func.
func (h *PageHost) Subscribe(changed func()) func() {
	h.mu.Lock()
	id := h.nextSub
	h.nextSub++
	h.listeners[id] = changed
	h.mu.Unlock()
	return func() {
		h.mu.Lock()
		delete(h.listeners, id)
		h.mu.Unlock()
	}
}

// CancelPending drops any in-flight asynchronous target open (e.g. when leaving the history entry).
func (h *PageHost) CancelPending() {
	h.mu.Lock()
	h.cancelLocked()
	h.mu.Unlock()
}

// OpenTarget opens target in the given face (defaults to FaceNone).
func (h *PageHost) OpenTarget(target Target, face ...Face) {
	f := FaceNone()
	if len(face) > 0 {
		f = face[0]
	}
	h.open(target, Opening{Kind: "face", Face: f})
}

// OpenWorkspace leaves for workspace's own address with no choice.
func (h *PageHost) OpenWorkspace(workspace string) {
	h.open(Target{Kind: "workspace", Workspace: workspace}, Opening{Kind: "leave"})
}

func (h *PageHost) open(target Target, opening Opening) {
	h.mu.Lock()
	h.cancelLocked()
	shown := h.shown
	for i, row := range shown.Path {
		if row.Workspace == target.Workspace {
			prefix := shown.Path[:i+1]
			h.mu.Unlock()
			if h.navigate != nil {
				h.navigate(AddressOf(target, prefix, opening, shown.App, h.appOfMove))
			}
			return
		}
	}
	if h.locate == nil {
		h.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	h.pending = cancel
	h.mu.Unlock()

	go func() {
		path, err := h.locate(ctx, target)
		if ctx.Err() != nil {
			return
		}
		h.mu.Lock()
		h.pending = nil
		h.mu.Unlock()
		cancel()
		if err != nil {
			if h.onError != nil {
				h.onError("pig-roam web: a target's path wasn't found", err)
			}
			return
		}
		if len(path) == 0 {
			h.mu.Lock()
			h.refused = shown.Screen
			h.mu.Unlock()
			h.tell()
			return
		}
		if h.navigate != nil {
			h.navigate(AddressOf(target, path, opening, shown.App, h.appOfMove))
		}
	}()
}

func (h *PageHost) cancelLocked() {
	if h.pending != nil {
		h.pending()
		h.pending = nil
	}
}

func (h *PageHost) tell() {
	h.mu.Lock()
	cbs := make([]func(), 0, len(h.listeners))
	for _, cb := range h.listeners {
		cbs = append(cbs, cb)
	}
	h.mu.Unlock()
	for _, cb := range cbs {
		cb()
	}
}
