package layout

import (
	"reflect"
	"testing"
)

func TestContractConstantsAndNames(t *testing.T) {
	if PluginName != "pi.layout" {
		t.Fatalf("PluginName = %q", PluginName)
	}
	if PluginID("panes") != "pi.layout.panes" {
		t.Fatalf("PluginID(panes) = %q", PluginID("panes"))
	}
	if PaneLayoutComponentID != "pi.layout.panes" {
		t.Fatalf("PaneLayoutComponentID = %q", PaneLayoutComponentID)
	}
	if EventPreview != "p4:pane-preview" || EventDrop != "p4:pane-drop" || AttrAccepts != "data-pane-drops" {
		t.Fatalf("unexpected drag constants: %q %q %q", EventPreview, EventDrop, AttrAccepts)
	}
	if EdgeFraction != 0.25 || DragStart != 6 {
		t.Fatalf("unexpected thresholds: EdgeFraction=%v DragStart=%v", EdgeFraction, DragStart)
	}
}

func TestTabBarAndBodyGeometry(t *testing.T) {
	tabs := []Rect{
		{Left: 0, Top: 0, Width: 100, Height: 30},
		{Left: 100, Top: 0, Width: 100, Height: 30},
	}
	for _, tc := range []struct {
		x    float64
		want int
	}{
		{10, 0},
		{49.9, 0},
		{50, 1},
		{149.9, 1},
		{150, 2},
		{300, 2},
	} {
		got := TabBarTarget(groupG1, tabs, tc.x)
		if got.Kind != DropTargetTabs || got.PaneGroup != groupG1 || got.Index != tc.want {
			t.Fatalf("x=%v: got %+v, want index %d", tc.x, got, tc.want)
		}
	}

	body := Rect{Left: 100, Top: 200, Width: 400, Height: 200}
	for _, tc := range []struct {
		name string
		x, y float64
		want PaneDropEdge
	}{
		{"left edge", 120, 300, DropEdgeLeft},
		{"right edge", 480, 300, DropEdgeRight},
		{"top edge", 300, 220, DropEdgeTop},
		{"bottom edge", 300, 380, DropEdgeBottom},
		{"center", 300, 300, DropEdgeCenter},
		// Exactly 0.25 is not < EdgeFraction, so center.
		{"exact 0.25 boundary", 200, 300, DropEdgeCenter},
	} {
		got := BodyTarget(groupG2, body, tc.x, tc.y)
		if got.Kind != DropTargetBody || got.PaneGroup != groupG2 || got.Edge != tc.want {
			t.Fatalf("%s: got %+v, want edge %s", tc.name, got, tc.want)
		}
	}
}

func TestDropAtAndOutsideDropAtNesting(t *testing.T) {
	// Outer layout (accepts outside drops) -> outerGroup (g1) -> inner layout (no accepts) -> innerGroup (g1).
	outerBody := Rect{Left: 0, Top: 0, Width: 400, Height: 400}
	innerBody := Rect{Left: 50, Top: 50, Width: 200, Height: 200}

	outerLayout := &HitNode{IsLayout: true, AcceptsDrops: true}
	outerGroup := &HitNode{Parent: outerLayout, PaneGroup: groupG1, BodyRect: &outerBody}
	outerTabs := &HitNode{
		Parent:   outerGroup,
		IsTabBar: true,
		TabBoxes: []Rect{{Left: 0, Top: 0, Width: 80, Height: 30}},
	}
	innerLayout := &HitNode{Parent: outerGroup, IsLayout: true, AcceptsDrops: false}
	innerGroup := &HitNode{Parent: innerLayout, PaneGroup: groupG2, BodyRect: &innerBody}
	innerLeaf := &HitNode{Parent: innerGroup}

	// Outside any layout -> nil.
	if got := DropAt(&HitNode{}, 10, 10); got != nil {
		t.Fatalf("expected nil outside layout, got %+v", got)
	}

	// Hovering over outer's tab bar hits outer layout + tabs target.
	hitTabs := DropAt(outerTabs, 20, 15)
	if hitTabs == nil || hitTabs.Root != outerLayout || hitTabs.Target == nil || hitTabs.Target.Kind != DropTargetTabs || hitTabs.Target.Index != 0 {
		t.Fatalf("unexpected outer tabs hit: %+v", hitTabs)
	}

	// Hovering inside inner layout: DropAt resolves to innerLayout and innerGroup (never outer).
	hitInner := DropAt(innerLeaf, 60, 150)
	if hitInner == nil || hitInner.Root != innerLayout || hitInner.Target == nil || hitInner.Target.PaneGroup != groupG2 || hitInner.Target.Edge != DropEdgeLeft {
		t.Fatalf("unexpected inner hit: %+v", hitInner)
	}

	// Hovering on innerLayout itself (no group of its own): Target is nil (does not leak to outerGroup).
	hitInnerRoot := DropAt(innerLayout, 200, 200)
	if hitInnerRoot == nil || hitInnerRoot.Root != innerLayout || hitInnerRoot.Target != nil {
		t.Fatalf("expected innerLayout with nil target, got %+v", hitInnerRoot)
	}

	// OutsideDropAt skips non-accepting innerLayout and resolves to outerLayout + outerGroup.
	outside := OutsideDropAt(innerLeaf, 350, 200)
	if outside == nil || outside.Root != outerLayout || outside.Target == nil || outside.Target.PaneGroup != groupG1 || outside.Target.Edge != DropEdgeRight {
		t.Fatalf("unexpected outside hit: %+v", outside)
	}

	// When outer does not accept drops either, OutsideDropAt returns nil.
	outerLayout.AcceptsDrops = false
	if got := OutsideDropAt(innerLeaf, 350, 200); got != nil {
		t.Fatalf("expected nil when no layout accepts drops, got %+v", got)
	}
}

func TestFollowDragAndStartPaneDrag(t *testing.T) {
	t.Run("threshold, pointer filtering, and release", func(t *testing.T) {
		var moves []Point
		var endedAt *Point
		endedCalled := false

		f := FollowDrag(
			PointerEvent{PointerID: 1, ClientX: 100, ClientY: 100},
			func(x, y float64) { moves = append(moves, Point{X: x, Y: y}) },
			func(at *Point) {
				endedCalled = true
				endedAt = at
			},
		)
		// Foreign pointer ignored.
		f.PointerMove(PointerEvent{PointerID: 2, ClientX: 200, ClientY: 200})
		// Below DragStart (distance 5 < 6).
		f.PointerMove(PointerEvent{PointerID: 1, ClientX: 103, ClientY: 104})
		if f.Dragging() || len(moves) != 0 {
			t.Fatalf("should not drag before threshold")
		}
		// At threshold (distance 6).
		f.PointerMove(PointerEvent{PointerID: 1, ClientX: 106, ClientY: 100})
		if !f.Dragging() || len(moves) != 1 {
			t.Fatalf("expected drag start at threshold")
		}
		f.PointerUp(PointerEvent{PointerID: 1, ClientX: 120, ClientY: 130})
		if f.Active() || !endedCalled || endedAt == nil || *endedAt != (Point{X: 120, Y: 130}) {
			t.Fatalf("unexpected end state: active=%v called=%v at=%+v", f.Active(), endedCalled, endedAt)
		}
		// Further moves ignored after stop.
		f.PointerMove(PointerEvent{PointerID: 1, ClientX: 200, ClientY: 200})
		if len(moves) != 1 {
			t.Fatalf("events after stop must be ignored")
		}
	})

	t.Run("release before threshold or cancel/Escape ends with nil", func(t *testing.T) {
		for _, mode := range []string{"short-up", "cancel", "escape"} {
			var endedAt *Point
			endedCalled := false
			f := FollowDrag(
				PointerEvent{PointerID: 1, ClientX: 0, ClientY: 0},
				nil,
				func(at *Point) {
					endedCalled = true
					endedAt = at
				},
			)
			if mode != "short-up" {
				f.PointerMove(PointerEvent{PointerID: 1, ClientX: 20, ClientY: 0})
			}
			switch mode {
			case "short-up":
				f.PointerUp(PointerEvent{PointerID: 1, ClientX: 2, ClientY: 0})
			case "cancel":
				f.PointerCancel(PointerEvent{PointerID: 1, ClientX: 20, ClientY: 0})
			case "escape":
				f.KeyDown("Enter")
				if !f.Active() {
					t.Fatalf("non-Escape key cancelled drag")
				}
				f.KeyDown("Escape")
			}
			if !endedCalled || endedAt != nil || f.Active() {
				t.Fatalf("%s: expected cancelled end (nil), got called=%v at=%+v active=%v", mode, endedCalled, endedAt, f.Active())
			}
		}
	})

	t.Run("StartPaneDrag previews, switches roots, and dispatches Dropped", func(t *testing.T) {
		var previewsA, previewsB []Preview
		var dropsA, dropsB []Dropped

		bodyA := Rect{Left: 0, Top: 0, Width: 200, Height: 200}
		layoutA := &HitNode{
			IsLayout:     true,
			AcceptsDrops: true,
			OnPreview:    func(p Preview) { previewsA = append(previewsA, p) },
			OnDrop:       func(d Dropped) { dropsA = append(dropsA, d) },
		}
		groupA := &HitNode{Parent: layoutA, PaneGroup: groupG1, BodyRect: &bodyA}

		layoutB := &HitNode{
			IsLayout:     true,
			AcceptsDrops: true,
			OnPreview:    func(p Preview) { previewsB = append(previewsB, p) },
			OnDrop:       func(d Dropped) { dropsB = append(dropsB, d) },
		}
		groupB := &HitNode{Parent: layoutB, PaneGroup: groupG2}
		tabsB := &HitNode{
			Parent:   groupB,
			IsTabBar: true,
			TabBoxes: []Rect{{Left: 200, Top: 0, Width: 100, Height: 30}},
		}

		hitTest := func(x, y float64) *HitNode {
			if x < 200 {
				return groupA
			}
			return tabsB
		}

		drop := PaneDrop{Kind: PaneDropKindTarget, Key: "doc-1"}
		drag := StartPaneDrag(drop, "Doc 1", PointerEvent{PointerID: 1, ClientX: 10, ClientY: 10}, hitTest)

		// Move over layoutA's left edge.
		drag.PointerMove(PointerEvent{PointerID: 1, ClientX: 20, ClientY: 100})
		// Move over layoutB's tab bar -> clears layoutA preview, previews layoutB.
		drag.PointerMove(PointerEvent{PointerID: 1, ClientX: 220, ClientY: 15})
		// Release on layoutB's tab bar -> clears layoutB preview and drops at center.
		drag.PointerUp(PointerEvent{PointerID: 1, ClientX: 220, ClientY: 15})

		if len(previewsA) != 2 || previewsA[0].Passing == nil || previewsA[1].Passing != nil {
			t.Fatalf("unexpected previewsA: %+v", previewsA)
		}
		if len(previewsB) != 2 || previewsB[0].Passing == nil || previewsB[1].Passing != nil {
			t.Fatalf("unexpected previewsB: %+v", previewsB)
		}
		if len(dropsA) != 0 {
			t.Fatalf("expected no drops on A, got %+v", dropsA)
		}
		wantDrop := Dropped{
			At:   PaneDropAt{PaneGroup: groupG2, Edge: DropEdgeCenter},
			Drop: drop,
		}
		if len(dropsB) != 1 || !reflect.DeepEqual(dropsB[0], wantDrop) {
			t.Fatalf("dropsB = %+v, want [%+v]", dropsB, wantDrop)
		}
	})
}
