package coding

import (
	"encoding/json"
	"math"
	"reflect"
	"slices"
	"testing"
)

func testThingView(name string) AreaView {
	return AreaView{Kind: AreaViewThing, Thing: name, Piece: []string{}}
}

func testPartView(name string) AreaView {
	return AreaView{Kind: AreaViewPart, Part: name, Piece: []string{}}
}

func testGroupOfView(grid AreaGrid, view AreaView) PaneGroupID {
	g, ok := GroupOf(grid.Tree, PaneOfView(view))
	if !ok {
		return ""
	}
	return g.PaneGroup
}

func approxSlice(a, b []float64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if math.Abs(a[i]-b[i]) > 1e-9 {
			return false
		}
	}
	return true
}

// Mirrors upstream apps/p4/plugins/coding/test/area-grid.test.ts.
func TestAreaGridPlacementRule(t *testing.T) {
	focused := OpenViewOptions{Focus: true}

	t.Run("splits first view off to transcript's right, transcript keeping 60%", func(t *testing.T) {
		grid := OpenView(FreshArea(), testThingView("plan"), focused)
		if grid.Tree.Kind != PaneKindSplit || grid.Tree.Direction != Row {
			t.Fatalf("expected row split, got %+v", grid.Tree)
		}
		if !approxSlice(grid.Tree.Sizes, []float64{0.6, 0.4}) {
			t.Fatalf("sizes = %v, want [0.6, 0.4]", grid.Tree.Sizes)
		}
		groups := GroupsOf(grid.Tree)
		if len(groups) != 2 ||
			!slices.Equal(groups[0].Tabs, []PaneID{TranscriptPane}) ||
			!slices.Equal(groups[1].Tabs, []PaneID{PaneOfView(testThingView("plan"))}) {
			t.Fatalf("unexpected groups: %+v", groups)
		}
		if grid.LastThing != testGroupOfView(grid, testThingView("plan")) {
			t.Fatalf("lastThing = %q, want %q", grid.LastThing, testGroupOfView(grid, testThingView("plan")))
		}
	})

	t.Run("puts later views as tabs into the group that last took one", func(t *testing.T) {
		two := OpenView(OpenView(FreshArea(), testThingView("plan"), focused), testThingView("notes"), focused)
		if len(GroupsOf(two.Tree)) != 2 {
			t.Fatalf("expected 2 groups, got %d", len(GroupsOf(two.Tree)))
		}
		if testGroupOfView(two, testThingView("notes")) != testGroupOfView(two, testThingView("plan")) {
			t.Fatalf("expected notes in same group as plan")
		}
		g, _ := GroupOf(two.Tree, PaneOfView(testThingView("notes")))
		if g.Active != PaneOfView(testThingView("notes")) {
			t.Fatalf("active = %q, want notes", g.Active)
		}
	})

	t.Run("puts a view where the last one landed after a drag", func(t *testing.T) {
		two := OpenView(OpenView(FreshArea(), testThingView("plan"), focused), testThingView("notes"), focused)
		notes := PaneOfView(testThingView("notes"))
		dragged := Arranged(two, SplitPane(two.Tree, notes, testGroupOfView(two, testThingView("notes")), EdgeBottom))
		if len(GroupsOf(dragged.Tree)) != 3 {
			t.Fatalf("expected 3 groups, got %d", len(GroupsOf(dragged.Tree)))
		}
		if dragged.LastThing != testGroupOfView(dragged, testThingView("notes")) {
			t.Fatalf("lastThing = %q, want notes group %q", dragged.LastThing, testGroupOfView(dragged, testThingView("notes")))
		}
		three := OpenView(dragged, testThingView("ideas"), focused)
		if testGroupOfView(three, testThingView("ideas")) != testGroupOfView(three, testThingView("notes")) {
			t.Fatalf("expected ideas in notes group")
		}
	})

	t.Run("keeps last group when transcript moves, falls back beside transcript when last group gone", func(t *testing.T) {
		one := OpenView(FreshArea(), testThingView("plan"), focused)
		side := testGroupOfView(one, testThingView("plan"))
		moved := Arranged(one, SplitPane(one.Tree, TranscriptPane, side, EdgeLeft))
		if moved.LastThing != one.LastThing {
			t.Fatalf("lastThing changed on transcript move: %q vs %q", moved.LastThing, one.LastThing)
		}
		gone := one
		gone.LastThing = "g9"
		next := OpenView(gone, testThingView("notes"), focused)
		if testGroupOfView(next, testThingView("notes")) != side {
			t.Fatalf("expected fallback to first group without transcript %q, got %q", side, testGroupOfView(next, testThingView("notes")))
		}
	})

	t.Run("leaves already-open view where it is, active only with focus", func(t *testing.T) {
		two := OpenView(OpenView(FreshArea(), testThingView("plan"), focused), testThingView("notes"), focused)
		planWithPiece := AreaView{Kind: AreaViewThing, Thing: "plan", Piece: []string{"x"}}
		kept := OpenView(two, planWithPiece, OpenViewOptions{Focus: false})
		g, _ := GroupOf(kept.Tree, PaneOfView(testThingView("plan")))
		if g.Active != PaneOfView(testThingView("notes")) {
			t.Fatalf("active = %q, want notes", g.Active)
		}
		if !slices.Equal(kept.Views[PaneOfView(testThingView("plan"))].Piece, []string{"x"}) {
			t.Fatalf("piece not updated: %+v", kept.Views[PaneOfView(testThingView("plan"))])
		}
		shown := OpenView(two, testThingView("plan"), focused)
		g, _ = GroupOf(shown.Tree, PaneOfView(testThingView("plan")))
		if g.Active != PaneOfView(testThingView("plan")) {
			t.Fatalf("active = %q, want plan", g.Active)
		}
	})

	t.Run("unfocused new tab: active in non-focused group, inactive in focused group, unseen in both", func(t *testing.T) {
		one := OpenView(FreshArea(), testThingView("plan"), focused)
		side := testGroupOfView(one, testThingView("plan"))
		trGroup, _ := GroupOf(one.Tree, TranscriptPane)

		elsewhere := OpenView(one, testThingView("notes"), OpenViewOptions{Focus: false, FocusedGroup: trGroup.PaneGroup})
		g, _ := GroupOf(elsewhere.Tree, PaneOfView(testThingView("notes")))
		if g.Active != PaneOfView(testThingView("notes")) {
			t.Fatalf("expected notes active in non-focused group, got %q", g.Active)
		}
		if !slices.Equal(elsewhere.Unseen, []PaneID{PaneOfView(testThingView("notes"))}) {
			t.Fatalf("unseen = %v", elsewhere.Unseen)
		}

		looked := OpenView(one, testThingView("notes"), OpenViewOptions{Focus: false, FocusedGroup: side})
		g, _ = GroupOf(looked.Tree, PaneOfView(testThingView("notes")))
		if g.Active != PaneOfView(testThingView("plan")) {
			t.Fatalf("expected plan to stay active in focused group, got %q", g.Active)
		}
		if !slices.Equal(looked.Unseen, []PaneID{PaneOfView(testThingView("notes"))}) {
			t.Fatalf("unseen = %v", looked.Unseen)
		}
	})
}

func TestAreaGridBelowAndApartPlacement(t *testing.T) {
	focused := OpenViewOptions{Focus: true}
	below := OpenViewOptions{Focus: true, Placement: PlacementBelow}
	apart := OpenViewOptions{Focus: true, Placement: PlacementApart}

	t.Run("below opens under transcript at 65/35 with no lastThing", func(t *testing.T) {
		grid := OpenView(FreshArea(), testPartView("terms"), below)
		if grid.Tree.Kind != PaneKindSplit || grid.Tree.Direction != Column {
			t.Fatalf("expected column split, got %+v", grid.Tree)
		}
		if !approxSlice(grid.Tree.Sizes, []float64{TranscriptAboveShare, 1 - TranscriptAboveShare}) {
			t.Fatalf("sizes = %v", grid.Tree.Sizes)
		}
		if grid.LastThing != "" {
			t.Fatalf("expected empty lastThing, got %q", grid.LastThing)
		}
	})

	t.Run("below goes under transcript, never a tab of last group, keeps active tabs", func(t *testing.T) {
		two := OpenView(OpenView(FreshArea(), testThingView("plan"), focused), testThingView("notes"), focused)
		side := testGroupOfView(two, testThingView("notes"))
		shown := OpenView(two, testThingView("plan"), focused)
		grid := OpenView(shown, testPartView("terms"), below)
		if testGroupOfView(grid, testPartView("terms")) == side {
			t.Fatalf("terms should not join side group")
		}
		gPlan, _ := GroupOf(grid.Tree, PaneOfView(testThingView("plan")))
		if gPlan.Active != PaneOfView(testThingView("plan")) {
			t.Fatalf("plan active tab not preserved: %q", gPlan.Active)
		}
		if grid.LastThing != shown.LastThing {
			t.Fatalf("lastThing changed")
		}
		if grid.Tree.Kind != PaneKindSplit || grid.Tree.Direction != Row {
			t.Fatalf("expected root row split")
		}
		col := grid.Tree.Children[0]
		if col.Kind != PaneKindSplit || col.Direction != Column {
			t.Fatalf("expected transcript column split, got %+v", col)
		}
	})

	t.Run("below stays where the person moved it", func(t *testing.T) {
		grid := OpenView(OpenView(FreshArea(), testThingView("plan"), focused), testPartView("terms"), below)
		terms := PaneOfView(testPartView("terms"))
		moved := Arranged(grid, SplitPane(grid.Tree, terms, testGroupOfView(grid, testThingView("plan")), EdgeRight))
		again, _ := WithFocused(moved, AreaFocus{Kind: AreaFocusView, View: testPartView("terms")}, PlacementBelow)
		gMoved, _ := GroupOf(moved.Tree, terms)
		gAgain, _ := GroupOf(again.Tree, terms)
		if gAgain.PaneGroup != gMoved.PaneGroup {
			t.Fatalf("terms moved back from %q to %q", gMoved.PaneGroup, gAgain.PaneGroup)
		}
	})

	t.Run("apart opens under last group halving it, keeping its active tab", func(t *testing.T) {
		one := OpenView(FreshArea(), testPartView("files"), focused)
		grid := OpenView(one, testPartView("file"), apart)
		groups := GroupsOf(grid.Tree)
		if len(groups) != 3 {
			t.Fatalf("expected 3 groups, got %d", len(groups))
		}
		if grid.Tree.Kind != PaneKindSplit || !approxSlice(grid.Tree.Sizes, []float64{0.6, 0.4}) {
			t.Fatalf("expected 60/40 root split, got %+v", grid.Tree)
		}
		col := grid.Tree.Children[1]
		if col.Kind != PaneKindSplit || col.Direction != Column || !approxSlice(col.Sizes, []float64{0.5, 0.5}) {
			t.Fatalf("expected halved column under last group, got %+v", col)
		}
		if grid.LastThing != one.LastThing {
			t.Fatalf("lastThing changed on apart open")
		}
		next := OpenView(grid, testThingView("plan"), focused)
		if testGroupOfView(next, testThingView("plan")) != testGroupOfView(next, testPartView("files")) {
			t.Fatalf("next view should join files group")
		}
	})

	t.Run("apart goes beside transcript when no view is open, and stays once open", func(t *testing.T) {
		grid := OpenView(FreshArea(), testPartView("file"), apart)
		if len(GroupsOf(grid.Tree)) != 2 {
			t.Fatalf("expected 2 groups, got %d", len(GroupsOf(grid.Tree)))
		}
		filePiece := AreaView{Kind: AreaViewPart, Part: "file", Piece: []string{"x"}}
		again, _ := WithFocused(grid, AreaFocus{Kind: AreaFocusView, View: filePiece}, PlacementApart)
		if len(GroupsOf(again.Tree)) != 2 {
			t.Fatalf("expected no second split, got %d groups", len(GroupsOf(again.Tree)))
		}
	})
}

func TestAreaGridCloseFocusKeyAndParse(t *testing.T) {
	focused := OpenViewOptions{Focus: true}

	t.Run("closing views restores transcript and never closes transcript", func(t *testing.T) {
		two := OpenView(OpenView(FreshArea(), testThingView("plan"), focused), testThingView("notes"), focused)
		firstGrid, firstFocus := CloseViews(two, []PaneID{PaneOfView(testThingView("notes"))}, PaneOfView(testThingView("notes")))
		if firstFocus != PaneOfView(testThingView("plan")) {
			t.Fatalf("first focus = %q, want plan", firstFocus)
		}
		lastGrid, lastFocus := CloseViews(firstGrid, []PaneID{PaneOfView(testThingView("plan")), TranscriptPane}, firstFocus)
		if !reflect.DeepEqual(lastGrid.Tree, FreshArea().Tree) || lastGrid.LastThing != "" || len(lastGrid.Views) != 0 || lastFocus != TranscriptPane {
			t.Fatalf("unexpected last state: %+v, focus=%q", lastGrid, lastFocus)
		}
	})

	t.Run("withFocused opens missing view, marks seen, returns changed=false when unchanged", func(t *testing.T) {
		unseen := OpenView(FreshArea(), testThingView("plan"), OpenViewOptions{Focus: false})
		gridFocused, changed := WithFocused(unseen, AreaFocus{Kind: AreaFocusView, View: testThingView("plan")}, "")
		if !changed || len(gridFocused.Unseen) != 0 {
			t.Fatalf("expected changed and seen: changed=%v unseen=%v", changed, gridFocused.Unseen)
		}
		_, changed2 := WithFocused(gridFocused, AreaFocus{Kind: AreaFocusView, View: testThingView("plan")}, "")
		if changed2 {
			t.Fatalf("expected changed=false on repeat")
		}
		_, changedMain := WithFocused(FreshArea(), TranscriptFocus, "")
		if changedMain {
			t.Fatalf("expected changed=false on fresh transcript focus")
		}
	})

	t.Run("areaGridKey uses legacy key for main and suffix for subagent", func(t *testing.T) {
		if got := AreaGridKey("s1", ""); got != "pi.coding.session:s1" {
			t.Fatalf("main key = %q", got)
		}
		if got := AreaGridKey("s1", "7"); got != "pi.coding.session:s1:7" {
			t.Fatalf("subagent key = %q", got)
		}
	})

	t.Run("parseAreaGrid roundtrips, drops malformed/misnamed views, refuses missing transcript", func(t *testing.T) {
		grid := OpenView(OpenView(FreshArea(), testThingView("plan"), focused), testThingView("notes"), OpenViewOptions{Focus: false})
		rawBytes, err := json.Marshal(grid)
		if err != nil {
			t.Fatal(err)
		}
		var stored map[string]any
		if err := json.Unmarshal(rawBytes, &stored); err != nil {
			t.Fatal(err)
		}
		parsed, ok := ParseAreaGrid(stored)
		if !ok || !reflect.DeepEqual(parsed, grid) {
			t.Fatalf("roundtrip mismatch:\ngot:  %+v\nwant: %+v", parsed, grid)
		}

		// Legacy conversation field reads as main's.
		storedWithConv := map[string]any{}
		for k, v := range stored {
			storedWithConv[k] = v
		}
		storedWithConv["conversation"] = "7"
		parsedConv, ok := ParseAreaGrid(storedWithConv)
		if !ok || !reflect.DeepEqual(parsedConv, grid) {
			t.Fatalf("legacy conversation field should be ignored")
		}

		// Stale lastThing becomes "".
		storedStale := map[string]any{}
		for k, v := range stored {
			storedStale[k] = v
		}
		storedStale["lastThing"] = "g7"
		if p, ok := ParseAreaGrid(storedStale); !ok || p.LastThing != "" {
			t.Fatalf("expected stale lastThing cleared, got (%+v, %v)", p, ok)
		}

		// Broken view shape leaves tree and unseen.
		notes := string(PaneOfView(testThingView("notes")))
		var broken map[string]any
		_ = json.Unmarshal(rawBytes, &broken)
		broken["views"].(map[string]any)[notes] = map[string]any{"kind": "thing", "thing": 3, "piece": []any{}}
		readBroken, ok := ParseAreaGrid(broken)
		if !ok {
			t.Fatal("expected broken view to parse with view dropped")
		}
		if _, exists := GroupOf(readBroken.Tree, PaneID(notes)); exists {
			t.Fatalf("broken view should be removed from tree")
		}
		if len(readBroken.Unseen) != 0 {
			t.Fatalf("broken view should be removed from unseen: %v", readBroken.Unseen)
		}

		// Misnamed key dropped.
		var misnamed map[string]any
		_ = json.Unmarshal(rawBytes, &misnamed)
		misnamed["views"] = map[string]any{"thing:other": stored["views"].(map[string]any)[notes]}
		readMisnamed, ok := ParseAreaGrid(misnamed)
		if !ok || len(readMisnamed.Views) != 0 {
			t.Fatalf("misnamed view key should be dropped: %+v", readMisnamed.Views)
		}

		// Missing transcript refused.
		var noTranscript map[string]any
		_ = json.Unmarshal(rawBytes, &noTranscript)
		noTranscript["tree"] = map[string]any{"kind": "group", "paneGroup": "g1", "tabs": []any{notes}, "active": notes}
		if _, ok := ParseAreaGrid(noTranscript); ok {
			t.Fatalf("expected tree without transcript to be refused")
		}

		if _, ok := ParseAreaGrid("nonsense"); ok {
			t.Fatalf("expected nonsense to be refused")
		}
	})
}
