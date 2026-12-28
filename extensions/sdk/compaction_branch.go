// SPDX-License-Identifier: MIT

package sdk

import (
	"fmt"
	"maps"
	"slices"
	"sync"
)

// SessionBeforeCompactFunc handles session_before_compact with lazy, on-demand
// branchEntries paging.
type SessionBeforeCompactFunc func(ctx Context, event *SessionBeforeCompactEvent) (any, error)

// SessionBeforeCompactEvent is Pi's session_before_compact event for handlers
// registered with [Extension.OnSessionBeforeCompact].
//
// Handlers that only inspect Payload or Preparation never fetch branchEntries
// from the host; calling BranchEntries or Snapshot pages them in bounded frames
// and caches the result for the rest of the dispatch.
type SessionBeforeCompactEvent struct {
	payload map[string]any
	branch  *compactionBranchState
}

func newSessionBeforeCompactEvent(ctx Context, data map[string]any) *SessionBeforeCompactEvent {
	payload := make(map[string]any, len(data))
	var branch *compactionBranchState
	if token, ok := data["_pigBranchEntriesToken"].(string); ok {
		branch = newPagedCompactionBranchState(ctx, token)
	} else if rawEntries, ok := data["branchEntries"].([]any); ok {
		branch = newInlineCompactionBranchState(rawEntries)
	} else {
		branch = newInlineCompactionBranchState(nil)
	}
	for k, v := range data {
		if k == "_pigBranchEntriesToken" || k == "branchEntries" {
			continue
		}
		payload[k] = v
	}
	return &SessionBeforeCompactEvent{
		payload: payload,
		branch:  branch,
	}
}

// Payload returns the eager event fields (type, preparation, customInstructions,
// reason, willRetry) without branchEntries.
func (e *SessionBeforeCompactEvent) Payload() map[string]any {
	return e.payload
}

// Preparation returns Pi's event.preparation map, or nil if absent.
func (e *SessionBeforeCompactEvent) Preparation() map[string]any {
	prep, _ := e.payload["preparation"].(map[string]any)
	return prep
}

// BranchEntries returns Pi's event.branchEntries, fetching them in bounded pages
// on the first call and caching the result.
func (e *SessionBeforeCompactEvent) BranchEntries() ([]any, error) {
	return e.branch.get()
}

// Snapshot returns the full Pi event object, including branchEntries.
func (e *SessionBeforeCompactEvent) Snapshot() (map[string]any, error) {
	entries, err := e.BranchEntries()
	if err != nil {
		return nil, err
	}
	out := make(map[string]any, len(e.payload)+1)
	maps.Copy(out, e.payload)
	out["branchEntries"] = slices.Clone(entries)
	return out, nil
}

type compactionBranchState struct {
	ctx     Context
	token   string
	mu      sync.Mutex
	loaded  bool
	entries []any
}

func newPagedCompactionBranchState(ctx Context, token string) *compactionBranchState {
	return &compactionBranchState{ctx: ctx, token: token}
}

func newInlineCompactionBranchState(entries []any) *compactionBranchState {
	if entries == nil {
		entries = []any{}
	}
	return &compactionBranchState{loaded: true, entries: entries}
}

type compactionBranchPage struct {
	Entries    []any `json:"entries"`
	NextCursor int   `json:"nextCursor"`
	HasMore    bool  `json:"hasMore"`
}

func (b *compactionBranchState) get() ([]any, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.loaded {
		return b.entries, nil
	}
	entries, err := loadCompactionBranchEntries(b.ctx, b.token)
	if err != nil {
		return nil, err
	}
	b.entries = entries
	b.loaded = true
	return b.entries, nil
}

func loadCompactionBranchEntries(ctx Context, token string) ([]any, error) {
	entries := []any{}
	cursor := 0
	for {
		page, err := hostDecoded[compactionBranchPage](ctx, "compaction.branchPage", map[string]any{
			"token":  token,
			"cursor": cursor,
		})
		if err != nil {
			return nil, err
		}
		entries = append(entries, page.Entries...)
		if !page.HasMore {
			break
		}
		if page.NextCursor <= cursor {
			return nil, fmt.Errorf("compaction.branchPage did not advance cursor (%d -> %d)", cursor, page.NextCursor)
		}
		cursor = page.NextCursor
	}
	return entries, nil
}
