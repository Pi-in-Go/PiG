package harness

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/durable"
	"github.com/Pi-in-Go/PiG/durable/storage"
)

func TestOnRunEndHookAndAbortWithdrawn(t *testing.T) {
	t.Run("onRunEnd observes answered runs and can read entries via RunEndApi", func(t *testing.T) {
		setup := chatSetup(t)
		var mu sync.Mutex
		var ends []RunEnd
		var answerTexts []string
		done := make(chan struct{}, 4)
		if err := setup.Registry.Install(&durable.Extension{
			Name: "observer",
			Hooks: []durable.HookRegistration{
				Hook(GenerationTask, &GenerationHooks{
					OnRunEnd: func(ctx context.Context, end RunEnd, api RunEndApi) error {
						mu.Lock()
						ends = append(ends, end)
						mu.Unlock()
						if end.Answer != nil {
							entry, err := api.Entry(ctx, *end.Answer)
							if err != nil {
								return err
							}
							if entry != nil {
								mu.Lock()
								answerTexts = append(answerTexts, entry.Kind)
								mu.Unlock()
							}
						}
						done <- struct{}{}
						return nil
					},
				}),
			},
		}); err != nil {
			t.Fatal(err)
		}
		setup.Faux.SetResponses([]ai.FauxResponseStep{
			ai.FauxResponse{Content: []ai.FauxContentBlock{ai.FauxText("hello")}},
		})
		h, root := openChat(t, storage.NewMemoryStorage(), setup, openChatOptions{})
		defer closeHarness(t, h)
		h.Resume()

		settled := must(submitInput(t, root, "hi").Wait(testContext))
		if settled.Status != durable.SubmissionDone {
			t.Fatalf("settled = %+v", settled)
		}
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for onRunEnd")
		}
		mu.Lock()
		defer mu.Unlock()
		if len(ends) != 1 {
			t.Fatalf("ends = %+v", ends)
		}
		if ends[0].Kind != RunEndKindAnswered || ends[0].Reason != RunEndAnswer || ends[0].Answer == nil || settled.Answer == nil || *ends[0].Answer != *settled.Answer {
			t.Fatalf("end = %+v, want answered with %v", ends[0], settled.Answer)
		}
		if len(answerTexts) != 1 || answerTexts[0] != "pi.assistant" {
			t.Fatalf("answerTexts = %v", answerTexts)
		}
	})

	t.Run("Conversation.Abort returns withdrawn inputs in ID order excluding onAbort keep", func(t *testing.T) {
		setup := chatSetup(t)
		started := make(chan struct{})
		release := make(chan struct{})
		setup.Faux.SetResponses([]ai.FauxResponseStep{
			ai.FauxFactoryStep(func(ctx ai.TranscriptContext, options ai.StreamOptions, _ *ai.FauxProviderState, _ *ai.Model) (ai.AssistantMessage, error) {
				close(started)
				select {
				case <-release:
				case <-options.Signal.Done():
					return ai.AssistantMessage{StopReason: ai.StopReasonAborted}, nil
				}
				return ai.FauxResponse{Content: []ai.FauxContentBlock{ai.FauxText("done")}}.AssistantMessage(), nil
			}),
		})
		h, root := openChat(t, storage.NewMemoryStorage(), setup, openChatOptions{})
		defer closeHarness(t, h)
		h.Resume()

		_ = submitInput(t, root, "running")
		<-started

		q1 := must(root.Submit(testContext, durable.SubmissionDraft{
			Type:     durable.SubmissionTypeInput,
			Content:  ai.UserText("drop-1"),
			WhenBusy: durable.WhenBusyFollowUp,
		}))
		_ = must(root.Submit(testContext, durable.SubmissionDraft{
			Type:     durable.SubmissionTypeInput,
			Content:  ai.UserText("keep-me"),
			WhenBusy: durable.WhenBusyFollowUp,
			OnAbort:  durable.OnAbortKeep,
		}))
		q2 := must(root.Submit(testContext, durable.SubmissionDraft{
			Type:     durable.SubmissionTypeInput,
			Content:  ai.UserText("drop-2"),
			WhenBusy: durable.WhenBusyFollowUp,
		}))

		abortRes, err := root.AbortWithResult(testContext, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(abortRes.Withdrawn) != 2 {
			t.Fatalf("withdrawn = %+v, want 2 items", abortRes.Withdrawn)
		}
		if abortRes.Withdrawn[0].Id != q1.Id() || abortRes.Withdrawn[1].Id != q2.Id() {
			t.Fatalf("withdrawn IDs = [%d, %d], want [%d, %d]", abortRes.Withdrawn[0].Id, abortRes.Withdrawn[1].Id, q1.Id(), q2.Id())
		}
		if abortRes.Withdrawn[0].ConversationId != root.Id() {
			t.Fatalf("conversationId = %d, want %d", abortRes.Withdrawn[0].ConversationId, root.Id())
		}
	})
}

func TestNestedToolSubjectEvaluation(t *testing.T) {
	okTool := &durable.ToolRegistration{
		Name: "writer",
		Subject: func(args any, outcome *durable.ToolOutcome) (durable.JsonObject, error) {
			m := args.(map[string]any)
			obj := delta.JsonObjectOf("path", m["path"])
			if outcome != nil && outcome.HasStructuredOutput {
				obj.Set("out", outcome.StructuredOutput)
			}
			return obj, nil
		},
	}
	res := evalListedSubject(&intendedCall{tool: okTool, args: map[string]any{"path": "a.txt"}}, &durable.ToolOutcome{StructuredOutput: "ok", HasStructuredOutput: true})
	if res.dropped != nil || res.subject.Value("path") != "a.txt" || res.subject.Value("out") != "ok" {
		t.Fatalf("res = %+v", res)
	}

	failTool := &durable.ToolRegistration{
		Name: "broken",
		Subject: func(any, *durable.ToolOutcome) (durable.JsonObject, error) {
			return nil, errors.New("boom")
		},
	}
	dropped := evalListedSubject(&intendedCall{tool: failTool, args: map[string]any{}}, nil)
	if dropped.dropped == nil || dropped.dropped.Code != "subject_dropped" || !strings.Contains(dropped.dropped.Message, "boom") {
		t.Fatalf("dropped = %+v", dropped)
	}

	bigTool := &durable.ToolRegistration{
		Name: "huge",
		Subject: func(any, *durable.ToolOutcome) (durable.JsonObject, error) {
			return delta.JsonObjectOf("data", strings.Repeat("x", 1100)), nil
		},
	}
	tooBig := evalListedSubject(&intendedCall{tool: bigTool, args: map[string]any{}}, nil)
	if tooBig.dropped == nil || tooBig.dropped.Code != "subject_dropped" || !strings.Contains(tooBig.dropped.Message, "more than 1024") {
		t.Fatalf("tooBig = %+v", tooBig)
	}
}

// Pi: packages/durable/test/harness-run-end.test.ts:1006-1031; packages/durable/src/harness/types.ts:1297-1315 (RunEndApi).
func TestRunEndApiCompleteSurface(t *testing.T) {
	setup := chatSetup(t)
	setup.SetNow(func() float64 { return 1700000000000 })
	observe := observeRunEnds(t, setup)
	setup.Faux.SetResponses([]ai.FauxResponseStep{ai.FauxResponse{Content: []ai.FauxContentBlock{ai.FauxText("surface-ok")}}})
	h, root := openChat(t, storage.NewMemoryStorage(), setup)
	defer closeHarness(t, h)
	h.Resume()
	seed := must(durable.Commit(testContext, root, func(tx durable.Tx) (durable.EntryRecord, error) {
		if err := setNote(tx, root.Id(), "first"); err != nil {
			return durable.EntryRecord{}, err
		}
		return tx.AppendEntry(root.Id(), durable.EntryDraft{Kind: "message", Model: []ai.Message{user("seed")}})
	}))
	must(h.Commit(testContext, func(tx durable.Tx) (any, error) { return nil, setNote(tx, root.Id(), "second") }))
	observe(root, "check", func(ctx context.Context, end RunEnd, api RunEndApi) {
		id := api.ConversationId()
		if id != root.Id() || api.Now() != 1700000000000 {
			t.Fatalf("hook received conversation %d at %v", id, api.Now())
		}
		setup.SetNow(func() float64 { return 1700000005000 })
		if api.Now() != 1700000005000 || api.Models() == nil || api.Models().GetModel("faux", "faux-1") == nil || api.Models().GetModel("faux", "missing") != nil {
			t.Fatal("hook did not see the live clock and model registry")
		}
		answer := *end.Answer
		raw := must(api.Entry(ctx, answer))
		typed := must(RunEndEntry(ctx, api, durable.AssistantEntry, answer))
		if raw == nil || typed == nil || typed.Id != answer || raw.Id != answer || raw.ConversationId != id || raw.Kind != "pi.assistant" || typed.Kind != raw.Kind {
			t.Fatalf("answer %d: raw %+v, typed %+v", answer, raw, typed)
		}
		for _, messages := range [][]ai.Message{raw.Model, typed.Model} {
			if len(messages) == 0 {
				t.Fatal("answer has no model messages")
			}
			if text, ok := textOf(messages[0]); !ok || text != "surface-ok" {
				t.Fatalf("answer text %q", text)
			}
		}
		if must(RunEndEntry(ctx, api, durable.UserEntry, answer)) != nil || must(api.Entry(ctx, answer+1)) != nil || must(RunEndEntry(ctx, api, durable.AssistantEntry, answer+1)) != nil {
			t.Fatal("wrong-kind or missing entry returned a record")
		}
		page := must(api.Entries(ctx, durable.EntryQuery{}, 10, nil))
		if page.Next != nil || len(page.Items) != 3 || page.Items[0].Id != answer || page.Items[1].Kind != "pi.user" || page.Items[2].Id != seed.Id {
			t.Fatalf("default descending history: %+v", page)
		}
		bounds := durable.EntryQuery{MinEntryId: end.First, MaxEntryId: end.Last, Order: new(durable.ScanAscending)}
		run := must(api.Entries(ctx, bounds, 100, nil))
		if len(run.Items) != 2 || run.Items[0].Kind != "pi.user" || run.Items[1].Kind != "pi.assistant" || run.Next != nil {
			t.Fatalf("run history: %+v", run)
		}
		if live := must(durable.Snapshot(ctx, api, LiveDoc, id)); live == nil || live.Run != nil {
			t.Fatalf("ended run state: %+v", live)
		}
		usage := must(durable.Snapshot(ctx, api, UsageDoc, id))
		if usage == nil {
			t.Fatal("no usage for committed answer")
		}
		if _, ok := usage.Models["faux/faux-1"]; !ok {
			t.Fatalf("recorded usage: %+v", usage)
		}
		if got := must(api.SnapshotErased(ctx, UsageDoc, id)); got == nil || !got.Has("models") {
			t.Fatalf("usage document: %+v", got)
		}
		live := must(durable.Snapshot(ctx, api, noteDoc, id))
		then := must(durable.SnapshotAsOf(ctx, api, noteDoc, seed.Id, id))
		if live == nil || then == nil || live.Text != "second" || then.Text != "first" {
			t.Fatalf("current note %+v, historical note %+v", live, then)
		}
		if got := must(api.SnapshotAsOfErased(ctx, noteDoc, seed.Id, id)); got == nil || got.Value("text") != "first" {
			t.Fatalf("historical document: %+v", got)
		}
		agent := must(durable.SnapshotAsOf(ctx, api, AgentDoc, answer, id))
		if agent == nil || agent.Model == nil || agent.Model.Provider != "faux" || agent.Model.ModelId != "faux-1" {
			t.Fatalf("agent at answer: %+v", agent)
		}
		if got := must(api.SnapshotAsOfErased(ctx, AgentDoc, answer, id)); got == nil || !got.Has("model") {
			t.Fatalf("agent document: %+v", got)
		}
	})
}

func TestConversationHandleAbortAndAbortWithResult(t *testing.T) {
	setup := chatSetup(t)
	h, root := openChat(t, storage.NewMemoryStorage(), setup, openChatOptions{})
	defer closeHarness(t, h)

	child, err := h.CreateConversation(testContext, ConversationCreateOptions{
		Agent: &AgentChange{Model: SetTo(durable.ModelRef{Provider: "faux", ModelId: "faux-1"})},
	})
	if err != nil {
		t.Fatal(err)
	}

	var handleAbortErr error
	var handleAbortRes durable.ConversationAbortResult
	if err := setup.Registry.Install(&durable.Extension{
		Name: "abort-handle-ext",
		Tools: []*durable.ToolRegistration{{
			Name: "abort_child",
			Execute: func(ctx context.Context, _ any, api durable.ToolExecutionApi) (durable.ToolExecutionResult, error) {
				handle, err := api.Conversation(ctx, child.Id())
				if err != nil || handle == nil {
					return durable.ToolExecutionResult{}, errors.New("missing child handle")
				}
				handleAbortErr = handle.Abort(ctx, nil)
				handleAbortRes, err = handle.AbortWithResult(ctx, nil)
				if err != nil {
					return durable.ToolExecutionResult{}, err
				}
				return durable.ToolExecutionResult{
					Output: []ai.ToolResultMessageContent{ai.TextContent{Text: "aborted"}},
				}, nil
			},
		}},
	}); err != nil {
		t.Fatal(err)
	}

	setup.Faux.SetResponses([]ai.FauxResponseStep{
		ai.FauxResponse{Content: []ai.FauxContentBlock{ai.FauxToolCall("abort_child", map[string]any{}, nil)}},
		ai.FauxResponse{Content: []ai.FauxContentBlock{ai.FauxText("done")}},
	})
	h.Resume()

	settled := must(submitInput(t, root, "go").Wait(testContext))
	if settled.Status != durable.SubmissionDone {
		t.Fatalf("settled = %+v", settled)
	}
	if handleAbortErr != nil {
		t.Fatalf("ConversationHandle.Abort returned %v", handleAbortErr)
	}
	if len(handleAbortRes.Withdrawn) != 0 {
		t.Fatalf("ConversationHandle.AbortWithResult withdrawn = %+v, want empty", handleAbortRes.Withdrawn)
	}
	// Dual-mode Conversation.Abort(...) error remains intact alongside AbortWithResult.
	if err := root.Abort(testContext, nil); err != nil {
		t.Fatalf("Conversation.Abort returned %v", err)
	}
}
