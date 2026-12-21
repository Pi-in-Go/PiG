package subagents

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/durable"
	durableharness "github.com/Pi-in-Go/PiG/durable/harness"
	durablestorage "github.com/Pi-in-Go/PiG/durable/storage"
)

func TestOutcomeAndReportAuthor(t *testing.T) {
	ctx := context.Background()
	st := durablestorage.NewMemoryStorage()
	reg := durableharness.CreateRegistry()
	d, err := durableharness.OpenHarness(ctx, st, durableharness.HarnessOptions{Registry: reg})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = d.Close(context.Background()) }()

	root, err := d.Root(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}

	// Non-input submission rejected.
	_, err = durable.Commit(ctx, d, func(tx durable.Tx) (Outcome, error) {
		return OutcomeOf(tx, root.Id(), durable.SettledSubmissionRecord{
			Id:     1,
			Type:   durable.SubmissionTypeWrite,
			Status: durable.SubmissionDone,
		})
	})
	if err == nil {
		t.Fatal("expected error for non-input settled submission")
	}

	// Verbatim answer with leading/trailing spaces, empty closing text, and reply details.
	verbatimText := "  indented code\nnext  "
	verbatimAns, err := durable.Commit(ctx, d, func(tx durable.Tx) (durable.EntryId, error) {
		ent, err := tx.AppendEntry(root.Id(), durable.EntryDraft{
			Kind: durable.AssistantEntry.Kind,
			Model: []ai.Message{
				ai.FauxAssistantMessage(ai.FauxContentBlocks{ai.FauxText(verbatimText)}, ai.FauxAssistantMessageOptions{}),
			},
		})
		if err != nil {
			return 0, err
		}
		return ent.Id, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	outVerbatim, err := durable.Commit(ctx, d, func(tx durable.Tx) (Outcome, error) {
		ansID := verbatimAns
		return OutcomeOf(tx, root.Id(), durable.SettledSubmissionRecord{
			Id:     2,
			Type:   durable.SubmissionTypeInput,
			Status: durable.SubmissionDone,
			Answer: &ansID,
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	if outVerbatim.State != OutcomeAnswered || outVerbatim.Text != verbatimText || outVerbatim.HasReply {
		t.Fatalf("unexpected verbatim outcome: %+v", outVerbatim)
	}

	// Blank assistant text -> NoClosing.
	blankAns, err := durable.Commit(ctx, d, func(tx durable.Tx) (durable.EntryId, error) {
		ent, err := tx.AppendEntry(root.Id(), durable.EntryDraft{
			Kind: durable.AssistantEntry.Kind,
			Model: []ai.Message{
				ai.FauxAssistantMessage(ai.FauxContentBlocks{ai.FauxText("   \n\t ")}, ai.FauxAssistantMessageOptions{}),
			},
		})
		if err != nil {
			return 0, err
		}
		return ent.Id, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	outBlank, err := durable.Commit(ctx, d, func(tx durable.Tx) (Outcome, error) {
		ansID := blankAns
		return OutcomeOf(tx, root.Id(), durable.SettledSubmissionRecord{
			Id:     3,
			Type:   durable.SubmissionTypeInput,
			Status: durable.SubmissionDone,
			Answer: &ansID,
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	if outBlank.Text != NoClosing {
		t.Fatalf("blank answer text = %q, want %q", outBlank.Text, NoClosing)
	}

	// Answer with reply tool call and matching non-error ToolResultMessage details.
	replyAns, err := durable.Commit(ctx, d, func(tx durable.Tx) (durable.EntryId, error) {
		asst, err := tx.AppendEntry(root.Id(), durable.EntryDraft{
			Kind: durable.AssistantEntry.Kind,
			Model: []ai.Message{
				ai.FauxAssistantMessage(ai.FauxContentBlocks{
					ai.FauxToolCall(ReplyTool, map[string]any{"n": 3}, nil),
				}, ai.FauxAssistantMessageOptions{StopReason: "toolUse"}),
			},
		})
		if err != nil {
			return 0, err
		}
		if _, err := tx.AppendEntry(root.Id(), durable.EntryDraft{
			Kind: durable.ToolResultEntry.Kind,
			Model: []ai.Message{
				ai.ToolResultMessage{
					ToolCallID: "c1",
					ToolName:   ReplyTool,
					Content:    []ai.ToolResultMessageContent{ai.TextContent{Text: "Replied."}},
					Details:    map[string]any{"reply": map[string]any{"n": float64(3)}},
				},
			},
		}); err != nil {
			return 0, err
		}
		return asst.Id, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	outReply, err := durable.Commit(ctx, d, func(tx durable.Tx) (Outcome, error) {
		ansID := replyAns
		return OutcomeOf(tx, root.Id(), durable.SettledSubmissionRecord{
			Id:     4,
			Type:   durable.SubmissionTypeInput,
			Status: durable.SubmissionDone,
			Answer: &ansID,
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	if !outReply.HasReply || outReply.Text != NoClosing {
		t.Fatalf("unexpected reply outcome: %+v", outReply)
	}
	rawReply, _ := json.Marshal(outReply.Reply)
	if string(rawReply) != `{"n":3}` {
		t.Fatalf("Reply = %s, want {\"n\":3}", rawReply)
	}

	// Aborted -> stopped, model_error -> failed with detail, no_model -> LiveDoc.RunFailure.Detail.
	abortedReason := "aborted"
	stoppedOut := Ended(abortedReason, nil)
	if stoppedOut.State != OutcomeStopped || stoppedOut.Text != StoppedText {
		t.Fatalf("stoppedOut = %+v", stoppedOut)
	}

	detail := "401 unauthorized"
	failedOut := Ended("model_error", &detail)
	if failedOut.State != OutcomeFailed || failedOut.Text != "Failed: model_error. 401 unauthorized" {
		t.Fatalf("failedOut = %+v", failedOut)
	}

	noModelReason := "no_model"
	noModelOut, err := durable.Commit(ctx, d, func(tx durable.Tx) (Outcome, error) {
		draft, err := durable.TxDoc(tx, durableharness.LiveDoc, root.Id())
		if err != nil {
			return Outcome{}, err
		}
		if err := draft.Set("runFailure", map[string]any{
			"taskId": 9,
			"inputs": []any{float64(77)},
			"reason": "no_model",
			"detail": "missing model p/m",
		}); err != nil {
			return Outcome{}, err
		}
		return OutcomeOf(tx, root.Id(), durable.SettledSubmissionRecord{
			Id:     77,
			Type:   durable.SubmissionTypeInput,
			Status: durable.SubmissionUnanswered,
			Reason: &noModelReason,
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	if noModelOut.State != OutcomeFailed || noModelOut.Text != "Failed: no_model. missing model p/m" {
		t.Fatalf("noModelOut = %+v", noModelOut)
	}

	auth := ReportAuthor(3, "reviewer", outVerbatim)
	if auth.Kind != harness.InputAuthorSubagent || auth.Conversation != "3" || auth.Name != "reviewer" || auth.Outcome != harness.SubagentOutcomeAnswered {
		t.Fatalf("ReportAuthor = %+v", auth)
	}
}

// Ports apps/p4/plugins/subagents/test/worker.test.ts ("a carrier stored by an earlier version")
// and apps/p4/plugins/subagents/test/migration.test.ts.
func TestLegacyCarrierAndDeliveredDocMigration(t *testing.T) {
	author := InputAuthor{Kind: "conversation", Conversation: "1", Name: "main"}
	baseInput := map[string]any{
		"to":     3,
		"name":   "old",
		"text":   "Old task",
		"author": author,
		"first":  false,
		"steer":  true,
	}
	once := map[string]any{"reply": true}
	outcome := map[string]any{"state": "answered", "text": "Done."}
	target := map[string]any{"main": "1", "run": "a9"}

	v1Cases := []struct {
		from map[string]any
		want CarrierState
	}{
		{map[string]any{"phase": "setup"}, CarrierState{Phase: "setup"}},
		{map[string]any{"phase": "deliver"}, CarrierState{Phase: "deliver"}},
		{map[string]any{"phase": "settled", "attempt": 1, "joined": 7}, CarrierState{Phase: "v1settled", Attempt: 1, Joined: ptrSub(7)}},
		{map[string]any{"phase": "report", "outcome": outcome, "target": target}, CarrierState{Phase: "v1report", Outcome: &Outcome{State: OutcomeAnswered, Text: "Done."}, Target: &LegacyTarget{Main: "1", Run: "a9"}}},
		{map[string]any{"phase": "handed", "outcome": outcome, "target": target, "waiter": 12}, CarrierState{Phase: "v1handed", Outcome: &Outcome{State: OutcomeAnswered, Text: "Done."}, Target: &LegacyTarget{Main: "1", Run: "a9"}, Waiter: 12}},
	}
	for _, tc := range v1Cases {
		inJSON, _ := durable.ToJsonValue(baseInput)
		cpJSON, _ := durable.ToJsonValue(tc.from)
		gotIn, gotCP, err := MigrateCarrier(inJSON, cpJSON, 1)
		if err != nil {
			t.Fatalf("MigrateCarrier(%v): %v", tc.from["phase"], err)
		}
		if gotIn.To != 3 || gotIn.Name != "old" || gotIn.Text != "Old task" || gotIn.PlainRequest {
			t.Fatalf("unexpected migrated input: %+v", gotIn)
		}
		if gotCP.Phase != tc.want.Phase || gotCP.Attempt != tc.want.Attempt || gotCP.Waiter != tc.want.Waiter {
			t.Fatalf("phase %v: got %+v, want %+v", tc.from["phase"], gotCP, tc.want)
		}
	}

	// One-shot v1 cases.
	onceInput := map[string]any{
		"to":     3,
		"name":   "old",
		"text":   "Old task",
		"author": author,
		"first":  false,
		"once":   once,
	}
	for _, tc := range []struct {
		from      map[string]any
		wantPhase string
	}{
		{map[string]any{"phase": "deliver"}, "v1deliver"},
		{map[string]any{"phase": "settled", "attempt": 2}, "v1settled"},
		{map[string]any{"phase": "ask"}, "v1ask"},
	} {
		inJSON, _ := durable.ToJsonValue(onceInput)
		cpJSON, _ := durable.ToJsonValue(tc.from)
		_, gotCP, err := MigrateCarrier(inJSON, cpJSON, 1)
		if err != nil {
			t.Fatalf("MigrateCarrier once %v: %v", tc.from["phase"], err)
		}
		if gotCP.Phase != tc.wantPhase || gotCP.Once == nil || !gotCP.Once.Reply {
			t.Fatalf("once %v: got %+v", tc.from["phase"], gotCP)
		}
	}

	// v2 carrier migration & RequestOf.
	v2InJSON, _ := durable.ToJsonValue(map[string]any{
		"to":     3,
		"name":   "two",
		"text":   "Task",
		"author": author,
		"first":  true,
	})
	v2CPJSON, _ := durable.ToJsonValue(map[string]any{"phase": "settled"})
	gotV2In, gotV2CP, err := MigrateCarrier(v2InJSON, v2CPJSON, 2)
	if err != nil {
		t.Fatal(err)
	}
	if !gotV2In.PlainRequest || gotV2CP.Phase != "settled" || gotV2CP.Attempt != 1 {
		t.Fatalf("v2 migration = (%+v, %+v)", gotV2In, gotV2CP)
	}
	if got := RequestOf(5, true, 1); got != "subagent:5" {
		t.Fatalf("RequestOf(5, true, 1) = %q", got)
	}
	if got := RequestOf(5, false, 1); got != "subagent:5:1" {
		t.Fatalf("RequestOf(5, false, 1) = %q", got)
	}

	// DeliveredDoc v1 and v2 migration via reopen on durable storage.
	for _, tc := range []struct {
		version int
		stored  map[string]any
		want    Delivered
	}{
		{1, map[string]any{"delivered": 4, "stopped": 57}, Delivered{Answer: 4, Stops: 0}},
		{2, map[string]any{"delivered": 5, "stops": 2}, Delivered{Answer: 5, Stops: 2}},
	} {
		ctx := context.Background()
		st := durablestorage.NewMemoryStorage()
		oldReg := durableharness.CreateRegistry()
		oldHarness, err := durableharness.OpenHarness(ctx, st, durableharness.HarnessOptions{Registry: oldReg})
		if err != nil {
			t.Fatal(err)
		}
		oldDoc := durable.DefineDoc(durable.DocDefinition[map[string]any]{
			Kind:              DeliveredDoc.AnyDefinition().Kind,
			Version:           tc.version,
			DocumentSemantics: durable.NewLatestConversationSemantics(durable.ForkInitial).DocumentSemantics,
			Initial:           func() map[string]any { return map[string]any{"delivered": 0} },
			CheckpointWhenRaw: func(_ durable.JsonObject, _ []durable.Op, _ durable.CheckpointInfo) bool { return true },
		})
		root, err := oldHarness.Root(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := durable.Commit(ctx, oldHarness, func(tx durable.Tx) (struct{}, error) {
			d, err := durable.TxDoc(tx, oldDoc, root.Id())
			if err != nil {
				return struct{}{}, err
			}
			for k, v := range tc.stored {
				if err := d.Set(k, v); err != nil {
					return struct{}{}, err
				}
			}
			return struct{}{}, nil
		}); err != nil {
			t.Fatal(err)
		}
		_ = oldHarness.Close(ctx)
		st.Reopen()

		nextReg := durableharness.CreateRegistry()
		nextHarness, err := durableharness.OpenHarness(ctx, st, durableharness.HarnessOptions{Registry: nextReg})
		if err != nil {
			t.Fatal(err)
		}
		snap, err := durable.Snapshot(ctx, nextHarness, DeliveredDoc, root.Id())
		_ = nextHarness.Close(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if snap == nil || snap.Senders[MainSender] != tc.want {
			t.Fatalf("v%d migrated DeliveredDoc = %+v, want %+v", tc.version, snap, tc.want)
		}
	}
}

// Reopens a v1 carrier stopped at `report` (model missing at spawn) and
// verifies it reports to main without submitting to the child conversation.
func TestLegacyV1CarrierReportReopen(t *testing.T) {
	ctx := context.Background()
	st := durablestorage.NewMemoryStorage()

	type oldInput struct {
		To     durable.ConversationId `json:"to"`
		Name   string                 `json:"name"`
		Text   string                 `json:"text"`
		Author InputAuthor            `json:"author"`
		First  bool                   `json:"first"`
		At     map[string]any         `json:"at"`
	}
	never := func(_ context.Context, _ durable.RunningTask[oldInput, map[string]any, any], _ durable.TaskRuntime[oldInput, map[string]any, any, struct{}]) error {
		return nil
	}
	oldTask := durable.DefineTask(durable.TaskDefinition[oldInput, map[string]any, any, struct{}]{
		Name:    PluginID("reporter"),
		Version: 1,
		Initial: func(in oldInput) map[string]any { return in.At },
		Phases: map[string]durable.PhaseHandler[oldInput, map[string]any, any, struct{}]{
			"setup":   never,
			"deliver": never,
			"settled": never,
			"ask":     never,
			"report":  never,
			"handed":  never,
		},
		Abort: never,
	})

	oldReg := durableharness.CreateRegistry()
	if err := oldReg.Install(&durable.Extension{
		Name:  "subagents-upgrade",
		Tasks: []durable.AnyTask{oldTask.Erased()},
	}); err != nil {
		t.Fatal(err)
	}
	oldHarness, err := durableharness.OpenHarness(ctx, st, durableharness.HarnessOptions{Registry: oldReg})
	if err != nil {
		t.Fatal(err)
	}
	root, err := oldHarness.Root(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	child, err := oldHarness.CreateConversation(ctx, durableharness.ConversationCreateOptions{
		Ownership: durable.ConversationOwnership{Kind: durable.ConversationOwnerless},
	})
	if err != nil {
		t.Fatal(err)
	}
	mainKey := harness.ConversationKeyOf(root.Id())
	taskID, err := durable.Commit(ctx, oldHarness, func(tx durable.Tx) (durable.TaskId, error) {
		return durable.CreateTask(tx, oldTask, oldInput{
			To:     child.Id(),
			Name:   "upgrade",
			Text:   "work exactly once",
			Author: InputAuthor{Kind: "conversation", Conversation: mainKey, Name: "main", Main: true},
			First:  true,
			At: map[string]any{
				"phase":   "report",
				"outcome": map[string]any{"state": "failed", "text": "Failed: the model missing of provider gone isn't available here; the task was not sent."},
				"target":  map[string]any{"main": string(mainKey), "run": "t1"},
			},
		}, durable.TaskOptions{
			Ownership:      durable.TaskOwnership{Kind: durable.TaskOwnedByConversation},
			ConversationId: ptrConv(root.Id()),
			Background:     true,
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = oldHarness.Close(ctx)
	st.Reopen()

	// Reopen with v3 Carrier.
	sources := SubagentSources{
		Settings: newStubWatchable(&SettingsState{
			Known: true,
			Main:  mainKey,
			Conversations: ConversationMap{
				harness.ConversationKeyOf(child.Id()): {Name: "upgrade"},
			},
		}),
		Harness: newStubWatchable[OpenHarness](&stubOpenHarness{readyErr: nil}),
		Given:   newStubWatchable[SessionObjects](nil),
	}
	nextReg := durableharness.CreateRegistry()
	carrierTask := NewCarrierTask(sources, nil)
	if err := nextReg.Install(&durable.Extension{
		Name:  "subagents-upgrade",
		Tasks: []durable.AnyTask{carrierTask.Erased()},
	}); err != nil {
		t.Fatal(err)
	}
	nextHarness, err := durableharness.OpenHarness(ctx, st, durableharness.HarnessOptions{Registry: nextReg})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = nextHarness.Close(context.Background()) }()

	settled, err := nextHarness.WaitForTask(ctx, taskID)
	if err != nil {
		t.Fatal(err)
	}
	if settled.State.Outcome == nil || settled.State.Outcome.Status != durable.OutcomeCompleted {
		t.Fatalf("unexpected migrated task outcome: %+v", settled.State.Outcome)
	}
	nextChild, err := nextHarness.Conversation(ctx, child.Id())
	if err != nil {
		t.Fatal(err)
	}
	childEntries, err := nextChild.Entries(ctx, durable.EntryQuery{}, 50, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(childEntries.Items) != 0 {
		t.Fatalf("expected no child entries, got %d", len(childEntries.Items))
	}
	nextRoot, err := nextHarness.Root(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	rootEntries, err := nextRoot.Entries(ctx, durable.EntryQuery{}, 50, nil)
	if err != nil {
		t.Fatal(err)
	}
	rawRoot, _ := json.Marshal(rootEntries.Items)
	if !strings.Contains(string(rawRoot), "isn't available here; the task was not sent") {
		t.Fatalf("expected missing-model report in root entries, got %s", rawRoot)
	}
}

// Ports apps/p4/plugins/subagents/test/worker.test.ts ("orphans").
func TestEndOrphans(t *testing.T) {
	ctx := context.Background()
	st := durablestorage.NewMemoryStorage()
	reg := durableharness.CreateRegistry()
	sleeper := durable.DefineTask(durable.TaskDefinition[any, AnchorState, any, struct{}]{
		Name:    "test.sleeper",
		Version: 1,
		Initial: func(_ any) AnchorState { return AnchorState{Phase: "sleep"} },
		Phases: map[string]durable.PhaseHandler[any, AnchorState, any, struct{}]{
			"sleep": func(ctx context.Context, _ durable.RunningTask[any, AnchorState, any], rt durable.TaskRuntime[any, AnchorState, any, struct{}]) error {
				return rt.Commit(ctx, func(_ durable.Tx, _ durable.RunningTask[any, AnchorState, any]) (*durable.NextTaskState[AnchorState, any], error) {
					until := rt.Now() + 3_600_000
					cp := AnchorState{Phase: "sleep"}
					return &durable.NextTaskState[AnchorState, any]{
						Status:     durable.TaskSleeping,
						Until:      &until,
						Checkpoint: &cp,
					}, nil
				})
			},
		},
		Abort: func(ctx context.Context, _ durable.RunningTask[any, AnchorState, any], rt durable.TaskRuntime[any, AnchorState, any, struct{}]) error {
			return rt.Commit(ctx, func(_ durable.Tx, _ durable.RunningTask[any, AnchorState, any]) (*durable.NextTaskState[AnchorState, any], error) {
				return &durable.NextTaskState[AnchorState, any]{
					Status:  durable.TaskTerminal,
					Outcome: &durable.TaskOutcome[any]{Status: durable.OutcomeAborted},
				}, nil
			})
		},
	})
	if err := reg.Install(&durable.Extension{
		Name:  TasksExtensionName,
		Tasks: []durable.AnyTask{Anchor.Erased(), sleeper.Erased()},
	}); err != nil {
		t.Fatal(err)
	}
	d, err := durableharness.OpenHarness(ctx, st, durableharness.HarnessOptions{Registry: reg})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = d.Close(context.Background()) }()

	root, err := d.Root(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	type pair struct {
		orphanAnchor durable.TaskId
		namedAnchor  durable.TaskId
		namedConv    durable.ConversationId
	}
	ids, err := durable.Commit(ctx, d, func(tx durable.Tx) (pair, error) {
		rootID := root.Id()
		oAnchor, err := durable.CreateTask(tx, Anchor, nil, durable.TaskOptions{
			Ownership:      durable.TaskOwnership{Kind: durable.TaskOwnedByConversation},
			ConversationId: &rootID,
			Background:     true,
		})
		if err != nil {
			return pair{}, err
		}
		oConv, err := tx.CreateConversation(durable.CreateConversationOptions{
			Ownership: durable.ConversationOwnership{Kind: durable.ConversationOwnedByTask, TaskId: oAnchor},
		})
		if err != nil {
			return pair{}, err
		}
		if _, err := durable.CreateTask(tx, sleeper, nil, durable.TaskOptions{
			Ownership:      durable.TaskOwnership{Kind: durable.TaskOwnedByConversation},
			ConversationId: &oConv.Id,
		}); err != nil {
			return pair{}, err
		}

		nAnchor, err := durable.CreateTask(tx, Anchor, nil, durable.TaskOptions{
			Ownership:      durable.TaskOwnership{Kind: durable.TaskOwnedByConversation},
			ConversationId: &rootID,
			Background:     true,
		})
		if err != nil {
			return pair{}, err
		}
		nConv, err := tx.CreateConversation(durable.CreateConversationOptions{
			Ownership: durable.ConversationOwnership{Kind: durable.ConversationOwnedByTask, TaskId: nAnchor},
		})
		if err != nil {
			return pair{}, err
		}
		if _, err := durable.CreateTask(tx, sleeper, nil, durable.TaskOptions{
			Ownership:      durable.TaskOwnership{Kind: durable.TaskOwnedByConversation},
			ConversationId: &nConv.Id,
		}); err != nil {
			return pair{}, err
		}
		return pair{orphanAnchor: oAnchor, namedAnchor: nAnchor, namedConv: nConv.Id}, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// Resume so both anchors run to `completing` (held open by their sleeper tasks), then EndOrphans aborts only the orphan.
	d.Resume()
	for {
		oRec, err := d.GetTask(ctx, ids.orphanAnchor)
		if err != nil {
			t.Fatal(err)
		}
		nRec, err := d.GetTask(ctx, ids.namedAnchor)
		if err != nil {
			t.Fatal(err)
		}
		if oRec != nil && oRec.State.Status == durable.TaskCompleting && nRec != nil && nRec.State.Status == durable.TaskCompleting {
			break
		}
	}

	settings := &SettingsState{
		Known: true,
		Main:  harness.ConversationKeyOf(root.Id()),
		Conversations: ConversationMap{
			harness.ConversationKeyOf(ids.namedConv): {Name: "kept"},
		},
	}
	if err := EndOrphans(ctx, d, settings); err != nil {
		t.Fatal(err)
	}
	if _, err := d.WaitForTask(ctx, ids.orphanAnchor); err != nil {
		t.Fatal(err)
	}

	oRec, err := d.GetTask(ctx, ids.orphanAnchor)
	if err != nil {
		t.Fatal(err)
	}
	if oRec == nil || oRec.State.Status != durable.TaskTerminal {
		t.Fatalf("orphan anchor state = %+v, want terminal", oRec)
	}
	nRec, err := d.GetTask(ctx, ids.namedAnchor)
	if err != nil {
		t.Fatal(err)
	}
	if nRec == nil || nRec.State.Status == durable.TaskTerminal {
		t.Fatalf("named anchor should still be live, got %+v", nRec)
	}
}

func ptrSub(v int64) *durable.SubmissionId {
	id := durable.SubmissionId(v)
	return &id
}

func ptrConv(v durable.ConversationId) *durable.ConversationId {
	return &v
}

type stubOpenHarness struct {
	readyErr error
}

func (s *stubOpenHarness) Durable() durableharness.Harness { return nil }
func (s *stubOpenHarness) Closing() bool                   { return false }
func (s *stubOpenHarness) Ready(context.Context) error     { return s.readyErr }
func (s *stubOpenHarness) Location(context.Context, harness.ConversationKey) (*harness.Location, error) {
	return nil, nil
}
func (s *stubOpenHarness) Objects() SessionObjects { return nil }
