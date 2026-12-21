package providers

import "sync"

// Turns serializes work per key in FIFO order; a key with nothing queued holds nothing.
// Upstream: apps/p4/plugins/providers/turns.ts:6-19.
type Turns struct {
	mu   sync.Mutex
	last map[string]chan struct{}
}

// NewTurns constructs an empty Turns queue.
func NewTurns() *Turns {
	return &Turns{last: make(map[string]chan struct{})}
}

// Run executes fn once every earlier call for key has settled, regardless of outcome.
func (t *Turns) Run(key string, fn func() error) error {
	t.mu.Lock()
	if t.last == nil {
		t.last = make(map[string]chan struct{})
	}
	prev := t.last[key]
	done := make(chan struct{})
	t.last[key] = done
	t.mu.Unlock()

	if prev != nil {
		<-prev
	}
	defer func() {
		close(done)
		t.mu.Lock()
		if t.last[key] == done {
			delete(t.last, key)
		}
		t.mu.Unlock()
	}()
	return fn()
}

// RunValue is the typed variant of Turns.Run.
func RunTurn[T any](t *Turns, key string, fn func() (T, error)) (T, error) {
	var out T
	err := t.Run(key, func() error {
		var runErr error
		out, runErr = fn()
		return runErr
	})
	return out, err
}
