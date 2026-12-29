package roamapi

import (
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// Described returns a copy of s with text as its JSON Schema "description" annotation
// (apps/p4/src/api/v1/shared/described.ts). It does not mutate s.
func Described(s contracts.Schema, text string) contracts.Schema {
	obj, ok := s.Node.(*delta.JsonObject)
	if !ok || obj == nil {
		return s
	}
	tracker := delta.Track(obj)
	change := tracker.BeginChange()
	defer change.Abort()
	if err := change.State().Set("description", text); err != nil {
		return s
	}
	return contracts.Schema{
		Node:     change.State().Snapshot(),
		Optional: s.Optional,
	}
}
