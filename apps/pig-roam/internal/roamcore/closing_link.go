// This file ports upstream apps/p4/src/closing-link.ts: a Chord link wrapper
// that notifies its owner once after its user's close listener has run,
// whichever side closed the link, and drops both callbacks once closed.
package roamcore

import (
	"sync"

	"github.com/Pi-in-Go/PiG/chord/next/link"
)

// ClosingLink wraps an inner link.Link and invokes its owner's closed callback
// exactly once, after the user's OnClose listener has run. Once closed, it
// releases references to both callbacks.
type ClosingLink struct {
	inner    link.Link
	mu       sync.Mutex
	closed   func()
	listener func()
	done     bool
}

var _ link.Link = (*ClosingLink)(nil)

// NewClosingLink wraps inner so closed runs once after the user's OnClose
// listener, whichever side closes the link.
func NewClosingLink(inner link.Link, closed func()) *ClosingLink {
	cl := &ClosingLink{
		inner:  inner,
		closed: closed,
	}
	inner.OnClose(func() {
		// Take and clear before invoking: re-entrant callers observe the link
		// closed and cleared, and no callback references remain retained.
		cl.mu.Lock()
		if cl.done {
			cl.mu.Unlock()
			return
		}
		listener := cl.listener
		told := cl.closed
		cl.done = true
		cl.listener = nil
		cl.closed = nil
		cl.mu.Unlock()

		if listener != nil {
			listener()
		}
		if told != nil {
			told()
		}
	})
	return cl
}

// Send forwards message to the inner link.
func (c *ClosingLink) Send(message []byte) {
	c.inner.Send(message)
}

// OnMessage registers the message listener on the inner link.
func (c *ClosingLink) OnMessage(listener func(message []byte)) {
	c.inner.OnMessage(listener)
}

// Close closes the inner link.
func (c *ClosingLink) Close() {
	c.inner.Close()
}

// OnClose registers listener to run on close, or runs it immediately if the
// link is already closed (without retaining it).
func (c *ClosingLink) OnClose(listener func()) {
	c.mu.Lock()
	if c.done {
		c.mu.Unlock()
		if listener != nil {
			listener()
		}
		return
	}
	c.listener = listener
	c.mu.Unlock()
}
