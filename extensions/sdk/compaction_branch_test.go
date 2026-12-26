// SPDX-License-Identifier: MIT

package sdk

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/extensions/sdk/json"
)

func TestOnSessionBeforeCompactLazyTransfersZeroPagesWhenUntouched(t *testing.T) {
	ext := New("compact-lazy")
	var gotReason string
	var gotPrepID string
	ext.OnSessionBeforeCompact(func(ctx Context, event *SessionBeforeCompactEvent) (any, error) {
		gotReason, _ = event.Payload()["reason"].(string)
		if _, hasBranch := event.Payload()["branchEntries"]; hasBranch {
			return nil, fmt.Errorf("Payload() unexpectedly contained branchEntries")
		}
		if _, hasToken := event.Payload()["_pigBranchEntriesToken"]; hasToken {
			return nil, fmt.Errorf("Payload() unexpectedly contained _pigBranchEntriesToken")
		}
		if prep := event.Preparation(); prep != nil {
			gotPrepID, _ = prep["firstKeptEntryId"].(string)
		}
		return map[string]any{"cancel": true}, nil
	})

	host, reg, done := surfaceHost(t, ext, nil)
	defer surfaceShutdown(t, host, done)

	args := json.RawMessage(`{"type":"session_before_compact","preparation":{"firstKeptEntryId":"e-42"},"_pigBranchEntriesToken":"cb-1","reason":"threshold","willRetry":false}`)
	calls, resp := runSurfaceRequest(t, host, "sbc-lazy-1", &requestMsg{
		Method:    "event",
		Event:     EventSessionBeforeCompact,
		HandlerID: reg.Handlers[0].HandlerID,
		Args:      args,
	}, func(call *callMsg) *callResultMsg {
		t.Errorf("unexpected host call %q", call.Method)
		return &callResultMsg{Error: &errorInfo{Message: "unexpected call"}}
	})
	if resp.Error != nil {
		t.Fatalf("response error = %+v", resp.Error)
	}
	if len(calls) != 0 {
		t.Fatalf("expected 0 host calls for lazy handler, got %d: %+v", len(calls), calls)
	}
	if gotReason != "threshold" || gotPrepID != "e-42" {
		t.Fatalf("got reason=%q prepID=%q, want threshold / e-42", gotReason, gotPrepID)
	}
}

func TestOnSessionBeforeCompactPagesAndCachesOnDemand(t *testing.T) {
	ext := New("compact-paged")
	var firstLen, secondLen, snapLen int
	ext.OnSessionBeforeCompact(func(ctx Context, event *SessionBeforeCompactEvent) (any, error) {
		entries, err := event.BranchEntries()
		if err != nil {
			return nil, err
		}
		firstLen = len(entries)
		cached, err := event.BranchEntries()
		if err != nil {
			return nil, err
		}
		secondLen = len(cached)
		snap, err := event.Snapshot()
		if err != nil {
			return nil, err
		}
		if arr, ok := snap["branchEntries"].([]any); ok {
			snapLen = len(arr)
		}
		return nil, nil
	})

	host, reg, done := surfaceHost(t, ext, nil)
	defer surfaceShutdown(t, host, done)

	args := json.RawMessage(`{"type":"session_before_compact","preparation":{"firstKeptEntryId":"e-2"},"_pigBranchEntriesToken":"cb-2","reason":"manual","willRetry":false}`)
	calls, resp := runSurfaceRequest(t, host, "sbc-paged-1", &requestMsg{
		Method:    "event",
		Event:     EventSessionBeforeCompact,
		HandlerID: reg.Handlers[0].HandlerID,
		Args:      args,
	}, func(call *callMsg) *callResultMsg {
		if call.Method != "compaction.branchPage" {
			return &callResultMsg{Error: &errorInfo{Message: "unexpected method " + call.Method}}
		}
		var req struct {
			Token  string `json:"token"`
			Cursor int    `json:"cursor"`
		}
		_ = json.Unmarshal(call.Args, &req)
		if req.Token != "cb-2" {
			return &callResultMsg{Error: &errorInfo{Message: "bad token " + req.Token}}
		}
		switch req.Cursor {
		case 0:
			return &callResultMsg{Result: json.RawMessage(`{"entries":[{"id":"e-1"},{"id":"e-2"}],"nextCursor":2,"hasMore":true}`)}
		case 2:
			return &callResultMsg{Result: json.RawMessage(`{"entries":[{"id":"e-3"}],"nextCursor":3,"hasMore":false}`)}
		default:
			return &callResultMsg{Error: &errorInfo{Message: fmt.Sprintf("unexpected cursor %d", req.Cursor)}}
		}
	})
	if resp.Error != nil {
		t.Fatalf("response error = %+v", resp.Error)
	}
	if len(calls) != 2 {
		t.Fatalf("expected 2 cached page calls, got %d", len(calls))
	}
	if firstLen != 3 || secondLen != 3 || snapLen != 3 {
		t.Fatalf("lengths = (%d, %d, %d), want (3, 3, 3)", firstLen, secondLen, snapLen)
	}
}

func TestOnEventSessionBeforeCompactLegacyHandlerReceivesPagedSlice(t *testing.T) {
	ext := New("compact-legacy")
	var ids []string
	ext.OnEvent(EventSessionBeforeCompact, func(ctx Context, data map[string]any) (any, error) {
		if _, leaked := data["_pigBranchEntriesToken"]; leaked {
			return nil, fmt.Errorf("_pigBranchEntriesToken leaked into legacy handler data")
		}
		entries, ok := data["branchEntries"].([]any)
		if !ok {
			return nil, fmt.Errorf("branchEntries has type %T, want []any", data["branchEntries"])
		}
		for _, raw := range entries {
			if m, ok := raw.(map[string]any); ok {
				if id, ok := m["id"].(string); ok {
					ids = append(ids, id)
				}
			}
		}
		return nil, nil
	})

	host, reg, done := surfaceHost(t, ext, nil)
	defer surfaceShutdown(t, host, done)

	args := json.RawMessage(`{"type":"session_before_compact","preparation":{},"_pigBranchEntriesToken":"cb-3","reason":"threshold","willRetry":false}`)
	calls, resp := runSurfaceRequest(t, host, "sbc-legacy-1", &requestMsg{
		Method:    "event",
		Event:     EventSessionBeforeCompact,
		HandlerID: reg.Handlers[0].HandlerID,
		Args:      args,
	}, func(call *callMsg) *callResultMsg {
		var req struct {
			Cursor int `json:"cursor"`
		}
		_ = json.Unmarshal(call.Args, &req)
		if req.Cursor == 0 {
			return &callResultMsg{Result: json.RawMessage(`{"entries":[{"id":"a"},{"id":"b"}],"nextCursor":2,"hasMore":true}`)}
		}
		return &callResultMsg{Result: json.RawMessage(`{"entries":[{"id":"c"}],"nextCursor":3,"hasMore":false}`)}
	})
	if resp.Error != nil {
		t.Fatalf("response error = %+v", resp.Error)
	}
	if len(calls) != 2 {
		t.Fatalf("expected 2 page calls, got %d", len(calls))
	}
	if got := strings.Join(ids, ","); got != "a,b,c" {
		t.Fatalf("ids = %q, want a,b,c", got)
	}
}

func TestSessionBeforeCompactRejectsStalledCursor(t *testing.T) {
	ext := New("compact-stalled")
	ext.OnSessionBeforeCompact(func(ctx Context, event *SessionBeforeCompactEvent) (any, error) {
		_, err := event.BranchEntries()
		return nil, err
	})

	host, reg, done := surfaceHost(t, ext, nil)
	defer surfaceShutdown(t, host, done)

	args := json.RawMessage(`{"type":"session_before_compact","preparation":{},"_pigBranchEntriesToken":"cb-bad","reason":"threshold","willRetry":false}`)
	_, resp := runSurfaceRequest(t, host, "sbc-bad-1", &requestMsg{
		Method:    "event",
		Event:     EventSessionBeforeCompact,
		HandlerID: reg.Handlers[0].HandlerID,
		Args:      args,
	}, func(*callMsg) *callResultMsg {
		return &callResultMsg{Result: json.RawMessage(`{"entries":[],"nextCursor":0,"hasMore":true}`)}
	})
	if resp.Error == nil || !strings.Contains(resp.Error.Message, "did not advance cursor") {
		t.Fatalf("expected stalled cursor error, got %+v", resp.Error)
	}
}
