// SPDX-License-Identifier: MIT

package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

// A fork inherits just the prefix through its cut, including who wrote each message. Restoring remaps ids, not the visible history.
func TestBackupBranchReplayGeneratedHistories(t *testing.T) {
	ctx := t.Context()
	src := startForBackup(t)
	root, err := src.CreateDurableConversationIn(ctx, "root", "/work", "/project")
	if err != nil {
		t.Fatal(err)
	}
	type message struct{ id, text, person string }
	want := make(map[string][]message)
	add := func(c DurableConversationSummary, text string) {
		t.Helper()
		person := "writer-" + c.Title
		entry, err := src.AppendDurablePersonMessage(ctx, c.ID, person, "Author", text)
		if err != nil {
			t.Fatal(err)
		}
		want[c.Title] = append(want[c.Title], message{entry.ID, text, person})
	}
	add(root, "first")
	add(root, "second")
	add(root, "parent tail")
	branches := []DurableConversationSummary{root}
	rng := rand.New(rand.NewPCG(83, 19))
	for i, parentIndex := range []int{0, 0, 1, 2, 3, 1} {
		parent := branches[parentIndex]
		history := want[parent.Title]
		cut := rng.IntN(len(history) - 1)
		child, err := src.ForkDurableConversation(ctx, parent.ID, history[cut].id)
		if err != nil {
			t.Fatal(err)
		}
		name := fmt.Sprintf("branch-%d", i)
		child, err = src.RenameDurableConversation(ctx, child.ID, name)
		if err != nil {
			t.Fatal(err)
		}
		want[name] = slices.Clone(history[:cut+1])
		add(child, name+" only")
		add(parent, "not in "+name)
		branches = append(branches, child)
	}
	check := func(rt *Runtime) {
		t.Helper()
		list, err := rt.ListDurableConversations(ctx)
		if err != nil || len(list) != len(want) {
			t.Fatalf("conversations: %v (%v)", list, err)
		}
		seen := map[string]bool{}
		for _, c := range list {
			expected, ok := want[c.Title]
			if !ok || seen[c.Title] || c.CWD != "/work" || c.Project != "/project" || c.EntryCount != len(expected) {
				t.Fatalf("unexpected or duplicated conversation: %+v", c)
			}
			seen[c.Title] = true
			entries, err := rt.DurableConversationEntries(ctx, c.ID, 0)
			if err != nil || len(entries) != len(expected) {
				t.Fatalf("%s entries: %v (%v)", c.Title, entries, err)
			}
			var parent string
			for i, m := range expected {
				e := entries[i]
				if e.ParentID != parent || e.Text != m.text || e.Sender == nil || e.Sender.Person != m.person || e.Role != "user" {
					t.Fatalf("%s[%d]: %+v, want %+v after %s", c.Title, i, e, m, parent)
				}
				parent = e.ID
			}
		}
	}
	check(src)
	raw, err := src.ExportBackup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	opts := Options{Name: "restore", IsolatedRoot: t.TempDir(), CWD: t.TempDir(), DisableChord: true}
	for pass := range 2 {
		func() {
			rt, err := Start(ctx, opts)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := rt.Close(context.Background()); err != nil {
					t.Error(err)
				}
			}()
			if pass == 1 {
				check(rt)
			}
			res, err := rt.ImportBackup(ctx, raw)
			if err != nil || res.Kept != pass*len(want) || res.Conversations != (1-pass)*len(want) {
				t.Fatalf("import %d: %+v (%v)", pass, res, err)
			}
			check(rt)
		}()
	}
}

func TestLongTranscriptExportRewindAndCompaction(t *testing.T) {
	ctx := t.Context()
	rt := startForBackup(t)
	c, err := rt.CreateDurableConversation(ctx, "long", "/work")
	if err != nil {
		t.Fatal(err)
	}
	const count = defaultDurableEntryLimit + 3
	var ids []string
	for i := range count {
		if i == 1 {
			if _, err := rt.RenameDurableConversation(ctx, c.ID, "renamed"); err != nil {
				t.Fatal(err)
			}
		}
		e, err := rt.AppendDurableMessage(ctx, c.ID, "user", fmt.Sprintf("message-%04d", i))
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, e.ID)
	}
	if _, err := rt.PinDurableConversation(ctx, c.ID, true); err != nil {
		t.Fatal(err)
	}
	latest, err := rt.DurableConversationEntries(ctx, c.ID, 1)
	if err != nil || len(latest) != 1 || latest[0].ID != ids[count-1] {
		t.Errorf("pinned chat latest entry = %v (%v)", latest, err)
	}
	raw, _, err := rt.ExportDurableConversation(ctx, c.ID, "json")
	var out struct{ Entries []DurableEntryView }
	if err != nil || json.Unmarshal(raw, &out) != nil || len(out.Entries) != count {
		t.Errorf("JSON export: %d entries, want %d (%v)", len(out.Entries), count, err)
	} else {
		var parent string
		for i, e := range out.Entries {
			if e.ID != ids[i] || e.ParentID != parent {
				t.Fatalf("export entry %d: %s after %s, want %s after %s", i, e.ID, e.ParentID, ids[i], parent)
			}
			parent = e.ID
		}
	}
	md, _, err := rt.ExportDurableConversation(ctx, c.ID, "md")
	markdown := string(md)
	if err != nil || strings.Count(markdown, "## User") != count || !strings.Contains(markdown, "message-0000") {
		t.Errorf("incomplete Markdown export (%v)", err)
	}
	for _, i := range []int{1, count - defaultDurableEntryLimit + 1} {
		fork, err := rt.RewindDurableConversation(ctx, c.ID, ids[i], "edited")
		if err != nil || fork.ForkEntryID != ids[i-1] || fork.EntryCount != i+1 {
			t.Errorf("rewind at %d: %+v (%v), want fork at %s", i, fork, err, ids[i-1])
			continue
		}
		if _, err := rt.RewindDurableConversation(ctx, fork.ID, ids[count-1], "hidden"); err == nil {
			t.Fatal("accepted an entry past the parent's fork cutoff")
		}
	}
	compacted, err := rt.CompactDurableConversation(ctx, c.ID, "")
	if err != nil || compacted.Text != fmt.Sprintf("Compacted %d conversation entries.", count) {
		t.Errorf("compaction count: %q (%v)", compacted.Text, err)
	}
}
