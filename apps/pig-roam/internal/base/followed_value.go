package base

import (
	"sync"
)

// FollowedValue is a JSON-serializable value kept by the base for observers
// that follow it (apps/p4/src/followed-value.ts:9).
type FollowedValue[T any] struct {
	mu        sync.RWMutex
	value     T
	nextID    uint64
	observers map[uint64]func(T)
}

// NewFollowedValue creates a FollowedValue with an initial value.
func NewFollowedValue[T any](initial T) *FollowedValue[T] {
	return &FollowedValue[T]{
		value:     initial,
		observers: make(map[uint64]func(T)),
	}
}

// Value returns the current value.
func (f *FollowedValue[T]) Value() T {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.value
}

// Observers returns how many observers are currently attached.
func (f *FollowedValue[T]) Observers() int {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return len(f.observers)
}

// Set updates the value and notifies every attached observer synchronously.
func (f *FollowedValue[T]) Set(next T) {
	f.mu.Lock()
	f.value = next
	cbs := make([]func(T), 0, len(f.observers))
	for _, cb := range f.observers {
		cbs = append(cbs, cb)
	}
	f.mu.Unlock()
	for _, cb := range cbs {
		cb(next)
	}
}

// Attach registers an observer and returns the current value plus a detach function.
func (f *FollowedValue[T]) Attach(cb func(T)) (current T, detach func()) {
	f.mu.Lock()
	f.nextID++
	id := f.nextID
	if cb != nil {
		f.observers[id] = cb
	}
	current = f.value
	f.mu.Unlock()
	return current, func() {
		f.mu.Lock()
		delete(f.observers, id)
		f.mu.Unlock()
	}
}
