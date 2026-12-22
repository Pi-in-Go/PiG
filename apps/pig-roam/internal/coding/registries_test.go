package coding

import (
	"context"
	"errors"
	"slices"
	"testing"
)

// Mirrors upstream apps/p4/plugins/coding/test/registries.test.ts.
func TestRegistriesComposition(t *testing.T) {
	t.Run("orders rail sections by order, ties in plugin order", func(t *testing.T) {
		var reported []RegistryConflict
		composed := ComposeSections([]RegistryContribution[[]CodingRailSection]{
			{Plugin: "acme-pins", Version: 1, Value: []CodingRailSection{
				{ID: "acme.pins.pinned", Order: 20, Section: "Stub"},
				{ID: "acme.pins.late", Order: 50, Section: "Stub"},
			}},
			{Plugin: "coding", Version: 1, Value: []CodingRailSection{
				{ID: "pi.coding.active", Order: 10, Section: "Stub"},
				{ID: "pi.coding.places", Order: 50, Section: "Stub"},
			}},
		}, ComposeContext{Report: func(c RegistryConflict) { reported = append(reported, c) }})

		ids := make([]string, len(composed))
		for i, s := range composed {
			ids[i] = s.ID
		}
		want := []string{"pi.coding.active", "acme.pins.pinned", "acme.pins.late", "pi.coding.places"}
		if !slices.Equal(ids, want) {
			t.Fatalf("ids = %v, want %v", ids, want)
		}
		if len(reported) != 0 {
			t.Fatalf("unexpected conflicts: %+v", reported)
		}
	})

	t.Run("reports duplicate section id and keeps first", func(t *testing.T) {
		var reported []RegistryConflict
		composed := ComposeSections([]RegistryContribution[[]CodingRailSection]{
			{Plugin: "a", Version: 1, Value: []CodingRailSection{{ID: "x.one", Order: 10, Section: "Stub"}}},
			{Plugin: "b", Version: 1, Value: []CodingRailSection{
				{ID: "x.one", Order: 5, Section: "Stub"},
				{ID: "x.two", Order: 1, Section: "Stub"},
			}},
		}, ComposeContext{Report: func(c RegistryConflict) { reported = append(reported, c) }})

		if len(composed) != 2 || composed[0].ID != "x.two" || composed[0].Order != 1 || composed[1].ID != "x.one" || composed[1].Order != 10 {
			t.Fatalf("composed = %+v", composed)
		}
		if len(reported) != 1 || reported[0].Message != `"x.one" is contributed twice` || !slices.Equal(reported[0].Plugins, []string{"a", "b"}) {
			t.Fatalf("reported = %+v", reported)
		}
	})

	t.Run("does the same for actions", func(t *testing.T) {
		var reported []RegistryConflict
		composed := ComposeActions([]RegistryContribution[[]RailAction]{
			{Plugin: "a", Version: 1, Value: []RailAction{{ID: "a.b", Order: 60, Title: Message("open")}}},
			{Plugin: "b", Version: 1, Value: []RailAction{
				{ID: "b.c", Order: 55, Title: Message("open")},
				{ID: "a.b", Order: 1, Title: Message("open")},
			}},
		}, ComposeContext{Report: func(c RegistryConflict) { reported = append(reported, c) }})

		ids := []string{composed[0].ID, composed[1].ID}
		if !slices.Equal(ids, []string{"b.c", "a.b"}) || len(reported) != 1 {
			t.Fatalf("actions = %v, reported = %+v", ids, reported)
		}
	})

	t.Run("keys row looks by kind, first wins, second reported", func(t *testing.T) {
		kind := "acme.boards.board"
		first := CodingRailRow{Kind: kind, Icon: "FirstIcon"}
		second := CodingRailRow{Kind: kind, Line: "SecondLine"}
		var reported []RegistryConflict
		composed := ComposeRows([]RegistryContribution[[]CodingRailRow]{
			{Plugin: "acme-boards", Version: 1, Value: []CodingRailRow{first}},
			{Plugin: "other", Version: 1, Value: []CodingRailRow{second}},
		}, ComposeContext{Report: func(c RegistryConflict) { reported = append(reported, c) }})

		if composed[kind].Icon != "FirstIcon" || composed[kind].Line != "" {
			t.Fatalf("got %+v, want first", composed[kind])
		}
		if len(reported) != 1 ||
			reported[0].Message != `rail rows of "acme.boards.board" are contributed twice` ||
			!slices.Equal(reported[0].Plugins, []string{"acme-boards", "other"}) {
			t.Fatalf("reported = %+v", reported)
		}
	})
}

// Mirrors upstream apps/p4/plugins/coding/test/session-parts.test.ts.
func TestSessionFrameParts(t *testing.T) {
	empty := ComposeFrameParts(nil)
	if len(empty.Header) != 0 || len(empty.Side) != 0 || len(empty.Toggles) != 0 {
		t.Fatalf("expected empty parts, got %+v", empty)
	}

	parts := ComposeFrameParts([]SessionPart{
		{Slot: SlotHeader, Part: "a.chip"},
		{Slot: SlotSide, Part: "a.pane", Opens: SideOpensToggle},
		{Slot: SlotHeader, Part: "b.chip"},
		{Slot: SlotSide, Part: "b.pane", Opens: SideOpensToggle},
		{Slot: SlotSide, Part: "a.file", Opens: SideOpensOpen},
	})
	if len(parts.Header) != 2 || parts.Header[0].Part != "a.chip" || parts.Header[1].Part != "b.chip" {
		t.Fatalf("header = %+v", parts.Header)
	}
	if len(parts.Side) != 3 || parts.Side[0].Part != "a.pane" || parts.Side[1].Part != "b.pane" || parts.Side[2].Part != "a.file" {
		t.Fatalf("side = %+v", parts.Side)
	}
	if len(parts.Toggles) != 2 || parts.Toggles[0].Part != "a.pane" || parts.Toggles[1].Part != "b.pane" {
		t.Fatalf("toggles = %+v", parts.Toggles)
	}
}

// Mirrors upstream apps/p4/plugins/coding/test/session-things-rows.test.ts.
func TestSessionThingRows(t *testing.T) {
	pi := "pi"
	rows := []ManagedRow{
		{Thing: "plan", Kind: "pi.notes.notes", Fixed: false, From: nil},
		{Thing: "agent", Kind: "pi.sessions.agent", Fixed: true, From: nil},
		{Thing: "badge", Kind: "p4-test-fixed-probe.badge", Fixed: true, From: nil},
		{Thing: "defaults", Kind: "pi.sessions.defaults", Fixed: false, From: &pi},
	}
	got := SessionThingRows(rows)
	if len(got) != 1 || got[0].Thing != "plan" {
		t.Fatalf("got %+v, want only plan", got)
	}
}

// Mirrors upstream apps/p4/plugins/coding/test/open-dialog.test.ts.
func TestOpenDialogCloseOf(t *testing.T) {
	state := NewOpenDialogState("make")
	closeMake := CloseOf(state, "make")
	closeMake()
	if _, ok := state.Open(); ok {
		t.Fatalf("expected closed after closeMake")
	}
	state.Set("make")
	state.Set("useAbove")
	// Late close for make leaves useAbove open.
	closeMake()
	if cur, ok := state.Open(); !ok || cur != "useAbove" {
		t.Fatalf("expected useAbove still open, got (%q, %v)", cur, ok)
	}
	CloseOf(state, "useAbove")()
	if _, ok := state.Open(); ok {
		t.Fatalf("expected closed after closeUseAbove")
	}
}

func TestMessagesCatalogAndHelpers(t *testing.T) {
	if len(Keys()) != 90 {
		t.Fatalf("expected 90 message keys, got %d", len(Keys()))
	}
	got, err := English(Message("noMachine"))
	if err != nil || got != "There is no machine to work on here: pick one." {
		t.Fatalf("noMachine = (%q, %v)", got, err)
	}
	got, err = English(Message("older", 7))
	if err != nil || got != "7 older" {
		t.Fatalf("older = (%q, %v)", got, err)
	}
	got, err = English(Message("hereNamed", "Anna", 1))
	if err != nil || got != "Anna is here" {
		t.Fatalf("hereNamed singular = (%q, %v)", got, err)
	}
	got, err = English(Message("hereNamed", "Anna and Bob", 2))
	if err != nil || got != "Anna and Bob are here" {
		t.Fatalf("hereNamed plural = (%q, %v)", got, err)
	}
	if _, err := English(MessageData{Plugin: PluginName, Key: "missing"}); err == nil {
		t.Fatalf("expected error for unknown message")
	}
}

func TestRailSwitchesAndWidth(t *testing.T) {
	if sw, ok := ParseSwitches(map[string]any{"showThings": true, "showTree": false}); !ok || !sw.ShowThings {
		t.Fatalf("expected showThings=true ignoring showTree, got (%+v, %v)", sw, ok)
	}
	if _, ok := ParseSwitches(map[string]any{"showThings": "yes"}); ok {
		t.Fatalf("expected invalid showThings refused")
	}
	if _, ok := ParseSwitches(nil); ok {
		t.Fatalf("expected nil refused")
	}

	if w, ok := ParseRailWidth("280", true); !ok || w != 280 {
		t.Fatalf("ParseRailWidth(280) = (%v, %v)", w, ok)
	}
	for _, bad := range []string{"", "0", "-10", "NaN", "Infinity", "abc"} {
		if _, ok := ParseRailWidth(bad, true); ok {
			t.Errorf("expected %q refused", bad)
		}
	}
	if got := DragRailWidth(200, 100, 150); got != 250 {
		t.Fatalf("DragRailWidth = %v, want 250", got)
	}
	if got := DragRailWidth(20, 100, 0); got != 0 {
		t.Fatalf("DragRailWidth clamped = %v, want 0", got)
	}
	if next, ok := StepRailWidth(200, "ArrowRight"); !ok || next != 216 {
		t.Fatalf("ArrowRight = (%v, %v)", next, ok)
	}
	if next, ok := StepRailWidth(10, "ArrowLeft"); !ok || next != 0 {
		t.Fatalf("ArrowLeft clamped = (%v, %v)", next, ok)
	}
	if _, ok := StepRailWidth(200, "Enter"); ok {
		t.Fatalf("Enter should not step width")
	}
}

func TestThingPlaceResolution(t *testing.T) {
	if got := ResolveThingPlace(ThingPlaceSnapshot{Outcome: HoldOutcomeRefused}); got != PlacedDeniedValue {
		t.Fatalf("refused -> %+v", got)
	}
	if got := ResolveThingPlace(ThingPlaceSnapshot{Outcome: HoldOutcomeHeld, HasLive: true, HasWorkspace: true, Workspace: ""}); got != PlacedDeniedValue {
		t.Fatalf("empty workspace -> %+v", got)
	}
	if got := ResolveThingPlace(ThingPlaceSnapshot{Outcome: HoldOutcomeHeld, HasLive: true, HasWorkspace: true, Workspace: "ws-1"}); got.Kind != PlacedReady || got.Workspace != "ws-1" {
		t.Fatalf("ready -> %+v", got)
	}
	if got := ResolveThingPlace(ThingPlaceSnapshot{Outcome: HoldOutcomeHeld, RefState: RefStateEnded}); got != PlacedDeniedValue {
		t.Fatalf("ended -> %+v", got)
	}
	if got := ResolveThingPlace(ThingPlaceSnapshot{Outcome: HoldOutcomeHeld, RefState: RefStateFailed, FailureCause: CauseTransient}); got != PlacedLoadingValue {
		t.Fatalf("transient failed should stay loading: %+v", got)
	}
	if got := ResolveThingPlace(ThingPlaceSnapshot{Outcome: HoldOutcomeHeld, RefState: RefStateFailed, FailureCause: CauseWaiting}); got != PlacedLoadingValue {
		t.Fatalf("waiting failed should stay loading: %+v", got)
	}
	if got := ResolveThingPlace(ThingPlaceSnapshot{Outcome: HoldOutcomeHeld, RefState: RefStateFailed, FailureCause: CauseDenied}); got != PlacedDeniedValue {
		t.Fatalf("denied failed -> %+v", got)
	}
}

type fakeMarksWriter struct {
	calls []int64
	err   error
}

func (f *fakeMarksWriter) MarkRead(_ context.Context, _ string, at int64) error {
	f.calls = append(f.calls, at)
	return f.err
}

func TestMarkReadTracker(t *testing.T) {
	ctx := context.Background()
	var reported []error
	tr := NewMarkReadTracker("s1", func(_ string, err error) { reported = append(reported, err) })

	// Reports before marks are held keep only the newest timestamp.
	tr.Report(ctx, 100)
	tr.Report(ctx, 250)

	w := &fakeMarksWriter{}
	tr.SetMarks(ctx, w)
	if !slices.Equal(w.calls, []int64{250}) {
		t.Fatalf("expected flushed [250], got %v", w.calls)
	}

	// ErrMarkBelow is treated as done (not reported).
	w.err = ErrMarkBelow
	tr.Report(ctx, 200)
	if len(reported) != 0 {
		t.Fatalf("ErrMarkBelow should not be reported: %v", reported)
	}

	// Any other error is reported.
	boom := errors.New("network")
	w.err = boom
	tr.Report(ctx, 300)
	if len(reported) != 1 || !errors.Is(reported[0], boom) {
		t.Fatalf("expected boom reported, got %v", reported)
	}
}

func TestDragGestureAndRailSwipe(t *testing.T) {
	t.Run("SettleDuration bounds", func(t *testing.T) {
		if d := SettleDuration(300, 300, 0); d != 320 {
			t.Fatalf("slow full settle = %d, want 320", d)
		}
		if d := SettleDuration(0, 300, 0); d != 120 {
			t.Fatalf("zero remaining = %d, want 120", d)
		}
		if d := SettleDuration(100, 300, 10.0); d != 120 {
			t.Fatalf("fast fling clamped to fastest = %d, want 120", d)
		}
	})

	t.Run("DragTracker axis decision, movement, velocity, and cancel", func(t *testing.T) {
		var moves []float64
		var endedVel float64
		var endedHasVel bool
		var endCalls int
		tracker := NewDragTracker(DragGesture[string]{
			Axis:  AxisX,
			Begin: func(TouchPoint) (string, bool) { return "ctx", true },
			Take:  func(_ string, along float64, _ bool) bool { return along > 0 },
			Move:  func(_ string, along float64) { moves = append(moves, along) },
			End: func(_ string, vel float64, hasVel bool) {
				endCalls++
				endedVel = vel
				endedHasVel = hasVel
			},
		})

		tracker.Start([]TouchPoint{{ID: 1, ClientX: 100, ClientY: 100}}, 1)
		// Inside slop (< 6px): not decided yet.
		if tracker.Move([]TouchPoint{{ID: 1, ClientX: 103, ClientY: 100}}, 10, true) {
			t.Fatalf("should not decide within slop")
		}
		// Horizontal move past 6px: taken.
		if !tracker.Move([]TouchPoint{{ID: 1, ClientX: 110, ClientY: 101}}, 20, true) {
			t.Fatalf("expected horizontal move taken")
		}
		if !tracker.Move([]TouchPoint{{ID: 1, ClientX: 160, ClientY: 101}}, 70, true) {
			t.Fatalf("expected active drag move consumed")
		}
		tracker.End([]TouchPoint{{ID: 1, ClientX: 160, ClientY: 101}}, 70, false)

		if len(moves) != 2 || moves[0] != 0 || moves[1] != 50 {
			t.Fatalf("moves = %v, want [0 50]", moves)
		}
		if endCalls != 1 || !endedHasVel || endedVel != 1.0 {
			t.Fatalf("end = (calls=%d, vel=%v, hasVel=%v), want (1, 1.0, true)", endCalls, endedVel, endedHasVel)
		}

		// Steep vertical drag is rejected.
		tracker.Start([]TouchPoint{{ID: 2, ClientX: 100, ClientY: 100}}, 1)
		if tracker.Move([]TouchPoint{{ID: 2, ClientX: 102, ClientY: 120}}, 100, true) {
			t.Fatalf("vertical move should not be taken by X gesture")
		}
	})

	t.Run("RailSwipeController edge guard, show threshold, fling settle, scroller guard", func(t *testing.T) {
		var opened bool
		var lastSettle SwipeSettleDecision
		ctrl := &RailSwipeController{
			OnOpen:   func() { opened = true },
			OnSettle: func(d SwipeSettleDecision) { lastSettle = d },
		}

		// Inside left edge (< 48px) rejected.
		if _, ok := ctrl.Begin(TouchPoint{ClientX: 20}, SwipeBeginEnv{InMain: true, WindowWidth: 400}); ok {
			t.Fatalf("edge touch should be ignored")
		}
		// Form input rejected.
		if _, ok := ctrl.Begin(TouchPoint{ClientX: 100}, SwipeBeginEnv{InMain: true, InOwnDrag: true, WindowWidth: 400}); ok {
			t.Fatalf("own drag input should be ignored")
		}
		// Valid begin.
		sess, ok := ctrl.Begin(TouchPoint{ClientX: 100}, SwipeBeginEnv{InMain: true, WindowWidth: 400})
		if !ok {
			t.Fatalf("expected valid swipe begin")
		}
		// Scroller that can scroll right takes touch.
		if ctrl.Take(sess, 10, true, SwipeTakeEnv{Scrollers: []ScrollerNode{{ScrollWidth: 500, ClientWidth: 200, ScrollLeft: 50, OverflowX: "auto"}}}) {
			t.Fatalf("scrollable container should take touch")
		}
		if !ctrl.Take(sess, 10, true, SwipeTakeEnv{}) {
			t.Fatalf("expected Take to succeed")
		}
		// Move below SwipeShow (24px) does not mount drawer.
		ctrl.Move(sess, 20, 300)
		if ctrl.Swiping {
			t.Fatalf("should not mount drawer before SwipeShow")
		}
		// Move past SwipeShow mounts drawer and tracks 1:1.
		ctrl.Move(sess, 124, 300)
		if !ctrl.Swiping || sess.Dragged != 100 {
			t.Fatalf("expected swiping with dragged=100, got (%v, %v)", ctrl.Swiping, sess.Dragged)
		}
		// Fling open even when dragged < 50%.
		ctrl.End(sess, 0.8, true, 300)
		if !opened || !lastSettle.Opened || lastSettle.Duration < 120 {
			t.Fatalf("expected fling settle open: opened=%v decision=%+v", opened, lastSettle)
		}
	})
}
