package transcript

import (
	"reflect"
	"testing"
)

func TestStreamingSteps(t *testing.T) {
	msg := &AssistantMessage{
		Timestamp: 42,
		Content: []Part{
			{Type: "thinking", Thinking: "hmm"},
			{Type: "toolCall", ID: "c1", Name: "bash"},
		},
	}
	before := StreamingStepsOf(msg, false, nil)
	wantBefore := []StreamingStep{
		{Kind: StepThought, At: 42, Streaming: false},
		{Kind: StepCall, At: 42, ToolCall: "c1", Name: "bash"},
	}
	if !reflect.DeepEqual(before, wantBefore) {
		t.Fatalf("before = %+v, want %+v", before, wantBefore)
	}
	if StreamingID(before[0]) != "t:42" || StreamingID(before[1]) != "c1" {
		t.Fatalf("unexpected ids: %q %q", StreamingID(before[0]), StreamingID(before[1]))
	}
	if !SameStreamingSteps(before, wantBefore) {
		t.Fatalf("expected SameStreamingSteps true")
	}

	// Still streaming thought when last part is thinking
	thinkingLast := &AssistantMessage{
		Timestamp: 7,
		Content:   []Part{{Type: "thinking", Thinking: "plan"}},
	}
	gotThinking := StreamingStepsOf(thinkingLast, false, nil)
	if len(gotThinking) != 1 || !gotThinking[0].Streaming {
		t.Fatalf("expected streaming thought, got %+v", gotThinking)
	}

	// Once answer has text, calls go to after=true
	withText := &AssistantMessage{
		Timestamp: 9,
		Content: []Part{
			{Type: "thinking", Thinking: "plan"},
			{Type: "text", Text: "Looking."},
			{Type: "toolCall", ID: "c2", Name: "read"},
		},
	}
	if got := StreamingStepsOf(withText, false, nil); len(got) != 1 || got[0].Kind != StepThought {
		t.Fatalf("before text = %+v", got)
	}
	if got := StreamingStepsOf(withText, true, nil); len(got) != 1 || got[0].ToolCall != "c2" {
		t.Fatalf("after text = %+v", got)
	}
	if got := StreamingStepsOf(withText, true, map[float64]bool{9: true}); got != nil {
		t.Fatalf("expected nil once committed, got %+v", got)
	}
}
