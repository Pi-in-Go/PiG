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

func TestRunEndApiCompleteSurface(t *testing.T) {
	setup := chatSetup(t)
	var nowMs float64 = 1700000000000
	var mu sync.Mutex
	var gotConvId durable.ConversationId
	var gotNow float64
	var gotHasModels bool
	var gotEntryKind string
	var gotTypedAssistant bool
	var gotMismatchedNil bool
	var gotEntriesCount int
	var gotSnapshotModels int
	var gotSnapshotAsOfOK bool
	var hookErr error
	done := make(chan struct{}, 2)

	setup.SetNow(func() float64 { return nowMs })
	if err := setup.Registry.Install(&durable.Extension{
		Name: "run-end-surface",
		Hooks: []durable.HookRegistration{
			Hook(GenerationTask, &GenerationHooks{
				OnRunEnd: func(ctx context.Context, end RunEnd, api RunEndApi) error {
					mu.Lock()
					defer mu.Unlock()
					defer func() { done <- struct{}{} }()
					gotConvId = api.ConversationId()
					gotNow = api.Now()
					gotHasModels = api.Models() != nil
					if end.Answer != nil {
						entry, err := api.Entry(ctx, *end.Answer)
						if err != nil {
							hookErr = err
							return err
						}
						if entry != nil {
							gotEntryKind = entry.Kind
						}
						typed, err := RunEndEntry(ctx, api, durable.AssistantEntry, *end.Answer)
						if err != nil {
							hookErr = err
							return err
						}
						gotTypedAssistant = typed != nil && typed.Kind == durable.AssistantEntry.Kind
						mismatch, err := RunEndEntry(ctx, api, durable.UserEntry, *end.Answer)
						if err != nil {
							hookErr = err
							return err
						}
						gotMismatchedNil = mismatch == nil
					}
					page, err := api.Entries(ctx, durable.EntryQuery{}, 10, durable.Cursor{})
					if err != nil {
						hookErr = err
						return err
					}
					gotEntriesCount = len(page.Items)
					usageSnap, err := durable.Snapshot(ctx, api, UsageDoc, api.ConversationId())
					if err != nil {
						hookErr = err
						return err
					}
					if usageSnap != nil {
						gotSnapshotModels = len(usageSnap.Models)
					}
					if _, err := api.SnapshotErased(ctx, UsageDoc, api.ConversationId()); err != nil {
						hookErr = err
						return err
					}
					if end.Answer != nil {
						if _, err := durable.SnapshotAsOf(ctx, api, AgentDoc, *end.Answer, api.ConversationId()); err != nil {
							hookErr = err
							return err
						}
						if _, err := api.SnapshotAsOfErased(ctx, AgentDoc, *end.Answer, api.ConversationId()); err != nil {
							hookErr = err
							return err
						}
						gotSnapshotAsOfOK = true
					}
					return nil
				},
			}),
		},
	}); err != nil {
		t.Fatal(err)
	}
	setup.Faux.SetResponses([]ai.FauxResponseStep{
		ai.FauxResponse{Content: []ai.FauxContentBlock{ai.FauxText("surface-ok")}},
	})
	h, root := openChat(t, storage.NewMemoryStorage(), setup, openChatOptions{})
	defer closeHarness(t, h)
	h.Resume()

	settled := must(submitInput(t, root, "check").Wait(testContext))
	if settled.Status != durable.SubmissionDone {
		t.Fatalf("settled = %+v", settled)
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for RunEndApi hook")
	}
	mu.Lock()
	defer mu.Unlock()
	if hookErr != nil {
		t.Fatalf("onRunEnd hook error: %v", hookErr)
	}
	if gotConvId != root.Id() {
		t.Fatalf("ConversationId = %d, want %d", gotConvId, root.Id())
	}
	if gotNow != nowMs {
		t.Fatalf("Now = %v, want %v", gotNow, nowMs)
	}
	if !gotHasModels {
		t.Fatal("Models() returned nil")
	}
	if gotEntryKind != "pi.assistant" || !gotTypedAssistant || !gotMismatchedNil {
		t.Fatalf("entry checks failed: kind=%q typed=%v mismatchNil=%v", gotEntryKind, gotTypedAssistant, gotMismatchedNil)
	}
	if gotEntriesCount < 2 {
		t.Fatalf("Entries count = %d, want >= 2", gotEntriesCount)
	}
	if gotSnapshotModels < 1 || !gotSnapshotAsOfOK {
		t.Fatalf("snapshot checks failed: usageModels=%d snapshotAsOfOK=%v", gotSnapshotModels, gotSnapshotAsOfOK)
	}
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
