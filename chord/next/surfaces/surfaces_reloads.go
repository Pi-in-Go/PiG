package surfaces

import "github.com/Pi-in-Go/PiG/chord/next/host"

// Ports packages/chord/src/surfaces/reloads.ts. A client host's reloads as page state (decision "Retired generations
// collected after a client reload"): a revision that moves when the client starts applying new plugin scripts and again
// once the host's reload resolved, and whether an apply is under way. What the UI keeps of a retired generation is let
// go against it. Read and followed by anyone, moved only by the client.

// ReloadState is where a client host's reloads stand: Revision moves (by one) when an apply starts and again when it
// ends; Applying holds in between.
type ReloadState struct {
	Revision int
	Applying bool
}

const reloadsKey = "chord.reloads"

// ReloadStateReader is the read-and-subscribe view of a host's reload state (only the client moves it).
type ReloadStateReader struct {
	state PageState[ReloadState]
}

// Read is the reload state now.
func (r ReloadStateReader) Read() ReloadState { return r.state.Read() }

// Subscribe calls changed after every change of the reload state, until the returned unsubscribe.
func (r ReloadStateReader) Subscribe(changed func()) (unsubscribe func()) {
	return r.state.Subscribe(changed)
}

// ReloadStateOf is h's reloads (see ReloadState), kept as its page state: read and followed; only the client moves them.
func ReloadStateOf(h host.Host) ReloadStateReader {
	return ReloadStateReader{state: PageStateOf(h, reloadsKey, ReloadState{})}
}

// Applying runs apply (a reload of h's plugins) inside an apply: the revision moves before it and once it settled. One
// at a time: the client's updates apply one after another. For code that performs reloads on a client host (the client
// itself, Chord's tests, an app's tests reloading a page host as its client would).
func Applying[T any](h host.Host, apply func() (T, error)) (T, error) {
	state := PageStateOf(h, reloadsKey, ReloadState{})
	state.Set(ReloadState{Revision: state.Read().Revision + 1, Applying: true})
	defer func() {
		state.Set(ReloadState{Revision: state.Read().Revision + 1, Applying: false})
	}()
	return apply()
}
