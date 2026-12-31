// SPDX-License-Identifier: MIT

package history

import (
	"bytes"
	"testing"
)

// TestColdOpenForkIsolationAndCompaction verifies that cold opens preserve fork isolation and avoid scanning
// inactive ranges before a head marker.
func TestColdOpenForkIsolationAndCompaction(t *testing.T) {
	tr := newTranscript(t, 2)
	var forkAt int64
	for i := range 100 {
		first := tr.turn(i)
		if i == 49 {
			forkAt = first + 3
		}
	}
	child := tr.nextID
	tr.nextID++
	tr.db.convs[child] = AppendConversation(nil, ConvRecord{ID: child, HasParent: true, ParentConv: 2, ParentAt: forkAt})
	ct := &transcript{t: t, db: tr.db, conv: child, nextID: tr.nextID, seq: tr.seq}
	for i := range 30 {
		ct.turn(1000 + i)
	}

	st := NewStore()
	v, err := tr.db.context(t, st, child, 0)
	if err != nil {
		t.Fatal(err)
	}
	// Parent has 50 visible turns (200 entries) up to forkAt; child has 30 turns (120 entries).
	if v.NumEntries() != 320 {
		t.Fatalf("fork NumEntries = %d, want 320", v.NumEntries())
	}
	parentCh := st.convs[2].chain
	childCh := st.convs[child].chain
	if parentCh.Len() != 200 || childCh.Len() != 120 {
		t.Fatalf("parent len=%d child len=%d, want 200 and 120", parentCh.Len(), childCh.Len())
	}
	if parentCh.LastID() != forkAt {
		t.Fatalf("parent loaded past fork point: last=%d, forkAt=%d", parentCh.LastID(), forkAt)
	}

	// Compaction head marker: cold open reads only the active range.
	comp := newTranscript(t, 2)
	var keep int64
	for i := range 300 {
		first := comp.turn(i)
		if i == 290 {
			keep = first
		}
	}
	comp.compact(keep)
	compSt := NewStore()
	cv, err := comp.db.context(t, compSt, 2, 0)
	if err != nil {
		t.Fatal(err)
	}
	compCh := compSt.chainList[0]
	if cv.NumEntries() != 41 || compCh.Len() != 41 {
		t.Fatalf("compacted active entries = %d (chain %d), want 41", cv.NumEntries(), compCh.Len())
	}
	if comp.db.rowsRead > 60 {
		t.Fatalf("compacted cold open read %d rows (scanned inactive range)", comp.db.rowsRead)
	}
}

// A warm parent can contain entries past the child's cutoff. Each successive fork must inherit only its visible prefix, even across a long chain of sparse ids.
func TestDeepForkKeepsVisiblePrefixesInOrder(t *testing.T) {
	tr := newTranscript(t, 2)
	warm := NewStore()
	var want []int64
	for depth := range 17 {
		tr.nextID += int64(depth * 101)
		at := tr.add("pi.user", `{"role":"user","content":"visible","timestamp":1}`, "")
		want = append(want, at)
		tr.add("pi.user", `{"role":"user","content":"after cutoff","timestamp":2}`, "")
		if _, err := tr.db.context(t, warm, tr.conv, 0); err != nil {
			t.Fatal(err)
		}
		child := tr.nextID
		tr.nextID++
		tr.db.convs[child] = AppendConversation(nil, ConvRecord{ID: child, HasParent: true, ParentConv: tr.conv, ParentAt: at})
		tr.conv = child
	}
	want = append(want, tr.add("pi.user", `{"role":"user","content":"tip","timestamp":3}`, ""))
	for _, st := range []*Store{warm, NewStore()} {
		v, err := tr.db.context(t, st, tr.conv, 0)
		if err != nil {
			t.Fatal(err)
		}
		if v.NumEntries() != len(want) || v.NumMessages() != len(want) {
			t.Fatalf("got %d entries and %d messages, want %d of each", v.NumEntries(), v.NumMessages(), len(want))
		}
		for i, id := range want {
			if v.EntryID(i) != id || bytes.Contains(v.Message(i), []byte("after cutoff")) {
				t.Fatalf("entry %d: got id %d, message %s, want visible id %d", i, v.EntryID(i), v.Message(i), id)
			}
		}
	}
}

// TestWarmAppendAndBoundedExtensionPreserveViews verifies that removing the redundant open-slice copy, pre-sizing
// synthesized missing tool results, lazy edit maps, and bounded extension preserve exact context derivation
// and earlier view isolation across appends.
func TestWarmAppendAndBoundedExtensionPreserveViews(t *testing.T) {
	tr := newTranscript(t, 2)
	// Start with leading user messages before any assistant or system message (userPrefix == len(settled) path).
	tr.add("pi.user", `{"role":"user","content":"u0","timestamp":1}`, "")
	tr.add("pi.user", `{"role":"user","content":"u1","timestamp":2}`, "")
	st := NewStore()
	v0, err := tr.db.context(t, st, 2, 0)
	if err != nil {
		t.Fatal(err)
	}
	snap0 := messagesOf(v0)

	// Append a system message, then two full tool-calling turns entry by entry, holding every intermediate view.
	start := len(tr.db.entries)
	tr.add("pi.system", `{"role":"system","content":"sys","timestamp":3}`, "")
	tr.turn(10)
	tr.turn(11)
	// Also append an edit targeting the first user entry to exercise lazy edits + rebuild.
	tr.add("pi.edit", "", `,"edits":[{"target":3,"action":"omit"}]`)

	type heldView struct {
		view *View
		want [][]byte
	}
	var held []heldView
	for _, row := range tr.db.entries[start:] {
		if err := st.Append(2, row.id, row.seq, row.rec); err != nil {
			t.Fatal(err)
		}
		got, need, err := st.Context(2, 0)
		if err != nil || need != nil {
			t.Fatalf("warm context at id %d: need=%v err=%v", row.id, need, err)
		}
		fresh, err := tr.db.context(t, NewStore(), 2, row.id)
		if err != nil {
			t.Fatal(err)
		}
		want := messagesOf(fresh)
		sameMessages(t, messagesOf(got), want)
		held = append(held, heldView{view: got, want: want})
	}
	// Earlier views must still match their snapshots (prefix isolation).
	sameMessages(t, messagesOf(v0), snap0)
	for i, h := range held {
		if !h.view.Valid() {
			t.Fatalf("held view %d unexpectedly invalidated", i)
		}
		sameMessages(t, messagesOf(h.view), h.want)
	}

	// Verify synthesized missing tool result JSON matches expected shape when assistant call has no result yet.
	synthTr := newTranscript(t, 2)
	synthTr.add("pi.assistant", `{"role":"assistant","content":[{"type":"toolCall","id":"call_miss","name":"read","arguments":{}}],"stopReason":"toolUse","timestamp":42}`, "")
	sv, err := synthTr.db.context(t, NewStore(), 2, 0)
	if err != nil {
		t.Fatal(err)
	}
	if sv.NumMessages() != 2 {
		t.Fatalf("NumMessages = %d, want 2", sv.NumMessages())
	}
	wantSynth := `{"role":"toolResult","toolCallId":"call_miss","toolName":"read","content":[{"type":"text","text":"` + missingResultText + `"}],"isError":true,"details":{"reason":"missing_result"},"timestamp":42}`
	if !bytes.Equal(sv.Message(1), []byte(wantSynth)) {
		t.Fatalf("synthesized = %s, want %s", sv.Message(1), wantSynth)
	}
}

// contextWithReserve answers NeedEntries the way durable/core/context.go does: BeginLoad, Reserve with the
// matching row count and byte size, then AddRow for each row.
func contextWithReserve(tb testing.TB, db *fakeDB, st *Store, conv, at int64) (*View, error) {
	tb.Helper()
	for range 64 {
		v, need, err := st.Context(conv, at)
		if err != nil || need == nil {
			return v, err
		}
		if need.Kind != NeedEntries {
			db.answer(tb, st, *need)
			continue
		}
		st.BeginLoad(need.Conv, need.Min, need.Max)
		count, size := 0, 0
		for _, r := range db.entries {
			if r.conv == need.Conv && r.id >= need.Min && r.id <= need.Max {
				count++
				size += len(r.rec)
			}
		}
		st.Reserve(need.Conv, count, size)
		for _, r := range db.entries {
			if r.conv == need.Conv && r.id >= need.Min && r.id <= need.Max {
				db.rowsRead++
				if err := st.AddRow(need.Conv, r.id, r.seq, r.rec); err != nil {
					tb.Fatal(err)
				}
			}
		}
	}
	tb.Fatal("read loop does not converge")
	return nil, nil
}

// BenchmarkColdOpenReserved measures cold opens through the production BeginLoad + Reserve + AddRow path for
// both contiguous ("normal") and widely spaced ("sparse") entry ids.
func BenchmarkColdOpenReserved(b *testing.B) {
	const turns = 200
	cases := []struct {
		name   string
		stride int64
	}{
		{name: "normal", stride: 0},
		{name: "sparse", stride: 1000},
	}
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			tr := newTranscript(b, 2)
			for i := range turns {
				tr.nextID += tc.stride
				tr.turn(i)
			}
			wantEntries := turns * 4
			wantMsgs := turns * 4
			wantTail := tr.db.entries[len(tr.db.entries)-1].id

			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				st := NewStore()
				view, err := contextWithReserve(b, tr.db, st, 2, 0)
				if err != nil {
					b.Fatal(err)
				}
				if view.NumEntries() != wantEntries || view.NumMessages() != wantMsgs || view.Tail() != wantTail {
					b.Fatalf("got entries=%d msgs=%d tail=%d, want %d %d %d",
						view.NumEntries(), view.NumMessages(), view.Tail(), wantEntries, wantMsgs, wantTail)
				}
			}
		})
	}
}
