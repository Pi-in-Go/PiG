// SPDX-License-Identifier: MIT

package history

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
)

// fakeDBLoader serves multi-conversation eviction reloads from db.
func fakeDBLoader(db *fakeDB, calls *int) Loader {
	return func(conv, lo, hi int64, fn func(id, seq int64, rec []byte) bool) error {
		*calls++
		for _, row := range db.entries {
			if row.conv != conv || row.id < lo || row.id > hi {
				continue
			}
			if !fn(row.id, row.seq, row.rec) {
				return nil
			}
		}
		return nil
	}
}

// readContextWithTrim drives Store.Context against db, calling EndLoad after NeedEntries for conv when trim is enabled.
func readContextWithTrim(t testing.TB, db *fakeDB, st *Store, conv, at int64, trim bool) (*View, int, error) {
	t.Helper()
	needs := 0
	for range 64 {
		v, need, err := st.Context(conv, at)
		if need == nil {
			return v, needs, err
		}
		needs++
		db.answer(t, st, *need)
		if trim && need.Kind == NeedEntries && need.Conv == conv {
			if err := st.EndLoad(need.Conv); err != nil {
				t.Fatalf("EndLoad(%d): %v", need.Conv, err)
			}
		}
	}
	t.Fatal("context read loop does not converge")
	return nil, needs, nil
}

// readBounds drives Store.Bounds against db.
func readBounds(t testing.TB, db *fakeDB, st *Store, conv, at int64) (tail int64, hasHead bool, headID int64, found bool, err error) {
	t.Helper()
	for range 64 {
		tail, hasHead, headID, found, need, err := st.Bounds(conv, at)
		if need == nil {
			return tail, hasHead, headID, found, err
		}
		db.answer(t, st, *need)
	}
	t.Fatal("bounds read loop does not converge")
	return 0, false, 0, false, nil
}

func viewHash(v *View) string {
	sum := sha256.Sum256([]byte(formatView(v)))
	return hex.EncodeToString(sum[:])
}

type oracleHeldView struct {
	line int
	conv int64
	at   int64
	view *View
	want string
}

// TestContextOracleInterleavedLaws replays the upstream-derived pi-durable oracle corpora against a single live Store
// that interleaves cold and warm conversations, forks, cutoffs, error queries, trim-at-head, eviction/reload,
// release/drop recovery, held views, repeated reads, and Bounds/compaction checks. Every derived view is verified
// against the independent upstream oracle hashes rather than a second Store or a reimplemented transform.
func TestContextOracleInterleavedLaws(t *testing.T) {
	for _, file := range []string{"context.hex", "real.hex", "real104.hex"} {
		t.Run(file, func(t *testing.T) {
			for _, trim := range []bool{false, true} {
				t.Run(fmt.Sprintf("trim=%v", trim), func(t *testing.T) {
					replayInterleavedOracle(t, file, trim)
				})
			}
		})
	}
}

func replayInterleavedOracle(t *testing.T, file string, trim bool) {
	lines := corpusLines(t, file)
	db := newFakeDB()
	st := NewStore()
	if trim {
		st.SetTrimAtHead()
	}
	reloads := 0
	st.SetLoader(fakeDBLoader(db, &reloads))

	var (
		last       *View
		held       []oracleHeldView
		convCount  int
		queries    int
		okQueries  int
		coldNeeds  int
		cutoffs    int
		errQueries int
		evictions  int
		releases   int
		drops      int
	)

	checkView := func(label string, line int, conv, at int64, v *View, err error, want string) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s line %d (conv=%d at=%d): unexpected error: %v", label, line, conv, at, err)
		}
		if v == nil || !v.Valid() {
			t.Fatalf("%s line %d (conv=%d at=%d): nil or invalid view", label, line, conv, at)
		}
		if got := viewHash(v); got != want {
			t.Fatalf("%s line %d (conv=%d at=%d): derived context differs from upstream oracle", label, line, conv, at)
		}
		checkMessageRoles(t, v)
		checkMessageIndex(t, v)
		if err := st.Err(); err != nil {
			t.Fatalf("%s line %d (conv=%d at=%d): Store.Err() = %v", label, line, conv, at, err)
		}
	}

	checkErr := func(label string, line int, conv, at int64, err error, want string) {
		t.Helper()
		if err == nil || err.Error() != want {
			t.Fatalf("%s line %d (conv=%d at=%d): err = %v, want %q", label, line, conv, at, err, want)
		}
		if at != 0 {
			var nve *NotVisibleError
			if !errors.As(err, &nve) || nve.Entry != at || nve.Conv != conv {
				t.Fatalf("%s line %d (conv=%d at=%d): err %T (%v) is not NotVisibleError{%d, %d}", label, line, conv, at, err, err, at, conv)
			}
		}
	}

	checkHeld := func(label string) {
		t.Helper()
		for _, hv := range held {
			if !hv.view.Valid() {
				continue
			}
			if got := viewHash(hv.view); got != hv.want {
				t.Fatalf("%s: held view (line %d conv=%d at=%d) drifted from upstream oracle", label, hv.line, hv.conv, hv.at)
			}
			if err := st.Err(); err != nil {
				t.Fatalf("%s: Store.Err() after reading held view = %v", label, err)
			}
		}
	}

	checkBounds := func(label string, line int, conv, at int64, v *View) {
		t.Helper()
		bTail, bHasHead, bHeadID, bFound, bErr := readBounds(t, db, st, conv, at)
		if bErr != nil {
			t.Fatalf("%s bounds line %d (conv=%d at=%d): unexpected error: %v", label, line, conv, at, bErr)
		}
		wantFound := v.NumEntries() > 0
		if bFound != wantFound || (wantFound && (bTail != v.Tail() || bHasHead != v.HasHead() || (bHasHead && bHeadID != v.HeadID()))) {
			t.Fatalf("%s bounds line %d (conv=%d at=%d): got (found=%v tail=%d head=%v/%d), view has (found=%v tail=%d head=%v/%d)",
				label, line, conv, at, bFound, bTail, bHasHead, bHeadID, wantFound, v.Tail(), v.HasHead(), v.HeadID())
		}
	}

	viewReadsAny := func(v *View, chains map[int32]bool) bool {
		for _, r := range v.d.reads {
			if chains[r.ch] {
				return true
			}
		}
		return false
	}

	for n, f := range lines {
		switch f[0] {
		case "S":
			compareCompaction(t, n, last, f[1], f[2])

		case "C":
			raw := unhex(t, f[1])
			rec, err := ParseConversation(raw)
			if err != nil {
				t.Fatalf("line %d: %v", n, err)
			}
			db.convs[rec.ID] = raw
			convCount++
			// Interleave pre-registered warm conversations with cold conversations loaded via Need.
			if convCount%2 == 1 {
				st.AddConversation(rec, true)
			}

		case "E":
			conv, seq := parseInt(t, f[1]), parseInt(t, f[2])
			rec := unhex(t, f[3])
			sc, err := scanRecord(rec)
			if err != nil {
				t.Fatalf("line %d: %v", n, err)
			}
			db.addEntry(t, conv, seq, rec)
			if err := st.Append(conv, sc.id, seq, rec); err != nil {
				t.Fatalf("line %d: %v", n, err)
			}

		case "Q":
			queries++
			conv, at := parseInt(t, f[1]), parseInt(t, f[2])
			if at != 0 {
				cutoffs++
			}
			v, needs, err := readContextWithTrim(t, db, st, conv, at, trim)
			coldNeeds += needs

			if f[3][0] == '!' {
				errQueries++
				wantErr := string(unhex(t, f[3][1:]))
				checkErr("live", n, conv, at, err, wantErr)
				_, _, _, _, bErr := readBounds(t, db, st, conv, at)
				checkErr("bounds", n, conv, at, bErr, wantErr)
				// Read-again must produce the same error.
				_, _, err2 := readContextWithTrim(t, db, st, conv, at, trim)
				checkErr("repeat", n, conv, at, err2, wantErr)
				last = nil
				continue
			}

			okQueries++
			want := f[3]
			checkView("live", n, conv, at, v, err, want)

			// Bounds must agree with the derived view.
			checkBounds("live", n, conv, at, v)

			// Read-again must agree identically.
			v2, _, err2 := readContextWithTrim(t, db, st, conv, at, trim)
			checkView("repeat", n, conv, at, v2, err2, want)
			last = v2

			// Retain a small ring of valid views across subsequent appends, evictions, and drops.
			if len(held) == 6 {
				held = held[1:]
			}
			held = append(held, oracleHeldView{line: n, conv: conv, at: at, view: v, want: want})
			checkHeld("after-read")

			// Exercise eviction and reload once resident text crosses evictAbove.
			if st.ResidentBytes() >= evictAbove && (evictions == 0 || queries%5 == 0) {
				validBefore := make([]bool, len(held))
				for i, hv := range held {
					validBefore[i] = hv.view.Valid()
				}
				before := st.ResidentBytes()
				st.Evict()
				if st.ResidentBytes() < before {
					evictions++
					for i, hv := range held {
						if validBefore[i] && !hv.view.Valid() {
							t.Fatalf("line %d: Evict invalidated held view (line %d conv=%d at=%d)", n, hv.line, hv.conv, hv.at)
						}
					}
					// Reading held views and re-deriving forces reload of evicted chunks via Loader.
					checkHeld("post-evict")
					ve, _, errE := readContextWithTrim(t, db, st, conv, at, trim)
					checkView("post-evict", n, conv, at, ve, errE, want)
					last = ve
				}
			}

			// Periodically exercise Release and Drop on a short deterministic cadence (every 4 valid queries)
			// so even short corpora exercise both transitions while preserving warm extension opportunities.
			if okQueries%4 == 0 {
				validBefore := make([]bool, len(held))
				for i, hv := range held {
					validBefore[i] = hv.view.Valid()
				}
				expectedReset := make(map[int32]bool)
				label := "post-drop"
				if (okQueries/4)%2 == 1 {
					label = "post-release"
					pinnedByOther := make(map[int32]bool)
					for otherConv, other := range st.convs {
						if otherConv == conv || other.ctx == nil {
							continue
						}
						for _, r := range other.ctx.reads {
							pinnedByOther[r.ch] = true
						}
					}
					for cur := conv; ; {
						c := st.convs[cur]
						if c == nil {
							break
						}
						if c.chain != nil && c.chain.From != unloadedFrom && !pinnedByOther[st.chainNo[cur]] {
							expectedReset[st.chainNo[cur]] = true
						}
						if !c.rec.HasParent {
							break
						}
						cur = c.rec.ParentConv
					}
					releases++
					st.Release(conv)
				} else {
					if chNo, ok := st.chainNo[conv]; ok && st.chainList[chNo] != nil {
						expectedReset[chNo] = true
					}
					drops++
					st.Drop(conv)
				}
				if cs := st.convs[conv]; cs != nil && cs.ctx != nil {
					t.Fatalf("%s line %d (conv=%d at=%d): cached context was not cleared", label, n, conv, at)
				}
				for i, hv := range held {
					if !validBefore[i] {
						continue
					}
					wantValid := !viewReadsAny(hv.view, expectedReset)
					if hv.view.Valid() != wantValid {
						t.Fatalf("%s line %d (conv=%d at=%d): held view (line %d conv=%d at=%d) Valid()=%v, want %v",
							label, n, conv, at, hv.line, hv.conv, hv.at, hv.view.Valid(), wantValid)
					}
				}
				checkHeld(label)
				convUnloaded := true
				if chNo, ok := st.chainNo[conv]; ok && st.chainList[chNo].From != unloadedFrom {
					convUnloaded = false
				}
				vr, needsR, errR := readContextWithTrim(t, db, st, conv, at, trim)
				if convUnloaded && needsR == 0 {
					t.Fatalf("%s line %d (conv=%d at=%d): expected cold reload after reset, got 0 needs", label, n, conv, at)
				}
				coldNeeds += needsR
				checkView(label, n, conv, at, vr, errR, want)
				checkBounds(label, n, conv, at, vr)
				checkHeld(label + "-recover")
				held[len(held)-1].view = vr
				last = vr
			}
		}
	}

	if queries < 10 || coldNeeds == 0 || releases == 0 || drops == 0 || st.extended == 0 {
		t.Fatalf("insufficient interleaved coverage (%s trim=%v): queries=%d coldNeeds=%d releases=%d drops=%d extended=%d",
			file, trim, queries, coldNeeds, releases, drops, st.extended)
	}
	if file == "context.hex" && (cutoffs == 0 || errQueries == 0 || evictions == 0 || reloads == 0) {
		t.Fatalf("insufficient context.hex coverage (trim=%v): cutoffs=%d errQueries=%d evictions=%d reloads=%d",
			trim, cutoffs, errQueries, evictions, reloads)
	}
}

type boundaryEntry struct {
	id   int64
	seq  int64
	kind string
	rec  []byte
}

type expectedView struct {
	found          bool
	tail           int64
	hasHead        bool
	headID         int64
	entries        []boundaryEntry
	contributions  [][]string
	messages       []string
	systemMessages []string
	owesAnswer     bool
}

func makeBoundaryEntry(t testing.TB, db *fakeDB, st *Store, conv, id, seq int64, kind string, hasHead bool, head int64, model []string, editsJSON string, padBytes int) boundaryEntry {
	t.Helper()
	var b strings.Builder
	b.WriteString(`{"kind":`)
	b.WriteString(strconv.Quote(kind))
	b.WriteString(`,"id":`)
	b.WriteString(strconv.FormatInt(id, 10))
	b.WriteString(`,"conversationId":`)
	b.WriteString(strconv.FormatInt(conv, 10))
	if hasHead {
		b.WriteString(`,"head":`)
		b.WriteString(strconv.FormatInt(head, 10))
	}
	if model != nil {
		b.WriteString(`,"model":[`)
		for i, m := range model {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(m)
		}
		b.WriteByte(']')
	}
	if editsJSON != "" {
		b.WriteString(`,"edits":`)
		b.WriteString(editsJSON)
	}
	if padBytes > 0 {
		b.WriteString(`,"data":{"pad":"`)
		b.WriteString(strings.Repeat("p", padBytes))
		b.WriteString(`"}`)
	}
	b.WriteByte('}')
	rec := []byte(b.String())
	db.addEntry(t, conv, seq, rec)
	if err := st.Append(conv, id, seq, rec); err != nil {
		t.Fatalf("Store.Append(conv=%d id=%d): %v", conv, id, err)
	}
	return boundaryEntry{id: id, seq: seq, kind: kind, rec: rec}
}

func assertExpectedView(t testing.TB, label string, st *Store, db *fakeDB, conv, at int64, v *View, err error, want expectedView, checkBounds bool) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s (conv=%d at=%d): unexpected error: %v", label, conv, at, err)
	}
	if v == nil || !v.Valid() {
		t.Fatalf("%s (conv=%d at=%d): nil or invalid view", label, conv, at)
	}
	if v.Tail() != want.tail {
		t.Fatalf("%s (conv=%d at=%d): Tail() = %d, want %d", label, conv, at, v.Tail(), want.tail)
	}
	if v.HasHead() != want.hasHead || (want.hasHead && v.HeadID() != want.headID) {
		t.Fatalf("%s (conv=%d at=%d): head = (%v, %d), want (%v, %d)", label, conv, at, v.HasHead(), v.HeadID(), want.hasHead, want.headID)
	}
	if v.NumEntries() != len(want.entries) {
		t.Fatalf("%s (conv=%d at=%d): NumEntries() = %d, want %d", label, conv, at, v.NumEntries(), len(want.entries))
	}
	for i, we := range want.entries {
		if got := v.EntryID(i); got != we.id {
			t.Fatalf("%s (conv=%d at=%d): EntryID(%d) = %d, want %d", label, conv, at, i, got, we.id)
		}
		if got := v.EntryKindString(i); got != we.kind {
			t.Fatalf("%s (conv=%d at=%d): EntryKindString(%d) = %q, want %q", label, conv, at, i, got, we.kind)
		}
		if got := v.EntrySeq(i); got != we.seq {
			t.Fatalf("%s (conv=%d at=%d): EntrySeq(%d) = %d, want %d", label, conv, at, i, got, we.seq)
		}
		if got := v.EntryRecord(i); !bytes.Equal(got, we.rec) {
			t.Fatalf("%s (conv=%d at=%d): EntryRecord(%d) differs from stored bytes", label, conv, at, i)
		}
		if got, wc := v.NumContributions(i), len(want.contributions[i]); got != wc {
			t.Fatalf("%s (conv=%d at=%d): NumContributions(%d) = %d, want %d", label, conv, at, i, got, wc)
		}
		for j, wm := range want.contributions[i] {
			if got := string(v.Contribution(i, j)); got != wm {
				t.Fatalf("%s (conv=%d at=%d): Contribution(%d, %d) =\n got  %s\n want %s", label, conv, at, i, j, got, wm)
			}
		}
	}
	if v.NumMessages() != len(want.messages) {
		t.Fatalf("%s (conv=%d at=%d): NumMessages() = %d, want %d", label, conv, at, v.NumMessages(), len(want.messages))
	}
	for i, wm := range want.messages {
		if got := string(v.Message(i)); got != wm {
			t.Fatalf("%s (conv=%d at=%d): Message(%d) =\n got  %s\n want %s", label, conv, at, i, got, wm)
		}
	}
	if v.NumSystemMessages() != len(want.systemMessages) {
		t.Fatalf("%s (conv=%d at=%d): NumSystemMessages() = %d, want %d", label, conv, at, v.NumSystemMessages(), len(want.systemMessages))
	}
	for j, wm := range want.systemMessages {
		if got := string(v.SystemMessage(j)); got != wm {
			t.Fatalf("%s (conv=%d at=%d): SystemMessage(%d) =\n got  %s\n want %s", label, conv, at, j, got, wm)
		}
	}
	if v.OwesAnswer() != want.owesAnswer {
		t.Fatalf("%s (conv=%d at=%d): OwesAnswer() = %v, want %v", label, conv, at, v.OwesAnswer(), want.owesAnswer)
	}
	if err := st.Err(); err != nil {
		t.Fatalf("%s (conv=%d at=%d): Store.Err() = %v", label, conv, at, err)
	}
	if !checkBounds {
		return
	}
	bTail, bHasHead, bHeadID, bFound, bErr := readBounds(t, db, st, conv, at)
	if bErr != nil {
		t.Fatalf("%s (conv=%d at=%d): Bounds unexpected error: %v", label, conv, at, bErr)
	}
	if bFound != want.found || bTail != want.tail || bHasHead != want.hasHead || (want.hasHead && bHeadID != want.headID) {
		t.Fatalf("%s (conv=%d at=%d): Bounds = (found=%v tail=%d head=%v/%d), want (found=%v tail=%d head=%v/%d)",
			label, conv, at, bFound, bTail, bHasHead, bHeadID, want.found, want.tail, want.hasHead, want.headID)
	}
}

func assertNotVisible(t testing.TB, label string, st *Store, db *fakeDB, conv, at int64) {
	t.Helper()
	wantMsg := (&NotVisibleError{Entry: at, Conv: conv}).Error()
	_, _, err := readContextWithTrim(t, db, st, conv, at, false)
	var nve *NotVisibleError
	if err == nil || err.Error() != wantMsg || !errors.As(err, &nve) || nve.Entry != at || nve.Conv != conv {
		t.Fatalf("%s (conv=%d at=%d): Context err = %v, want NotVisibleError{%d, %d}", label, conv, at, err, at, conv)
	}
	_, _, _, _, bErr := readBounds(t, db, st, conv, at)
	if bErr == nil || bErr.Error() != wantMsg {
		t.Fatalf("%s (conv=%d at=%d): Bounds err = %v, want %q", label, conv, at, bErr, wantMsg)
	}
}

// TestHistoryStoreViewBoundaryAndEvictionLaws deterministically pins sibling isolation, multi-level fork clipping,
// empty/head/edit boundaries, held-view immutability and invalidation, and single-chain + cross-conversation
// eviction/reload against manually specified expected values (no second Store, no reimplemented transform).
func TestHistoryStoreViewBoundaryAndEvictionLaws(t *testing.T) {
	db := newFakeDB()
	st := NewStore()
	reloads := 0
	st.SetLoader(fakeDBLoader(db, &reloads))

	addConv := func(rec ConvRecord) int64 {
		db.convs[rec.ID] = AppendConversation(nil, rec)
		return rec.ID
	}
	check := func(label string, conv, at int64, want expectedView) *View {
		t.Helper()
		v, _, err := readContextWithTrim(t, db, st, conv, at, false)
		assertExpectedView(t, label, st, db, conv, at, v, err, want, true)
		return v
	}

	const (
		u1Msg           = `{"role":"user","content":"hello","timestamp":1700000000010}`
		a1Msg           = `{"role":"assistant","content":[{"type":"text","text":"calling"},{"type":"toolCall","id":"call_1","name":"read","arguments":{"k":"v"}}],"stopReason":"toolUse","timestamp":1700000000020}`
		r1Msg           = `{"role":"toolResult","toolCallId":"call_1","toolName":"read","content":[{"type":"text","text":"ok"}],"isError":false,"timestamp":1700000000030}`
		missingCall1Msg = `{"role":"toolResult","toolCallId":"call_1","toolName":"read","content":[{"type":"text","text":"Tool result unavailable: history ends before this call completed."}],"isError":true,"details":{"reason":"missing_result"},"timestamp":1700000000020}`
		pPostMsg        = `{"role":"user","content":"parent-after-fork","timestamp":1700000000040}`
		aPostMsg        = `{"role":"user","content":"sibA-msg","timestamp":1700000000050}`
		bPostMsg        = `{"role":"user","content":"sibB-msg","timestamp":1700000000060}`
		repAnsMsg       = `{"role":"assistant","content":[{"type":"text","text":"replaced-answer"}],"stopReason":"stop","timestamp":1700000000070}`
		summaryMsg      = `{"role":"user","content":"compacted-summary","timestamp":1700000000080}`
		freshMsg        = `{"role":"user","content":"fresh","timestamp":1700000000090}`
		baseSysMsg      = `{"role":"system","content":"baseline","sections":{"base":"baseline"},"timestamp":1700000000100}`
	)

	// 1. Empty root read, invisible cutoff, then append after empty read.
	root := addConv(ConvRecord{ID: 2})
	check("empty-root", root, 0, expectedView{found: false})
	assertNotVisible(t, "empty-root-invis", st, db, root, 999)

	u1 := makeBoundaryEntry(t, db, st, root, 3, 1, "pi.user", false, 0, []string{u1Msg}, "", 256<<10)
	a1 := makeBoundaryEntry(t, db, st, root, 4, 2, "pi.assistant", false, 0, []string{a1Msg}, "", 256<<10)
	r1 := makeBoundaryEntry(t, db, st, root, 5, 3, "pi.tool-result", false, 0, []string{r1Msg}, "", 256<<10)

	wantRootTurn1 := expectedView{
		found:         true,
		tail:          r1.id,
		entries:       []boundaryEntry{u1, a1, r1},
		contributions: [][]string{{u1Msg}, {a1Msg}, {r1Msg}},
		messages:      []string{u1Msg, a1Msg, r1Msg},
		owesAnswer:    true,
	}
	check("root-turn1", root, 0, wantRootTurn1)

	// 2. Sibling forks at a1 (before r1 -> synthesized missing result) and at r1.
	sibA := addConv(ConvRecord{ID: 6, HasParent: true, ParentConv: root, ParentAt: a1.id})
	sibB := addConv(ConvRecord{ID: 7, HasParent: true, ParentConv: root, ParentAt: a1.id})
	sibC := addConv(ConvRecord{ID: 8, HasParent: true, ParentConv: root, ParentAt: r1.id})

	wantForkAtA1 := expectedView{
		found:         true,
		tail:          a1.id,
		entries:       []boundaryEntry{u1, a1},
		contributions: [][]string{{u1Msg}, {a1Msg}},
		messages:      []string{u1Msg, a1Msg, missingCall1Msg},
		owesAnswer:    true,
	}
	heldA := check("sibA-empty", sibA, 0, wantForkAtA1)
	check("sibB-empty", sibB, 0, wantForkAtA1)
	check("sibC-empty", sibC, 0, wantRootTurn1)
	assertNotVisible(t, "sibA-cannot-see-r1", st, db, sibA, r1.id)

	// 3. Append to parent, sibA, and sibB; verify strict sibling isolation and held-view immutability.
	pPost := makeBoundaryEntry(t, db, st, root, 9, 4, "pi.user", false, 0, []string{pPostMsg}, "", 256<<10)
	aPost := makeBoundaryEntry(t, db, st, sibA, 10, 5, "pi.user", false, 0, []string{aPostMsg}, "", 256<<10)
	bPost := makeBoundaryEntry(t, db, st, sibB, 11, 6, "pi.user", false, 0, []string{bPostMsg}, "", 256<<10)

	assertExpectedView(t, "heldA-unchanged", st, db, sibA, a1.id, heldA, nil, wantForkAtA1, false)

	wantRootPost := expectedView{
		found:         true,
		tail:          pPost.id,
		entries:       []boundaryEntry{u1, a1, r1, pPost},
		contributions: [][]string{{u1Msg}, {a1Msg}, {r1Msg}, {pPostMsg}},
		messages:      []string{u1Msg, a1Msg, r1Msg, pPostMsg},
		owesAnswer:    true,
	}
	wantSibA := expectedView{
		found:         true,
		tail:          aPost.id,
		entries:       []boundaryEntry{u1, a1, aPost},
		contributions: [][]string{{u1Msg}, {a1Msg}, {aPostMsg}},
		messages:      []string{u1Msg, a1Msg, missingCall1Msg, aPostMsg},
		owesAnswer:    true,
	}
	check("root-post", root, 0, wantRootPost)
	check("sibA-post", sibA, 0, wantSibA)

	assertNotVisible(t, "sibA-cannot-see-parent-post", st, db, sibA, pPost.id)
	assertNotVisible(t, "sibA-cannot-see-sibB", st, db, sibA, bPost.id)
	assertNotVisible(t, "sibB-cannot-see-sibA", st, db, sibB, aPost.id)
	assertNotVisible(t, "root-cannot-see-sibA", st, db, root, aPost.id)
	assertNotVisible(t, "sibC-cannot-see-parent-post", st, db, sibC, pPost.id)

	// 4. Grandchild forked from sibA at u1 (parentAt < sibA.parentAt): clips both sibA and root at u1.
	grand := addConv(ConvRecord{ID: 12, HasParent: true, ParentConv: sibA, ParentAt: u1.id})
	wantGrand := expectedView{
		found:         true,
		tail:          u1.id,
		entries:       []boundaryEntry{u1},
		contributions: [][]string{{u1Msg}},
		messages:      []string{u1Msg},
		owesAnswer:    true,
	}
	check("grand-clips-to-u1", grand, 0, wantGrand)
	assertNotVisible(t, "grand-cannot-see-a1", st, db, grand, a1.id)
	assertNotVisible(t, "grand-cannot-see-sibA-post", st, db, grand, aPost.id)

	// 5. Context edit + compaction head marker on sibB: head marker leads active entries, followed by range IDs in order.
	ed := makeBoundaryEntry(t, db, st, sibB, 13, 7, "custom.edit", false, 0, nil,
		`[{"target":11,"action":"replace","messages":[`+repAnsMsg+`]}]`, 0)
	wantSibBEdited := expectedView{
		found:         true,
		tail:          ed.id,
		entries:       []boundaryEntry{u1, a1, bPost, ed},
		contributions: [][]string{{u1Msg}, {a1Msg}, {repAnsMsg}, nil},
		messages:      []string{u1Msg, a1Msg, missingCall1Msg, repAnsMsg},
		owesAnswer:    false,
	}
	check("sibB-edited", sibB, 0, wantSibBEdited)

	cmp := makeBoundaryEntry(t, db, st, sibB, 14, 8, "pi.compaction", true, bPost.id, []string{summaryMsg}, "", 0)
	wantSibBCompacted := expectedView{
		found:         true,
		tail:          cmp.id,
		hasHead:       true,
		headID:        cmp.id,
		entries:       []boundaryEntry{cmp, bPost, ed},
		contributions: [][]string{{summaryMsg}, {repAnsMsg}, nil},
		messages:      []string{summaryMsg, repAnsMsg},
		owesAnswer:    false,
	}
	check("sibB-compacted", sibB, 0, wantSibBCompacted)
	check("sibB-cutoff-before-compaction", sibB, ed.id, wantSibBEdited)

	// 6. Head="self" reset in sibC, cutoff before/at reset, and baseline system message leading Messages.
	rst := makeBoundaryEntry(t, db, st, sibC, 15, 9, "pi.reset", true, 15, []string{freshMsg}, "", 256<<10)
	wantSibCAtReset := expectedView{
		found:         true,
		tail:          rst.id,
		hasHead:       true,
		headID:        rst.id,
		entries:       []boundaryEntry{rst},
		contributions: [][]string{{freshMsg}},
		messages:      []string{freshMsg},
		owesAnswer:    true,
	}
	check("sibC-at-reset", sibC, 0, wantSibCAtReset)
	check("sibC-cutoff-before-reset", sibC, r1.id, wantRootTurn1)
	check("sibC-cutoff-at-reset", sibC, rst.id, wantSibCAtReset)

	sys := makeBoundaryEntry(t, db, st, sibC, 16, 10, "pi.system", false, 0, []string{baseSysMsg}, "", 0)
	wantSibCWithSys := expectedView{
		found:          true,
		tail:           sys.id,
		hasHead:        true,
		headID:         rst.id,
		entries:        []boundaryEntry{rst, sys},
		contributions:  [][]string{{freshMsg}, {baseSysMsg}},
		messages:       []string{baseSysMsg, freshMsg},
		systemMessages: []string{baseSysMsg},
		owesAnswer:     true,
	}
	check("sibC-baseline-leads-after-reset", sibC, 0, wantSibCWithSys)

	// 7. Single-chain EvictLoaded and cross-conversation Evict + Loader reload while heldA stays valid.
	if st.ResidentBytes() <= evictAbove {
		t.Fatalf("expected resident bytes > %d before EvictLoaded, got %d", evictAbove, st.ResidentBytes())
	}
	st.EvictLoaded(root)
	assertExpectedView(t, "heldA-after-evict-loaded", st, db, sibA, a1.id, heldA, nil, wantForkAtA1, false)
	check("root-after-evict-loaded", root, 0, wantRootPost)
	if reloads == 0 {
		t.Fatal("expected EvictLoaded + read to trigger at least one Loader reload")
	}

	reloadsBeforeEvict := reloads
	st.Evict()
	assertExpectedView(t, "heldA-after-evict", st, db, sibA, a1.id, heldA, nil, wantForkAtA1, false)
	for _, tc := range []struct {
		name string
		conv int64
		want expectedView
	}{
		{"root", root, wantRootPost},
		{"sibA", sibA, wantSibA},
		{"sibB", sibB, wantSibBCompacted},
		{"sibC", sibC, wantSibCWithSys},
		{"grand", grand, wantGrand},
	} {
		check("post-evict-"+tc.name, tc.conv, 0, tc.want)
		check("post-evict-repeat-"+tc.name, tc.conv, 0, tc.want)
	}
	if reloads == reloadsBeforeEvict {
		t.Fatal("expected Evict + read to trigger at least one Loader reload")
	}

	// 8. Release parent while child/heldA still reads it, then Drop root to confirm invalidation + recovery.
	st.Release(root)
	assertExpectedView(t, "heldA-after-release-root", st, db, sibA, a1.id, heldA, nil, wantForkAtA1, false)
	st.Drop(root)
	if heldA.Valid() {
		t.Fatal("Drop(root) did not invalidate child view reading root")
	}
	check("sibA-recovers-after-drop", sibA, 0, wantSibA)
	check("root-recovers-after-drop", root, 0, wantRootPost)
}
