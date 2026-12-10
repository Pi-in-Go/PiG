// SPDX-License-Identifier: MIT

package ai

// Ports packages/ai/test/google-interactions.test.ts.

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func googleInteractionsFrame(t *testing.T, data map[string]any) string {
	t.Helper()
	b, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	return "event: " + data["event_type"].(string) + "\ndata: " + string(b) + "\n\n"
}

func TestGoogleInteractionsStream(t *testing.T) {
	model, ok := GoogleAIUltraModels().Get("gemini-4-hydrogen")
	if !ok || model == nil {
		t.Fatal("missing gemini-4-hydrogen in GoogleAIUltraModels")
	}
	transcript := NormalizeContext(Context{Messages: []Message{UserMessage{Content: UserText("Hi")}}})
	headers := ProviderHeaders{"Authorization": new("Bearer token")}

	t.Run("turns thought, text and function_call steps into one message", func(t *testing.T) {
		frames := []string{
			googleInteractionsFrame(t, map[string]any{"event_type": "step.start", "index": 0, "step": map[string]any{"type": "thought"}}),
			googleInteractionsFrame(t, map[string]any{
				"event_type": "step.delta",
				"index":      0,
				"delta":      map[string]any{"type": "thought_summary", "content": map[string]any{"type": "text", "text": "Need the file."}},
			}),
			googleInteractionsFrame(t, map[string]any{"event_type": "step.delta", "index": 0, "delta": map[string]any{"type": "thought_signature", "signature": "c2ln"}}),
			googleInteractionsFrame(t, map[string]any{"event_type": "step.stop", "index": 0}),
			googleInteractionsFrame(t, map[string]any{"event_type": "step.start", "index": 1, "step": map[string]any{"type": "model_output"}}),
			googleInteractionsFrame(t, map[string]any{"event_type": "step.delta", "index": 1, "delta": map[string]any{"type": "text", "text": "Reading it."}}),
			googleInteractionsFrame(t, map[string]any{"event_type": "step.stop", "index": 1}),
			googleInteractionsFrame(t, map[string]any{"event_type": "step.start", "index": 2, "step": map[string]any{"type": "function_call", "id": "call_1", "name": "read_file", "arguments": map[string]any{}}}),
			googleInteractionsFrame(t, map[string]any{"event_type": "step.delta", "index": 2, "delta": map[string]any{"type": "arguments_delta", "arguments": `{"path":`}}),
			googleInteractionsFrame(t, map[string]any{"event_type": "step.delta", "index": 2, "delta": map[string]any{"type": "arguments_delta", "arguments": `"a.py"}`}}),
			googleInteractionsFrame(t, map[string]any{"event_type": "step.stop", "index": 2}),
			googleInteractionsFrame(t, map[string]any{
				"event_type": "interaction.completed",
				"interaction": map[string]any{
					"status": "requires_action",
					"usage": map[string]any{
						"total_tokens":         184,
						"total_input_tokens":   114,
						"total_cached_tokens":  10,
						"total_output_tokens":  26,
						"total_thought_tokens": 44,
					},
				},
			}),
			"event: done\ndata: [DONE]\n\n",
		}
		client := &http.Client{
			Transport: FetchFunction(func(_ *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: 200,
					Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
					Body:       io.NopCloser(strings.NewReader(strings.Join(frames, ""))),
				}, nil
			}),
		}

		stream, err := StreamGoogleInteractions(t.Context(), model, transcript, StreamOptions{Headers: headers, Fetch: client})
		if err != nil {
			t.Fatalf("StreamGoogleInteractions: %v", err)
		}
		msg := stream.Result()
		if msg == nil {
			t.Fatal("Result returned nil")
		}
		if msg.StopReason != StopReasonToolUse {
			t.Fatalf("stopReason = %q, want toolUse (err: %s)", msg.StopReason, msg.ErrorMessage)
		}
		wantContent := []AssistantContentBlock{
			ThinkingContent{Thinking: "Need the file.", ThinkingSignature: "c2ln"},
			TextContent{Text: "Reading it."},
			ToolCall{ID: "call_1", Name: "read_file", Arguments: map[string]any{"path": "a.py"}},
		}
		if !reflect.DeepEqual(msg.Content, wantContent) {
			t.Fatalf("content =\n%#v\nwant:\n%#v", msg.Content, wantContent)
		}
		if msg.Usage.Input != 104 || msg.Usage.CacheRead != 10 || msg.Usage.Output != 70 || msg.Usage.Reasoning == nil || *msg.Usage.Reasoning != 44 || msg.Usage.TotalTokens != 184 {
			t.Fatalf("usage = %+v", msg.Usage)
		}
	})

	t.Run("fails a stream that closes before interaction.completed", func(t *testing.T) {
		frames := []string{
			googleInteractionsFrame(t, map[string]any{"event_type": "step.start", "index": 0, "step": map[string]any{"type": "model_output"}}),
			googleInteractionsFrame(t, map[string]any{"event_type": "step.delta", "index": 0, "delta": map[string]any{"type": "text", "text": "Partial"}}),
		}
		client := &http.Client{
			Transport: FetchFunction(func(_ *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: 200,
					Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
					Body:       io.NopCloser(strings.NewReader(strings.Join(frames, ""))),
				}, nil
			}),
		}
		stream, err := StreamGoogleInteractions(t.Context(), model, transcript, StreamOptions{Headers: headers, Fetch: client, MaxRetries: new(0)})
		if err != nil {
			t.Fatalf("StreamGoogleInteractions: %v", err)
		}
		msg := stream.Result()
		if msg == nil {
			t.Fatal("Result returned nil")
		}
		if msg.StopReason != StopReasonError || !strings.Contains(msg.ErrorMessage, "Google stream ended before interaction.completed") {
			t.Fatalf("got stopReason=%q err=%q", msg.StopReason, msg.ErrorMessage)
		}
	})
}

func TestGoogleInteractionsRequest(t *testing.T) {
	model, ok := GoogleAIUltraModels().Get("gemini-4-hydrogen")
	if !ok || model == nil {
		t.Fatal("missing gemini-4-hydrogen in GoogleAIUltraModels")
	}
	var body map[string]any
	client := &http.Client{
		Transport: FetchFunction(func(req *http.Request) (*http.Response, error) {
			raw, _ := io.ReadAll(req.Body)
			_ = json.Unmarshal(raw, &body)
			return &http.Response{StatusCode: 500, Header: http.Header{}, Body: io.NopCloser(bytes.NewBuffer(nil))}, nil
		}),
	}
	tool := ToolSchema{
		Name:        "read_file",
		Description: "Read a file",
		Parameters:  map[string]any{"type": "object", "properties": map[string]any{"path": map[string]any{"type": "string"}}, "required": []string{"path"}},
	}
	transcript := NormalizeContext(Context{
		SystemPrompt: "Be brief.",
		Tools:        []ToolSchema{tool},
		Messages:     []Message{UserMessage{Content: UserText("Hi")}},
	})
	stream, err := StreamSimpleGoogleInteractions(t.Context(), model, transcript, StreamOptions{
		Headers:        ProviderHeaders{"Authorization": new("Bearer token")},
		Fetch:          client,
		Thinking:       ThinkingLevelMinimal,
		Temperature:    0.5,
		TemperatureSet: true,
		MaxRetries:     new(0),
	})
	if err != nil {
		t.Fatalf("StreamSimpleGoogleInteractions: %v", err)
	}
	_ = stream.Result()

	if body["model"] != "gemini-4-hydrogen" || body["store"] != false || body["stream"] != true || body["system_instruction"] != "Be brief." {
		t.Fatalf("unexpected request body: %#v", body)
	}
	genCfg, ok := body["generation_config"].(map[string]any)
	if !ok {
		t.Fatalf("missing generation_config: %#v", body)
	}
	if genCfg["thinking_level"] != "low" || genCfg["thinking_summaries"] != "auto" {
		t.Fatalf("generation_config = %#v", genCfg)
	}
	if _, hasTemp := genCfg["temperature"]; hasTemp {
		t.Fatalf("generation_config must not include temperature: %#v", genCfg)
	}
}

func TestGoogleInteractionsRequestTimeout(t *testing.T) {
	model, ok := GoogleAIUltraModels().Get("gemini-4-hydrogen")
	if !ok || model == nil {
		t.Fatal("missing gemini-4-hydrogen in GoogleAIUltraModels")
	}
	transcript := NormalizeContext(Context{Messages: []Message{UserMessage{Content: UserText("Hi")}}})
	headers := ProviderHeaders{"Authorization": new("Bearer token")}

	t.Run("covers only the wait for the response headers, not a long stream", func(t *testing.T) {
		pr, pw := io.Pipe()
		go func() {
			defer func() { _ = pw.Close() }()
			_, _ = io.WriteString(pw, googleInteractionsFrame(t, map[string]any{"event_type": "step.start", "index": 0, "step": map[string]any{"type": "model_output"}}))
			time.Sleep(100 * time.Millisecond)
			_, _ = io.WriteString(pw, googleInteractionsFrame(t, map[string]any{"event_type": "step.delta", "index": 0, "delta": map[string]any{"type": "text", "text": "Hello"}}))
			_, _ = io.WriteString(pw, googleInteractionsFrame(t, map[string]any{"event_type": "step.stop", "index": 0}))
			_, _ = io.WriteString(pw, googleInteractionsFrame(t, map[string]any{"event_type": "interaction.completed", "interaction": map[string]any{"status": "completed"}}))
		}()
		client := &http.Client{
			Transport: FetchFunction(func(_ *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: 200, Header: http.Header{}, Body: pr}, nil
			}),
		}
		stream, err := StreamGoogleInteractions(t.Context(), model, transcript, StreamOptions{
			Headers:   headers,
			Fetch:     client,
			TimeoutMs: new(20),
		})
		if err != nil {
			t.Fatalf("StreamGoogleInteractions: %v", err)
		}
		msg := stream.Result()
		if msg == nil {
			t.Fatal("Result returned nil")
		}
		if msg.StopReason != StopReasonStop {
			t.Fatalf("stopReason = %q, err = %q", msg.StopReason, msg.ErrorMessage)
		}
		if len(msg.Content) != 1 || msg.Content[0] != (TextContent{Text: "Hello"}) {
			t.Fatalf("content = %#v", msg.Content)
		}
	})

	t.Run("fails when the response headers do not arrive in time", func(t *testing.T) {
		client := &http.Client{
			Transport: FetchFunction(func(req *http.Request) (*http.Response, error) {
				<-req.Context().Done()
				return nil, req.Context().Err()
			}),
		}
		stream, err := StreamGoogleInteractions(t.Context(), model, transcript, StreamOptions{
			Headers:    headers,
			Fetch:      client,
			TimeoutMs:  new(20),
			MaxRetries: new(0),
		})
		if err != nil {
			t.Fatalf("StreamGoogleInteractions: %v", err)
		}
		msg := stream.Result()
		if msg == nil {
			t.Fatal("Result returned nil")
		}
		if msg.StopReason != StopReasonError || !strings.Contains(msg.ErrorMessage, "Google response headers timed out after 20ms") {
			t.Fatalf("stopReason = %q, err = %q", msg.StopReason, msg.ErrorMessage)
		}
	})
}

func TestGoogleAIUltraProviderNotInBuiltinProviders(t *testing.T) {
	if slices.ContainsFunc(BuiltinProviders(), func(p *ModelsProvider) bool { return p.ID == string(KnownProviderGoogleAIUltra) }) {
		t.Fatal("google-ai-ultra must not be in BuiltinProviders()")
	}
	p := GoogleAIUltraProvider(GoogleAIUltraClient{ClientID: "cid", ClientSecret: "csec"})
	if p.ID != "google-ai-ultra" || p.Name != "Google AI Ultra plan" {
		t.Fatalf("provider = %+v", p)
	}
	if p.Auth.OAuth == nil || p.Auth.OAuth.LoginLabel != "Sign in with Google (AI Ultra)" || p.Auth.OAuth.SignedInLabel != "Google AI Ultra plan connected" || !p.Auth.OAuth.IsSubscription {
		t.Fatalf("oauth = %+v", p.Auth.OAuth)
	}
	models, err := p.GetModels()
	if err != nil || len(models) != 4 {
		t.Fatalf("models = %d, err = %v", len(models), err)
	}
}
