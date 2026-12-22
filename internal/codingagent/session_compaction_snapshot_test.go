// SPDX-License-Identifier: MIT

package codingagent

import (
	"path/filepath"
	"testing"
)

func TestCompactionBranchSnapshotKeepsSlotsAcrossLeafMove(t *testing.T) {
	path, _ := buildLargeCustomFixture(t, 4, 64<<10, true)
	m, err := NewSessionManagerWithDir(t.TempDir(), filepath.Dir(path)).Open(path)
	if err != nil {
		t.Fatal(err)
	}
	full := m.GetBranch()
	entries, hydrate := CaptureCompactionBranch(m)
	if len(entries) != len(full) {
		t.Fatalf("branch lengths %d and %d", len(entries), len(full))
	}
	leaf := entries[0].Base().ID
	if err := m.SetLeafID(&leaf); err != nil {
		t.Fatal(err)
	}
	got, err := hydrate.FullEntries(m)
	if err != nil {
		t.Fatal(err)
	}
	for i, entry := range got {
		if string(entry.Raw()) != string(full[i].Raw()) {
			t.Fatalf("changed entry at %d", i)
		}
	}
	if _, err := m.NewSession(nil); err != nil {
		t.Fatal(err)
	}
	if _, err := hydrate.FullEntries(m); err == nil {
		t.Fatal("hydrated after replacing the slot table")
	}
}

func TestLegacyCompactionSnapshotIncludesEarlierSummarizedTurns(t *testing.T) {
	path, _ := buildLargeCustomFixture(t, 7, 64<<10, true)
	m, err := NewSessionManagerWithDir(t.TempDir(), filepath.Dir(path)).Open(path)
	if err != nil {
		t.Fatal(err)
	}
	refs := m.BranchRefs()
	if _, err := m.AppendCompactionEntry(CompactionEntry{Summary: "earlier turns", FirstKeptEntryID: refs[12].ID, TokensBefore: 100}); err != nil {
		t.Fatal(err)
	}
	preparation, snapshot := CaptureCompactionBranch(m)
	full, err := snapshot.FullEntries(m)
	if err != nil {
		t.Fatal(err)
	}
	if len(preparation) >= len(full) || len(full) != len(refs)+1 {
		t.Fatalf("context count=%d, legacy branch count=%d, original=%d", len(preparation), len(full), len(refs))
	}
	for i, ref := range refs {
		if full[i].Base().ID != ref.ID {
			t.Fatalf("old entry %d was replaced", i)
		}
	}
}
