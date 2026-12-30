// SPDX-License-Identifier: MIT

package subprocess

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/extensions/sdk/json"
	"github.com/Pi-in-Go/PiG/internal/eventwire"
)

// hugeCompactionBranch synthesizes a branch whose combined JSON exceeds MaxFrameSize
// (128 MiB) without allocating 128+ MiB in RAM, proving session_before_compact never
// serializes unbounded branchEntries into a single IPC frame.
type hugeCompactionBranch struct {
	entryCount int
	entryRaw   json.RawMessage
	pageCalls  atomic.Int64
}

func (b *hugeCompactionBranch) FullEntries() ([]extension.SessionEntry, error) {
	return nil, nil
}

func (b *hugeCompactionBranch) RawPage(cursor, maxBytes int) ([]json.RawMessage, int, bool, error) {
	b.pageCalls.Add(1)
	if cursor < 0 || cursor > b.entryCount {
		return nil, 0, false, io.ErrUnexpectedEOF
	}
	if cursor == b.entryCount {
		return []json.RawMessage{}, b.entryCount, false, nil
	}
	if maxBytes <= 0 {
		maxBytes = sessionLogPageBytes
	}
	var page []json.RawMessage
	size := 0
	next := cursor
	for next < b.entryCount {
		if len(page) > 0 && size+len(b.entryRaw)+1 > maxBytes {
			break
		}
		page = append(page, b.entryRaw)
		size += len(b.entryRaw) + 1
		next++
	}
	return page, next, next < b.entryCount, nil
}

func readWireFrame(t *testing.T, r io.Reader) (Envelope, int) {
	t.Helper()
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		t.Fatalf("read frame header: %v", err)
	}
	size := int(binary.BigEndian.Uint32(hdr[:]))
	buf := make([]byte, size)
	if _, err := io.ReadFull(r, buf); err != nil {
		t.Fatalf("read frame body: %v", err)
	}
	var env Envelope
	if err := json.Unmarshal(buf, &env); err != nil {
		t.Fatalf("unmarshal envelope: %v", err)
	}
	return env, size
}

func writeWireFrame(t *testing.T, w io.Writer, env Envelope) {
	t.Helper()
	data, err := json.Marshal(env)
	if err != nil {
		t.Fatalf("marshal envelope: %v", err)
	}
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], uint32(len(data)))
	if _, err := w.Write(hdr[:]); err != nil {
		t.Fatalf("write frame header: %v", err)
	}
	if _, err := w.Write(data); err != nil {
		t.Fatalf("write frame body: %v", err)
	}
}

func TestSessionBeforeCompactLargeBranchDispatchesUnderMaxFrameSize(t *testing.T) {
	// 2000 entries x 100 KiB ~= 200 MiB (> 128 MiB MaxFrameSize if serialized in one frame).
	entryPayload := strings.Repeat("x", 100*1024)
	entryRaw := json.RawMessage(`{"type":"custom","id":"e1","customType":"blob","data":"` + entryPayload + `"}`)
	branch := &hugeCompactionBranch{
		entryCount: 2000,
		entryRaw:   entryRaw,
	}

	t.Run("lazy handler transfers zero branchEntries pages", func(t *testing.T) {
		branch.pageCalls.Store(0)
		hostEnd, peerEnd := net.Pipe()
		t.Cleanup(func() { _ = hostEnd.Close() })
		t.Cleanup(func() { _ = peerEnd.Close() })

		bridge := NewUIBridge(func() {})
		host := &Host{uiBridge: bridge}
		conn := NewConn("compact-lazy", hostEnd)
		conn.Start(context.Background())
		t.Cleanup(func() { _ = conn.Close("test") })

		me := &managedExt{
			config: ExtConfig{Name: "compact-lazy"},
			host:   host,
		}
		me.conn.Store(conn)
		handler := me.makeEventHandler("session_before_compact", 1)

		var observedFrameSize int
		var observedToken string
		done := make(chan struct{})
		go func() {
			defer close(done)
			var env Envelope
			var size int
			for {
				env, size = readWireFrame(t, peerEnd)
				if env.Type == MsgNotify {
					continue
				}
				break
			}
			observedFrameSize = size
			if env.Type != MsgRequest || env.Request == nil {
				t.Errorf("expected MsgRequest, got %+v", env)
				return
			}
			var payload map[string]any
			if err := json.Unmarshal(env.Request.Args, &payload); err != nil {
				t.Errorf("unmarshal request args: %v", err)
				return
			}
			if _, hasInline := payload["branchEntries"]; hasInline {
				t.Errorf("expected branchEntries to be omitted from wire request")
			}
			observedToken, _ = payload["_pigBranchEntriesToken"].(string)
			writeWireFrame(t, peerEnd, Envelope{
				Type: MsgResponse,
				ID:   env.ID,
				Response: &ResponsePayload{
					Result: json.RawMessage(`{"cancel":true}`),
				},
			})
		}()

		ctx := eventwire.WithCompactionBranch(context.Background(), branch)
		event := extension.SessionBeforeCompactEvent{
			Type:   "session_before_compact",
			Reason: "threshold",
		}
		res, err := handler(event, ctx)
		if err != nil {
			t.Fatalf("handler failed: %v", err)
		}
		<-done

		if observedFrameSize <= 0 || observedFrameSize >= MaxFrameSize {
			t.Fatalf("wire frame size = %d, want (0, %d)", observedFrameSize, MaxFrameSize)
		}
		if observedFrameSize > 16*1024 {
			t.Fatalf("wire frame size = %d, expected tiny token frame (< 16 KiB)", observedFrameSize)
		}
		if observedToken == "" {
			t.Fatalf("expected non-empty _pigBranchEntriesToken")
		}
		if calls := branch.pageCalls.Load(); calls != 0 {
			t.Fatalf("lazy handler triggered %d compaction.branchPage calls, want 0", calls)
		}
		raw, ok := res.(json.RawMessage)
		if !ok {
			t.Fatalf("unexpected result type %T: %#v", res, res)
		}
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil || m["cancel"] != true {
			t.Fatalf("unexpected result: %s (err=%v)", raw, err)
		}
		// Token must be unregistered after handler returns.
		staleArgs, _ := json.Marshal(CompactionBranchPageArgs{Token: observedToken, Cursor: 0})
		staleRes, err := bridge.HandleCall("compact-lazy", &CallPayload{
			Method: CallCompactionBranchPage,
			Args:   staleArgs,
		})
		if err != nil {
			t.Fatalf("HandleCall stale token: %v", err)
		}
		if staleRes.Error == nil {
			t.Fatalf("expected error for unregistered token %q, got success", observedToken)
		}
	})

	t.Run("paging via compaction.branchPage stays bounded below MaxFrameSize", func(t *testing.T) {
		smallBranch := &hugeCompactionBranch{
			entryCount: 100, // ~10 MiB total across multiple 4 MiB pages
			entryRaw:   entryRaw,
		}
		bridge := NewUIBridge(func() {})
		token, _ := bridge.prepareCompactionBranch(smallBranch, nil)
		defer bridge.unregisterCompactionBranch(token)

		totalEntries := 0
		pages := 0
		cursor := 0
		for {
			args, err := json.Marshal(CompactionBranchPageArgs{
				Token:  token,
				Cursor: cursor,
			})
			if err != nil {
				t.Fatal(err)
			}
			res, err := bridge.HandleCall("ext", &CallPayload{
				Method: CallCompactionBranchPage,
				Args:   args,
			})
			if err != nil {
				t.Fatalf("HandleCall error: %v", err)
			}
			if res.Error != nil {
				t.Fatalf("HandleCall payload error: %+v", res.Error)
			}
			if len(res.Result) >= MaxFrameSize {
				t.Fatalf("page %d exceeded MaxFrameSize: %d", pages, len(res.Result))
			}
			if len(res.Result) > sessionLogPageBytes+len(entryRaw)+1024 {
				t.Fatalf("page %d exceeded bounded page budget: %d", pages, len(res.Result))
			}
			var page CompactionBranchPageResult
			if err := json.Unmarshal(res.Result, &page); err != nil {
				t.Fatalf("unmarshal page: %v", err)
			}
			totalEntries += len(page.Entries)
			pages++
			if !page.HasMore {
				break
			}
			if page.NextCursor <= cursor {
				t.Fatalf("cursor did not advance: %d -> %d", cursor, page.NextCursor)
			}
			cursor = page.NextCursor
		}
		if totalEntries != 100 {
			t.Fatalf("paged %d entries, want 100", totalEntries)
		}
		if pages < 2 {
			t.Fatalf("expected multiple pages for ~10 MiB branch, got %d", pages)
		}
	})
}

func TestInlineCompactionBranchRawPage(t *testing.T) {
	entries := []extension.SessionEntry{
		extension.CustomEntry{Type: "custom", ID: "e1", CustomType: "t", Data: strings.Repeat("a", 200)},
		extension.CustomEntry{Type: "custom", ID: "e2", CustomType: "t", Data: strings.Repeat("b", 200)},
		extension.CustomEntry{Type: "custom", ID: "e3", CustomType: "t", Data: strings.Repeat("c", 200)},
	}
	bridge := NewUIBridge(func() {})
	token, _ := bridge.prepareCompactionBranch(nil, extension.SessionBeforeCompactEvent{
		Type:          "session_before_compact",
		BranchEntries: entries,
	})
	if token == "" {
		t.Fatalf("expected non-empty token for inline compaction branch")
	}
	defer bridge.unregisterCompactionBranch(token)
	branch := bridge.compactionBranches[token]
	if branch == nil {
		t.Fatalf("expected non-nil inline compaction branch")
	}

	var got []json.RawMessage
	pages := 0
	cursor := 0
	for {
		page, next, hasMore, err := branch.RawPage(cursor, 300)
		if err != nil {
			t.Fatalf("RawPage(%d): %v", cursor, err)
		}
		got = append(got, page...)
		pages++
		if !hasMore {
			break
		}
		cursor = next
	}
	if len(got) != 3 {
		t.Fatalf("got %d entries, want 3", len(got))
	}
	if pages != 3 {
		t.Fatalf("got %d pages, want 3", pages)
	}
}
