package coding

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/MichaelKinsy/PiG/agent"
	"github.com/MichaelKinsy/PiG/ai"
	"github.com/MichaelKinsy/PiG/coding/extension"
	"github.com/MichaelKinsy/PiG/coding/extension/host/subprocess"
)

func TestNextRequestToolChoiceReachesOpenAIResponsesAndAnthropic(t *testing.T) {
	t.Run("openai-responses", func(t *testing.T) {
		var bodies []map[string]any
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode request: %v", err)
			}
			bodies = append(bodies, body)
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_1\",\"status\":\"completed\",\"output\":[{\"type\":\"message\",\"id\":\"msg_1\",\"role\":\"assistant\",\"status\":\"completed\",\"content\":[{\"type\":\"output_text\",\"text\":\"done\"}]}]}}\n\n")
		}))
		defer server.Close()

		provider := ai.NewOpenAIResponsesProvider(ai.OpenAIResponsesConfig{
			APIKey:  "test-key",
			Model:   "gpt-4.1",
			BaseURL: server.URL,
		})
		model := &ai.Model{
			ID:           "gpt-4.1",
			DisplayName:  "gpt-4.1",
			Input:        []string{"text"},
			Provider:     provider,
			ProviderMeta: ai.ProviderMetadata{ProviderID: "openai", API: ai.APIOpenAIResponses},
		}

		var a *agent.Agent
		var err error
		a, err = agent.NewAgent(agent.AgentOptions{
			Model: model,
			StreamFn: func(ctx context.Context, m *ai.Model, tc ai.TranscriptContext, opts ai.StreamOptions) (*ai.AssistantMessageEventStream, error) {
				return m.Provider.Stream(ctx, tc, opts)
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		// Wire through Session + UIBridge so the call follows the exact SDK → host path.
		sess := &Session{agent: a}
		bridge := subprocess.NewUIBridge(func() {})
		BindSessionExtensionActions(nil, bridge, func() *Session { return sess }, extension.ContextActions{}, nil)

		if res, err := bridge.HandleCall("ext", &subprocess.CallPayload{
			Method: "setNextRequestToolChoice",
			Args:   json.RawMessage(`{"toolChoice":"none"}`),
		}); err != nil || (res != nil && res.Error != nil) {
			t.Fatalf("setNextRequestToolChoice: %v / %+v", err, res)
		}

		// First request carries tool_choice: "none".
		if _, err := a.Send(t.Context(), "first"); err != nil {
			t.Fatalf("first Send: %v", err)
		}
		// Second request must NOT carry tool_choice (one-shot was consumed).
		if _, err := a.Send(t.Context(), "second"); err != nil {
			t.Fatalf("second Send: %v", err)
		}

		if len(bodies) != 2 {
			t.Fatalf("got %d requests, want 2", len(bodies))
		}
		if got := bodies[0]["tool_choice"]; got != "none" {
			t.Errorf("first request tool_choice = %#v, want %q", got, "none")
		}
		if got, present := bodies[1]["tool_choice"]; present {
			t.Errorf("second request tool_choice = %#v, want omitted after one-shot consumption", got)
		}
	})

	t.Run("anthropic-messages", func(t *testing.T) {
		var bodies []map[string]any
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode request: %v", err)
			}
			bodies = append(bodies, body)
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_1\",\"type\":\"message\",\"role\":\"assistant\",\"content\":[],\"model\":\"claude-sonnet-4-5\",\"usage\":{\"input_tokens\":1,\"output_tokens\":1}}}\n\nevent: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":1}}\n\nevent: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
		}))
		defer server.Close()

		provider := ai.NewAnthropicProvider(ai.AnthropicConfig{
			APIKey:     "test-key",
			Model:      "claude-sonnet-4-5",
			ProviderID: "anthropic",
			BaseURL:    server.URL,
		})
		model := &ai.Model{
			ID:           "claude-sonnet-4-5",
			DisplayName:  "claude-sonnet-4-5",
			Input:        []string{"text"},
			Provider:     provider,
			ProviderMeta: ai.ProviderMetadata{ProviderID: "anthropic", API: ai.APIAnthropicMessages},
		}

		a, err := agent.NewAgent(agent.AgentOptions{
			Model: model,
			StreamFn: func(ctx context.Context, m *ai.Model, tc ai.TranscriptContext, opts ai.StreamOptions) (*ai.AssistantMessageEventStream, error) {
				return m.Provider.Stream(ctx, tc, opts)
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		sess := &Session{agent: a}
		bridge := subprocess.NewUIBridge(func() {})
		BindSessionExtensionActions(nil, bridge, func() *Session { return sess }, extension.ContextActions{}, nil)

		if res, err := bridge.HandleCall("ext", &subprocess.CallPayload{
			Method: "setNextRequestToolChoice",
			Args:   json.RawMessage(`{"toolChoice":"none"}`),
		}); err != nil || (res != nil && res.Error != nil) {
			t.Fatalf("setNextRequestToolChoice: %v / %+v", err, res)
		}

		if _, err := a.Send(t.Context(), "first"); err != nil {
			t.Fatalf("first Send: %v", err)
		}
		if _, err := a.Send(t.Context(), "second"); err != nil {
			t.Fatalf("second Send: %v", err)
		}

		if len(bodies) != 2 {
			t.Fatalf("got %d requests, want 2", len(bodies))
		}
		want := map[string]any{"type": "none"}
		if !reflect.DeepEqual(bodies[0]["tool_choice"], want) {
			t.Errorf("first request tool_choice = %#v, want %#v", bodies[0]["tool_choice"], want)
		}
		if got, present := bodies[1]["tool_choice"]; present {
			t.Errorf("second request tool_choice = %#v, want omitted after one-shot consumption", got)
		}
	})
}
