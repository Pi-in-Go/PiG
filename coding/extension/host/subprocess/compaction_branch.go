// SPDX-License-Identifier: MIT

package subprocess

import (
	"errors"
	"strconv"

	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/extensions/sdk/json"
	"github.com/Pi-in-Go/PiG/internal/eventwire"
)

// pagedSessionBeforeCompactWire is the wire payload of a session_before_compact dispatch
// backed by a host-side CompactionBranch snapshot. Extensions that only inspect preparation
// never transfer branchEntries over IPC; extensions that read branchEntries page it via
// compaction.branchPage without hitting MaxFrameSize.
// pig additive (D112): Pi passes branchEntries by reference in-process; subprocess hosts page large branches on demand.
type pagedSessionBeforeCompactWire struct {
	Type               string                           `json:"type"`
	Preparation        *extension.CompactionPreparation `json:"preparation"`
	BranchEntriesToken string                           `json:"_pigBranchEntriesToken"`
	CustomInstructions string                           `json:"customInstructions,omitempty"`
	Reason             string                           `json:"reason"`
	WillRetry          bool                             `json:"willRetry"`
}

func (b *UIBridge) prepareCompactionBranch(branch eventwire.CompactionBranch, event any) (string, any) {
	var ev *extension.SessionBeforeCompactEvent
	switch typed := event.(type) {
	case extension.SessionBeforeCompactEvent:
		ev = &typed
	case *extension.SessionBeforeCompactEvent:
		ev = typed
	}
	if branch == nil && ev != nil && len(ev.BranchEntries) > 0 {
		branch = &inlineCompactionBranch{entries: ev.BranchEntries}
	}
	if branch == nil {
		return "", event
	}
	b.compactionBranchMu.Lock()
	if b.compactionBranches == nil {
		b.compactionBranches = make(map[string]eventwire.CompactionBranch)
	}
	b.compactionBranchSeq++
	token := "cb-" + strconv.FormatUint(b.compactionBranchSeq, 10)
	b.compactionBranches[token] = branch
	b.compactionBranchMu.Unlock()
	if ev == nil {
		return token, event
	}
	return token, pagedSessionBeforeCompactWire{
		Type:               ev.Type,
		Preparation:        &ev.Preparation,
		BranchEntriesToken: token,
		CustomInstructions: ev.CustomInstructions,
		Reason:             ev.Reason,
		WillRetry:          ev.WillRetry,
	}
}

func (b *UIBridge) unregisterCompactionBranch(token string) {
	b.compactionBranchMu.Lock()
	delete(b.compactionBranches, token)
	b.compactionBranchMu.Unlock()
}

type inlineCompactionBranch struct {
	entries []extension.SessionEntry
}

func (b *inlineCompactionBranch) FullEntries() ([]extension.SessionEntry, error) {
	out := make([]extension.SessionEntry, len(b.entries))
	copy(out, b.entries)
	return out, nil
}

func (b *inlineCompactionBranch) RawPage(cursor, maxBytes int) ([]json.RawMessage, int, bool, error) {
	total := len(b.entries)
	if cursor < 0 || cursor > total {
		return nil, 0, false, errors.New("compaction branch cursor out of range")
	}
	if cursor == total {
		return []json.RawMessage{}, total, false, nil
	}
	if maxBytes <= 0 {
		maxBytes = sessionLogPageBytes
	}
	page := make([]json.RawMessage, 0)
	size := 0
	next := cursor
	for next < total {
		raw, err := json.Marshal(b.entries[next])
		if err != nil {
			return nil, 0, false, err
		}
		if len(page) > 0 && size+len(raw)+1 > maxBytes {
			break
		}
		page = append(page, json.RawMessage(raw))
		size += len(raw) + 1
		next++
	}
	return page, next, next < total, nil
}

func (b *UIBridge) handleCompactionBranchPage(args json.RawMessage) (*CallResultPayload, error) {
	var params CompactionBranchPageArgs
	if err := json.Unmarshal(args, &params); err != nil {
		return nil, err
	}
	if params.Token == "" {
		return &CallResultPayload{Error: &ErrorInfo{Message: CallCompactionBranchPage + " requires token"}}, nil
	}
	b.compactionBranchMu.Lock()
	branch := b.compactionBranches[params.Token]
	b.compactionBranchMu.Unlock()
	if branch == nil {
		return &CallResultPayload{Error: &ErrorInfo{Message: "compaction branch snapshot is no longer active"}}, nil
	}
	maxBytes := params.MaxBytes
	if maxBytes <= 0 || maxBytes > sessionLogPageBytes {
		maxBytes = sessionLogPageBytes
	}
	entries, nextCursor, hasMore, err := branch.RawPage(params.Cursor, maxBytes)
	if err != nil {
		return &CallResultPayload{Error: &ErrorInfo{Message: err.Error()}}, nil
	}
	if entries == nil {
		entries = []json.RawMessage{}
	}
	data, err := json.Marshal(CompactionBranchPageResult{
		Entries:    entries,
		NextCursor: nextCursor,
		HasMore:    hasMore,
	})
	return &CallResultPayload{Result: data}, err
}
