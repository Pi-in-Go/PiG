package testingkit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

// Named test waits without fixed deadlines (apps/p4/src/api/v1/testing/waits.ts).

// WaitTracker records named waits begun by a test case so a timeout or cleanup
// reports where the case stopped.
type WaitTracker struct {
	mu    sync.Mutex
	begun []trackedWait
}

type trackedWait struct {
	what   func() string
	cancel context.CancelCauseFunc
}

// NewWaitTracker creates a WaitTracker attached to t's Cleanup.
func NewWaitTracker(t testing.TB) *WaitTracker {
	wt := &WaitTracker{}
	if t != nil {
		t.Cleanup(func() {
			wt.AbortIfFailed(t)
		})
	}
	return wt
}

// Within derives a child context from ctx and registers what on this tracker.
func (w *WaitTracker) Within(what string, ctx context.Context) context.Context {
	child, cancel := context.WithCancelCause(ctx)
	w.mu.Lock()
	w.begun = append(w.begun, trackedWait{
		what:   func() string { return what },
		cancel: cancel,
	})
	w.mu.Unlock()
	return child
}

// Waits returns the descriptions of all recorded waits in order.
func (w *WaitTracker) Waits() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := make([]string, len(w.begun))
	for i, item := range w.begun {
		out[i] = item.what()
	}
	return out
}

// AbortIfFailed cancels active tracked waits and logs the wait trail when t failed.
func (w *WaitTracker) AbortIfFailed(t testing.TB) {
	w.mu.Lock()
	waits := w.begun
	w.begun = nil
	w.mu.Unlock()
	if len(waits) == 0 {
		return
	}
	for _, item := range waits {
		item.cancel(fmt.Errorf("%s: the case ended", item.what()))
	}
	if t != nil && t.Failed() {
		lines := make([]string, len(waits))
		for i, item := range waits {
			lines[i] = "  " + item.what()
		}
		t.Logf("%s: the waits it began, the last where it stopped:\n%s", t.Name(), strings.Join(lines, "\n"))
	}
}

// Within returns a child context bound to ctx (and registered if a tracker is provided).
func Within(what string, ctx context.Context, tracker ...*WaitTracker) context.Context {
	if len(tracker) > 0 && tracker[0] != nil {
		return tracker[0].Within(what, ctx)
	}
	return ctx
}

// Eventually polls probe every 10ms until it returns without error and done(val)
// is true, or until ctx is canceled.
func Eventually[T any](ctx context.Context, probe func() (T, error), done func(T) bool) (T, error) {
	var zero T
	if ctx == nil {
		ctx = context.Background()
	}
	if done == nil {
		done = func(T) bool { return true }
	}
	lastErr := errors.New("nothing passed yet")
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()

	for {
		val, err := probe()
		if err == nil && done(val) {
			return val, nil
		}
		if err != nil {
			lastErr = err
		} else {
			b, _ := json.Marshal(val)
			lastErr = fmt.Errorf("%s did not pass", string(b))
		}
		select {
		case <-ctx.Done():
			return zero, fmt.Errorf("%w (last: %v)", ctx.Err(), lastErr)
		case <-ticker.C:
		}
	}
}
