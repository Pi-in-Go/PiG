package roamthings

import (
	"errors"
	"slices"
	"strings"
	"sync"
)

// Records plugins bind to things (e.g. encrypted secret tokens): reserved on the things
// store's transaction line, committed while the thing is live or making, recovered on start,
// and removed on thing retirement.
// Upstream: apps/p4/src/things/thing-records.ts.

// ThingRecordRow is a plugin-owned record bound to a thing.
type ThingRecordRow struct {
	Owner     string `json:"owner"`
	Token     string `json:"token"`
	Thing     string `json:"thing"`
	Committed bool   `json:"committed"`
}

// RecordReserveKind is the outcome of Reserve: "reserved", "changed", or "collision".
type RecordReserveKind string

const (
	RecordReserved  RecordReserveKind = "reserved"
	RecordChanged   RecordReserveKind = "changed"
	RecordCollision RecordReserveKind = "collision"
)

// RecordCommitKind is the outcome of Commit: "committed" or "changed".
type RecordCommitKind string

const (
	RecordCommitted     RecordCommitKind = "committed"
	RecordCommitChanged RecordCommitKind = "changed"
)

// PendingSecretV1 represents a legacy v1 uncommitted secret write to migrate into ThingRecords.
type PendingSecretV1 struct {
	Token string
	Thing string
}

// ErrRecordWriteChanged signals an owner race where a pending thing ceased to be eligible at commit time.
var ErrRecordWriteChanged = errors.New("things: record write changed")

// RefusedRecordWrite converts ErrRecordWriteChanged into RecordChanged and returns any other error unchanged.
func RefusedRecordWrite(err error) (RecordReserveKind, error) {
	if errors.Is(err, ErrRecordWriteChanged) {
		return RecordChanged, nil
	}
	return "", err
}

// RecordThingLookup checks whether thing is live (archivedAt == 0) in the things table.
type RecordThingLookup func(thing string) (exists bool, archivedAt int64)

// RecordWrites implements transactional reserve/commit/pending/cancel/isBound/remove/owners
// over an in-memory or backing record table.
type RecordWrites struct {
	mu              sync.Mutex
	records         map[string]ThingRecordRow // keyed by token
	lookupThing     RecordThingLookup
	makingThingKind func(thing string) (string, bool)
}

// NewRecordWrites constructs a RecordWrites coordinator.
func NewRecordWrites(lookupThing RecordThingLookup, makingThingKind func(thing string) (string, bool)) *RecordWrites {
	return &RecordWrites{
		records:         make(map[string]ThingRecordRow),
		lookupThing:     lookupThing,
		makingThingKind: makingThingKind,
	}
}

func (rw *RecordWrites) thingPhaseLocked(thing string) string {
	if rw.lookupThing != nil {
		if exists, archivedAt := rw.lookupThing(thing); exists {
			if archivedAt == NotArchived {
				return "live"
			}
			return "none"
		}
	}
	if rw.makingThingKind != nil {
		if _, ok := rw.makingThingKind(thing); ok {
			return "making"
		}
	}
	return "none"
}

// CheckThing refuses unless thing is a live ordinary thing or its make is still pending.
func (rw *RecordWrites) CheckThing(thing string) error {
	rw.mu.Lock()
	defer rw.mu.Unlock()
	if rw.thingPhaseLocked(thing) == "none" {
		return newInvalid("things: no thing to bind a record to")
	}
	return nil
}

// Reserve reserves write before its owner writes what it stands for.
func (rw *RecordWrites) Reserve(write ThingRecordRow) RecordReserveKind {
	rw.mu.Lock()
	defer rw.mu.Unlock()
	phase := rw.thingPhaseLocked(write.Thing)
	if phase == "none" {
		return RecordChanged
	}
	if _, exists := rw.records[write.Token]; exists {
		return RecordCollision
	}
	if phase == "making" && (rw.makingThingKind == nil) {
		return RecordChanged
	}
	if phase == "making" {
		if _, ok := rw.makingThingKind(write.Thing); !ok {
			return RecordChanged
		}
	}
	row := write
	row.Committed = false
	rw.records[write.Token] = row
	return RecordReserved
}

// Commit atomically promotes one exact pending write to committed while its thing remains eligible.
func (rw *RecordWrites) Commit(write ThingRecordRow) RecordCommitKind {
	rw.mu.Lock()
	defer rw.mu.Unlock()
	pending, exists := rw.records[write.Token]
	if !exists || pending.Thing != write.Thing || pending.Owner != write.Owner || pending.Committed {
		return RecordCommitChanged
	}
	phase := rw.thingPhaseLocked(write.Thing)
	if phase == "none" {
		return RecordCommitChanged
	}
	if phase == "making" {
		if rw.makingThingKind == nil {
			return RecordCommitChanged
		}
		if _, ok := rw.makingThingKind(write.Thing); !ok {
			return RecordCommitChanged
		}
	}
	pending.Committed = true
	rw.records[write.Token] = pending
	return RecordCommitted
}

// Pending reads owner's first uncommitted reservation ordered by thing ascending.
func (rw *RecordWrites) Pending(owner string) *ThingRecordRow {
	rw.mu.Lock()
	defer rw.mu.Unlock()
	var best *ThingRecordRow
	for _, row := range rw.records {
		if row.Owner != owner || row.Committed {
			continue
		}
		if best == nil || row.Thing < best.Thing || (row.Thing == best.Thing && row.Token < best.Token) {
			cp := row
			best = &cp
		}
	}
	return best
}

// Owners returns all plugins owning any record (committed or not) of thing, each once, sorted.
func (rw *RecordWrites) Owners(thing string) []string {
	rw.mu.Lock()
	defer rw.mu.Unlock()
	seen := make(map[string]struct{})
	var out []string
	for _, row := range rw.records {
		if row.Thing != thing {
			continue
		}
		if _, ok := seen[row.Owner]; !ok {
			seen[row.Owner] = struct{}{}
			out = append(out, row.Owner)
		}
	}
	slices.Sort(out)
	return out
}

// CancelPending deletes one exact uncommitted reservation.
func (rw *RecordWrites) CancelPending(write ThingRecordRow) {
	rw.mu.Lock()
	defer rw.mu.Unlock()
	pending, exists := rw.records[write.Token]
	if exists && pending.Thing == write.Thing && pending.Owner == write.Owner && !pending.Committed {
		delete(rw.records, write.Token)
	}
}

// IsBound reports whether the exact record is committed.
func (rw *RecordWrites) IsBound(write ThingRecordRow) bool {
	rw.mu.Lock()
	defer rw.mu.Unlock()
	row, exists := rw.records[write.Token]
	return exists && row.Thing == write.Thing && row.Owner == write.Owner && row.Committed
}

// Remove deletes one committed record matching owner, token, and thing; idempotent.
func (rw *RecordWrites) Remove(write ThingRecordRow) {
	rw.mu.Lock()
	defer rw.mu.Unlock()
	row, exists := rw.records[write.Token]
	if exists && row.Thing == write.Thing && row.Owner == write.Owner && row.Committed {
		delete(rw.records, write.Token)
	}
}

// Records returns a sorted snapshot of all records currently stored.
func (rw *RecordWrites) Records() []ThingRecordRow {
	rw.mu.Lock()
	defer rw.mu.Unlock()
	out := make([]ThingRecordRow, 0, len(rw.records))
	for _, r := range rw.records {
		out = append(out, r)
	}
	slices.SortFunc(out, func(a, b ThingRecordRow) int {
		if c := strings.Compare(a.Owner, b.Owner); c != 0 {
			return c
		}
		if c := strings.Compare(a.Thing, b.Thing); c != 0 {
			return c
		}
		return strings.Compare(a.Token, b.Token)
	})
	return out
}

// MovePendingSecrets migrates legacy v1 uncommitted secret writes into RecordWrites as
// uncommitted pi.secrets records and clears the pendingV1 slice.
func (rw *RecordWrites) MovePendingSecrets(pendingV1 *[]PendingSecretV1) {
	rw.mu.Lock()
	defer rw.mu.Unlock()
	for _, p := range *pendingV1 {
		rw.records[p.Token] = ThingRecordRow{
			Owner:     SecretsOwner,
			Token:     p.Token,
			Thing:     p.Thing,
			Committed: false,
		}
	}
	*pendingV1 = nil
}
