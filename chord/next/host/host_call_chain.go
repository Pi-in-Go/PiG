package host

import (
	chordctx "github.com/Pi-in-Go/PiG/chord/context"
)

// Ports packages/chord/src/host/call-chain.ts. The call chain (§6, §8): the method calls a call runs under, found
// through its context, each a node that knows the call above it. Old work walks it during a reload (host_old_work.go);
// a commit marks its calls through it, so a change of their objects' admission answers them with their results (§6,
// "A call that committed answers").

// callNode is one link of a call chain: the attempt a method call runs on, and the chain of the call that made it (up).
type callNode interface {
	// on is the attempt the call runs on: old work while that attempt drains for a restart. Nil for a call a provider
	// serves to a link: its record, above the handler's ctx, runs on no attempt of this host.
	on() oldWorkSource
	up() callNode
	// commit: a commit under the call passed the seal fence: the call and the calls above it are committed (§6,
	// "Admission").
	commit()
}

// oldWorkSource is what a call chain's node runs on: an attempt, or another host's old work.
type oldWorkSource interface{ draining() bool }

// callChainKey is the key under which a context carries its call chain (a method ctx is its own node: no allocation per
// call).
var callChainKey = chordctx.NewKey[callNode]("chord.callChain")
