package base

import "sync"

// CurrentWorkers tracks the Chord incarnation of the last greeted worker link
// per session (apps/p4/src/current-workers.ts:13). A late close of an older
// worker link never clears a newer greeted worker's incarnation.
type CurrentWorkers struct {
	mu      sync.RWMutex
	current map[SessionId]string
}

// NewCurrentWorkers creates a CurrentWorkers incarnation fence.
func NewCurrentWorkers() *CurrentWorkers {
	return &CurrentWorkers{
		current: make(map[SessionId]string),
	}
}

// Of returns the current greeted worker's incarnation for session, if any.
func (c *CurrentWorkers) Of(session SessionId) (string, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	inc, ok := c.current[session]
	return inc, ok
}

// Track returns opened(incarnation) and closed() callbacks for a single worker
// link of session. Calling closed() clears the session's entry only if it still
// matches the incarnation passed to opened().
func (c *CurrentWorkers) Track(session SessionId) (opened func(incarnation string), closed func()) {
	var mu sync.Mutex
	var greeted string
	var hasGreeted bool

	opened = func(incarnation string) {
		mu.Lock()
		greeted = incarnation
		hasGreeted = true
		mu.Unlock()

		c.mu.Lock()
		c.current[session] = incarnation
		c.mu.Unlock()
	}

	closed = func() {
		mu.Lock()
		inc := greeted
		ok := hasGreeted
		mu.Unlock()
		if !ok {
			return
		}
		c.mu.Lock()
		if c.current[session] == inc {
			delete(c.current, session)
		}
		c.mu.Unlock()
	}

	return opened, closed
}
