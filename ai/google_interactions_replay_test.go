// SPDX-License-Identifier: MIT

package ai

// Ports packages/ai/test/google-interactions-replay.test.ts.

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"testing"
)

func TestGoogleInteractionsHistoryReplay(t *testing.T) {
	model, ok := GoogleAIUltraModels().Get("gemini-4-hydrogen")
	if !ok || model == nil {
		t.Fatal("missing gemini-4-hydrogen in GoogleAIUltraModels")
	}

	assistant := func(api API, provider, modelID string) AssistantMessage {
		return AssistantMessage{
			API:      api,
			Provider: provider,
			Model:    modelID,
			Content: []AssistantContentBlock{
				ThinkingContent{Thinking: "Read the file first.", ThinkingSignature: "c2lnbmF0dXJl"},
				ToolCall{ID: "call_1", Name: "read_file", Arguments: map[string]any{"path": "a.py"}},
			},
			StopReason: StopReasonToolUse,
		}
	}

	history := func(prev AssistantMessage) []Message {
		return []Message{
			UserMessage{Content: UserText("Read a.py")},
			prev,
			ToolResultMessage{
				ToolCallID: "call_1",
				ToolName:   "read_file",
				Content:    []ToolResultMessageContent{TextContent{Text: "x = 1"}},
				IsError:    false,
			},
		}
	}

	sentSteps := func(t *testing.T, msgs []Message) []map[string]any {
		t.Helper()
		var body []byte
		client := &http.Client{
			Transport: FetchFunction(func(req *http.Request) (*http.Response, error) {
				body, _ = io.ReadAll(req.Body)
				return &http.Response{
					StatusCode: 500,
					Header:     http.Header{},
					Body:       io.NopCloser(bytes.NewBuffer(nil)),
				}, nil
			}),
		}
		stream, err := StreamGoogleInteractions(t.Context(), model, NormalizeContext(Context{Messages: msgs}), StreamOptions{
			Headers:    ProviderHeaders{"Authorization": new("Bearer token")},
			Fetch:      client,
			MaxRetries: new(0),
		})
		if err != nil {
			t.Fatalf("StreamGoogleInteractions: %v", err)
		}
		_ = stream.Result()
		var decoded struct {
			Input []map[string]any `json:"input"`
		}
		if err := json.Unmarshal(body, &decoded); err != nil {
			t.Fatalf("unmarshal body %q: %v", string(body), err)
		}
		return decoded.Input
	}

	t.Run("replays the model's own signed thought before its function call", func(t *testing.T) {
		steps := sentSteps(t, history(assistant(APIGoogleInteractions, model.ProviderMeta.ProviderID, model.ID)))
		if len(steps) < 3 {
			t.Fatalf("got %d steps: %#v", len(steps), steps)
		}
		want := []map[string]any{
			{
				"type":      "thought",
				"signature": "c2lnbmF0dXJl",
				"summary":   []any{map[string]any{"type": "text", "text": "Read the file first."}},
			},
			{
				"type":      "function_call",
				"id":        "call_1",
				"name":      "read_file",
				"arguments": map[string]any{"path": "a.py"},
			},
		}
		if !reflect.DeepEqual(steps[1:3], want) {
			t.Fatalf("steps[1:3] =\n%#v\nwant:\n%#v", steps[1:3], want)
		}
	})

	t.Run("marks function calls from another model with Google's skip sentinel", func(t *testing.T) {
		steps := sentSteps(t, history(assistant(APIAnthropicMessages, "anthropic", "claude-opus-5-5")))
		if len(steps) < 3 {
			t.Fatalf("got %d steps: %#v", len(steps), steps)
		}
		want := []map[string]any{
			{
				"type":      "thought",
				"signature": "skip_thought_signature_validator",
			},
			{
				"type":      "function_call",
				"id":        "call_1",
				"name":      "read_file",
				"arguments": map[string]any{"path": "a.py"},
			},
		}
		if !reflect.DeepEqual(steps[1:3], want) {
			t.Fatalf("steps[1:3] =\n%#v\nwant:\n%#v", steps[1:3], want)
		}
	})
}
