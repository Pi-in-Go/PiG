package ai

import (
	"encoding/json"
	"io"
	"math"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// .upstream/v0.87.1/packages/ai/test/xai-responses.test.ts:116
func TestXAIResponsesExcludesRetiredAndRedundantModels(t *testing.T) {
	for _, id := range []string{"grok-3", "grok-3-fast", "grok-4.20-0309-non-reasoning", "grok-4.20-0309-reasoning", "grok-build-0.1", "grok-code-fast-1"} {
		if _, ok := LookupModelExact("xai/" + id); ok {
			t.Errorf("retired model %s in catalog", id)
		}
	}
}

// .upstream/v1.3.0+fdce48eb/packages/ai/test/xai-responses.test.ts:129 (Pi fbc456d8): Pi's assertion for grok-4.5 and grok-4.3 now
// includes xhigh, the level the catalog (packages/ai/src/providers/data/xai.json) maps for them, the same data the Go catalog is generated from.
func TestXAIResponsesRoutesEveryBuiltInModelThroughResponses(t *testing.T) {
	models := ListModels("xai")
	if len(models) == 0 {
		t.Fatal("empty xAI catalog")
	}
	for _, m := range models {
		if m.API != APIOpenAIResponses {
			t.Errorf("%s api = %s", m.ID, m.API)
		}
	}
	for _, tc := range []struct {
		id   string
		want []ModelThinkingLevel
	}{
		{"grok-4.5", []ModelThinkingLevel{ThinkingLow, ThinkingMedium, ThinkingHigh, ThinkingXHigh}},
		{"grok-4.6", []ModelThinkingLevel{ThinkingLow, ThinkingMedium, ThinkingHigh, ThinkingXHigh}},
		{"grok-4.7", []ModelThinkingLevel{ThinkingLow, ThinkingMedium, ThinkingHigh, ThinkingXHigh}},
		{"grok-5-beta", []ModelThinkingLevel{ThinkingLow, ThinkingMedium, ThinkingHigh, ThinkingMax}},
		{"grok-4.3", []ModelThinkingLevel{ThinkingOff, ThinkingLow, ThinkingMedium, ThinkingHigh, ThinkingXHigh}},
	} {
		if got := GetSupportedThinkingLevels(upstreamThinkingModel(t, "xai/"+tc.id)); !slices.Equal(got, tc.want) {
			t.Errorf("%s levels = %v, want %v", tc.id, got, tc.want)
		}
	}
}

// .upstream/v0.87.1/packages/ai/test/xai-responses.test.ts:139
func TestXAIResponsesGrok47CapabilitiesAndLongContextPricing(t *testing.T) {
	m := upstreamThinkingModel(t, "xai/grok-4.7")
	if m.ProviderMeta.API != APIOpenAIResponses || !m.ProviderMeta.Reasoning || !slices.Equal(m.Input, []string{"text", "image"}) || m.Capabilities.ContextWindow != 500000 || m.Capabilities.MaxOutputTokens != 500000 {
		t.Fatalf("model = %+v", m)
	}
	want := ModelCost{Input: 2, Output: 6, CacheRead: 0.5, CacheWrite: 0, Tiers: []CostTier{{InputTokensAbove: 200000, InputCostPer1M: 4, OutputCostPer1M: 12, CacheReadCostPer1M: 1, CacheWriteCostPer1M: 0}}}
	if got := m.CostRates(); !reflect.DeepEqual(got, want) {
		t.Fatalf("cost = %+v, want %+v", got, want)
	}
}

// Pi dda8e30b94d993bdf673a925f1307bd9dc4669b6 packages/ai/test/xai-responses.test.ts
func TestXAIResponsesGrok5BetaCapabilitiesAndPromotionalPricing(t *testing.T) {
	m := upstreamThinkingModel(t, "xai/grok-5-beta")
	if m.DisplayName != "Grok 5 Beta" || m.ProviderMeta.API != APIOpenAIResponses || m.ProviderMeta.BaseURL != "https://api.grok.com/v1" || !m.ProviderMeta.Reasoning || !slices.Equal(m.Input, []string{"text", "image"}) || m.Capabilities.ContextWindow != 576000 || m.Capabilities.MaxOutputTokens != 128000 {
		t.Fatalf("model = %+v", m)
	}
	if m.ProviderMeta.Compat == nil || m.ProviderMeta.Compat.SupportsLongCacheRetention == nil || *m.ProviderMeta.Compat.SupportsLongCacheRetention {
		t.Fatalf("compat = %+v", m.ProviderMeta.Compat)
	}
	want := ModelCost{Input: 1, Output: 3, CacheRead: 0.1, CacheWrite: 0, Tiers: []CostTier{{InputTokensAbove: 255999, InputCostPer1M: 2, OutputCostPer1M: 6, CacheReadCostPer1M: 0.2, CacheWriteCostPer1M: 0}}}
	if got := m.CostRates(); !reflect.DeepEqual(got, want) {
		t.Fatalf("cost = %+v, want %+v", got, want)
	}
	older := upstreamThinkingModel(t, "xai/grok-4.7")
	if older.ProviderMeta.BaseURL != "https://api.x.ai/v1" {
		t.Fatalf("grok-4.7 base URL = %s", older.ProviderMeta.BaseURL)
	}
}

func TestXAIResponsesGrok5BetaLongContextPricing(t *testing.T) {
	m := upstreamThinkingModel(t, "xai/grok-5-beta")
	for _, tc := range []struct {
		promptTokens int
		multiplier   float64
	}{
		{255999, 1},
		{256000, 2},
		{256001, 2},
	} {
		usage := Usage{Input: tc.promptTokens - 100000, CacheRead: 100000, Output: 1000, TotalTokens: tc.promptTokens + 1000}
		cost := CalculateCost(m, &usage)
		if math.Abs(cost.Input-(float64(usage.Input)/1000000)*tc.multiplier) > 1e-10 {
			t.Errorf("%d input cost = %v", tc.promptTokens, cost.Input)
		}
		if math.Abs(cost.CacheRead-0.01*tc.multiplier) > 1e-10 {
			t.Errorf("%d cache read cost = %v", tc.promptTokens, cost.CacheRead)
		}
		if math.Abs(cost.Output-0.003*tc.multiplier) > 1e-10 {
			t.Errorf("%d output cost = %v", tc.promptTokens, cost.Output)
		}
		if cost.CacheWrite != 0 {
			t.Errorf("%d cache write cost = %v", tc.promptTokens, cost.CacheWrite)
		}
		if math.Abs(cost.Total-(cost.Input+cost.CacheRead+cost.Output)) > 1e-10 {
			t.Errorf("%d total = %v", tc.promptTokens, cost.Total)
		}
	}
}

func TestXAIResponsesGrok5BetaEffortAndOutputBudget(t *testing.T) {
	m := upstreamThinkingModel(t, "xai/grok-5-beta")
	for _, tc := range []struct {
		requested ThinkingLevel
		sent      string
	}{
		{ThinkingLevelMinimal, "low"},
		{ThinkingLevelLow, "low"},
		{ThinkingLevelMedium, "medium"},
		{ThinkingLevelHigh, "high"},
		{ThinkingLevelXHigh, "max"},
		{ThinkingLevelMax, "max"},
	} {
		t.Run(string(tc.requested), func(t *testing.T) {
			body, headers, url := captureXAIResponsesSimple(t, m, Context{Messages: []Message{UserMessage{Content: UserText("hello"), Timestamp: 1}}}, StreamOptions{APIKey: "xai-test-token", Thinking: tc.requested, CacheRetention: CacheRetentionLong})
			if url != "https://api.grok.com/v1/responses" {
				t.Errorf("url = %s", url)
			}
			if got := headers.Get("Authorization"); got != "Bearer xai-test-token" {
				t.Errorf("authorization = %q", got)
			}
			want := map[string]any{"model": "grok-5-beta", "stream": true, "store": false, "max_output_tokens": float64(128000), "reasoning": map[string]any{"effort": tc.sent, "summary": "auto"}, "include": []any{"reasoning.encrypted_content"}}
			for key, value := range want {
				if got, ok := body[key]; !ok || !reflect.DeepEqual(got, value) {
					t.Errorf("%s = %#v, want %#v", key, got, value)
				}
			}
			if _, ok := body["prompt_cache_retention"]; ok {
				t.Errorf("unexpected prompt_cache_retention = %#v", body["prompt_cache_retention"])
			}
		})
	}
}

func TestXAIResponsesGrok5BetaImageInputLeavesEffortToTheServer(t *testing.T) {
	m := upstreamThinkingModel(t, "xai/grok-5-beta")
	body, _, url := captureXAIResponsesSimple(t, m, Context{Messages: []Message{UserMessage{Timestamp: 1, Content: UserContentBlocks{TextContent{Text: "Describe this image."}, ImageContent{Data: "aW1hZ2U=", MimeType: "image/png"}}}}}, StreamOptions{APIKey: "xai-test-token"})
	if url != "https://api.grok.com/v1/responses" {
		t.Fatalf("url = %s", url)
	}
	if _, ok := body["reasoning"]; ok {
		t.Fatalf("reasoning = %#v", body["reasoning"])
	}
	if !reflect.DeepEqual(body["include"], []any{"reasoning.encrypted_content"}) {
		t.Fatalf("include = %#v", body["include"])
	}
	want := []any{map[string]any{"role": "user", "content": []any{
		map[string]any{"type": "input_text", "text": "Describe this image."},
		map[string]any{"type": "input_image", "image_url": "data:image/png;base64,aW1hZ2U=", "detail": "auto"},
	}}}
	if !reflect.DeepEqual(body["input"], want) {
		t.Fatalf("input = %#v", body["input"])
	}
}

func TestXAIResponsesGrok5BetaReplaysEncryptedReasoningThroughAToolCall(t *testing.T) {
	m := upstreamThinkingModel(t, "xai/grok-5-beta")
	reasoning := map[string]any{"type": "reasoning", "id": "rs_grok5", "summary": []any{}, "encrypted_content": "opaque-grok-reasoning"}
	toolCall := map[string]any{"type": "function_call", "id": "fc_grok5", "call_id": "call_grok5", "name": "lookup", "arguments": `{"value":7}`, "status": "completed"}
	events := []any{
		map[string]any{"type": "response.output_item.added", "output_index": 0, "item": map[string]any{"type": "reasoning", "id": "rs_grok5", "summary": []any{}, "encrypted_content": nil}},
		map[string]any{"type": "response.output_item.done", "output_index": 0, "item": reasoning},
		map[string]any{"type": "response.output_item.added", "output_index": 1, "item": map[string]any{"type": "function_call", "id": "fc_grok5", "call_id": "call_grok5", "name": "lookup", "arguments": "", "status": "completed"}},
		map[string]any{"type": "response.function_call_arguments.delta", "output_index": 1, "delta": `{"value":`},
		map[string]any{"type": "response.function_call_arguments.delta", "output_index": 1, "delta": `7}`},
		map[string]any{"type": "response.output_item.done", "output_index": 1, "item": toolCall},
		map[string]any{"type": "response.completed", "response": map[string]any{"id": "resp_grok5", "status": "completed", "output": []any{reasoning, toolCall}, "usage": map[string]any{"input_tokens": 100, "output_tokens": 30, "total_tokens": 130, "input_tokens_details": map[string]any{"cached_tokens": 20}, "output_tokens_details": map[string]any{"reasoning_tokens": 25}}}},
	}
	context := Context{
		Messages: []Message{UserMessage{Content: UserText("Look up 7."), Timestamp: 1}},
		Tools:    []ToolSchema{{Name: "lookup", Description: "Look up a number", Parameters: map[string]any{"type": "object", "properties": map[string]any{"value": map[string]any{"type": "number"}}, "required": []any{"value"}}}},
	}
	result, eventTypes := streamXAIResponsesEvents(t, m, context, events)
	if result.StopReason != StopReasonToolUse {
		t.Fatalf("stop = %s (%s)", result.StopReason, result.ErrorMessage)
	}
	if !slices.Contains(eventTypes, EventToolCallDelta) {
		t.Fatalf("events = %v", eventTypes)
	}
	var call ToolCall
	found := false
	for _, block := range result.Content {
		if tool, ok := block.(ToolCall); ok {
			call, found = tool, true
		}
	}
	if !found || call.ID != "call_grok5|fc_grok5" || call.Name != "lookup" || call.Arguments["value"] != float64(7) {
		t.Fatalf("tool call = %+v", call)
	}
	if result.Usage.Input != 80 || result.Usage.CacheRead != 20 || result.Usage.Output != 30 || result.Usage.Reasoning == nil || *result.Usage.Reasoning != 25 || result.Usage.TotalTokens != 130 {
		t.Fatalf("usage = %+v", result.Usage)
	}
	replay := context
	replay.Messages = append(append([]Message{}, context.Messages...), *result, ToolResultMessage{ToolCallID: "call_grok5|fc_grok5", ToolName: "lookup", Content: []ToolResultMessageContent{TextContent{Text: "seven"}}, Timestamp: 2})
	body, _, _ := captureXAIResponsesSimple(t, m, replay, StreamOptions{APIKey: "xai-test-token"})
	input, ok := body["input"].([]any)
	if !ok || len(input) != 4 {
		t.Fatalf("replay input = %#v", body["input"])
	}
	if !reflect.DeepEqual(input[1], reasoning) {
		t.Errorf("replayed reasoning = %#v", input[1])
	}
	gotCall, _ := input[2].(map[string]any)
	if gotCall["type"] != "function_call" || gotCall["call_id"] != "call_grok5" || gotCall["name"] != "lookup" {
		t.Errorf("replayed tool call = %#v", input[2])
	}
	if !reflect.DeepEqual(input[3], map[string]any{"type": "function_call_output", "call_id": "call_grok5", "output": "seven"}) {
		t.Errorf("replayed tool result = %#v", input[3])
	}
}

func TestXAIResponsesRequestUpstream(t *testing.T) {
	for _, tc := range []struct {
		name, id, system string
		opts             StreamOptions
		want             map[string]any
		absent           []string
	}{
		// .upstream/v0.87.1/packages/ai/test/xai-responses.test.ts:164
		{"uses /responses with bearer auth and xAI-compatible request fields", "grok-4.5", "You are a careful coding assistant.", StreamOptions{SessionID: "pi-session-123", CacheRetention: CacheRetentionLong, Thinking: ThinkingLevelMedium}, map[string]any{"model": "grok-4.5", "store": false, "stream": true, "prompt_cache_key": "pi-session-123", "reasoning": map[string]any{"effort": "medium", "summary": "auto"}, "include": []any{"reasoning.encrypted_content"}}, []string{"prompt_cache_retention"}},
		// .upstream/v0.87.1/packages/ai/test/xai-responses.test.ts:202
		{"requests encrypted reasoning without an effort override", "grok-4.5", "", StreamOptions{}, map[string]any{"model": "grok-4.5", "store": false, "include": []any{"reasoning.encrypted_content"}}, []string{"reasoning"}},
		// .upstream/v0.87.1/packages/ai/test/xai-responses.test.ts:217
		{"uses /responses for Grok 4.7 with xhigh effort and encrypted reasoning", "grok-4.7", "You are a careful coding assistant.", StreamOptions{Thinking: ThinkingLevelXHigh}, map[string]any{"model": "grok-4.7", "store": false, "stream": true, "reasoning": map[string]any{"effort": "xhigh", "summary": "auto"}, "include": []any{"reasoning.encrypted_content"}}, nil},
		// .upstream/v0.87.1/packages/ai/test/xai-responses.test.ts:240
		{"uses /responses for Grok 4.3", "grok-4.3", "", StreamOptions{Thinking: ThinkingLevelLow}, map[string]any{"model": "grok-4.3", "store": false, "reasoning": map[string]any{"effort": "low", "summary": "auto"}, "include": []any{"reasoning.encrypted_content"}}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := upstreamThinkingModel(t, "xai/"+tc.id)
			captured, headers, url := captureXAIResponses(t, m, tc.system, tc.opts)
			if url != "https://api.x.ai/v1/responses" {
				t.Errorf("url = %s", url)
			}
			if got := headers.Get("Authorization"); got != "Bearer xai-test-token" {
				t.Errorf("authorization = %q", got)
			}
			// D65 changes only product identity; default/override semantics match Pi.
			if got := headers.Get("User-Agent"); got != FormatUserAgent(&ClientIdentity{Client: new("")}) {
				t.Errorf("user-agent = %q", got)
			}
			if tc.opts.SessionID != "" && (headers.Get("session-id") != tc.opts.SessionID || headers.Get("session_id") != "") {
				t.Errorf("session-id = %q, session_id = %q", headers.Get("session-id"), headers.Get("session_id"))
			}
			for key, want := range tc.want {
				if got, ok := captured[key]; !ok || !reflect.DeepEqual(got, want) {
					t.Errorf("%s = %#v, want %#v", key, got, want)
				}
			}
			for _, key := range tc.absent {
				if got, ok := captured[key]; ok {
					t.Errorf("unexpected %s = %#v", key, got)
				}
			}
			if tc.system != "" {
				input, ok := captured["input"].([]any)
				if !ok {
					t.Fatalf("input = %#v", captured["input"])
				}
				found := false
				for _, item := range input {
					if m, ok := item.(map[string]any); ok && m["role"] == "developer" && m["content"] == tc.system {
						found = true
					}
				}
				if !found {
					t.Errorf("developer message absent from input: %#v", input)
				}
			}
		})
	}
}

func TestXAIResponsesUserAgentUpstream(t *testing.T) {
	for _, tc := range []struct {
		name     string
		api      API
		override string
	}{
		// .upstream/v0.87.1/packages/ai/test/xai-responses.test.ts:261
		{"uses pi's User-Agent by default for Responses requests", APIOpenAIResponses, ""},
		// .upstream/v0.87.1/packages/ai/test/xai-responses.test.ts:283
		{"lets explicit headers override the default Responses User-Agent", APIOpenAIResponses, "custom-agent"},
		// .upstream/v0.87.1/packages/ai/test/xai-responses.test.ts:293
		{"uses pi's User-Agent by default for Completions requests", APIOpenAICompletions, ""},
		// .upstream/v0.87.1/packages/ai/test/xai-responses.test.ts:297
		{"lets explicit headers override the default Completions User-Agent", APIOpenAICompletions, "custom-agent"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := StreamOptions{}
			if tc.override != "" {
				opts.Headers = ProviderHeaders{"User-Agent": new(tc.override)}
			}
			var headers http.Header
			if tc.api == APIOpenAIResponses {
				m := upstreamThinkingModel(t, "xai/grok-4.5")
				if tc.override == "" {
					m.ProviderMeta.ProviderID = "openai"
					m.ProviderMeta.BaseURL = "https://api.openai.com/v1"
				}
				_, headers, _ = captureXAIResponses(t, m, "", opts)
			} else {
				p := &openAIProvider{cfg: OpenAIConfig{BaseURL: "https://api.x.ai/v1", APIKey: "xai-test-token", Model: "grok-custom", ProviderID: "xai"}, client: sseClient(&headers, "data: {\"id\":\"chatcmpl-ua\",\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":null,\"index\":0}]}\n\ndata: {\"id\":\"chatcmpl-ua\",\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\",\"index\":0}],\"usage\":{\"prompt_tokens\":1,\"completion_tokens\":1,\"prompt_tokens_details\":{\"cached_tokens\":0},\"completion_tokens_details\":{\"reasoning_tokens\":0}}}\n\ndata: [DONE]\n\n")}
				s, err := p.Stream(t.Context(), NormalizeContext(Context{Messages: []Message{UserMessage{Content: UserText("hello"), Timestamp: 1}}}), opts)
				if err != nil {
					t.Fatal(err)
				}
				if got := s.Result(); got.StopReason != StopReasonStop {
					t.Fatalf("result = %+v", got)
				}
			}
			// D65 preserves the Pi header contract with PiG's approved product identity.
			want := tc.override
			if want == "" {
				want = FormatUserAgent(&ClientIdentity{Client: new("")})
			}
			if got := headers.Get("User-Agent"); got != want {
				t.Fatalf("user-agent = %q, want %q", got, want)
			}
		})
	}
}

func captureXAIResponsesSimple(t *testing.T, m *Model, request Context, opts StreamOptions) (map[string]any, http.Header, string) {
	t.Helper()
	transcript := NormalizeContext(request)
	opts = BuildBaseOptions(m, transcript, opts, opts.APIKey)
	opts.IsReasoning = m.ProviderMeta.Reasoning
	return captureXAIResponsesRequest(t, m, transcript, opts)
}

func streamXAIResponsesEvents(t *testing.T, m *Model, request Context, events []any) (*AssistantMessage, []AssistantEventType) {
	t.Helper()
	var body strings.Builder
	for _, event := range events {
		encoded, err := json.Marshal(event)
		if err != nil {
			t.Fatal(err)
		}
		body.WriteString("data: ")
		body.Write(encoded)
		body.WriteString("\n\n")
	}
	body.WriteString("data: [DONE]\n\n")
	p := xaiResponsesProvider(t, m)
	p.client = &http.Client{Transport: userAgentTestRoundTripperFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(body.String()))}, nil
	})}
	stream, err := p.Stream(t.Context(), NormalizeContext(request), StreamOptions{APIKey: "xai-test-token"})
	if err != nil {
		t.Fatal(err)
	}
	var types []AssistantEventType
	for event := range stream.Events(t.Context()) {
		types = append(types, event.EventType())
	}
	return stream.Result(), types
}

func xaiResponsesProvider(t *testing.T, m *Model) *openAIResponsesProvider {
	t.Helper()
	p, ok := NewOpenAIResponsesProvider(OpenAIResponsesConfig{BaseURL: m.ProviderMeta.BaseURL, APIKey: "xai-test-token", Model: m.ID, ProviderID: m.ProviderMeta.ProviderID, Compat: m.ProviderMeta.Compat, IsReasoning: m.ProviderMeta.Reasoning, ThinkingLevelMap: m.ThinkingLevelMap, ModelMetadata: m}).(*openAIResponsesProvider)
	if !ok {
		t.Fatal("unexpected provider type")
	}
	t.Cleanup(func() {
		if err := p.Close(); err != nil {
			t.Error(err)
		}
	})
	return p
}

func captureXAIResponses(t *testing.T, m *Model, system string, opts StreamOptions) (map[string]any, http.Header, string) {
	t.Helper()
	return captureXAIResponsesRequest(t, m, NormalizeContext(Context{SystemPrompt: system, Messages: []Message{UserMessage{Content: UserText("hello"), Timestamp: 1}}}), opts)
}

func captureXAIResponsesRequest(t *testing.T, m *Model, transcript TranscriptContext, opts StreamOptions) (map[string]any, http.Header, string) {
	t.Helper()
	var body map[string]any
	var headers http.Header
	var url string
	p := xaiResponsesProvider(t, m)
	p.client = &http.Client{Transport: userAgentTestRoundTripperFunc(func(r *http.Request) (*http.Response, error) {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			return nil, err
		}
		headers = r.Header.Clone()
		url = r.URL.String()
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"text/event-stream"}}, Body: io.NopCloser(strings.NewReader("data: {\"type\":\"response.completed\",\"sequence_number\":0,\"response\":{\"id\":\"resp_xai_test\",\"status\":\"completed\",\"output\":[],\"usage\":{\"input_tokens\":1,\"output_tokens\":1,\"total_tokens\":2,\"input_tokens_details\":{\"cached_tokens\":0}}}}\n\ndata: [DONE]\n\n"))}, nil
	})}
	s, err := p.Stream(t.Context(), transcript, opts)
	if err != nil {
		t.Fatal(err)
	}
	if result := s.Result(); result.StopReason != StopReasonStop {
		t.Fatalf("result = %+v", result)
	}
	if body == nil {
		t.Fatal("request was not captured")
	}
	return body, headers, url
}
