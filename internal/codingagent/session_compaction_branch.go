// SPDX-License-Identifier: MIT

package codingagent

import (
	"errors"
	"slices"
	"sync/atomic"
)

// CompactionBranchSnapshot is the full active branch at preparation time, including
// entries before the previous compaction. The built-in projection may use a shorter
// context branch, but the legacy Pi before-compact hook receives the full branch.
type CompactionBranchSnapshot struct {
	session    *Session
	generation uint64
	slots      []int32
}

// CaptureCompactionBranch snapshots the branch membership without loading opaque custom bodies.
func CaptureCompactionBranch(s *Session) ([]SessionEntry, *CompactionBranchSnapshot) {
	s.mu.Lock()
	defer s.mu.Unlock()
	snapshot := &CompactionBranchSnapshot{session: s, generation: s.logGeneration}
	if s.leafID != nil {
		snapshot.slots = slices.Clone(s.pathIndexesLocked(*s.leafID))
	}
	return s.getContextBranchLocked(false), snapshot
}

var errCompactionBranchChanged = errors.New("session log replaced during compaction")

// FullEntries is the legacy hook's complete branch. Reject a replaced log or a
// changed record rather than delivering an incomplete payload to an extension.
func (b *CompactionBranchSnapshot) FullEntries(current *Session) ([]SessionEntry, error) {
	s := b.session
	s.mu.RLock()
	defer s.mu.RUnlock()
	if current != s || s.logGeneration != b.generation {
		return nil, errCompactionBranchChanged
	}
	return b.readLocked(b.slots)
}

func (b *CompactionBranchSnapshot) readLocked(indexes []int32) ([]SessionEntry, error) {
	s := b.session
	entries := make([]SessionEntry, len(indexes))
	var positions []int
	var cold []int32
	for i, idx := range indexes {
		if v := s.resident.get(int(idx)); v != nil {
			entries[i] = v
		} else {
			positions = append(positions, i)
			cold = append(cold, idx)
		}
	}
	if len(cold) == 0 {
		return entries, nil
	}
	var stale atomic.Int64
	decoded := s.readSlotsStaleLocked(cold, &stale)
	if slot := stale.Load(); slot != 0 {
		return nil, &RecordChangedError{ID: s.idAt(int(slot - 1)), Err: errRecordChanged}
	}
	for i, pos := range positions {
		entries[pos] = decoded[i]
	}
	return entries, nil
}
