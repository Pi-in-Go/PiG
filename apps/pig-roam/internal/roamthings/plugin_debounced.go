package roamthings

import (
	"sync"
	"time"
)

// Search field debouncing (`useDebounced`): settles a value only once typing pauses for 300ms.
// Upstream: apps/p4/plugins/things/debounced.ts.

// DebouncePause is how long typing must pause before a search query settles (300ms).
const DebouncePause = 300 * time.Millisecond

// Debouncer settles updates after a configurable quiet duration (defaults to DebouncePause).
type Debouncer[T any] struct {
	mu       sync.Mutex
	pause    time.Duration
	settled  T
	timer    *time.Timer
	onSettle func(T)
}

// NewDebouncer creates a Debouncer starting at initial, calling onSettle after pause elapses with no new Push.
func NewDebouncer[T any](initial T, pause time.Duration, onSettle func(T)) *Debouncer[T] {
	if pause <= 0 {
		pause = DebouncePause
	}
	return &Debouncer[T]{
		pause:    pause,
		settled:  initial,
		onSettle: onSettle,
	}
}

// Value returns the last settled value.
func (d *Debouncer[T]) Value() T {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.settled
}

// Push schedules value to become settled after pause, cancelling any prior pending timer.
func (d *Debouncer[T]) Push(value T) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.timer != nil {
		d.timer.Stop()
	}
	var t *time.Timer
	t = time.AfterFunc(d.pause, func() {
		d.mu.Lock()
		if d.timer != t {
			d.mu.Unlock()
			return
		}
		d.settled = value
		d.timer = nil
		cb := d.onSettle
		d.mu.Unlock()
		if cb != nil {
			cb(value)
		}
	})
	d.timer = t
}

// Stop cancels any pending timer without settling it.
func (d *Debouncer[T]) Stop() {
	d.mu.Lock()
	if d.timer != nil {
		d.timer.Stop()
		d.timer = nil
	}
	d.mu.Unlock()
}
