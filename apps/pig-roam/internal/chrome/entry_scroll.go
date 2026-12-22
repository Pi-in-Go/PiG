package chrome

import (
	"net/url"
	"strings"
)

// The main area at each history entry: its scroll position, and the keyboard's
// scrolling. Ports the pure URL-drawing comparison, focus rules, and entry
// arrival/replace/restore state machine from `entry-scroll.ts`.
//
// Upstream: apps/p4/plugins/chrome/entry-scroll.ts.

// MainShows is what the main area shows: loading, a view in main (scroller), or
// a whole-page view (no scroller).
type MainShows string

const (
	ShowsLoading MainShows = "loading"
	ShowsMain    MainShows = "main"
	ShowsPage    MainShows = "page"
)

// ArrivalKind is how far the current history entry's arrival got.
type ArrivalKind string

const (
	ArrivalLoading   ArrivalKind = "loading"
	ArrivalDrawn     ArrivalKind = "drawn"
	ArrivalRestoring ArrivalKind = "restoring"
)

// Arrival records the entry the page is at and its restore state.
type Arrival struct {
	Kind    ArrivalKind
	Entry   string
	Restore Waiting
}

// FocusTarget identifies which element received or lost focus in the document.
type FocusTarget int

const (
	FocusTargetOther FocusTarget = iota
	FocusTargetMain
	FocusTargetBody
)

// ScrollFocusSurface provides the document/element focus hooks needed by
// EntryScrollController.
type ScrollFocusSurface interface {
	CurrentEntryID() string
	HasDocumentFocus() bool
	ActiveTarget() (target FocusTarget, active bool)
	TakeFocus()
	RemoveTabIndex()
}

// EntryScrollController implements the scroll position and focus state machine
// of upstream `useEntryScroll`.
type EntryScrollController struct {
	scroller  RestoreScroller
	host      RestoreHost
	surface   ScrollFocusSurface
	positions *EntryPositions

	arrival  *Arrival
	clipped  bool
	owed     bool
	bodyHeld bool
	decided  string
	hasDecid bool
}

// NewEntryScrollController creates a controller managing scroller's per-entry
// scroll positions and keyboard focus.
func NewEntryScrollController(
	scroller RestoreScroller,
	host RestoreHost,
	surface ScrollFocusSurface,
	positions *EntryPositions,
) *EntryScrollController {
	if positions == nil {
		positions = NewEntryPositions(nil)
	}
	return &EntryScrollController{
		scroller:  scroller,
		host:      host,
		surface:   surface,
		positions: positions,
	}
}

// Positions returns the controller's EntryPositions store.
func (c *EntryScrollController) Positions() *EntryPositions {
	return c.positions
}

// Arrival returns the current Arrival state (nil before first Sync).
func (c *EntryScrollController) Arrival() *Arrival {
	return c.arrival
}

// Leave records the current entry's scroll position when leaving it (on
// non-replace navigation, pagehide, or unmount).
func (c *EntryScrollController) Leave() {
	if c.arrival != nil && c.arrival.Kind == ArrivalRestoring && c.arrival.Restore != nil {
		c.arrival.Restore.Yielded()
	}
	at := c.arrival
	if at == nil || at.Kind != ArrivalDrawn || c.clipped || at.Entry != c.surface.CurrentEntryID() {
		return
	}
	c.positions.Set(at.Entry, Position{
		Top:  c.scroller.ScrollTop(),
		Left: c.scroller.ScrollLeft(),
	})
}

// OnNavigate handles a Navigation API `navigate` event (`navigationType`).
// Non-replace navigations record the outgoing entry's scroll position.
func (c *EntryScrollController) OnNavigate(navigationType string) {
	if navigationType != "replace" {
		c.Leave()
	}
}

// OnCurrentEntryChange handles a Navigation API `currententrychange` event.
// A replace keeping the same drawing hands the position and arrival on.
func (c *EntryScrollController) OnCurrentEntryChange(navigationType, fromID, fromURL, nowID, nowURL string) {
	if navigationType != "replace" || nowID == "" {
		return
	}
	if !SameDrawing(fromURL, nowURL) {
		return
	}
	c.positions.Move(fromID, nowID)
	if c.arrival != nil && c.arrival.Entry == fromID {
		updated := *c.arrival
		updated.Entry = nowID
		c.arrival = &updated
	}
}

// OnPageHide handles `pagehide`.
func (c *EntryScrollController) OnPageHide() {
	c.Leave()
}

// OnWindowFocus handles window `focus` (takes owed focus if nothing holds it).
func (c *EntryScrollController) OnWindowFocus() {
	if !c.owed {
		return
	}
	c.owed = false
	if !c.isFocusHeld() {
		c.surface.TakeFocus()
	}
}

// OnWindowBlur handles window `blur` (clears tabindex when an inner iframe took focus).
func (c *EntryScrollController) OnWindowBlur() {
	if c.surface.HasDocumentFocus() {
		c.surface.RemoveTabIndex()
	}
}

// OnDocumentFocus handles capture-phase document `focus`.
func (c *EntryScrollController) OnDocumentFocus(target FocusTarget) {
	c.bodyHeld = target == FocusTargetBody
	if target != FocusTargetMain {
		c.surface.RemoveTabIndex()
	}
}

// OnDocumentBlur handles capture-phase document `blur`.
func (c *EntryScrollController) OnDocumentBlur(target FocusTarget) {
	if target == FocusTargetBody && c.surface.HasDocumentFocus() {
		c.bodyHeld = false
	}
}

// OnPointerDown handles capture-phase pointerdown on main.
func (c *EntryScrollController) OnPointerDown() {
	c.owed = false
	c.surface.RemoveTabIndex()
}

// Unmount records the outgoing position and stops any active restore.
func (c *EntryScrollController) Unmount() {
	c.Leave()
	if c.arrival != nil && c.arrival.Kind == ArrivalRestoring && c.arrival.Restore != nil {
		c.arrival.Restore.Stop()
	}
}

// Sync runs the arrival layout effect for the current (entry, shows) pair.
func (c *EntryScrollController) Sync(entry string, shows MainShows) {
	before := c.arrival
	if before == nil || before.Entry != entry {
		if before != nil && before.Kind == ArrivalRestoring && before.Restore != nil {
			before.Restore.Stop()
		}
		c.arrival = &Arrival{Kind: ArrivalLoading, Entry: entry}
		c.owed = false
		c.hasDecid = false
		c.decided = ""
	}
	at := c.arrival
	if shows == ShowsLoading {
		return
	}
	fromWhole := c.clipped
	c.clipped = shows == ShowsPage
	if at.Kind == ArrivalLoading {
		var pos Position
		var hasPos bool
		if shows == ShowsMain {
			pos, hasPos = c.positions.Get(entry)
		}
		if !hasPos && fromWhole {
			c.scroller.ScrollTo(0, 0)
		}
		var restored Restored
		if !hasPos {
			restored = Reached
		} else {
			restored = Restore(c.scroller, c.host, pos, func() {
				now := c.arrival
				if now != nil && now.Kind == ArrivalRestoring && now.Restore == restored.Waiting {
					c.arrival = &Arrival{Kind: ArrivalDrawn, Entry: now.Entry}
				}
			})
		}
		if restored.Kind == RestoredWaiting {
			c.arrival = &Arrival{Kind: ArrivalRestoring, Entry: entry, Restore: restored.Waiting}
		} else {
			c.arrival = &Arrival{Kind: ArrivalDrawn, Entry: entry}
		}
	}
	// Also at an entry a replace handed the arrival on to: the control that had focus may be gone.
	if shows != ShowsMain || (c.hasDecid && c.decided == entry) {
		return
	}
	c.hasDecid = true
	c.decided = entry
	if !c.surface.HasDocumentFocus() {
		c.owed = true
	} else if !c.isFocusHeld() {
		c.surface.TakeFocus()
	}
}

func (c *EntryScrollController) isFocusHeld() bool {
	target, active := c.surface.ActiveTarget()
	return FocusHeld(!active, target == FocusTargetBody, c.bodyHeld)
}

// FocusHeld reports whether an element holds the focus: any element other than
// body, or body when bodyHeld is true (a script focused it).
// Upstream: `focusHeld` in apps/p4/plugins/chrome/entry-scroll.ts.
func FocusHeld(activeIsNil, activeIsBody, bodyHeld bool) bool {
	return !activeIsNil && (!activeIsBody || bodyHeld)
}

// SameDrawing reports whether two absolute URLs draw the main area the same
// way: the same path up to its `-` piece segment and the same decoded query
// parameters (order-preserving). Empty or malformed URLs return false.
// Upstream: `sameDrawing` in apps/p4/plugins/chrome/entry-scroll.ts.
func SameDrawing(from, to string) bool {
	if from == "" || to == "" {
		return false
	}
	a, errA := url.Parse(from)
	b, errB := url.Parse(to)
	if errA != nil || errB != nil || a.Scheme == "" || b.Scheme == "" {
		return false
	}
	if a.RawQuery != b.RawQuery && !SameQuery(a.RawQuery, b.RawQuery) {
		return false
	}
	pathA := a.RawPath
	if pathA == "" {
		pathA = a.EscapedPath()
	}
	pathB := b.RawPath
	if pathB == "" {
		pathB = b.EscapedPath()
	}
	before, okA := DrawingPath(pathA)
	after, okB := DrawingPath(pathB)
	if !okA || !okB || len(before) != len(after) {
		return false
	}
	for i := range before {
		if before[i] != after[i] {
			return false
		}
	}
	return true
}

type queryPair struct {
	name  string
	value string
}

// SameQuery reports whether two raw query strings (with or without leading `?`)
// contain the same decoded (name, value) pairs in the same order.
// Upstream: `sameQuery` in apps/p4/plugins/chrome/entry-scroll.ts.
func SameQuery(a, b string) bool {
	pa := parseQueryPairs(a)
	pb := parseQueryPairs(b)
	if len(pa) != len(pb) {
		return false
	}
	for i := range pa {
		if pa[i] != pb[i] {
			return false
		}
	}
	return true
}

func parseQueryPairs(raw string) []queryPair {
	raw = strings.TrimPrefix(raw, "?")
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, "&")
	out := make([]queryPair, 0, len(parts))
	for _, part := range parts {
		if part == "" {
			continue
		}
		name, value, _ := strings.Cut(part, "=")
		out = append(out, queryPair{
			name:  decodeQueryComponent(name),
			value: decodeQueryComponent(value),
		})
	}
	return out
}

func decodeQueryComponent(s string) string {
	decoded, err := url.QueryUnescape(s)
	if err != nil {
		return s
	}
	return decoded
}

// DrawingPath splits pathname into non-empty percent-decoded segments up to the
// first `-` segment (the view's piece). Returns (nil, false) on malformed
// percent-encoding.
// Upstream: `drawingPath` in apps/p4/plugins/chrome/entry-scroll.ts.
func DrawingPath(pathname string) ([]string, bool) {
	parts := strings.Split(pathname, "/")
	segments := make([]string, 0, len(parts))
	for _, part := range parts {
		if part == "" {
			continue
		}
		decoded, err := url.PathUnescape(part)
		if err != nil {
			return nil, false
		}
		if decoded == "-" {
			break
		}
		segments = append(segments, decoded)
	}
	return segments, true
}
