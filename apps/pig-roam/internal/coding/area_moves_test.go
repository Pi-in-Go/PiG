package coding

import (
	"slices"
	"testing"
)

type routeMove struct {
	how   string // "go" or "replace"
	route CodingRoute
	inner []string
}

type fakeAreaRoute struct {
	val   CodingRoute
	inner []string
	moves []routeMove
}

func (r *fakeAreaRoute) Value() CodingRoute { return r.val }
func (r *fakeAreaRoute) Inner() []string    { return r.inner }
func (r *fakeAreaRoute) Go(route CodingRoute, inner []string) {
	r.val = route
	r.inner = slices.Clone(inner)
	r.moves = append(r.moves, routeMove{how: "go", route: route, inner: slices.Clone(inner)})
}
func (r *fakeAreaRoute) Replace(route CodingRoute, inner []string) {
	r.val = route
	r.inner = slices.Clone(inner)
	r.moves = append(r.moves, routeMove{how: "replace", route: route, inner: slices.Clone(inner)})
}

func TestAreaMovesDesktopAndPhone(t *testing.T) {
	entries := []SessionPart{
		{
			Slot:      SlotSide,
			Part:      "pi.files.pane",
			Opens:     SideOpensToggle,
			Placement: PlacementBeside,
			PieceOf: func(v any) []string {
				if s, ok := v.(string); ok {
					return []string{s}
				}
				return nil
			},
		},
		{
			Slot:      SlotSide,
			Part:      "pi.terminals.pane",
			Opens:     SideOpensToggle,
			Placement: PlacementBelow,
		},
	}

	t.Run("missing side entry falls back to transcript via replace and hides unknown stored views", func(t *testing.T) {
		stored := OpenView(FreshArea(), AreaView{Kind: AreaViewPart, Part: "gone.part", Piece: []string{}}, OpenViewOptions{Focus: true})
		route := &fakeAreaRoute{val: CodingRoute{Kind: RouteSide, Part: "gone.part"}}
		writes := 0
		ctrl := NewAreaMovesState(route, "", entries, stored, func(AreaGrid) { writes++ }, false)

		if ctrl.Focused() != TranscriptPane {
			t.Fatalf("focused = %q, want transcript", ctrl.Focused())
		}
		if len(route.moves) != 1 || route.moves[0].how != "replace" || route.moves[0].route != MainRoute {
			t.Fatalf("expected replace to main, got %+v", route.moves)
		}
		// Unknown stored view stays stored, but ShownGrid hides it.
		shown := ctrl.ShownGrid()
		if _, ok := GroupOf(shown.Tree, PaneID("side:gone.part")); ok {
			t.Fatalf("unknown part should be hidden in ShownGrid")
		}
		if _, ok := ctrl.stored.Views[PaneID("side:gone.part")]; !ok {
			t.Fatalf("unknown part should remain in stored views")
		}
		if writes != 0 {
			t.Fatalf("transcript was already active in its own group, expected 0 writes, got %d", writes)
		}

		// When transcript is inactive in its own group, focusing transcript writes stored grid.
		storedInactive := stored
		storedInactive.Tree = MovePane(stored.Tree, PaneID("side:gone.part"), "g1", 1)
		route2 := &fakeAreaRoute{val: CodingRoute{Kind: RouteSide, Part: "gone.part"}}
		writes2 := 0
		_ = NewAreaMovesState(route2, "", entries, storedInactive, func(AreaGrid) { writes2++ }, false)
		if writes2 != 1 {
			t.Fatalf("expected 1 stored write when activating inactive transcript, got %d", writes2)
		}
	})

	t.Run("unfocused open writes grid only without route move; focused open pushes route", func(t *testing.T) {
		route := &fakeAreaRoute{val: MainRoute}
		var saved AreaGrid
		ctrl := NewAreaMovesState(route, "", entries, FreshArea(), func(g AreaGrid) { saved = g }, false)

		focusFalse := false
		ctrl.OpenThing("plan", &SideOpenOptions{Focus: &focusFalse})
		if len(route.moves) != 0 {
			t.Fatalf("unfocused open should not navigate, got %+v", route.moves)
		}
		if !slices.Equal(saved.Unseen, []PaneID{"thing:plan"}) {
			t.Fatalf("expected thing:plan unseen, got %v", saved.Unseen)
		}

		// MarkSeen clears unseen.
		ctrl.MarkSeen("thing:plan")
		if len(saved.Unseen) != 0 {
			t.Fatalf("expected unseen cleared, got %v", saved.Unseen)
		}

		// Focused open pushes route.
		ctrl.OpenPart("pi.files.pane", "src/main.go", true, nil)
		if len(route.moves) != 1 || route.moves[0].how != "go" || route.moves[0].route.Part != "pi.files.pane" || !slices.Equal(route.moves[0].inner, []string{"src/main.go"}) {
			t.Fatalf("unexpected open part move: %+v", route.moves)
		}
	})

	t.Run("phone narrow mode: view-to-view is replace and closing shown view replaces with transcript", func(t *testing.T) {
		stored := OpenView(
			OpenView(FreshArea(), testThingView("plan"), OpenViewOptions{Focus: true}),
			testThingView("notes"),
			OpenViewOptions{Focus: true},
		)
		route := &fakeAreaRoute{val: CodingRoute{Kind: RouteThing, Thing: "notes"}}
		ctrl := NewAreaMovesState(route, "", entries, stored, nil, true)

		// Switching from notes to plan on phone is replace (so Back lands on transcript).
		ctrl.Focus("thing:plan")
		if len(route.moves) != 1 || route.moves[0].how != "replace" || route.moves[0].route.Thing != "plan" {
			t.Fatalf("phone view->view should replace: %+v", route.moves)
		}
		ctrl.Sync()

		// Closing plan on phone replaces with transcript (even though notes is still open).
		ctrl.Close([]PaneID{"thing:plan"})
		last := route.moves[len(route.moves)-1]
		if last.how != "replace" || last.route != MainRoute {
			t.Fatalf("phone close should show transcript via replace, got %+v", last)
		}
	})

	t.Run("toggle opens and closes side part; conversation switch pushes subagent and replaces main", func(t *testing.T) {
		route := &fakeAreaRoute{val: MainRoute}
		ctrl := NewAreaMovesState(route, "", entries, FreshArea(), nil, false)

		ctrl.Toggle("pi.files.pane")
		if len(route.moves) != 1 || route.moves[0].how != "go" || route.moves[0].route.Part != "pi.files.pane" {
			t.Fatalf("toggle open: %+v", route.moves)
		}
		ctrl.Sync()
		if !ctrl.OpenParts()["pi.files.pane"] {
			t.Fatalf("expected pi.files.pane in OpenParts")
		}

		ctrl.Toggle("pi.files.pane")
		last := route.moves[len(route.moves)-1]
		if last.how != "replace" || last.route != MainRoute {
			t.Fatalf("toggle close: %+v", last)
		}

		ctrl.Conversation("7")
		last = route.moves[len(route.moves)-1]
		if last.how != "go" || last.route != (CodingRoute{Kind: RouteConversation, Conversation: "7"}) {
			t.Fatalf("subagent switch: %+v", last)
		}

		subCtrl := NewAreaMovesState(route, "7", entries, FreshArea(), nil, false)
		subCtrl.Conversation("")
		last = route.moves[len(route.moves)-1]
		if last.how != "replace" || last.route != MainRoute {
			t.Fatalf("back to main conversation: %+v", last)
		}
	})

	t.Run("piece moves on focused and unfocused panes", func(t *testing.T) {
		stored := OpenView(
			OpenView(FreshArea(), testThingView("plan"), OpenViewOptions{Focus: true}),
			testThingView("notes"),
			OpenViewOptions{Focus: true},
		)
		route := &fakeAreaRoute{val: CodingRoute{Kind: RouteThing, Thing: "notes"}}
		var saved AreaGrid
		ctrl := NewAreaMovesState(route, "", entries, stored, func(g AreaGrid) { saved = g }, false)

		// Unfocused pane replace updates stored grid only.
		ctrl.Piece("thing:plan", []string{"p1"}, PieceReplace)
		if len(route.moves) != 0 || !slices.Equal(saved.Views["thing:plan"].Piece, []string{"p1"}) {
			t.Fatalf("unfocused replace: moves=%+v piece=%v", route.moves, saved.Views["thing:plan"].Piece)
		}

		// Focused pane push on desktop pushes route.
		ctrl.Piece("thing:notes", []string{"n2"}, PiecePush)
		if len(route.moves) != 1 || route.moves[0].how != "go" || !slices.Equal(route.moves[0].inner, []string{"n2"}) {
			t.Fatalf("focused desktop push: %+v", route.moves)
		}
	})
}
