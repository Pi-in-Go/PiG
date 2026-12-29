package roamthings

import "github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"

// Owner access checks for objects outside the things layer (`OwnerAccess`, `admitOwner`).
// Upstream: apps/p4/src/things/owner-access.ts.

// OwnerAdmission is the admission decision returned by AdmitOwner.
type OwnerAdmission struct {
	Allowed bool
	Error   *Error
}

// ErrNotOwner is the denial of a caller without the owner flag.
var ErrNotOwner = newForbidden("things: the owner's only")

// OwnerAccessOf reports whether callerKey names a person who currently holds the owner flag in c.
// Non-person callers (agents, server) and absent persons return false.
func OwnerAccessOf(c *Caches, callerKey string) bool {
	caller, err := things.CallerOfKey(callerKey)
	if err != nil || caller.Kind != "person" {
		return false
	}
	row, ok := c.Persons[caller.Person]
	return ok && row.Owner == 1
}

// AdmitOwner admits principal iff they are a person holding the owner flag in c.
// Every other person, a session's agent, and the server are denied.
func AdmitOwner(c *Caches, principal Principal) OwnerAdmission {
	if OwnerAccessOf(c, CallerKeyOfPrincipal(principal)) {
		return OwnerAdmission{Allowed: true}
	}
	return OwnerAdmission{Allowed: false, Error: ErrNotOwner}
}
