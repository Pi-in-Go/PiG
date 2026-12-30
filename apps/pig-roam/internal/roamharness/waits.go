package roamharness

import (
	"context"
	"sync"
)

// Completion is a one-shot barrier that callers wait on with detachable cancellation
// (apps/p4/plugins/harness/waits.ts:14). A cancelled caller leaves immediately without
// retaining anything on the Completion.
type Completion struct {
	mu       sync.Mutex
	complete bool
	done     chan struct{}
}

// NewCompletion constructs an incomplete Completion.
func NewCompletion() *Completion {
	return &Completion{done: make(chan struct{})}
}

// Complete marks the Completion complete, waking all current and future waiters.
func (c *Completion) Complete() {
	c.mu.Lock()
	if !c.complete {
		c.complete = true
		close(c.done)
	}
	c.mu.Unlock()
}

// Done reports whether Complete has been called.
func (c *Completion) Done() bool {
	c.mu.Lock()
	d := c.complete
	c.mu.Unlock()
	return d
}

// Wait blocks until Complete is called or ctx is cancelled.
// If Complete has already been called, Wait returns nil even if ctx is cancelled.
func (c *Completion) Wait(ctx context.Context) error {
	c.mu.Lock()
	if c.complete {
		c.mu.Unlock()
		return nil
	}
	done := c.done
	c.mu.Unlock()

	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}
