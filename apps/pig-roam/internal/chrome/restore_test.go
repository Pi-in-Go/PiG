package chrome

import (
	"math"
	"testing"
	"time"
)

// Mirrors apps/p4/plugins/chrome/test/restore.test.ts (all 20 quiet-time tests)
// plus immediate reach, yielding, person input cancellation, and Moved rules.

type fakeElement struct {
	height   float64
	top      float64
	reads    int
	padding  float64
	border   float64
	scroller *fakeScroller
	children []*fakeElement
}

func newFakeElement(height float64) *fakeElement {
	return &fakeElement{height: height}
}

func (e *fakeElement) Bottom() float64 {
	e.reads++
	var scrollTop float64
	if e.scroller != nil {
		scrollTop = e.scroller.scrollTop
	}
	return e.top + e.height - scrollTop
}

func (e *fakeElement) PaddingBottom() float64     { return e.padding }
func (e *fakeElement) BorderBottomWidth() float64 { return e.border }
func (e *fakeElement) ChildElements() []RestoreElement {
	out := make([]RestoreElement, len(e.children))
	for i, c := range e.children {
		out[i] = c
	}
	return out
}

type fakeScroller struct {
	scrollTop    float64
	scrollLeft   float64
	scrollHeight float64
	scrollWidth  float64
	clientHeight float64
	clientWidth  float64
	clientTop    float64
	padding      float64
	restoring    bool
	view         *fakeElement
	children     []*fakeElement
}

func newFakeScroller(height float64, viewHeight ...float64) *fakeScroller {
	vh := height
	if len(viewHeight) > 0 {
		vh = viewHeight[0]
	}
	s := &fakeScroller{
		scrollHeight: height,
		scrollWidth:  800,
		clientHeight: 500,
		clientWidth:  800,
	}
	s.view = newFakeElement(vh)
	s.view.scroller = s
	s.children = []*fakeElement{s.view}
	return s
}

func (s *fakeScroller) ScrollTop() float64     { return s.scrollTop }
func (s *fakeScroller) ScrollLeft() float64    { return s.scrollLeft }
func (s *fakeScroller) ScrollHeight() float64  { return s.scrollHeight }
func (s *fakeScroller) ScrollWidth() float64   { return s.scrollWidth }
func (s *fakeScroller) ClientHeight() float64  { return s.clientHeight }
func (s *fakeScroller) ClientWidth() float64   { return s.clientWidth }
func (s *fakeScroller) ClientTop() float64     { return s.clientTop }
func (s *fakeScroller) RectTop() float64       { return 0 }
func (s *fakeScroller) PaddingBottom() float64 { return s.padding }
func (s *fakeScroller) ChildElements() []RestoreElement {
	out := make([]RestoreElement, len(s.children))
	for i, c := range s.children {
		out[i] = c
	}
	return out
}
func (s *fakeScroller) ScrollTo(top, left float64) {
	s.scrollTop = math.Max(0, math.Min(top, s.scrollHeight-s.clientHeight))
	s.scrollLeft = math.Max(0, math.Min(left, s.scrollWidth-s.clientWidth))
}
func (s *fakeScroller) SetRestoring(active bool) { s.restoring = active }

type fakeTimer struct {
	fireAt   time.Duration
	fn       func()
	canceled bool
}

type fakeSizeWatch struct {
	cb      func()
	targets map[any]bool
}

type fakeChangeWatch struct {
	cb func(target any, added []RestoreElement)
}

type fakeRestoreHost struct {
	now       time.Duration
	timers    []*fakeTimer
	frames    []func()
	sizes     []*fakeSizeWatch
	changes   []*fakeChangeWatch
	listeners map[string][]func()
}

func newFakeRestoreHost() *fakeRestoreHost {
	return &fakeRestoreHost{
		listeners: make(map[string][]func()),
	}
}

func (h *fakeRestoreHost) SetTimeout(d time.Duration, fn func()) func() {
	tm := &fakeTimer{fireAt: h.now + d, fn: fn}
	h.timers = append(h.timers, tm)
	return func() { tm.canceled = true }
}

func (h *fakeRestoreHost) RequestAnimationFrame(fn func()) func() {
	idx := len(h.frames)
	h.frames = append(h.frames, fn)
	return func() {
		if idx < len(h.frames) {
			h.frames[idx] = nil
		}
	}
}

func (h *fakeRestoreHost) ObserveResize(onResize func()) (func(any), func()) {
	w := &fakeSizeWatch{cb: onResize, targets: make(map[any]bool)}
	h.sizes = append(h.sizes, w)
	return func(target any) { w.targets[target] = true }, func() { w.cb = nil }
}

func (h *fakeRestoreHost) ObserveMutation(onMutate func(target any, added []RestoreElement)) func() {
	w := &fakeChangeWatch{cb: onMutate}
	h.changes = append(h.changes, w)
	return func() { w.cb = nil }
}

func (h *fakeRestoreHost) AddEventListener(eventType string, listener func()) func() {
	h.listeners[eventType] = append(h.listeners[eventType], listener)
	idx := len(h.listeners[eventType]) - 1
	return func() {
		if idx < len(h.listeners[eventType]) {
			h.listeners[eventType][idx] = nil
		}
	}
}

func (h *fakeRestoreHost) frame() {
	due := h.frames
	h.frames = nil
	for _, fn := range due {
		if fn != nil {
			fn()
		}
	}
}

func (h *fakeRestoreHost) tick(d time.Duration) {
	target := h.now + d
	for {
		var next *fakeTimer
		for _, tm := range h.timers {
			if tm.canceled || tm.fireAt > target {
				continue
			}
			if next == nil || tm.fireAt < next.fireAt {
				next = tm
			}
		}
		if next == nil {
			h.now = target
			return
		}
		next.canceled = true
		h.now = next.fireAt
		next.fn()
	}
}

func (h *fakeRestoreHost) resized(targets ...any) {
	for _, w := range h.sizes {
		if w.cb == nil {
			continue
		}
		for _, t := range targets {
			if w.targets[t] {
				w.cb()
				break
			}
		}
	}
}

func (h *fakeRestoreHost) grow(s *fakeScroller, height float64, viewHeight ...float64) {
	vh := height
	if len(viewHeight) > 0 {
		vh = viewHeight[0]
	}
	s.scrollHeight = height
	s.view.height = vh
	h.resized(s.view)
}

func (h *fakeRestoreHost) changed(target any) {
	for _, w := range h.changes {
		if w.cb != nil {
			w.cb(target, nil)
		}
	}
}

func (h *fakeRestoreHost) swap(s *fakeScroller, child *fakeElement) {
	child.scroller = s
	s.children = []*fakeElement{child}
	for _, w := range h.changes {
		if w.cb != nil {
			w.cb(s, []RestoreElement{child})
		}
	}
	h.resized(child)
}

func (h *fakeRestoreHost) dispatch(eventType string) {
	for _, fn := range h.listeners[eventType] {
		if fn != nil {
			fn()
		}
	}
}

func startRestore2000(t *testing.T, s *fakeScroller, h *fakeRestoreHost) (ended func() bool, waiting Waiting) {
	t.Helper()
	var isEnded bool
	res := Restore(s, h, Position{Top: 2000, Left: 0}, func() { isEnded = true })
	if res.Kind != RestoredWaiting || res.Waiting == nil {
		t.Fatalf("Restore = %+v, want waiting", res)
	}
	return func() bool { return isEnded }, res.Waiting
}

func TestRestoreQuietTime(t *testing.T) {
	t.Run("waits for content growing within the quiet time of its last growth", func(t *testing.T) {
		h := newFakeRestoreHost()
		s := newFakeScroller(1000)
		ended, _ := startRestore2000(t, s, h)
		h.frame()
		h.tick(QuietDuration - 100*time.Millisecond)
		h.grow(s, 1500)
		if s.scrollTop != 1000 {
			t.Fatalf("scrollTop = %v, want 1000", s.scrollTop)
		}
		h.tick(QuietDuration - 100*time.Millisecond)
		if ended() {
			t.Fatal("should still be waiting (counted from last growth)")
		}
		h.grow(s, 3000)
		if s.scrollTop != 2000 || !ended() {
			t.Fatalf("scrollTop=%v ended=%v, want 2000/true", s.scrollTop, ended())
		}
	})

	t.Run("restores a list's first page arriving 150 ms after Back", func(t *testing.T) {
		h := newFakeRestoreHost()
		s := newFakeScroller(600)
		ended, _ := startRestore2000(t, s, h)
		h.frame()
		h.tick(150 * time.Millisecond)
		h.grow(s, 4000)
		if s.scrollTop != 2000 || !ended() {
			t.Fatalf("scrollTop=%v ended=%v", s.scrollTop, ended())
		}
	})

	t.Run("moves nothing for content growing only after the quiet time", func(t *testing.T) {
		h := newFakeRestoreHost()
		s := newFakeScroller(1000)
		ended, _ := startRestore2000(t, s, h)
		h.frame()
		h.tick(QuietDuration)
		if !ended() {
			t.Fatal("expected ended after quiet time")
		}
		if s.restoring {
			t.Fatal("expected restoring flag cleared")
		}
		h.grow(s, 4000)
		if s.scrollTop != 500 {
			t.Fatalf("scrollTop = %v, want 500 (no jump)", s.scrollTop)
		}
	})

	t.Run("counts a growth before the first frame from itself, not from the frame", func(t *testing.T) {
		h := newFakeRestoreHost()
		s := newFakeScroller(1000)
		ended, _ := startRestore2000(t, s, h)
		h.grow(s, 1200)
		h.tick(200 * time.Millisecond)
		h.frame()
		h.tick(QuietDuration - 200*time.Millisecond)
		if !ended() {
			t.Fatal("expected ended (quiet since growth)")
		}
		h.grow(s, 4000)
		if s.scrollTop != 700 {
			t.Fatalf("scrollTop = %v, want 700", s.scrollTop)
		}
	})

	t.Run("counts a view's growth while it is shorter than the scroller", func(t *testing.T) {
		h := newFakeRestoreHost()
		s := newFakeScroller(500, 200)
		ended, _ := startRestore2000(t, s, h)
		h.frame()
		h.tick(QuietDuration - 100*time.Millisecond)
		h.grow(s, 500, 400)
		h.tick(QuietDuration - 100*time.Millisecond)
		if ended() {
			t.Fatal("view's growth should restart quiet time")
		}
		h.grow(s, 3000)
		if s.scrollTop != 2000 || !ended() {
			t.Fatalf("scrollTop=%v ended=%v", s.scrollTop, ended())
		}
	})

	t.Run("counts a child put in place of a shorter one as a growth, and watches it", func(t *testing.T) {
		h := newFakeRestoreHost()
		s := newFakeScroller(500, 248)
		ended, _ := startRestore2000(t, s, h)
		h.frame()
		h.tick(300 * time.Millisecond)
		list := newFakeElement(448)
		h.swap(s, list)
		h.tick(QuietDuration - 100*time.Millisecond)
		if ended() {
			t.Fatal("taller child should restart quiet time")
		}
		list.height = 3000
		s.scrollHeight = 3000
		h.resized(list)
		if s.scrollTop != 2000 || !ended() {
			t.Fatalf("scrollTop=%v ended=%v", s.scrollTop, ended())
		}
	})

	t.Run("counts no growth for a child put in place of another as high", func(t *testing.T) {
		h := newFakeRestoreHost()
		s := newFakeScroller(500, 248)
		ended, _ := startRestore2000(t, s, h)
		h.frame()
		h.tick(300 * time.Millisecond)
		h.swap(s, newFakeElement(248))
		h.tick(QuietDuration - 300*time.Millisecond)
		if !ended() {
			t.Fatal("equal-height child should be no growth")
		}
	})

	t.Run("counts content growing inside a view as high as the scroller", func(t *testing.T) {
		h := newFakeRestoreHost()
		s := newFakeScroller(500)
		rows := newFakeElement(200)
		rows.scroller = s
		s.view.children = []*fakeElement{rows}
		ended, _ := startRestore2000(t, s, h)
		h.frame()
		h.tick(QuietDuration - 100*time.Millisecond)
		rows.height = 400
		h.changed(s.view)
		h.tick(QuietDuration - 100*time.Millisecond)
		if ended() {
			t.Fatal("rows growth inside filling view should restart quiet time")
		}
		rows.height = 3000
		s.scrollHeight = 3000
		h.changed(s.view)
		if s.scrollTop != 2000 || !ended() {
			t.Fatalf("scrollTop=%v ended=%v", s.scrollTop, ended())
		}
	})

	t.Run("counts the first rows of a view root as high as the scroller, drawn empty", func(t *testing.T) {
		h := newFakeRestoreHost()
		s := newFakeScroller(500)
		ended, _ := startRestore2000(t, s, h)
		h.frame()
		h.tick(330 * time.Millisecond)
		level := newFakeElement(162)
		level.scroller = s
		s.view.children = []*fakeElement{level}
		h.changed(s.view)
		h.tick(330 * time.Millisecond)
		if ended() {
			t.Fatal("first rows of empty root should restart quiet time")
		}
		level.height = 3000
		s.scrollHeight = 3000
		h.changed(s.view)
		if s.scrollTop != 2000 {
			t.Fatalf("scrollTop = %v, want 2000", s.scrollTop)
		}
	})

	t.Run("counts content growing two boxes deep in a column filling a root", func(t *testing.T) {
		h := newFakeRestoreHost()
		s := newFakeScroller(500)
		column := newFakeElement(500)
		rail := newFakeElement(112)
		column.scroller = s
		rail.scroller = s
		column.children = []*fakeElement{rail}
		s.view.children = []*fakeElement{column}
		ended, _ := startRestore2000(t, s, h)
		h.frame()
		h.tick(QuietDuration - 100*time.Millisecond)
		rail.height = 232
		h.changed(column)
		h.tick(QuietDuration - 100*time.Millisecond)
		if ended() {
			t.Fatal("rail growth two boxes deep should restart quiet time")
		}
	})

	t.Run("counts content growing in a column filling a padded root's content box", func(t *testing.T) {
		h := newFakeRestoreHost()
		s := newFakeScroller(500)
		s.view.padding = 8
		column := newFakeElement(484)
		column.top = 8
		column.scroller = s
		rows := newFakeElement(80)
		rows.top = 8
		rows.scroller = s
		column.children = []*fakeElement{rows}
		s.view.children = []*fakeElement{column}
		ended, _ := startRestore2000(t, s, h)
		h.frame()
		h.tick(QuietDuration - 100*time.Millisecond)
		rows.height = 200
		h.changed(column)
		h.tick(QuietDuration - 100*time.Millisecond)
		if ended() {
			t.Fatal("rows growth in padded root's column should restart quiet time")
		}
	})

	t.Run("counts content growing inside a view filling a padded scroller", func(t *testing.T) {
		h := newFakeRestoreHost()
		s := newFakeScroller(500, 452)
		s.padding = 24
		s.view.top = 24
		rows := newFakeElement(200)
		rows.top = 24
		rows.scroller = s
		s.view.children = []*fakeElement{rows}
		ended, _ := startRestore2000(t, s, h)
		h.frame()
		h.tick(QuietDuration - 100*time.Millisecond)
		rows.height = 400
		h.changed(s.view)
		h.tick(QuietDuration - 100*time.Millisecond)
		if ended() {
			t.Fatal("rows growth inside view filling padded scroller should restart quiet time")
		}
	})

	t.Run("counts content growing in a body filling what a header above it leaves", func(t *testing.T) {
		h := newFakeRestoreHost()
		s := newFakeScroller(500)
		header := newFakeElement(48)
		body := newFakeElement(452)
		body.top = 48
		rows := newFakeElement(80)
		rows.top = 48
		header.scroller = s
		body.scroller = s
		rows.scroller = s
		body.children = []*fakeElement{rows}
		s.view.children = []*fakeElement{header, body}
		ended, _ := startRestore2000(t, s, h)
		h.frame()
		h.tick(QuietDuration - 100*time.Millisecond)
		rows.height = 400
		h.changed(body)
		h.tick(QuietDuration - 100*time.Millisecond)
		if ended() {
			t.Fatal("list growth below header should restart quiet time")
		}
	})

	t.Run("counts content growing in a root held lower than the scroller's end, drawn empty", func(t *testing.T) {
		h := newFakeRestoreHost()
		s := newFakeScroller(600, 600)
		ended, _ := startRestore2000(t, s, h)
		h.frame()
		h.tick(330 * time.Millisecond)
		level := newFakeElement(162)
		level.scroller = s
		s.view.children = []*fakeElement{level}
		h.changed(s.view)
		h.tick(330 * time.Millisecond)
		if ended() {
			t.Fatal("first rows of root held lower should restart quiet time")
		}
	})

	t.Run("counts a shorter root's own growth, its children as they were", func(t *testing.T) {
		h := newFakeRestoreHost()
		s := newFakeScroller(500, 200)
		inner := newFakeElement(100)
		inner.scroller = s
		s.view.children = []*fakeElement{inner}
		ended, _ := startRestore2000(t, s, h)
		h.frame()
		h.tick(QuietDuration - 100*time.Millisecond)
		h.grow(s, 500, 300)
		h.tick(QuietDuration - 100*time.Millisecond)
		if ended() {
			t.Fatal("shorter root's own growth should restart quiet time")
		}
	})

	t.Run("counts content that shrank and came back as no growth", func(t *testing.T) {
		h := newFakeRestoreHost()
		s := newFakeScroller(1000)
		ended, _ := startRestore2000(t, s, h)
		h.frame()
		h.tick(100 * time.Millisecond)
		h.grow(s, 700)
		h.tick(100 * time.Millisecond)
		h.grow(s, 1000)
		h.tick(QuietDuration - 200*time.Millisecond)
		if !ended() {
			t.Fatal("content that shrank and came back is no growth")
		}
	})

	t.Run("counts a short view that shrank and came back as no growth", func(t *testing.T) {
		h := newFakeRestoreHost()
		s := newFakeScroller(500, 400)
		ended, _ := startRestore2000(t, s, h)
		h.frame()
		h.tick(100 * time.Millisecond)
		h.grow(s, 500, 200)
		h.tick(100 * time.Millisecond)
		h.grow(s, 500, 400)
		h.tick(QuietDuration - 200*time.Millisecond)
		if !ended() {
			t.Fatal("short view that came back is no growth")
		}
	})

	t.Run("counts sideways content that shrank and came back as no growth", func(t *testing.T) {
		h := newFakeRestoreHost()
		s := newFakeScroller(1000)
		s.scrollWidth = 1600
		ended, _ := startRestore2000(t, s, h)
		h.frame()
		h.tick(100 * time.Millisecond)
		s.scrollWidth = 800
		h.resized(s.view)
		h.tick(100 * time.Millisecond)
		s.scrollWidth = 1600
		h.resized(s.view)
		h.tick(QuietDuration - 200*time.Millisecond)
		if !ended() {
			t.Fatal("sideways content that came back is no growth")
		}
	})

	t.Run("counts a growth sideways", func(t *testing.T) {
		h := newFakeRestoreHost()
		s := newFakeScroller(1000)
		ended, _ := startRestore2000(t, s, h)
		h.frame()
		h.tick(QuietDuration - 100*time.Millisecond)
		s.scrollWidth = 1600
		h.resized(s.view)
		h.tick(QuietDuration - 100*time.Millisecond)
		if ended() {
			t.Fatal("sideways growth should restart quiet time")
		}
	})

	t.Run("reads no box once a growth lets the position be reached", func(t *testing.T) {
		h := newFakeRestoreHost()
		s := newFakeScroller(1000)
		ended, _ := startRestore2000(t, s, h)
		h.frame()
		reads := s.view.reads
		h.grow(s, 3000)
		if s.scrollTop != 2000 || !ended() {
			t.Fatalf("scrollTop=%v ended=%v", s.scrollTop, ended())
		}
		if s.view.reads != reads {
			t.Fatalf("reads = %d, want %d (no box read once reached)", s.view.reads, reads)
		}
	})

	t.Run("counts the quiet time from the first frame where nothing grows", func(t *testing.T) {
		h := newFakeRestoreHost()
		s := newFakeScroller(1000)
		ended, _ := startRestore2000(t, s, h)
		h.tick(QuietDuration * 2)
		if ended() {
			t.Fatal("should not end before first frame")
		}
		h.frame()
		h.tick(499 * time.Millisecond)
		if ended() {
			t.Fatal("should still be waiting at 499ms")
		}
		h.tick(1 * time.Millisecond)
		if !ended() {
			t.Fatal("should end at 500ms")
		}
	})

	t.Run("tries once more at the quiet time's end where content grew unobserved", func(t *testing.T) {
		h := newFakeRestoreHost()
		s := newFakeScroller(1000)
		ended, _ := startRestore2000(t, s, h)
		h.frame()
		h.tick(QuietDuration - 100*time.Millisecond)
		s.scrollHeight = 3000
		reads := s.view.reads
		h.tick(100 * time.Millisecond)
		if s.scrollTop != 2000 || !ended() {
			t.Fatalf("scrollTop=%v ended=%v", s.scrollTop, ended())
		}
		if s.view.reads != reads {
			t.Fatalf("reads = %d, want %d", s.view.reads, reads)
		}
	})

	t.Run("ends a quiet time after a growth found at the last one's end, content quiet since", func(t *testing.T) {
		h := newFakeRestoreHost()
		s := newFakeScroller(1000)
		ended, _ := startRestore2000(t, s, h)
		h.frame()
		s.scrollHeight = 1500
		h.tick(QuietDuration)
		h.tick(499 * time.Millisecond)
		if ended() {
			t.Fatal("should be waiting the new quiet time")
		}
		h.tick(1 * time.Millisecond)
		if !ended() {
			t.Fatal("should end after re-armed quiet time")
		}
		h.grow(s, 4000)
		if s.scrollTop != 1000 {
			t.Fatalf("scrollTop = %v, want 1000 (no jump)", s.scrollTop)
		}
	})

	t.Run("counts a growth found at the quiet time's end as a growth: restarts quiet time", func(t *testing.T) {
		h := newFakeRestoreHost()
		s := newFakeScroller(1000)
		ended, _ := startRestore2000(t, s, h)
		h.frame()
		s.scrollHeight = 1500
		h.tick(QuietDuration)
		if s.scrollTop != 1000 || ended() {
			t.Fatalf("scrollTop=%v ended=%v", s.scrollTop, ended())
		}
		h.tick(QuietDuration - 100*time.Millisecond)
		h.grow(s, 3000)
		if s.scrollTop != 2000 || !ended() {
			t.Fatalf("scrollTop=%v ended=%v", s.scrollTop, ended())
		}
	})
}

func TestRestoreImmediateYieldAndPersonInput(t *testing.T) {
	t.Run("reaches position immediately without invoking ended or setting restoring", func(t *testing.T) {
		h := newFakeRestoreHost()
		s := newFakeScroller(3000)
		ended := false
		res := Restore(s, h, Position{Top: 2000, Left: 0}, func() { ended = true })
		if res.Kind != RestoredReached || s.scrollTop != 2000 || ended || s.restoring {
			t.Fatalf("res=%+v scrollTop=%v ended=%v restoring=%v", res, s.scrollTop, ended, s.restoring)
		}
	})

	t.Run("yields when something else scrolls the scroller, not on shrink clamp", func(t *testing.T) {
		h := newFakeRestoreHost()
		s := newFakeScroller(1000)
		ended, w := startRestore2000(t, s, h)
		// Shrink clamp: scrollHeight shrinks from 1000 to 800, browser clamps scrollTop from 500 to 300.
		s.scrollHeight = 800
		s.scrollTop = 300
		if w.Yielded() || ended() {
			t.Fatal("shrink clamp must not count as yielded")
		}
		// Another script scrolls to 100 (away from end=300 and away from made=300).
		s.scrollTop = 100
		h.dispatch("scroll")
		if !ended() {
			t.Fatal("scroll by something else must end restore")
		}
	})

	t.Run("stops on any person input event", func(t *testing.T) {
		for _, ev := range PersonEvents {
			h := newFakeRestoreHost()
			s := newFakeScroller(1000)
			ended, w := startRestore2000(t, s, h)
			h.dispatch(ev)
			if !ended() || s.restoring {
				t.Fatalf("event %q did not stop restore", ev)
			}
			// Idempotent stop does not panic.
			w.Stop()
		}
	})

	t.Run("Moved distinguishes scroll from shrink clamp", func(t *testing.T) {
		if Moved(500, 500, 500) {
			t.Fatal("unchanged offset is not moved")
		}
		if Moved(300, 500, 300) {
			t.Fatal("clamped downward to end is not moved")
		}
		if !Moved(200, 500, 300) {
			t.Fatal("scrolled past clamp is moved")
		}
		if !Moved(600, 500, 700) {
			t.Fatal("scrolled forward is moved")
		}
	})
}
