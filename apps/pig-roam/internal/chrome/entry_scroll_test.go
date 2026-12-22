package chrome

import (
	"reflect"
	"testing"
)

func TestSameDrawingAndURLHelpers(t *testing.T) {
	t.Run("DrawingPath decodes segments and stops at piece marker", func(t *testing.T) {
		got, ok := DrawingPath("/w/pi/w1/-/step/2")
		if !ok || !reflect.DeepEqual(got, []string{"w", "pi", "w1"}) {
			t.Fatalf("DrawingPath = %v, %v", got, ok)
		}
		got2, ok := DrawingPath("/w/pi%3A1/t/t%201")
		if !ok || !reflect.DeepEqual(got2, []string{"w", "pi:1", "t", "t 1"}) {
			t.Fatalf("DrawingPath encoded = %v, %v", got2, ok)
		}
		if _, ok := DrawingPath("/w/%ZZ"); ok {
			t.Fatal("expected malformed escape to fail")
		}
	})

	t.Run("SameQuery compares decoded query pairs in order", func(t *testing.T) {
		if !SameQuery("?app=pi.home.app", "app=pi.home%2Eapp") {
			t.Fatal("expected percent-encoded dot to match decoded dot")
		}
		if SameQuery("a=1&b=2", "b=2&a=1") {
			t.Fatal("different order should not match")
		}
		if SameQuery("app=a", "app=b") {
			t.Fatal("different values should not match")
		}
	})

	t.Run("SameDrawing matches piece changes and rejects target/query/malformed changes", func(t *testing.T) {
		if !SameDrawing("https://pi.local/w/a/-/tab1?app=pi.coding.app", "https://pi.local/w/a/-/tab2?app=pi.coding%2Eapp") {
			t.Fatal("piece-only change with equivalent query should be SameDrawing")
		}
		if SameDrawing("https://pi.local/w/a?app=pi.coding.app", "https://pi.local/w/b?app=pi.coding.app") {
			t.Fatal("different workspace path must not be SameDrawing")
		}
		if SameDrawing("https://pi.local/w/a?app=pi.coding.app", "https://pi.local/w/a?app=pi.home.app") {
			t.Fatal("different app query must not be SameDrawing")
		}
		if SameDrawing("", "https://pi.local/") || SameDrawing("https://pi.local/", "") {
			t.Fatal("empty URL must return false")
		}
		if SameDrawing("https://pi.local/w/%ZZ", "https://pi.local/w/%ZZ") {
			t.Fatal("malformed URL must return false")
		}
	})

	t.Run("FocusHeld rules", func(t *testing.T) {
		if FocusHeld(true, false, false) {
			t.Fatal("nil activeElement is not held")
		}
		if FocusHeld(false, true, false) {
			t.Fatal("body without bodyHeld is not held")
		}
		if !FocusHeld(false, true, true) {
			t.Fatal("body with bodyHeld is held")
		}
		if !FocusHeld(false, false, false) {
			t.Fatal("non-body element holds focus")
		}
	})
}

type fakeFocusSurface struct {
	entryID        string
	hasDocFocus    bool
	activeTarget   FocusTarget
	hasActive      bool
	takeFocusCount int
	tabIndex       *int
}

func (f *fakeFocusSurface) CurrentEntryID() string { return f.entryID }
func (f *fakeFocusSurface) HasDocumentFocus() bool { return f.hasDocFocus }
func (f *fakeFocusSurface) ActiveTarget() (FocusTarget, bool) {
	return f.activeTarget, f.hasActive
}
func (f *fakeFocusSurface) TakeFocus() {
	f.takeFocusCount++
	v := -1
	f.tabIndex = &v
	f.activeTarget = FocusTargetMain
	f.hasActive = true
}
func (f *fakeFocusSurface) RemoveTabIndex() {
	f.tabIndex = nil
}

func TestEntryScrollController(t *testing.T) {
	t.Run("saves on navigate, restores on Back, and ignores loading pages", func(t *testing.T) {
		h := newFakeRestoreHost()
		s := newFakeScroller(3000)
		surf := &fakeFocusSurface{entryID: "e1", hasDocFocus: true, activeTarget: FocusTargetBody, hasActive: true}
		positions := NewEntryPositions(newFakeStorage())
		ctrl := NewEntryScrollController(s, h, surf, positions)

		// Arrive at e1 loading -> drawn.
		ctrl.Sync("e1", ShowsLoading)
		ctrl.Sync("e1", ShowsMain)
		if surf.takeFocusCount != 1 {
			t.Fatalf("takeFocusCount = %d, want 1", surf.takeFocusCount)
		}
		s.ScrollTo(1200, 0)

		// Push to e2.
		ctrl.OnNavigate("push")
		surf.entryID = "e2"
		ctrl.Sync("e2", ShowsLoading)
		// Leaving e2 while still loading must NOT record a position for e2.
		ctrl.OnNavigate("traverse")
		if _, ok := positions.Get("e2"); ok {
			t.Fatal("loading entry e2 must not save a position")
		}

		// Back to e1 restores 1200.
		s.ScrollTo(0, 0)
		surf.entryID = "e1"
		ctrl.Sync("e1", ShowsMain)
		if s.scrollTop != 1200 {
			t.Fatalf("scrollTop after Back to e1 = %v, want 1200", s.scrollTop)
		}
	})

	t.Run("whole-page view resets scroll to top on next new main entry", func(t *testing.T) {
		h := newFakeRestoreHost()
		s := newFakeScroller(3000)
		surf := &fakeFocusSurface{entryID: "e1", hasDocFocus: true}
		ctrl := NewEntryScrollController(s, h, surf, NewEntryPositions(newFakeStorage()))

		ctrl.Sync("e1", ShowsMain)
		s.ScrollTo(900, 0)
		ctrl.OnNavigate("push")

		surf.entryID = "e2"
		ctrl.Sync("e2", ShowsPage)
		ctrl.OnNavigate("push")
		if _, ok := ctrl.Positions().Get("e2"); ok {
			t.Fatal("whole-page view e2 must not store a scroll position")
		}

		surf.entryID = "e3"
		ctrl.Sync("e3", ShowsMain)
		if s.scrollTop != 0 {
			t.Fatalf("new entry after whole-page view should start at top, got %v", s.scrollTop)
		}
	})

	t.Run("replace keeping same drawing hands position and waiting restore on", func(t *testing.T) {
		h := newFakeRestoreHost()
		s := newFakeScroller(1000)
		surf := &fakeFocusSurface{entryID: "e1", hasDocFocus: true}
		pos := NewEntryPositions(newFakeStorage())
		pos.Set("e1", Position{Top: 2000, Left: 0})
		ctrl := NewEntryScrollController(s, h, surf, pos)

		ctrl.Sync("e1", ShowsMain)
		if ctrl.Arrival().Kind != ArrivalRestoring {
			t.Fatalf("arrival = %+v, want restoring", ctrl.Arrival())
		}

		// Replace changing only the piece keeps the waiting restore and moves position.
		ctrl.OnNavigate("replace")
		surf.entryID = "e1-rep"
		ctrl.OnCurrentEntryChange(
			"replace",
			"e1", "https://pi.local/w/a/-/p1?app=pi.coding.app",
			"e1-rep", "https://pi.local/w/a/-/p2?app=pi.coding.app",
		)
		ctrl.Sync("e1-rep", ShowsMain)
		if ctrl.Arrival().Kind != ArrivalRestoring || ctrl.Arrival().Entry != "e1-rep" {
			t.Fatalf("arrival after same-drawing replace = %+v", ctrl.Arrival())
		}
		if _, ok := pos.Get("e1-rep"); !ok {
			t.Fatal("position should have moved to e1-rep")
		}

		// Content grows and reaches 2000 -> arrival becomes drawn for e1-rep.
		h.grow(s, 3000)
		if s.scrollTop != 2000 || ctrl.Arrival().Kind != ArrivalDrawn || ctrl.Arrival().Entry != "e1-rep" {
			t.Fatalf("after growth: scrollTop=%v arrival=%+v", s.scrollTop, ctrl.Arrival())
		}
		ctrl.Unmount()
		if got, ok := pos.Get("e1-rep"); !ok || got.Top != 2000 {
			t.Fatalf("unmount saved pos = %+v, %v", got, ok)
		}
	})

	t.Run("focus owed when unfocused, taken on window focus, cancelled by pointerdown or focus", func(t *testing.T) {
		h := newFakeRestoreHost()
		s := newFakeScroller(1000)
		surf := &fakeFocusSurface{entryID: "e1", hasDocFocus: false}
		ctrl := NewEntryScrollController(s, h, surf, NewEntryPositions(nil))

		ctrl.Sync("e1", ShowsMain)
		if surf.takeFocusCount != 0 {
			t.Fatal("must not take focus while document lacks focus")
		}
		surf.hasDocFocus = true
		ctrl.OnWindowFocus()
		if surf.takeFocusCount != 1 || surf.tabIndex == nil {
			t.Fatalf("expected owed focus taken on window focus: count=%d tabIndex=%v", surf.takeFocusCount, surf.tabIndex)
		}

		// Pointerdown removes tabindex.
		ctrl.OnPointerDown()
		if surf.tabIndex != nil {
			t.Fatal("pointerdown must clear tabindex")
		}

		// Body explicitly focused by script prevents takeFocus on next entry.
		ctrl.OnDocumentFocus(FocusTargetBody)
		surf.activeTarget = FocusTargetBody
		surf.hasActive = true
		surf.entryID = "e2"
		ctrl.Sync("e2", ShowsMain)
		if surf.takeFocusCount != 1 {
			t.Fatalf("bodyHeld must block takeFocus, got count=%d", surf.takeFocusCount)
		}
		// Body blur with document focused clears bodyHeld.
		ctrl.OnDocumentBlur(FocusTargetBody)
		surf.entryID = "e3"
		ctrl.Sync("e3", ShowsMain)
		if surf.takeFocusCount != 2 {
			t.Fatalf("after body blur, e3 should take focus; count=%d", surf.takeFocusCount)
		}
		// Window blur while document retains focus (iframe) removes tabindex.
		ctrl.OnWindowBlur()
		if surf.tabIndex != nil {
			t.Fatal("iframe window blur must clear tabindex")
		}
	})
}
