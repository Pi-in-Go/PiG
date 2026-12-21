package harness

import (
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	durableharness "github.com/Pi-in-Go/PiG/durable/harness"
)

// longestTimerMs is setTimeout's longest delay (2^31 - 1 ms); a later deadline is re-armed when it fires
// (apps/p4/plugins/harness/wakeups.ts:10).
const longestTimerMs = (1 << 31) - 1

// Wakeups tracks Durable's onWake(active, at), publishes Deadline changes, and arms a timer
// (clamped to 2^31-1 ms) to call resume when a sleep becomes due (apps/p4/plugins/harness/wakeups.ts:13).
type Wakeups struct {
	mu       sync.Mutex
	active   *Writable[bool]
	deadline *Writable[Deadline]
	resume   func()
	now      func() int64
	timer    *time.Timer
	resumed  bool
	closed   bool
}

// NewWakeups constructs a Wakeups scheduler publishing to active and deadline, calling resume when due.
func NewWakeups(active *Writable[bool], deadline *Writable[Deadline], resume func()) *Wakeups {
	return &Wakeups{
		active:   active,
		deadline: deadline,
		resume:   resume,
		now:      func() int64 { return time.Now().UnixMilli() },
	}
}

// Woken handles Durable's OnWake callback (apps/p4/plugins/harness/wakeups.ts:28).
func (w *Wakeups) Woken(wake durableharness.Wake) {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	w.active.Set(wake.Active)
	var wakeAt *base.EpochMs
	if wake.At != nil {
		ep := base.EpochOf(int64(*wake.At))
		wakeAt = &ep
	}
	cur := w.deadline.Value().WakeAt
	same := (cur == nil && wakeAt == nil) || (cur != nil && wakeAt != nil && *cur == *wakeAt)
	if same {
		w.mu.Unlock()
		return
	}
	w.deadline.Set(Deadline{WakeAt: wakeAt})
	w.armLocked()
	w.mu.Unlock()
}

// Resumed marks work as resumed, calls resume, and arms any pending deadline timer
// (apps/p4/plugins/harness/wakeups.ts:38).
func (w *Wakeups) Resumed() {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	w.resumed = true
	resume := w.resume
	w.armLocked()
	w.mu.Unlock()
	if resume != nil {
		resume()
	}
}

// Close disarms any active timer and stops future wakeups (apps/p4/plugins/harness/wakeups.ts:45).
func (w *Wakeups) Close() {
	w.mu.Lock()
	w.resumed = false
	w.closed = true
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
	w.mu.Unlock()
}

func (w *Wakeups) armLocked() {
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
	at := w.deadline.Value().WakeAt
	if !w.resumed || at == nil {
		return
	}
	targetMs := int64(*at)
	delayMs := targetMs - w.now()
	if delayMs < 0 {
		delayMs = 0
	}
	if delayMs > longestTimerMs {
		delayMs = longestTimerMs
	}
	w.timer = time.AfterFunc(time.Duration(delayMs)*time.Millisecond, func() {
		w.mu.Lock()
		if w.closed || !w.resumed {
			w.mu.Unlock()
			return
		}
		if w.now() < targetMs {
			w.armLocked()
			w.mu.Unlock()
			return
		}
		resume := w.resume
		w.mu.Unlock()
		if resume != nil {
			resume()
		}
	})
}
