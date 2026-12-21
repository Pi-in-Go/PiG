package transcript

// The streaming answer's steps, before it is committed (apps/p4/plugins/transcript/streaming-steps.ts):
// its thinking (one thought, streaming while its last part is thinking) and its calls whose arguments still stream.

// StreamingStep is a step of the streaming answer: its thinking, or a call whose arguments still stream.
type StreamingStep struct {
	Kind      string // "thought" | "call"
	At        float64
	Streaming bool   // thought
	ToolCall  string // call
	Name      string // call
}

// StreamingStepsOf computes `answer`'s steps on the requested side (`after`) of its text, returning nil once
// `answer.Timestamp` is present in `committedAt` (streaming-steps.ts streamingStepsOf).
func StreamingStepsOf(answer *AssistantMessage, after bool, committedAt map[float64]bool) []StreamingStep {
	if answer == nil || committedAt[answer.Timestamp] {
		return nil
	}
	parts := StreamingPartsOf(answer)
	var steps []StreamingStep
	at := answer.Timestamp
	if !after && parts.Thinking {
		streaming := len(answer.Content) > 0 && answer.Content[len(answer.Content)-1].Type == "thinking"
		steps = append(steps, StreamingStep{Kind: StepThought, At: at, Streaming: streaming})
	}
	if parts.Text == after {
		for _, part := range answer.Content {
			if part.Type == "toolCall" {
				steps = append(steps, StreamingStep{Kind: StepCall, At: at, ToolCall: part.ID, Name: part.Name})
			}
		}
	}
	return steps
}

// StreamingID returns a streaming step's id, matching its committed `StepID`.
func StreamingID(step StreamingStep) string {
	if step.Kind == StepThought {
		return ThoughtID(step.At)
	}
	return step.ToolCall
}

// SameStreamingStep reports whether two streaming steps draw identically, field by field.
func SameStreamingStep(one, other StreamingStep) bool {
	if one.Kind == StepThought {
		return other.Kind == StepThought && one.At == other.At && one.Streaming == other.Streaming
	}
	return other.Kind == StepCall && one.At == other.At && one.ToolCall == other.ToolCall && one.Name == other.Name
}

// SameStreamingSteps reports whether two slices of streaming steps are identical.
func SameStreamingSteps(one, other []StreamingStep) bool {
	if len(one) != len(other) {
		return false
	}
	for i := range one {
		if !SameStreamingStep(one[i], other[i]) {
			return false
		}
	}
	return true
}
