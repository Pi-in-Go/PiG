package chrome

import (
	"math"
	"time"
)

// A restore of a scroller's position (`entry-scroll.ts`, the main area's at
// Back, Forward, a reload): the scroller put at the position at once where its
// content reaches it, else again as the content comes, until the content has
// not grown for a while (`QuietDuration`, our stand-in for the browser's load
// event), the person acts on the scroller, or something else scrolls it.
//
// Upstream: apps/p4/plugins/chrome/restore.ts.

// QuietDuration is how long the content of a page Back went to may stay as it
// is before the restore takes it for whole: 500 ms after its last growth, or
// after the first frame when nothing grows (`QUIET_MS = 500`).
const QuietDuration = 500 * time.Millisecond

// PersonEvents are the user input events that cancel a waiting restore.
var PersonEvents = []string{"wheel", "touchstart", "pointerdown", "keydown"}

// RestoredKind is what a restore came to: reached at once, or still waiting.
type RestoredKind string

const (
	RestoredReached RestoredKind = "reached"
	RestoredWaiting RestoredKind = "waiting"
)

// Waiting is a restore still waiting: Stop for when the page moves on, and
// Yielded to check whether something else scrolled the scroller.
type Waiting interface {
	Stop()
	// Yielded ends the restore if something else scrolled the main area since it
	// last positioned it, and reports whether it yielded.
	Yielded() bool
}

// Restored is the outcome of Restore: reached immediately, or waiting.
type Restored struct {
	Kind    RestoredKind
	Waiting Waiting
}

// Reached is a restore that reached its position at once, or had none to reach.
var Reached = Restored{Kind: RestoredReached}

// RestoreElement is the geometric subset of a child Element read by Restore.
type RestoreElement interface {
	Bottom() float64
	PaddingBottom() float64
	BorderBottomWidth() float64
	ChildElements() []RestoreElement
}

// RestoreScroller is the scroller surface operated on by Restore.
type RestoreScroller interface {
	ScrollTop() float64
	ScrollLeft() float64
	ScrollHeight() float64
	ScrollWidth() float64
	ClientHeight() float64
	ClientWidth() float64
	ClientTop() float64
	RectTop() float64
	PaddingBottom() float64
	ChildElements() []RestoreElement
	ScrollTo(top, left float64)
	SetRestoring(active bool)
}

// RestoreHost supplies timers, animation frames, observers, and DOM listeners
// for Restore.
type RestoreHost interface {
	SetTimeout(d time.Duration, fn func()) (cancel func())
	RequestAnimationFrame(fn func()) (cancel func())
	ObserveResize(onResize func()) (observe func(target any), disconnect func())
	ObserveMutation(onMutate func(target any, added []RestoreElement)) (disconnect func())
	AddEventListener(eventType string, listener func()) (remove func())
}

type waitingRestore struct {
	stopFn    func()
	yieldedFn func() bool
}

func (w *waitingRestore) Stop()         { w.stopFn() }
func (w *waitingRestore) Yielded() bool { return w.yieldedFn() }

// Restore scrolls scroller to position, and while it falls short (its content
// not all there yet), retries as content changes until the position is reached,
// content has not grown for QuietDuration, the person acts on it, or something
// else scrolls it; then ended is called (not for an immediate Reached).
func Restore(scroller RestoreScroller, host RestoreHost, position Position, ended func()) Restored {
	top, left := position.Top, position.Left
	// Where the restore put the main area last: a scroll to anywhere else was not the restore's.
	var made Position
	again := func() bool {
		// Only where the main area can come closer: a scroll that cannot move it
		// would still stop a view's smooth scroll that has not moved it yet.
		closerTop := math.Min(top, scroller.ScrollHeight()-scroller.ClientHeight())
		closerLeft := math.Min(left, scroller.ScrollWidth()-scroller.ClientWidth())
		if math.Abs(closerTop-scroller.ScrollTop()) >= 1 || math.Abs(closerLeft-scroller.ScrollLeft()) >= 1 {
			scroller.ScrollTo(top, left)
		}
		made = Position{Top: scroller.ScrollTop(), Left: scroller.ScrollLeft()}
		return math.Abs(made.Top-top) < 1 && math.Abs(made.Left-left) < 1
	}
	if again() {
		return Reached
	}

	var stopped bool
	var cancelFirst func()
	var cancelQuiet func()
	var quietArmed bool
	var disconnectSizes func()
	var disconnectChanges func()
	var removers []func()

	stop := func() {
		if stopped {
			return
		}
		stopped = true
		if cancelFirst != nil {
			cancelFirst()
		}
		if cancelQuiet != nil {
			cancelQuiet()
		}
		if disconnectSizes != nil {
			disconnectSizes()
		}
		if disconnectChanges != nil {
			disconnectChanges()
		}
		scroller.SetRestoring(false)
		for _, remove := range removers {
			if remove != nil {
				remove()
			}
		}
		removers = nil
		if ended != nil {
			ended()
		}
	}

	yielded := func() bool {
		y, x := scroller.ScrollTop(), scroller.ScrollLeft()
		if Moved(y, made.Top, scroller.ScrollHeight()-scroller.ClientHeight()) ||
			Moved(x, made.Left, scroller.ScrollWidth()-scroller.ClientWidth()) {
			stop()
			return true
		}
		made = Position{Top: y, Left: x}
		return false
	}

	reach := func() float64 {
		origin := scroller.RectTop() + scroller.ClientTop() - scroller.ScrollTop()
		return Ends(scroller.ChildElements(), scroller.ClientHeight()-scroller.PaddingBottom(), origin)
	}

	// The content's size, the largest so far: the quiet time counts from its last growth past it.
	height := scroller.ScrollHeight()
	width := scroller.ScrollWidth()
	reached := reach()
	extended := func() bool {
		return scroller.ScrollHeight() > height || scroller.ScrollWidth() > width
	}
	grown := func(end float64) bool {
		return extended() || end > reached
	}

	var check func()
	var settle func()
	quieted := func() {
		if stopped {
			return
		}
		// The scroll extent first: grown, it may let the position be reached with no box read.
		if extended() || reach() > reached {
			check()
		} else {
			stop()
		}
	}
	settle = func() {
		if stopped {
			return
		}
		if cancelQuiet != nil {
			cancelQuiet()
		}
		quietArmed = true
		cancelQuiet = host.SetTimeout(QuietDuration, quieted)
	}
	check = func() {
		if stopped {
			return
		}
		if yielded() {
			return
		}
		if again() {
			stop()
			return
		}
		// Measured only while the position is still out of reach: a growth then starts the quiet time again.
		end := reach()
		if grown(end) {
			settle()
		}
		if sh := scroller.ScrollHeight(); sh > height {
			height = sh
		}
		if sw := scroller.ScrollWidth(); sw > width {
			width = sw
		}
		if end > reached {
			reached = end
		}
	}

	scrolled := func() {
		_ = yielded()
	}

	var observeSize func(target any)
	observeSize, disconnectSizes = host.ObserveResize(check)
	disconnectChanges = host.ObserveMutation(func(target any, added []RestoreElement) {
		if stopped {
			return
		}
		if target == any(scroller) {
			for _, node := range added {
				if node != nil {
					observeSize(node)
				}
			}
		}
		check()
	})

	// No scroll anchoring meanwhile (`data-restoring`).
	scroller.SetRestoring(true)
	// From the first frame, unless content grew before it (that growth counts from itself).
	cancelFirst = host.RequestAnimationFrame(func() {
		if !stopped && !quietArmed {
			settle()
		}
	})
	observeSize(scroller)
	for _, child := range scroller.ChildElements() {
		observeSize(child)
	}
	removers = append(removers, host.AddEventListener("scroll", scrolled))
	removers = append(removers, host.AddEventListener("load", check))
	for _, eventType := range PersonEvents {
		removers = append(removers, host.AddEventListener(eventType, stop))
	}

	return Restored{
		Kind: RestoredWaiting,
		Waiting: &waitingRestore{
			stopFn:    stop,
			yieldedFn: yielded,
		},
	}
}

// Ends computes how far below origin the content in children reaches, where
// last is the end of the parent's content box.
// Upstream: `ends` in apps/p4/plugins/chrome/restore.ts.
func Ends(children []RestoreElement, last, origin float64) float64 {
	end := 0.0
	for _, child := range children {
		bottom := child.Bottom() - origin
		var candidate float64
		if bottom > last-1 {
			below := child.PaddingBottom() + child.BorderBottomWidth()
			candidate = Ends(child.ChildElements(), bottom-below, origin)
		} else {
			candidate = bottom
		}
		if candidate > end {
			end = candidate
		}
	}
	return end
}

// Moved reports whether a scroll offset `at` is no longer `made` (where the
// restore put it) due to something else's scroll, rather than a browser clamp
// to `end` (the content's scrollable end) as content shrank.
// Upstream: `moved` in apps/p4/plugins/chrome/restore.ts.
func Moved(at, made, end float64) bool {
	return math.Abs(at-made) >= 1 && !(at < made && math.Abs(at-end) < 1)
}
