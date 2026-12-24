package runtime

import (
	"context"
	"encoding/json"
	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/durable"
	dh "github.com/Pi-in-Go/PiG/durable/harness"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
	"time"
)

func TestRuntimeDurableHistoryForkAndRecovery(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	opts := Options{DataDir: filepath.Join(t.TempDir(), "instance"), DisableChord: true}
	rt, err := Start(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer closeCancel()
		if err := rt.Close(closeCtx); err != nil {
			t.Error(err)
		}
	})
	h := rt.DurableHarness()
	root, err := h.Root(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	entry, err := durable.Commit(ctx, root, func(tx durable.Tx) (durable.EntryRecord, error) {
		return tx.AppendEntry(root.Id(), durable.EntryDraft{Kind: "message", Model: []ai.Message{ai.UserMessage{Content: ai.UserText("persist me")}}})
	})
	if err != nil {
		t.Fatal(err)
	}
	branch, err := root.Fork(ctx, entry.Id, dh.ConversationCreateOptions{Ownership: durable.ConversationOwnership{Kind: durable.ConversationOwnerless}})
	if err != nil {
		t.Fatal(err)
	}
	type checkpoint struct {
		Phase string `json:"phase"`
	}
	task := durable.DefineTask(durable.TaskDefinition[string, checkpoint, string, any]{
		Name: "test.pig-roam.recovery", Version: 1,
		Initial: func(string) checkpoint { return checkpoint{Phase: "run"} },
		Phases: map[string]durable.PhaseHandler[string, checkpoint, string, any]{
			"run": func(ctx context.Context, record durable.RunningTask[string, checkpoint, string], runtime durable.TaskRuntime[string, checkpoint, string, any]) error {
				return runtime.Commit(ctx, func(durable.Tx, durable.RunningTask[string, checkpoint, string]) (*durable.NextTaskState[checkpoint, string], error) {
					return &durable.NextTaskState[checkpoint, string]{Status: durable.TaskTerminal, Outcome: &durable.TaskOutcome[string]{Status: durable.OutcomeCompleted, Result: &record.Input}}, nil
				})
			},
		},
	})
	taskID, err := durable.Commit(ctx, root, func(tx durable.Tx) (durable.TaskId, error) {
		return durable.CreateTask(tx, task, "recovered", durable.TaskOptions{Ownership: durable.TaskOwnership{Kind: durable.TaskOwnedByConversation}})
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.Close(ctx); err != nil {
		t.Fatal(err)
	}
	registry := dh.CreateRegistry()
	if err := registry.Install(&durable.Extension{Name: "test.recovery", Tasks: []durable.AnyTask{task.Erased()}}); err != nil {
		t.Fatal(err)
	}
	opts.Harness.Registry = registry
	rt, err = Start(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	h = rt.DurableHarness()
	// Startup Resume must run the persisted task without a progress-enabling Wait call.
	for {
		record, err := h.GetTask(ctx, taskID)
		if err != nil {
			t.Fatal(err)
		}
		if record != nil && record.State.Status == durable.TaskTerminal {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("startup did not resume pending task")
		case <-time.After(10 * time.Millisecond):
		}
	}
	for _, id := range []durable.ConversationId{root.Id(), branch.Id()} {
		conversation, err := h.Conversation(ctx, id)
		if err != nil || conversation == nil {
			t.Fatalf("conversation %d: %v", id, err)
		}
		page, err := conversation.Entries(ctx, durable.EntryQuery{}, 10, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Items) != 1 || page.Items[0].Id != entry.Id {
			t.Fatalf("conversation %d lost fork history: %+v", id, page)
		}
	}
}

func TestRuntimeDurableOpsAndRestartPersistence(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	opts := Options{
		DataDir:      filepath.Join(t.TempDir(), "instance"),
		DisableChord: true,
	}
	rt, err := Start(ctx, opts)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}

	created, err := rt.CreateDurableConversation(ctx, "Sprint planning", t.TempDir())
	if err != nil {
		t.Fatalf("CreateDurableConversation: %v", err)
	}
	if created.ID == "" || created.Title != "Sprint planning" {
		t.Fatalf("unexpected created conversation: %+v", created)
	}

	u1, err := rt.AppendDurableMessage(ctx, created.ID, "user", "Design the durable worker API")
	if err != nil {
		t.Fatalf("AppendDurableMessage user: %v", err)
	}
	if u1.Role != "user" || u1.Text != "Design the durable worker API" || u1.ID == "" {
		t.Fatalf("unexpected user entry: %+v", u1)
	}

	a1, err := rt.AppendDurableMessage(ctx, created.ID, "assistant", "Let's expose /api/durable/conversations and /fork.")
	if err != nil {
		t.Fatalf("AppendDurableMessage assistant: %v", err)
	}
	if a1.Role != "assistant" || a1.Text != "Let's expose /api/durable/conversations and /fork." {
		t.Fatalf("unexpected assistant entry: %+v", a1)
	}

	// Fork at the first user entry so the branch inherits only u1 (not a1).
	forked, err := rt.ForkDurableConversation(ctx, created.ID, u1.ID)
	if err != nil {
		t.Fatalf("ForkDurableConversation: %v", err)
	}
	if forked.ID == "" || forked.ID == created.ID {
		t.Fatalf("expected distinct fork ID, got %+v", forked)
	}
	if forked.ParentID != created.ID || forked.ForkEntryID != u1.ID {
		t.Fatalf("expected parentId=%s forkEntryId=%s, got %+v", created.ID, u1.ID, forked)
	}

	// Add a divergent reply on the fork.
	if _, err := rt.AppendDurableMessage(ctx, forked.ID, "assistant", "Alternative fork reply"); err != nil {
		t.Fatalf("AppendDurableMessage on fork: %v", err)
	}

	convs, err := rt.ListDurableConversations(ctx)
	if err != nil {
		t.Fatalf("ListDurableConversations: %v", err)
	}
	if len(convs) < 2 {
		t.Fatalf("expected at least 2 durable conversations, got %d: %+v", len(convs), convs)
	}

	// Restart the runtime against the same DataDir and verify full persistence.
	if err := rt.Close(ctx); err != nil {
		t.Fatalf("Close: %v", err)
	}
	rt2, err := Start(ctx, opts)
	if err != nil {
		t.Fatalf("Restart: %v", err)
	}
	t.Cleanup(func() {
		_ = rt2.Close(context.Background())
	})

	reloadedConvs, err := rt2.ListDurableConversations(ctx)
	if err != nil {
		t.Fatalf("ListDurableConversations after restart: %v", err)
	}
	var foundOrig, foundFork *DurableConversationSummary
	for i := range reloadedConvs {
		c := &reloadedConvs[i]
		if c.ID == created.ID {
			foundOrig = c
		}
		if c.ID == forked.ID {
			foundFork = c
		}
	}
	if foundOrig == nil || foundFork == nil {
		t.Fatalf("expected both conversations after restart, got %+v", reloadedConvs)
	}
	if foundFork.ParentID != created.ID || foundFork.ForkEntryID != u1.ID {
		t.Fatalf("fork ancestry lost after restart: %+v", foundFork)
	}

	origEntries, err := rt2.DurableConversationEntries(ctx, created.ID, 50)
	if err != nil {
		t.Fatalf("DurableConversationEntries orig: %v", err)
	}
	if len(origEntries) != 2 || origEntries[0].ID != u1.ID || origEntries[1].ID != a1.ID {
		t.Fatalf("unexpected orig entries after restart: %+v", origEntries)
	}

	forkEntries, err := rt2.DurableConversationEntries(ctx, forked.ID, 50)
	if err != nil {
		t.Fatalf("DurableConversationEntries fork: %v", err)
	}
	if len(forkEntries) != 2 || forkEntries[0].ID != u1.ID || forkEntries[1].Text != "Alternative fork reply" {
		t.Fatalf("unexpected fork entries after restart: %+v", forkEntries)
	}
}

func TestDurableConversationRenameDeleteAndExport(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	opts := Options{
		DataDir:      filepath.Join(t.TempDir(), "instance"),
		DisableChord: true,
	}
	rt, err := Start(ctx, opts)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		_ = rt.Close(context.Background())
	})

	conv, err := rt.CreateDurableConversation(ctx, "Initial Title", t.TempDir())
	if err != nil {
		t.Fatalf("CreateDurableConversation: %v", err)
	}
	if _, err := rt.AppendDurableMessage(ctx, conv.ID, "user", "Hello world"); err != nil {
		t.Fatalf("AppendDurableMessage user: %v", err)
	}
	if _, err := rt.AppendDurableMessage(ctx, conv.ID, "assistant", "Hi there"); err != nil {
		t.Fatalf("AppendDurableMessage assistant: %v", err)
	}

	renamed, err := rt.RenameDurableConversation(ctx, conv.ID, "Renamed Title")
	if err != nil {
		t.Fatalf("RenameDurableConversation: %v", err)
	}
	if renamed.Title != "Renamed Title" {
		t.Fatalf("expected title Renamed Title, got %q", renamed.Title)
	}

	mdBytes, mdType, err := rt.ExportDurableConversation(ctx, conv.ID, "md")
	if err != nil {
		t.Fatalf("ExportDurableConversation md: %v", err)
	}
	if !strings.HasPrefix(mdType, "text/markdown") {
		t.Fatalf("unexpected md content-type: %q", mdType)
	}
	mdText := string(mdBytes)
	if !strings.Contains(mdText, "# Renamed Title") || !strings.Contains(mdText, "Hello world") || !strings.Contains(mdText, "Hi there") {
		t.Fatalf("unexpected markdown export:\n%s", mdText)
	}

	jsonBytes, jsonType, err := rt.ExportDurableConversation(ctx, conv.ID, "json")
	if err != nil {
		t.Fatalf("ExportDurableConversation json: %v", err)
	}
	if !strings.HasPrefix(jsonType, "application/json") {
		t.Fatalf("unexpected json content-type: %q", jsonType)
	}
	var exported struct {
		Conversation DurableConversationSummary `json:"conversation"`
		Entries      []DurableEntryView         `json:"entries"`
	}
	if err := json.Unmarshal(jsonBytes, &exported); err != nil {
		t.Fatalf("decode json export: %v", err)
	}
	if exported.Conversation.Title != "Renamed Title" || len(exported.Entries) != 2 {
		t.Fatalf("unexpected json export payload: %+v", exported)
	}

	if err := rt.DeleteDurableConversation(ctx, conv.ID); err != nil {
		t.Fatalf("DeleteDurableConversation: %v", err)
	}
	convs, err := rt.ListDurableConversations(ctx)
	if err != nil {
		t.Fatalf("ListDurableConversations: %v", err)
	}
	for _, c := range convs {
		if c.ID == conv.ID {
			t.Fatalf("deleted conversation %s still present in list", conv.ID)
		}
	}
	if _, _, err := rt.ExportDurableConversation(ctx, conv.ID, "md"); err == nil {
		t.Fatalf("expected export of deleted conversation to fail")
	}
}

func TestThingsCRUDAndPersistence(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	dataDir := filepath.Join(t.TempDir(), "instance")
	rt, err := Start(ctx, Options{DataDir: dataDir, DisableChord: true})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		_ = rt.Close(context.Background())
	})

	initial, err := rt.ListThings()
	if err != nil {
		t.Fatalf("ListThings: %v", err)
	}
	// 5 default workspace surfaces + 11 things seeded in Global (TestGlobalHoldsItsSeededThings names them).
	if len(initial) != 16 {
		t.Fatalf("expected 16 seeded things (5 defaults + 11 in Global), got %d", len(initial))
	}
	thingsDBPath := filepath.Join(dataDir, thingsDBFileName)
	if _, err := os.Stat(thingsDBPath); err != nil {
		t.Fatalf("expected things.db to be created: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, legacyThingsFile)); !os.IsNotExist(err) {
		t.Fatalf("expected flat things.json not to be created on fresh start, got err=%v", err)
	}

	created, err := rt.CreateThing(WorkspaceThing{
		Name:        "Runbook",
		Kind:        "docs.runbook",
		Route:       "notes",
		Description: "Incident response notes",
		Pinned:      true,
	})
	if err != nil {
		t.Fatalf("CreateThing: %v", err)
	}
	if created.ID == "" || created.Name != "Runbook" || !created.Pinned {
		t.Fatalf("unexpected created thing: %+v", created)
	}

	newName := "Ops Runbook"
	unpin := false
	updated, err := rt.UpdateThing(created.ID, ThingPatch{
		Name:   &newName,
		Pinned: &unpin,
	})
	if err != nil {
		t.Fatalf("UpdateThing: %v", err)
	}
	if updated.Name != "Ops Runbook" || updated.Pinned {
		t.Fatalf("unexpected updated thing: %+v", updated)
	}

	if err := rt.DeleteThing(created.ID); err != nil {
		t.Fatalf("DeleteThing: %v", err)
	}
	afterDelete, err := rt.ListThings()
	if err != nil {
		t.Fatalf("ListThings after delete: %v", err)
	}
	if len(afterDelete) != 16 {
		t.Fatalf("expected 16 things after delete, got %d", len(afterDelete))
	}
}

func TestToolsPolicyPersistence(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	dataDir := filepath.Join(t.TempDir(), "instance")
	rt, err := Start(ctx, Options{DataDir: dataDir, DisableChord: true})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		_ = rt.Close(context.Background())
	})

	def := rt.GetToolsPolicy()
	if !def.Read || !def.Write || !def.Edit || !def.Bash || !def.MCP {
		t.Fatalf("expected all tools enabled by default, got %+v", def)
	}

	updated, err := rt.UpdateToolsPolicy(ToolsPolicy{
		Read:  true,
		Write: true,
		Edit:  true,
		Bash:  false,
		MCP:   false,
	})
	if err != nil {
		t.Fatalf("UpdateToolsPolicy: %v", err)
	}
	if updated.Bash || updated.MCP || !updated.Read {
		t.Fatalf("unexpected updated tools policy: %+v", updated)
	}

	policyPath := filepath.Join(dataDir, toolsPolicyFileName)
	info, err := os.Stat(policyPath)
	if err != nil {
		t.Fatalf("expected tools_policy.json to exist: %v", err)
	}
	if goruntime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("expected tools_policy.json mode 0600, got %o", info.Mode().Perm())
	}

	got := rt.GetToolsPolicy()
	if got != updated {
		t.Fatalf("GetToolsPolicy() = %+v, want %+v", got, updated)
	}
}
