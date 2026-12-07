package agent

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/MichaelKinsy/PiG/ai"
)

func TestRunMaxTurnsCap_SetBeforeAndDuringRunAndClearedAtEnd(t *testing.T) {
	// 1) Set before run: 1-turn cap stops before second request and emits endReason "max_turns".
	prov := providerFromSeqs(
		toolCallSeq(struct{ id, name string }{"c1", "t"}),
		toolCallSeq(struct{ id, name string }{"c2", "t"}),
		textSeq("done"),
	)
	a := mustNewAgent(AgentOptions{
		Model: fakeTestModel(prov),
		Tools: []AgentTool{&fakeTool{name: "t", mode: ToolModeSequential, content: "ok"}},
	})
	var endReasons []string
	a.Subscribe(func(_ context.Context, ev AgentEvent) error {
		if end, ok := ev.(AgentEndEvent); ok {
			endReasons = append(endReasons, end.EndReason)
		}
		return nil
	})

	a.SetRunMaxTurns(1)
	if got := a.RunMaxTurns(); got != 1 {
		t.Fatalf("RunMaxTurns = %d, want 1", got)
	}
	_, err := a.Send(context.Background(), "go")
	if !errors.Is(err, ErrMaxTurnsReached) {
		t.Fatalf("Send err = %v, want ErrMaxTurnsReached", err)
	}
	if len(endReasons) != 1 || endReasons[0] != "max_turns" {
		t.Fatalf("endReasons = %v, want [max_turns]", endReasons)
	}
	if got := a.RunMaxTurns(); got != 0 {
		t.Fatalf("RunMaxTurns after run end = %d, want 0", got)
	}

	// 2) Next run is uncapped because the cap was cleared when the first run ended.
	prov2 := providerFromSeqs(
		toolCallSeq(struct{ id, name string }{"c1", "t"}),
		toolCallSeq(struct{ id, name string }{"c2", "t"}),
		textSeq("finished"),
	)
	a.SetModel(fakeTestModel(prov2))
	endReasons = nil
	msgs, err := a.Send(context.Background(), "go again")
	if err != nil {
		t.Fatalf("second Send: %v", err)
	}
	if last := msgs[len(msgs)-1]; last.Assistant == nil || panicTestAssistantText(last.Assistant) != "finished" {
		t.Fatalf("second run last = %+v, want finished", last)
	}
	if len(endReasons) != 1 || endReasons[0] != "" {
		t.Fatalf("second run endReasons = %v, want [\"\"]", endReasons)
	}

	// 3) Set during run (inside tool execution, before next provider request).
	prov3 := providerFromSeqs(
		toolCallSeq(struct{ id, name string }{"c1", "cap"}),
		textSeq("unreachable"),
	)
	var capAgent *Agent
	capTool := &hookedTool{
		fakeTool: fakeTool{name: "cap", mode: ToolModeSequential},
		fn: func() {
			capAgent.SetRunMaxTurns(1)
		},
	}
	capAgent = mustNewAgent(AgentOptions{
		Model: fakeTestModel(prov3),
		Tools: []AgentTool{capTool},
	})
	var midRunReason string
	capAgent.Subscribe(func(_ context.Context, ev AgentEvent) error {
		if end, ok := ev.(AgentEndEvent); ok {
			midRunReason = end.EndReason
		}
		return nil
	})
	_, err = capAgent.Send(context.Background(), "start")
	if !errors.Is(err, ErrMaxTurnsReached) {
		t.Fatalf("mid-run capped Send err = %v, want ErrMaxTurnsReached", err)
	}
	if midRunReason != "max_turns" {
		t.Fatalf("mid-run EndReason = %q, want max_turns", midRunReason)
	}
	if capAgent.RunMaxTurns() != 0 {
		t.Fatalf("RunMaxTurns after mid-run cap = %d, want 0", capAgent.RunMaxTurns())
	}
}

type hookedTool struct {
	fakeTool
	fn func()
}

func (h *hookedTool) Name() string          { return h.name }
func (h *hookedTool) Schema() ai.ToolSchema { return ai.ToolSchema{Name: h.name} }
func (h *hookedTool) Execute(context.Context, string, json.RawMessage, ToolUpdateCallback) (AgentToolResult, error) {
	if h.fn != nil {
		h.fn()
	}
	return AgentToolResult{Content: []ai.ToolResultMessageContent{ai.TextContent{Text: "ok"}}}, nil
}

func TestServiceTierReachesProviderStreamOptions(t *testing.T) {
	provider := &recordingProvider{seqs: [][]ai.AssistantMessageEvent{textSeq("one"), textSeq("two"), textSeq("three")}}
	a := mustNewAgent(AgentOptions{
		Model: &ai.Model{ID: "model", Provider: provider},
	})
	if got := a.ServiceTier(); got != "" {
		t.Fatalf("initial ServiceTier = %q, want empty", got)
	}
	a.SetServiceTier("priority")
	if got := a.ServiceTier(); got != "priority" {
		t.Fatalf("ServiceTier = %q, want priority", got)
	}
	if _, err := a.Send(context.Background(), "first"); err != nil {
		t.Fatalf("first Send: %v", err)
	}
	a.SetServiceTier("flex")
	if _, err := a.Send(context.Background(), "second"); err != nil {
		t.Fatalf("second Send: %v", err)
	}
	a.SetServiceTier("")
	if _, err := a.Send(context.Background(), "third"); err != nil {
		t.Fatalf("third Send: %v", err)
	}
	opts := provider.StreamOptions()
	want := []string{"priority", "flex", ""}
	if len(opts) != len(want) {
		t.Fatalf("stream options count = %d, want %d", len(opts), len(want))
	}
	for i := range want {
		if opts[i].ServiceTier != want[i] {
			t.Fatalf("opts[%d].ServiceTier = %q, want %q", i, opts[i].ServiceTier, want[i])
		}
	}
}

func TestPendingMessageQueueRemoveUserMessageAt(t *testing.T) {
	q := NewPendingMessageQueue(QueueModeAll)
	q.Enqueue(AgentMessage{User: &UserMessage{Role: RoleUser, Content: ai.UserText("u0")}})
	q.Enqueue(AgentMessage{Custom: map[string]any{"kind": "custom"}})
	q.Enqueue(AgentMessage{User: &UserMessage{Role: RoleUser, Content: ai.UserText("u1")}})
	q.Enqueue(AgentMessage{User: &UserMessage{Role: RoleUser, Content: ai.UserText("u2")}})

	if _, ok := q.RemoveUserMessageAt(-1); ok {
		t.Fatal("negative index should fail")
	}
	if _, ok := q.RemoveUserMessageAt(3); ok {
		t.Fatal("out-of-range index should fail")
	}
	removed, ok := q.RemoveUserMessageAt(1)
	if !ok || removed.User == nil || removed.User.Content != ai.UserText("u1") {
		t.Fatalf("removed = %+v, %v; want u1", removed, ok)
	}
	msgs := q.Messages()
	if len(msgs) != 3 || msgs[0].User.Content != ai.UserText("u0") || msgs[1].Custom == nil || msgs[2].User.Content != ai.UserText("u2") {
		t.Fatalf("remaining messages = %+v", msgs)
	}
}
