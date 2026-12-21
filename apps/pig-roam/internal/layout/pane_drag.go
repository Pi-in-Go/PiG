package layout

import (
	"math"
	"sort"
)

// Drags onto pane layouts: where a point falls (`DropAt`: the innermost layout
// under it and the place on its own groups, never a group of a layout nested
// inside it), outside drags (`OutsideDropAt` and `StartPaneDrag`) onto the
// innermost layout that accepts them, and pointer drag tracking (`FollowDrag`:
// movement threshold `DragStart`, release, cancel, and Escape).
//
// Upstream: apps/p4/plugins/layout/pane-drag.ts.

// PaneDropKindTarget is the kind of a PaneDrop carrying a target key.
const PaneDropKindTarget = "target"

// PaneDrop is what a component outside a layout drags onto one: a target, by
// its key (a tab's).
// Upstream: pane-drag.ts:12.
type PaneDrop struct {
	Kind string `json:"kind"`
	Key  string `json:"key"`
}

// DropTargetKind distinguishes a drop on a group's tab bar from a drop on its
// body.
type DropTargetKind string

const (
	// DropTargetTabs targets a group's tab bar at an insertion index.
	DropTargetTabs DropTargetKind = "tabs"
	// DropTargetBody targets a group's body at an edge or its center.
	DropTargetBody DropTargetKind = "body"
)

// DropTarget is where a dragged pane would drop on a layout: into a group's
// tab bar at an index, or on its body's edge or middle.
// Upstream: pane-drag.ts:15-17.
type DropTarget struct {
	Kind      DropTargetKind `json:"kind"`
	PaneGroup PaneGroupID    `json:"paneGroup"`
	// Index is set when Kind == DropTargetTabs.
	Index int `json:"index,omitempty"`
	// Edge is set when Kind == DropTargetBody.
	Edge PaneDropEdge `json:"edge,omitempty"`
}

// Ghost is what a drag shows while it moves: its pane's title, optional icon
// identifier, and pointer coordinates.
// Upstream: pane-drag.ts:20-25.
type Ghost struct {
	Title string  `json:"title"`
	Icon  string  `json:"icon,omitempty"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
}

// DOM custom event names and attribute used by outside drags to communicate
// across module boundaries.
// Upstream: pane-drag.ts:33-39.
const (
	EventPreview = "p4:pane-preview"
	EventDrop    = "p4:pane-drop"
	AttrAccepts  = "data-pane-drops"
)

// PassingDrag is the payload of a Preview when a drag is over a layout.
type PassingDrag struct {
	Target *DropTarget `json:"target,omitempty"`
	Ghost  Ghost       `json:"ghost"`
}

// Preview is what EventPreview carries: the drag over the layout, or Passing
// nil when it left.
// Upstream: pane-drag.ts:42-44.
type Preview struct {
	Passing *PassingDrag `json:"passing"`
}

// Dropped is what EventDrop carries.
// Upstream: pane-drag.ts:47.
type Dropped struct {
	At   PaneDropAt `json:"at"`
	Drop PaneDrop   `json:"drop"`
}

// EdgeFraction is how close to a body's edge (a share of its size) a drop
// splits there.
// Upstream: pane-drag.ts:50 (`EDGE`).
const EdgeFraction = 0.25

// DragStart is how far (px) a pointer moves before it drags.
// Upstream: pane-drag.ts:121 (`DRAG_START`).
const DragStart = 6.0

// Rect is an axis-aligned bounding box (matching DOMRect).
type Rect struct {
	Left   float64
	Top    float64
	Width  float64
	Height float64
}

// Point is a 2D pointer position.
type Point struct {
	X float64
	Y float64
}

// TabBarTarget computes the insertion index on a group's tab bar from the
// bounding boxes of its tabs and pointer coordinate x.
// Upstream: pane-drag.ts:99-104.
func TabBarTarget(paneGroup PaneGroupID, tabBoxes []Rect, x float64) DropTarget {
	index := len(tabBoxes)
	for i, box := range tabBoxes {
		if x < box.Left+box.Width/2 {
			index = i
			break
		}
	}
	return DropTarget{
		Kind:      DropTargetTabs,
		PaneGroup: paneGroup,
		Index:     index,
	}
}

// BodyTarget computes which edge (or center) of a group's body (x, y) falls on.
// Upstream: pane-drag.ts:108-117.
func BodyTarget(paneGroup PaneGroupID, body Rect, x, y float64) DropTarget {
	across := (x - body.Left) / body.Width
	down := (y - body.Top) / body.Height
	type candidate struct {
		edge     PaneDropEdge
		distance float64
	}
	edges := []candidate{
		{DropEdgeLeft, across},
		{DropEdgeRight, 1 - across},
		{DropEdgeTop, down},
		{DropEdgeBottom, 1 - down},
	}
	sort.SliceStable(edges, func(i, j int) bool {
		return edges[i].distance < edges[j].distance
	})
	chosen := DropEdgeCenter
	if edges[0].distance < EdgeFraction {
		chosen = edges[0].edge
	}
	return DropTarget{
		Kind:      DropTargetBody,
		PaneGroup: paneGroup,
		Edge:      chosen,
	}
}

// HitNode models the DOM hierarchy inspected by DropAt, OutsideDropAt, and
// StartPaneDrag without requiring a browser DOM.
type HitNode struct {
	Parent       *HitNode
	IsLayout     bool
	AcceptsDrops bool
	PaneGroup    PaneGroupID
	IsTabBar     bool
	TabBoxes     []Rect
	BodyRect     *Rect

	// OnPreview and OnDrop receive events dispatched to layout roots.
	OnPreview func(Preview)
	OnDrop    func(Dropped)
}

func (n *HitNode) closestLayout() *HitNode {
	for cur := n; cur != nil; cur = cur.Parent {
		if cur.IsLayout {
			return cur
		}
	}
	return nil
}

func (n *HitNode) closestGroup() *HitNode {
	for cur := n; cur != nil; cur = cur.Parent {
		if cur.PaneGroup != "" {
			return cur
		}
	}
	return nil
}

func (n *HitNode) closestTabBar() *HitNode {
	for cur := n; cur != nil; cur = cur.Parent {
		if cur.IsTabBar {
			return cur
		}
	}
	return nil
}

// DropHit is the result of DropAt or OutsideDropAt: the matched layout root
// and optional drop target on one of its own groups.
type DropHit struct {
	Root   *HitNode
	Target *DropTarget
}

// DropAt resolves where (x, y) falls given the hit-tested element at (x, y):
// the innermost layout's root under it, and the place on one of that layout's
// own groups (nil Target where the point is on the layout but no group of its
// own, such as over a nested layout's group).
// Upstream: pane-drag.ts:57-66.
func DropAt(element *HitNode, x, y float64) *DropHit {
	if element == nil {
		return nil
	}
	root := element.closestLayout()
	if root == nil {
		return nil
	}
	group := element.closestGroup()
	var target *DropTarget
	if group != nil && group.closestLayout() == root {
		target = targetOn(group, element, x, y)
	}
	return &DropHit{Root: root, Target: target}
}

// OutsideDropAt resolves where (x, y) falls for a drag from outside any layout:
// the innermost layout under element that accepts outside drops (`AcceptsDrops`),
// and the place on the group of that layout the point is in, a nested layout
// inside it counting as that group's body.
// Upstream: pane-drag.ts:73-90.
func OutsideDropAt(element *HitNode, x, y float64) *DropHit {
	if element == nil {
		return nil
	}
	for root := element.closestLayout(); root != nil; {
		if root.AcceptsDrops {
			group := element.closestGroup()
			for group != nil && group.closestLayout() != root {
				if group.Parent == nil {
					group = nil
				} else {
					group = group.Parent.closestGroup()
				}
			}
			var target *DropTarget
			if group != nil {
				target = targetOn(group, element, x, y)
			}
			return &DropHit{Root: root, Target: target}
		}
		if root.Parent == nil {
			break
		}
		root = root.Parent.closestLayout()
	}
	return nil
}

// targetOn computes the DropTarget on group for element at (x, y).
// Upstream: pane-drag.ts:93-118.
func targetOn(group, element *HitNode, x, y float64) *DropTarget {
	if group == nil || group.PaneGroup == "" {
		return nil
	}
	if bar := element.closestTabBar(); bar != nil && bar.closestGroup() == group {
		t := TabBarTarget(group.PaneGroup, bar.TabBoxes, x)
		return &t
	}
	if group.BodyRect == nil {
		return nil
	}
	t := BodyTarget(group.PaneGroup, *group.BodyRect, x, y)
	return &t
}

// PointerEvent carries the pointer fields used by FollowDrag.
type PointerEvent struct {
	PointerID int
	ClientX   float64
	ClientY   float64
}

// DragFollower tracks one pointer drag begun by FollowDrag.
// Upstream: pane-drag.ts:128-161.
type DragFollower struct {
	pointerID int
	startX    float64
	startY    float64
	dragging  bool
	active    bool
	moved     func(x, y float64)
	ended     func(at *Point)
}

// FollowDrag starts tracking a pointer drag begun by start: calls moved with
// each position once the pointer has moved at least DragStart pixels, then
// ended with the final position on PointerUp (or nil if never past DragStart,
// or if cancelled via PointerCancel or KeyDown("Escape")).
// Upstream: pane-drag.ts:128-161.
func FollowDrag(start PointerEvent, moved func(x, y float64), ended func(at *Point)) *DragFollower {
	return &DragFollower{
		pointerID: start.PointerID,
		startX:    start.ClientX,
		startY:    start.ClientY,
		active:    true,
		moved:     moved,
		ended:     ended,
	}
}

// Active reports whether the follower is still listening for events.
func (f *DragFollower) Active() bool { return f.active }

// Dragging reports whether the pointer has crossed the DragStart threshold.
func (f *DragFollower) Dragging() bool { return f.dragging }

// PointerMove processes a pointermove event.
func (f *DragFollower) PointerMove(ev PointerEvent) {
	if !f.active || ev.PointerID != f.pointerID {
		return
	}
	if !f.dragging && math.Hypot(ev.ClientX-f.startX, ev.ClientY-f.startY) < DragStart {
		return
	}
	f.dragging = true
	if f.moved != nil {
		f.moved(ev.ClientX, ev.ClientY)
	}
}

// PointerUp processes a pointerup event.
func (f *DragFollower) PointerUp(ev PointerEvent) {
	if !f.active || ev.PointerID != f.pointerID {
		return
	}
	f.stop(&Point{X: ev.ClientX, Y: ev.ClientY})
}

// PointerCancel processes a pointercancel event.
func (f *DragFollower) PointerCancel(ev PointerEvent) {
	if !f.active || ev.PointerID != f.pointerID {
		return
	}
	f.stop(nil)
}

// KeyDown processes a keydown event; "Escape" cancels the drag.
func (f *DragFollower) KeyDown(key string) {
	if !f.active || key != "Escape" {
		return
	}
	f.stop(nil)
}

func (f *DragFollower) stop(at *Point) {
	if !f.active {
		return
	}
	f.active = false
	if f.ended != nil {
		if f.dragging {
			f.ended(at)
		} else {
			f.ended(nil)
		}
	}
}

// StartPaneDrag starts dragging drop (titled title) from outside any layout,
// using hitTest(x, y) to locate the element under the pointer. The layout under
// the pointer receives Preview callbacks while hovering and a Dropped callback
// on release (a tab bar target counts as DropEdgeCenter).
// Upstream: pane-drag.ts:167-198.
func StartPaneDrag(drop PaneDrop, title string, start PointerEvent, hitTest func(x, y float64) *HitNode) *DragFollower {
	var shown *HitNode
	show := func(root *HitNode, passing *PassingDrag) {
		if shown != nil && shown != root {
			if shown.OnPreview != nil {
				shown.OnPreview(Preview{Passing: nil})
			}
		}
		shown = root
		if root != nil && root.OnPreview != nil {
			root.OnPreview(Preview{Passing: passing})
		}
	}
	return FollowDrag(
		start,
		func(x, y float64) {
			over := OutsideDropAt(hitTest(x, y), x, y)
			if over == nil {
				show(nil, nil)
				return
			}
			show(over.Root, &PassingDrag{
				Target: over.Target,
				Ghost:  Ghost{Title: title, X: x, Y: y},
			})
		},
		func(at *Point) {
			var over *DropHit
			if at != nil {
				over = OutsideDropAt(hitTest(at.X, at.Y), at.X, at.Y)
			}
			show(nil, nil)
			if over == nil || over.Target == nil {
				return
			}
			edge := over.Target.Edge
			if over.Target.Kind == DropTargetTabs {
				edge = DropEdgeCenter
			}
			dropped := Dropped{
				At:   PaneDropAt{PaneGroup: over.Target.PaneGroup, Edge: edge},
				Drop: drop,
			}
			if over.Root.OnDrop != nil {
				over.Root.OnDrop(dropped)
			}
		},
	)
}
