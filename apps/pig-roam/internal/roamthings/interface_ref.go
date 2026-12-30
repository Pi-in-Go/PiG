package roamthings

import "github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"

// A thing held through an interface: InterfaceRef holds the reference to the thing's
// own kind's object, typed by the interface's members, with truthful Granted iteration.
// Upstream: apps/p4/src/things/interface-ref.ts.

// InterfaceGranted is the set of names granted to a caller holding a thing through an interface.
type InterfaceGranted = things.InterfaceGranted

// InterfaceRef wraps a held thing reference accessed through an interface.
type InterfaceRef[T any] struct {
	Workspace string
	Thing     string
	Kind      string
	Interface things.InterfaceIdentity
	Granted   InterfaceGranted
	Target    T
}

// Has reports whether name is in the granted set.
func (r InterfaceRef[T]) Has(name string) bool {
	return r.Granted.Has(name)
}
