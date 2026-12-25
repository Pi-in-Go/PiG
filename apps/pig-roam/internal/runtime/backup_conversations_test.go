// SPDX-License-Identifier: MIT

package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/ai"
)

func startForBackup(t *testing.T) *Runtime {
	t.Helper()
	iso := t.TempDir()
	rt, err := Start(context.Background(), Options{Name: "backup", IsolatedRoot: iso, CWD: t.TempDir(), DisableChord: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rt.Close(context.Background()) })
	return rt
}

// told gives everything a person sees of the conversations, without the ids, which a restore makes anew.
func told(t *testing.T, rt *Runtime) string {
	t.Helper()
	list, err := rt.ListDurableConversations(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, c := range list {
		entries, err := rt.DurableConversationEntries(context.Background(), c.ID, 5000)
		if err != nil {
			t.Fatal(err)
		}
		for i := range entries {
			entries[i].ID, entries[i].ParentID = "", ""
		}
		raw, _ := json.Marshal(entries)
		out = append(out, fmt.Sprintf("%s|%s|%v|%v|%d|%s", c.Title, c.CWD, c.Archived, c.Pinned, c.CreatedAt, raw))
	}
	return strings.Join(out, "\n")
}

func TestBackupHoldsEveryConversation(t *testing.T) {
	ctx := context.Background()
	from := startForBackup(t)
	must := func(_ any, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	a, err := from.CreateDurableConversation(ctx, "first", "/work")
	must(a, err)
	must(from.AppendDurableMessage(ctx, a.ID, "user", "question <&> \u00e9\U0001F437"))
	ms := int64(12)
	answer, err := from.AppendDurableAssistantTurn(ctx, a.ID, DurableAssistantTurn{Text: "answer", Thinking: "hm", Harness: "pig",
		Usage: &ai.Usage{Input: 7, Output: 2, CacheRead: 5, TotalTokens: 14, Cost: ai.UsageCost{Total: 0.5}},
		Spent: &ai.Usage{Input: 9, Output: 3, CacheRead: 5, TotalTokens: 17, Cost: ai.UsageCost{Total: 0.75}},
		Tools: []DurableToolCallView{{ID: "c", Name: "bash", Args: `{"command":"ls"}`, Result: "x", Status: "err", DurationMs: &ms}}})
	must(answer, err)
	if answer.Usage == nil || answer.Usage.TotalTokens != 14 || answer.Spent == nil || answer.Spent.Cost.Total != 0.75 {
		t.Fatalf("the answer lost what its requests measured: %+v", answer)
	}
	must(from.AppendDurableAssistantTurn(ctx, a.ID, DurableAssistantTurn{Text: "half", Stopped: true}))
	must(from.AppendDurableShellEntry(ctx, a.ID, "pwd", "/work", 0))
	must(from.CompactDurableConversation(ctx, a.ID, "summary"))
	must(from.PinDurableConversation(ctx, a.ID, true))
	fork, err := from.ForkDurableConversation(ctx, a.ID, answer.ID)
	must(fork, err)
	must(from.AppendDurableMessage(ctx, fork.ID, "user", "only in the fork"))
	must(from.ArchiveDurableConversation(ctx, fork.ID, true))
	long, err := from.CreateDurableConversation(ctx, "long", "")
	must(long, err)
	for i := range backupEntryPage + 30 {
		must(from.AppendDurableMessage(ctx, long.ID, "user", fmt.Sprint("m", i)))
	}
	gone, err := from.CreateDurableConversation(ctx, "deleted one", "")
	must(gone, err)
	must(nil, from.DeleteDurableConversation(ctx, gone.ID))

	raw, err := from.ExportBackup(ctx)
	must(raw, err)
	if strings.Contains(string(raw), "deleted one") {
		t.Fatal("the backup holds a deleted conversation")
	}

	to := startForBackup(t)
	res, err := to.ImportBackup(ctx, raw)
	must(res, err)
	if res.Conversations != 3 || res.Kept != 0 || res.Missing != 0 {
		t.Fatalf("restored %+v", res)
	}
	want := told(t, from)
	if got := told(t, to); got != want {
		t.Fatalf("restored\n%.1500s\nwant\n%.1500s", got, want)
	}

	// The same backup again, there and at home, and a backup of the restored instance: nothing doubles.
	again, err := to.ExportBackup(ctx)
	must(again, err)
	for name, step := range map[string]struct {
		rt  *Runtime
		raw []byte
	}{"twice": {to, raw}, "at home": {from, raw}, "a restored one at home": {from, again}} {
		res, err := step.rt.ImportBackup(ctx, step.raw)
		if err != nil || res.Conversations != 0 || res.Kept != 3 {
			t.Fatalf("%s: %+v (%v)", name, res, err)
		}
	}
	// A deleted conversation comes back.
	must(nil, from.DeleteDurableConversation(ctx, long.ID))
	if res, err := from.ImportBackup(ctx, raw); err != nil || res.Conversations != 1 {
		t.Fatalf("after a delete: %+v (%v)", res, err)
	}
}

func TestDamagedBackupChangesNothing(t *testing.T) {
	rt := startForBackup(t)
	for _, bad := range []string{
		`{"format":"pig-roam-backup/v1","providers":{"defaultModel":"x"},"conversations":[{"origin":"1@1","title":"ok","entries":[]},{"origin":"2@1","title":"t","entries":[{"kind":"message","model":[{"role":"nobody"}]}]}]}`,
		`{"format":"pig-roam-backup/v1","providers":{"defaultModel":"x"},"conversations":[{"title":"t"}]}`,
		`{"format":"pig-roam-backup/v1","providers":{"defaultModel":"x"},"conversations":[{"origin":"1@1","title":"ok","entries":[]}],"chordArchives":[{"kind":"","key":"k"}]}`,
		`{"format":"pig-roam-backup/v1","providers":{"defaultModel":"x"},"conversations":[{"origin":"1@1","title":"ok","entries":[]}],"chordArchives":[{"kind":"k","key":"k","archiveBase64":"%%"}]}`,
	} {
		if _, err := rt.ImportBackup(context.Background(), []byte(bad)); err == nil || !strings.Contains(err.Error(), "invalid") {
			t.Fatalf("error %v", err)
		}
		if told(t, rt) != "" || rt.GetProvidersConfig().DefaultModel == "x" {
			t.Fatal("a damaged backup was restored in part")
		}
	}
	res, err := rt.ImportBackup(context.Background(), []byte(`{"format":"pig-roam-backup/v1","durable":{"conversationCount":4}}`))
	if err != nil || res.Missing != 4 {
		t.Fatalf("a backup from before conversations were kept: %+v (%v)", res, err)
	}
}

func TestCloseSavesConversationsWhenTimeIsUp(t *testing.T) {
	rt := startForBackup(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := rt.Close(ctx); err != nil && strings.Contains(err.Error(), "durable") {
		t.Fatal(err)
	}
}

// The title and folder are the first entry of a conversation: a summary read from the newest entries alone lost them, and
// the agent of a long chat ran in another folder.
func TestLongConversationKeepsItsTitleAndFolder(t *testing.T) {
	ctx := context.Background()
	rt := startForBackup(t)
	c, err := rt.CreateDurableConversation(ctx, "a long talk", "/work")
	if err != nil {
		t.Fatal(err)
	}
	for i := range defaultDurableEntryLimit + 20 {
		if _, err := rt.AppendDurableMessage(ctx, c.ID, "user", fmt.Sprint("m", i)); err != nil {
			t.Fatal(err)
		}
	}
	check := func(title string) {
		t.Helper()
		list, err := rt.ListDurableConversations(ctx)
		if err != nil || len(list) != 1 || list[0].Title != title || list[0].EntryCount != defaultDurableEntryLimit+20 {
			t.Fatalf("%+v (%v)", list, err)
		}
		if got := rt.DurableConversationCWD(ctx, c.ID); got != "/work" {
			t.Fatalf("folder %q", got)
		}
	}
	check("a long talk")
	if _, err := rt.RenameDurableConversation(ctx, c.ID, "renamed"); err != nil {
		t.Fatal(err)
	}
	check("renamed")
	rt.facts = nil // as after a restart
	check("renamed")
}

// A fork of a restored conversation holds its parent's mark. Its backup restores both once, and either one again when it
// was deleted.
func TestBackupOfAForkOfARestoredConversation(t *testing.T) {
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	first := startForBackup(t)
	conv, err := first.CreateDurableConversation(ctx, "first", "/work")
	must(err)
	_, err = first.AppendDurableMessage(ctx, conv.ID, "user", "q")
	must(err)
	raw, err := first.ExportBackup(ctx)
	must(err)

	second := startForBackup(t)
	_, err = second.ImportBackup(ctx, raw)
	must(err)
	list, err := second.ListDurableConversations(ctx)
	must(err)
	at, err := second.AppendDurableMessage(ctx, list[0].ID, "user", "more")
	must(err)
	fork, err := second.ForkDurableConversation(ctx, list[0].ID, at.ID)
	must(err)
	_, err = second.AppendDurableMessage(ctx, fork.ID, "user", "only in the fork")
	must(err)
	raw, err = second.ExportBackup(ctx)
	must(err)

	third := startForBackup(t)
	for i, want := range []BackupImportResult{{Conversations: 2}, {Kept: 2}, {Kept: 2}} {
		got, err := third.ImportBackup(ctx, raw)
		must(err)
		if got.Conversations != want.Conversations || got.Kept != want.Kept {
			t.Fatalf("restore %d made %d and kept %d, want %d and %d", i+1, got.Conversations, got.Kept, want.Conversations, want.Kept)
		}
	}
	list, err = third.ListDurableConversations(ctx)
	must(err)
	if len(list) != 2 {
		t.Fatalf("%d conversations after three restores, want 2", len(list))
	}
	for _, each := range list {
		before := told(t, third)
		must(third.DeleteDurableConversation(ctx, each.ID))
		got, err := third.ImportBackup(ctx, raw)
		must(err)
		if got.Conversations != 1 || got.Kept != 1 {
			t.Fatalf("after deleting %s: made %d, kept %d", each.ID, got.Conversations, got.Kept)
		}
		if now := told(t, third); len(now) != len(before) {
			t.Fatalf("the deleted conversation did not come back:\n%s\nwant\n%s", now, before)
		}
	}
}

func TestImportBackupFailsOnInactiveChordAndRestoresProvidersOnFailure(t *testing.T) {
	ctx := context.Background()
	rt := startForBackup(t) // DisableChord: true

	// Seed initial providers config.
	if _, err := rt.UpdateProvidersConfig(ProvidersConfig{DefaultModel: "keep-me"}); err != nil {
		t.Fatalf("seed providers: %v", err)
	}

	// Bundle with ChordArchives must error clearly when Chord is inactive (not silently succeed).
	withChord := `{"format":"pig-roam-backup/v1","providers":{"defaultModel":"clobber"},"chordArchives":[{"kind":"session","key":"s1","archiveBase64":"dGVzdA=="}]}`
	if res, err := rt.ImportBackup(ctx, []byte(withChord)); err == nil || res.OK || !strings.Contains(err.Error(), "chord") {
		t.Fatalf("expected chord inactive error, got res=%+v err=%v", res, err)
	}
	if got := rt.GetProvidersConfig().DefaultModel; got != "keep-me" {
		t.Fatalf("providers.json was overwritten on inactive chord error: got %q", got)
	}

	// Mid-import failure (e.g. durable inactive) must restore providers.json to pre-import snapshot.
	rt.mu.Lock()
	rt.durableActive = false
	rt.mu.Unlock()
	midFail := `{"format":"pig-roam-backup/v1","providers":{"defaultModel":"clobber"},"conversations":[{"origin":"1@1","title":"t","entries":[]}]}`
	if _, err := rt.ImportBackup(ctx, []byte(midFail)); err == nil {
		t.Fatal("expected error when durable storage inactive during conversation import")
	}
	if got := rt.GetProvidersConfig().DefaultModel; got != "keep-me" {
		t.Fatalf("providers.json was not restored after mid-import failure: got %q", got)
	}
}
