package base

import "sync"

// SignInLinks tracks open WebSocket links by SignInId (apps/p4/src/links.ts:11).
// Record-then-check on open vs delete-then-close on revoke leaves no race window;
// empty sign-in entries are pruned immediately so memory does not grow.
type SignInLinks struct {
	mu     sync.Mutex
	nextID uint64
	closes map[SignInId]map[uint64]func()
}

// NewSignInLinks constructs a SignInLinks tracker.
func NewSignInLinks() *SignInLinks {
	return &SignInLinks{
		closes: make(map[SignInId]map[uint64]func()),
	}
}

// Record registers a link's close callback under signIn and returns a drop
// function to call once the link closes.
func (s *SignInLinks) Record(signIn SignInId, closeFn func()) func() {
	s.mu.Lock()
	s.nextID++
	id := s.nextID
	set := s.closes[signIn]
	if set == nil {
		set = make(map[uint64]func())
		s.closes[signIn] = set
	}
	set[id] = closeFn
	s.mu.Unlock()

	return func() {
		s.mu.Lock()
		if cur, ok := s.closes[signIn]; ok {
			delete(cur, id)
			if len(cur) == 0 {
				delete(s.closes, signIn)
			}
		}
		s.mu.Unlock()
	}
}

// Close invokes every open link's close callback for signIn.
func (s *SignInLinks) Close(signIn SignInId) {
	s.mu.Lock()
	set := s.closes[signIn]
	cbs := make([]func(), 0, len(set))
	for _, fn := range set {
		if fn != nil {
			cbs = append(cbs, fn)
		}
	}
	s.mu.Unlock()
	for _, fn := range cbs {
		fn()
	}
}

// Size returns the number of sign-ins that currently have at least one open link.
func (s *SignInLinks) Size() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.closes)
}
