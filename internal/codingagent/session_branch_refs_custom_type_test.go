package codingagent

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestBranchRefsExposeCustomTypeWithoutReadingBodies(t *testing.T) {
	dir := t.TempDir()
	s, err := NewSessionManagerWithDir(dir, filepath.Join(dir, "sessions")).Create("", "")
	if err != nil {
		t.Fatal(err)
	}
	userID, err := s.AppendMessage(mkUserMsg("hello"))
	if err != nil {
		t.Fatal(err)
	}
	markerID, err := s.AppendCustomEntry("example.marker", map[string]any{"model": "test"})
	if err != nil {
		t.Fatal(err)
	}
	largeID, err := s.AppendCustomEntry("example.large-payload", map[string]any{"blob": strings.Repeat("x", 5<<20)})
	if err != nil {
		t.Fatal(err)
	}
	cmsgID, err := s.AppendCustomMessageEntry("example.visible-message", "ctx", false, nil)
	if err != nil {
		t.Fatal(err)
	}

	checkRefs := func(label string, sess *Session) {
		t.Helper()
		beforeReads := sess.EntryReads()
		refs := sess.BranchRefs()
		if sess.EntryReads() != beforeReads {
			t.Fatalf("%s: BranchRefs read %d entries, want 0", label, sess.EntryReads()-beforeReads)
		}
		byID := make(map[string]BranchRef, len(refs))
		for _, r := range refs {
			byID[r.ID] = r
		}
		if got := byID[userID].CustomType; got != "" {
			t.Fatalf("%s: message CustomType = %q, want empty", label, got)
		}
		if got := byID[markerID].CustomType; got != "example.marker" {
			t.Fatalf("%s: marker CustomType = %q, want example.marker", label, got)
		}
		if got := byID[largeID].CustomType; got != "example.large-payload" {
			t.Fatalf("%s: oversized custom CustomType = %q, want example.large-payload", label, got)
		}
		if got := byID[cmsgID].CustomType; got != "example.visible-message" {
			t.Fatalf("%s: custom_message CustomType = %q, want example.visible-message", label, got)
		}
		// Selective ReadEntries for only example.marker must read 1 entry and skip the 5 MiB large entry.
		before := sess.EntryReads()
		entries, err := sess.ReadEntries(context.Background(), []string{markerID})
		if err != nil {
			t.Fatalf("%s: ReadEntries failed: %v", label, err)
		}
		if len(entries) != 1 || entries[0].Base().ID != markerID {
			t.Fatalf("%s: unexpected ReadEntries result: %+v", label, entries)
		}
		if label == "reopened" && sess.EntryReads()-before != 1 {
			t.Fatalf("%s: selective ReadEntries read %d entries, want 1", label, sess.EntryReads()-before)
		}
	}

	checkRefs("in-memory", s)
	reopened, err := NewSessionManagerWithDir(t.TempDir(), filepath.Dir(s.Path())).Open(s.Path())
	if err != nil {
		t.Fatal(err)
	}
	checkRefs("reopened", reopened)
}

func TestBranchRefCustomTypeFollowsSessionFileReplacement(t *testing.T) {
	dir := t.TempDir()
	manager := NewSessionManagerWithDir(dir, filepath.Join(dir, "sessions"))
	old, err := manager.Create("", "")
	if err != nil {
		t.Fatal(err)
	}
	next, err := manager.Create("", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []struct {
		s    *Session
		kind string
	}{{old, "example.before"}, {next, "example.after"}} {
		if _, err := v.s.AppendMessage(mkUserMsg("hello")); err != nil {
			t.Fatal(err)
		}
		if _, err := v.s.AppendCustomEntry(v.kind, "synthetic"); err != nil {
			t.Fatal(err)
		}
	}
	if err := old.SetSessionFile(next.Path()); err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		before := old.EntryReads()
		refs := old.BranchRefs()
		if len(refs) == 0 || refs[len(refs)-1].CustomType != want || old.EntryReads() != before {
			t.Fatalf("refs=%+v reads=%d; want final kind %q without entry reads", refs, old.EntryReads()-before, want)
		}
	}
	check("example.after")
	if _, err := old.AppendCustomEntry("example.appended", nil); err != nil {
		t.Fatal(err)
	}
	check("example.appended")
	if _, err := old.NewSession(nil); err != nil {
		t.Fatal(err)
	}
	if refs := old.BranchRefs(); len(refs) != 0 {
		t.Fatalf("new session has old refs: %+v", refs)
	}
	if _, err := old.AppendCustomEntry("example.fresh", nil); err != nil {
		t.Fatal(err)
	}
	check("example.fresh")
}
