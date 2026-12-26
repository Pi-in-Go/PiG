// SPDX-License-Identifier: MIT

package codingagent

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"sync/atomic"

	"github.com/Pi-in-Go/PiG/extensions/sdk/json"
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

// Validate reports whether the captured branch still belongs to current and its slot table generation.
func (b *CompactionBranchSnapshot) Validate(current *Session) error {
	s := b.session
	s.mu.RLock()
	defer s.mu.RUnlock()
	if current != s || s.logGeneration != b.generation {
		return errCompactionBranchChanged
	}
	return nil
}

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

// defaultCompactionBranchPageBytes bounds one compaction.branchPage response well below the subprocess IPC frame limit.
// pig additive (D112): Pi delivers branchEntries in-process; subprocess hosts page large branches on demand.
const defaultCompactionBranchPageBytes = 4 << 20

// RawPage returns raw JSON records for b's active branch starting at cursor until adding another
// record would exceed maxBytes, always including at least one record while cursor < len(b.slots).
// Like FullEntries, it rejects a replaced session log or a cold record whose bytes changed on disk.
func (b *CompactionBranchSnapshot) RawPage(current *Session, cursor, maxBytes int) ([]json.RawMessage, int, bool, error) {
	s := b.session
	s.mu.RLock()
	defer s.mu.RUnlock()
	if current != s || s.logGeneration != b.generation {
		return nil, 0, false, errCompactionBranchChanged
	}
	total := len(b.slots)
	if cursor < 0 || cursor > total {
		return nil, 0, false, fmt.Errorf("compaction branch cursor %d out of range [0,%d]", cursor, total)
	}
	if cursor == total {
		return []json.RawMessage{}, total, false, nil
	}
	if maxBytes <= 0 {
		maxBytes = defaultCompactionBranchPageBytes
	}
	page := make([]json.RawMessage, 0)
	records := recordSource{s: s}
	defer records.close()
	reader := recordReader{blocks: s.blockList, window: true}
	size := 0
	next := cursor
	for next < total {
		idx := int(b.slots[next])
		slot := &s.slots[idx]
		var raw []byte
		if resident := s.resident.get(idx); resident != nil {
			raw = resident.Raw()
			if len(page) > 0 && size+len(raw)+1 > maxBytes {
				break
			}
		} else {
			coldSize := s.coldSizeLocked(slot)
			if len(page) > 0 && int64(size)+coldSize+1 > int64(maxBytes) {
				break
			}
			reader.file = records.get()
			record, ok := reader.recordSized(s.coldPart(slot), coldSize)
			if !ok {
				s.staleReads.Add(1)
				return nil, 0, false, &RecordChangedError{ID: s.idAt(idx), Err: errRecordChanged}
			}
			var base struct {
				Type string `json:"type"`
				ID   string `json:"id"`
			}
			if err := json.Unmarshal(record, &base); err != nil || base.ID != s.idOf(slot) || base.Type != slot.typ() {
				s.staleReads.Add(1)
				return nil, 0, false, &RecordChangedError{ID: s.idAt(idx), Err: errRecordChanged}
			}
			raw = bytes.Clone(record)
		}
		page = append(page, json.RawMessage(raw))
		size += len(raw) + 1
		next++
	}
	return page, next, next < total, nil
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
