package harness

import (
	"context"
	"sync"
)

// Completion is a one-shot barrier that callers wait on with detachable cancellation
// (apps/p4/plugins/harness/waits.ts:14).
// A caller whose context is cancelled drops out immediately without retaining anything on the Completion.
type Completion struct {
	mu       sync.Mutex
	complete bool
	done     chan struct{}
}

// NewCompletion creates an incomplete Completion.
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

// Done reports whether Complete has already been called.
func (c *Completion) Done() bool {
	c.mu.Lock()
	d := c.complete
	c.mu.Unlock()
	return d
}

// Wait blocks until Complete() is called or ctx is cancelled.
// On cancellation, Wait returns context.Cause(ctx) immediately.
func (c *Completion) Wait(ctx context.Context) error {
	c.mu.Lock()
	done := c.done
	if c.complete {
		c.mu.Unlock()
		return nil
	}
	c.mu.Unlock()

	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}

// Writable is a thread-safe in-memory NativeWatchable[T] supporting synchronous updates
// and live watchers.
type Writable[T any] struct {
	mu       sync.RWMutex
	val      T
	nextID   uint64
	watchers map[uint64]func(T)
}

// NewWritable creates a Writable initialized to initial.
func NewWritable[T any](initial T) *Writable[T] {
	return &Writable[T]{
		val:      initial,
		watchers: make(map[uint64]func(T)),
	}
}

// Value returns the current value.
func (w *Writable[T]) Value() T {
	w.mu.RLock()
	v := w.val
	w.mu.RUnlock()
	return v
}

// Set replaces the value and notifies all registered watchers.
func (w *Writable[T]) Set(v T) {
	w.mu.Lock()
	w.val = v
	fns := make([]func(T), 0, len(w.watchers))
	for _, fn := range w.watchers {
		fns = append(fns, fn)
	}
	w.mu.Unlock()
	for _, fn := range fns {
		fn(v)
	}
}

type writableHandle[T any] struct {
	w    *Writable[T]
	id   uint64
	once sync.Once
}

func (h *writableHandle[T]) Stop() {
	h.once.Do(func() {
		h.w.mu.Lock()
		delete(h.w.watchers, h.id)
		h.w.mu.Unlock()
	})
}

// Watch subscribes onChange to future updates until Stop() or ctx cancellation.
func (w *Writable[T]) Watch(ctx context.Context, onChange func(T)) (WatchHandle, error) {
	if ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}
	w.mu.Lock()
	w.nextID++
	id := w.nextID
	w.watchers[id] = onChange
	w.mu.Unlock()
	h := &writableHandle[T]{w: w, id: id}
	if ctx != context.Background() && ctx.Done() != nil {
		go func() {
			<-ctx.Done()
			h.Stop()
		}()
	}
	return h, nil
}
