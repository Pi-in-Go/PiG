// Package eventsegment carries the runner's ordered subscription snapshot across the subprocess boundary without exposing transport identities to extension authors.
package eventsegment

import "sync/atomic"

// Route binds a subscription to the member and connection that registered it, not to a later occupant of the same extension name.
type Route struct {
	Owner      any
	Connection any
	Stream     uint32
	HandlerID  int
}

type Step struct {
	Path     string
	Handler  func(...any) (any, error)
	Route    *Route
	JSONOnly bool
}

// Register and Snapshot are bound by extension, which owns the handler registry and its lock. Only host packages can import this package.
var (
	Register func(ext any, event string, step Step)
	Snapshot func(extensions any, event string, dst []Step) []Step
)

// Cursor offers a suffix of the snapshot to its first handler. Taken is the confirmed prefix, including that handler. An unknown outcome stops the dispatch: no possible effect can be replayed.
type Cursor struct {
	all     []Step
	Steps   []Step
	Taken   int
	Unknown bool
	// Prefix is the input transform before a final handler whose result needs the runner's ordinary coercion.
	Prefix any
}

// A dispatch exclusively owns its subscription snapshot through its last
// reply, including nested emissions and changes to the registry. Keep only
// one spare backing array, never the handlers or their connections.
var spare atomic.Pointer[Cursor]

func Capture(extensions any, event string) *Cursor {
	c := spare.Swap(nil)
	if c == nil {
		c = new(Cursor)
	}
	c.all = Snapshot(extensions, event, c.all)
	c.Steps = c.all
	return c
}

func (c *Cursor) Release() {
	if cap(c.all) > 256 {
		return
	}
	clear(c.all)
	*c = Cursor{all: c.all[:0]}
	spare.CompareAndSwap(nil, c)
}

// Notification reports events with no return value and the same top-level member edit semantics.
func Notification(event string) bool {
	return event == "message_update" || event == "turn_start" || event == "agent_start"
}

// NodeEvent reports events that a packed Node cell can dispatch in one segment.
func NodeEvent(event string) bool {
	return event == "before_agent_start" || event == "tool_call" || event == "turn_end"
}
