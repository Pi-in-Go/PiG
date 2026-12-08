package codingagent

import (
	"context"
	"fmt"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func buildLargeCustomFixture(tb testing.TB, customCount, payloadBytes int, withMessages bool) (string, int64) {
	tb.Helper()
	dir := tb.TempDir()
	s, err := NewSessionManagerWithDir(dir, filepath.Join(dir, "sessions")).Create("", "")
	if err != nil {
		tb.Fatal(err)
	}
	payload := strings.Repeat("a", payloadBytes)
	var totalCustom int64
	for i := range customCount {
		if withMessages {
			if _, err := s.AppendMessage(mkUserMsg(fmt.Sprintf("user turn %d", i))); err != nil {
				tb.Fatal(err)
			}
			if _, err := s.AppendMessage(mkAssistantMsg(fmt.Sprintf("assistant turn %d", i))); err != nil {
				tb.Fatal(err)
			}
		}
		data := map[string]any{
			"version": 1,
			"seq":     i,
			"blob":    payload,
		}
		if _, err := s.AppendCustomEntry("synthetic.snapshot", data); err != nil {
			tb.Fatal(err)
		}
		totalCustom += int64(payloadBytes)
	}
	return s.Path(), totalCustom
}

func measureHeapDelta(fn func() any) (retained int64, totalAlloc uint64) {
	runtime.GC()
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	kept := fn()
	runtime.GC()
	runtime.GC()
	runtime.ReadMemStats(&after)
	runtime.KeepAlive(kept)
	return int64(after.HeapAlloc) - int64(before.HeapAlloc), after.TotalAlloc - before.TotalAlloc
}

// TestCustomEntryContextCachesDoNotRetainUnboundedPayloads verifies that calling GetContextBranch and BuildSessionProjectionView
// on a file-backed session with large custom entries does not pin decoded custom payloads in Session.ctxEntries or Session.projView,
// while still returning exact decoded entries and keeping BuildContext / BuildSessionContext free of custom record reads.
func TestCustomEntryContextCachesDoNotRetainUnboundedPayloads(t *testing.T) {
	path, totalCustom := buildLargeCustomFixture(t, 40, 250<<10, true)
	openFresh := func() *Session {
		s, err := NewSessionManagerWithDir(t.TempDir(), filepath.Dir(path)).Open(path)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}

	// Correctness check: returned slices match full branch / fresh projection.
	check := openFresh()
	gotBranch := check.GetContextBranch()
	wantBranch := check.GetBranch()
	if !reflect.DeepEqual(gotBranch, wantBranch) {
		t.Fatalf("GetContextBranch differed from GetBranch: got %d entries, want %d", len(gotBranch), len(wantBranch))
	}
	gotView := check.BuildSessionProjectionView()
	wantView := freshProjectionView(check)
	if !reflect.DeepEqual(gotView, wantView) {
		t.Fatalf("BuildSessionProjectionView differed from freshProjectionView")
	}

	// BuildContext and BuildSessionContext must not read non-resident custom entries.
	ctxSess := openFresh()
	beforeReads := ctxSess.EntryReads()
	if msgs := ctxSess.BuildContext(ctxSess.GetLeafID()); len(msgs) != 80 {
		t.Fatalf("BuildContext returned %d messages, want 80", len(msgs))
	}
	if delta := ctxSess.EntryReads() - beforeReads; delta != 0 {
		t.Fatalf("BuildContext read %d non-resident entries (expected 0; 80 messages are resident in tail)", delta)
	}
	if ctx := ctxSess.BuildSessionContext(); len(ctx.Messages) != 80 {
		t.Fatalf("BuildSessionContext returned %d messages, want 80", len(ctx.Messages))
	}
	if delta := ctxSess.EntryReads() - beforeReads; delta != 0 {
		t.Fatalf("BuildSessionContext read %d non-resident entries (expected 0)", delta)
	}

	// Heap retention check: neither GetContextBranch nor BuildSessionProjectionView pins custom payloads.
	const maxRetainedRatio = 0.25
	cases := []struct {
		name string
		run  func(*Session)
	}{
		{"OpenOnly", func(s *Session) {}},
		{"GetContextBranch", func(s *Session) { _ = s.GetContextBranch() }},
		{"BuildSessionProjectionView", func(s *Session) { _ = s.BuildSessionProjectionView() }},
		{"GetContextBranch+BuildSessionProjectionView", func(s *Session) {
			_ = s.GetContextBranch()
			_ = s.BuildSessionProjectionView()
		}},
		{"BuildContext", func(s *Session) { _ = s.BuildContext(s.GetLeafID()) }},
		{"BuildSessionContext", func(s *Session) { _ = s.BuildSessionContext() }},
		{"BranchRefs+BatchedReadEntries", func(s *Session) {
			refs := s.BranchRefs()
			var ids []string
			for _, ref := range refs {
				if ref.Type == "custom" {
					ids = append(ids, ref.ID)
				}
			}
			for i := 0; i < len(ids); i += 8 {
				end := min(i+8, len(ids))
				if _, err := s.ReadEntries(context.Background(), ids[i:end]); err != nil {
					t.Fatal(err)
				}
			}
		}},
	}

	for _, tc := range cases {
		retained, totalAlloc := measureHeapDelta(func() any {
			s := openFresh()
			tc.run(s)
			return s
		})
		ratio := float64(retained) / float64(totalCustom)
		t.Logf("%-44s retained=%10d B (%.2fx)  totalAlloc=%10d B (%.2fx)",
			tc.name, retained, ratio, totalAlloc, float64(totalAlloc)/float64(totalCustom))
		if ratio > maxRetainedRatio {
			t.Fatalf("%s retained %d B (%.2fx of %d B custom payload), want <= %.2fx",
				tc.name, retained, ratio, totalCustom, maxRetainedRatio)
		}
	}
}

// TestProjectionFirstKeptCustomEntryMatchesFresh verifies that when a compaction's firstKeptEntryId points at a non-resident
// custom entry, stubbing custom payloads during projection still locates firstKeptEntryId and projects identically.
func TestProjectionFirstKeptCustomEntryMatchesFresh(t *testing.T) {
	dir := t.TempDir()
	s, err := NewSessionManagerWithDir(dir, filepath.Join(dir, "sessions")).Create("", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AppendMessage(mkUserMsg("before")); err != nil {
		t.Fatal(err)
	}
	firstKept, err := s.AppendCustomEntry("marker", map[string]any{"payload": strings.Repeat("z", 64<<10)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AppendMessage(mkUserMsg("kept question")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AppendMessage(mkAssistantMsg("kept answer")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AppendCompaction("summary", firstKept, 1000, nil, false, nil); err != nil {
		t.Fatal(err)
	}
	reopened, err := NewSessionManagerWithDir(t.TempDir(), filepath.Dir(s.Path())).Open(s.Path())
	if err != nil {
		t.Fatal(err)
	}
	sameProjection(t, "firstKept custom", reopened.BuildSessionProjectionView(), freshProjectionView(reopened))
	if msgs := reopened.BuildContext(reopened.GetLeafID()); len(msgs) != 3 {
		t.Fatalf("BuildContext returned %d messages (want compaction summary + 2 kept messages)", len(msgs))
	}
}

func TestContextSettingsBranchDoesNotRereadBranchSummary(t *testing.T) {
	dir := t.TempDir()
	manager := NewSessionManagerWithDir(dir, filepath.Join(dir, "sessions"))
	s, err := manager.Create("", "")
	if err != nil {
		t.Fatal(err)
	}
	parent, err := s.AppendMessage(mkUserMsg("hello"))
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.BranchWithSummary(&parent, "synthetic branch summary", nil, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := manager.Open(s.Path())
	if err != nil {
		t.Fatal(err)
	}
	first := ContextSettingsBranch(reopened)
	var found bool
	for _, entry := range first {
		if summary, ok := entry.(BranchSummaryEntry); ok && summary.ID == id && summary.Summary == "synthetic branch summary" {
			found = true
		}
	}
	if !found {
		t.Fatal("missing branch summary")
	}
	before := reopened.EntryReads()
	second := ContextSettingsBranch(reopened)
	if got := reopened.EntryReads() - before; got != 0 || !reflect.DeepEqual(first, second) {
		t.Fatalf("repeat context read decoded %d records; want no reads and unchanged entries", got)
	}
}
