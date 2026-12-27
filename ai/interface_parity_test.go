package ai

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGoogleInteractionsOptionsAndApiOptionsMap(t *testing.T) {
	t.Parallel()
	gi := GoogleInteractionsOptions{
		StreamOptions: StreamOptions{
			APIKey:      "k",
			MaxTokens:   1024,
			Temperature: 0.4,
			SessionID:   "sess-1",
		},
		ToolChoice:    "any",
		ThinkingLevel: ResolvedGoogleThinkingLevelHigh,
	}
	converted := gi.ToStreamOptions()
	if converted.APIKey != "k" || converted.MaxTokens != 1024 || converted.SessionID != "sess-1" {
		t.Fatalf("StreamOptions fields not preserved: %+v", converted)
	}
	if converted.ToolChoice != "any" {
		t.Fatalf("ToolChoice = %v, want %q", converted.ToolChoice, "any")
	}
	if converted.GoogleThinking == nil || !converted.GoogleThinking.Enabled || converted.GoogleThinking.Level != GoogleThinkingLevel(ResolvedGoogleThinkingLevelHigh) {
		t.Fatalf("GoogleThinking = %+v, want enabled high", converted.GoogleThinking)
	}

	optsMap := ApiOptionsMap{
		AnthropicMessages:     StreamOptions{APIKey: "a"},
		OpenAICompletions:     StreamOptions{APIKey: "oc"},
		OpenAIResponses:       StreamOptions{APIKey: "or"},
		OpenAICodexResponses:  StreamOptions{APIKey: "codex"},
		AzureOpenAIResponses:  StreamOptions{APIKey: "az"},
		GoogleGenerativeAI:    StreamOptions{APIKey: "gg"},
		GoogleVertex:          StreamOptions{APIKey: "gv"},
		GoogleInteractions:    gi,
		MistralConversations:  StreamOptions{APIKey: "mc"},
		BedrockConverseStream: StreamOptions{APIKey: "br"},
		PiMessages:            StreamOptions{APIKey: "pm"},
	}
	if optsMap.GoogleInteractions.ThinkingLevel != ResolvedGoogleThinkingLevelHigh ||
		optsMap.AnthropicMessages.APIKey != "a" ||
		optsMap.AzureOpenAIResponses.APIKey != "az" ||
		optsMap.BedrockConverseStream.APIKey != "br" ||
		optsMap.GoogleGenerativeAI.APIKey != "gg" ||
		optsMap.GoogleVertex.APIKey != "gv" ||
		optsMap.MistralConversations.APIKey != "mc" ||
		optsMap.OpenAICodexResponses.APIKey != "codex" ||
		optsMap.OpenAICompletions.APIKey != "oc" ||
		optsMap.OpenAIResponses.APIKey != "or" ||
		optsMap.PiMessages.APIKey != "pm" {
		t.Fatalf("ApiOptionsMap fields mismatch: %+v", optsMap)
	}
}

func TestMergeHeaders(t *testing.T) {
	t.Parallel()
	if got := MergeHeaders(nil, nil); got != nil {
		t.Fatalf("MergeHeaders(nil, nil) = %v, want nil", got)
	}
	base := ProviderHeaders{
		"Authorization": new("Bearer old"),
		"X-Keep":        new("1"),
	}
	override := ProviderHeaders{
		"authorization": new("Bearer new"),
		"X-Added":       new("2"),
	}
	got := MergeHeaders(base, override)
	if _, exists := got["Authorization"]; exists {
		t.Fatalf("stale-cased Authorization header was not replaced: %+v", got)
	}
	if got["authorization"] == nil || *got["authorization"] != "Bearer new" {
		t.Fatalf("authorization = %v, want Bearer new", got["authorization"])
	}
	if got["X-Keep"] == nil || *got["X-Keep"] != "1" || got["X-Added"] == nil || *got["X-Added"] != "2" {
		t.Fatalf("merged headers = %+v", got)
	}
}

func TestAnthropicMessagesAPIWithSettings(t *testing.T) {
	t.Parallel()
	var seenToolName string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if len(body.Tools) > 0 {
			seenToolName = body.Tools[0].Name
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"m1\",\"type\":\"message\",\"role\":\"assistant\",\"content\":[],\"model\":\"claude-sonnet-4-5\",\"stop_reason\":null,\"usage\":{\"input_tokens\":1,\"output_tokens\":0}}}\n\n"))
		_, _ = w.Write([]byte("event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":1}}\n\n"))
		_, _ = w.Write([]byte("event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"))
	}))
	defer server.Close()

	streams := AnthropicMessagesAPI(AnthropicMessagesSettings{ClaudeCodeToolNames: new(false)})
	model := &Model{ID: "claude-sonnet-4-5"}
	model.ProviderMeta.API = APIAnthropicMessages
	model.ProviderMeta.ProviderID = "anthropic"
	model.ProviderMeta.BaseURL = server.URL
	transcript := NormalizeContext(Context{
		Messages: []Message{UserMessage{Content: UserText("hi")}},
		Tools:    []ToolSchema{{Name: "bash", Description: "run", Parameters: map[string]any{"type": "object"}}},
	})
	stream, err := streams.Stream(t.Context(), model, transcript, StreamOptions{
		APIKey: "sk-ant-oat01-test",
		Fetch:  server.Client(),
	})
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	_ = stream.Result()
	if seenToolName != "bash" {
		t.Fatalf("seenToolName = %q, want %q (ClaudeCodeToolNames=false should preserve raw tool name)", seenToolName, "bash")
	}
}

func TestAuthRedirectAcceptsVariantsJSON(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		val  AuthRedirectAccepts
		want string
	}{
		{"exact", AuthRedirectExact{URI: "http://localhost:1455/auth/callback"}, `{"type":"exact","uri":"http://localhost:1455/auth/callback"}`},
		{"loopback default", AuthRedirectLoopback{}, `{"type":"loopback"}`},
		{"loopback path", AuthRedirectLoopback{Path: "/cb"}, `{"type":"loopback","path":"/cb"}`},
		{"any", AuthRedirectAny{}, `{"type":"any"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := json.Marshal(tc.val)
			if err != nil {
				t.Fatalf("Marshal: %v", err)
			}
			if string(raw) != tc.want {
				t.Fatalf("Marshal = %s, want %s", raw, tc.want)
			}
		})
	}
}

func TestRequiresToolCallID(t *testing.T) {
	t.Parallel()
	if RequiresToolCallID(nil) {
		t.Fatal("nil model should return false")
	}
	if !RequiresToolCallID(&Model{ID: "claude-sonnet-4-5"}) {
		t.Fatal("claude-* model should require tool call ID")
	}
	if RequiresToolCallID(&Model{ID: "gemini-2.5-pro"}) {
		t.Fatal("gemini-2.5-pro should not require tool call ID by default")
	}
	compatOverride := &Model{ID: "gemini-2.5-pro"}
	compatOverride.ProviderMeta.Compat = &ProviderCompat{RequiresToolCallID: new(true)}
	if !RequiresToolCallID(compatOverride) {
		t.Fatal("compat.RequiresToolCallID=true should override model ID heuristic")
	}
}

func TestOpenRouterImagesSharedHelpers(t *testing.T) {
	t.Parallel()
	failed := FailImageResult(AssistantImages{Model: "m1"}, "boom")
	if failed.StopReason != ImagesStopReasonError || failed.ErrorMessage != "boom" || failed.Model != "m1" {
		t.Fatalf("FailImageResult = %+v", failed)
	}

	if got := FiniteNonNegative(42.5); got != 42.5 {
		t.Fatalf("FiniteNonNegative(42.5) = %v", got)
	}
	if got := FiniteNonNegative(-1.0); got != 0 {
		t.Fatalf("FiniteNonNegative(-1) = %v, want 0", got)
	}
	if got := FiniteNonNegative(math.NaN()); got != 0 {
		t.Fatalf("FiniteNonNegative(NaN) = %v, want 0", got)
	}
	if got := FiniteNonNegative(math.Inf(1)); got != 0 {
		t.Fatalf("FiniteNonNegative(+Inf) = %v, want 0", got)
	}
	if got := FiniteNonNegative("10"); got != 0 {
		t.Fatalf("FiniteNonNegative(string) = %v, want 0", got)
	}

	img, ok := ParseDataURL("data:image/png;base64,iVBORw0KGgo=")
	if !ok || img == nil || img.MimeType != "image/png" || img.Data != "iVBORw0KGgo=" {
		t.Fatalf("ParseDataURL valid = (%+v, %v)", img, ok)
	}
	if _, ok := ParseDataURL("https://example.com/a.png"); ok {
		t.Fatal("ParseDataURL should reject non-data URL")
	}

	if msg, ok := ParseOpenRouterError(map[string]any{"message": "  rate limited  "}); !ok || msg != "rate limited" {
		t.Fatalf("ParseOpenRouterError message = (%q, %v)", msg, ok)
	}
	if msg, ok := ParseOpenRouterError(map[string]any{"code": 429}); !ok || msg != "Provider error (429)" {
		t.Fatalf("ParseOpenRouterError numeric code = (%q, %v)", msg, ok)
	}
	if msg, ok := ParseOpenRouterError(map[string]any{"code": "quota_exceeded"}); !ok || msg != "Provider error (quota_exceeded)" {
		t.Fatalf("ParseOpenRouterError string code = (%q, %v)", msg, ok)
	}
	if _, ok := ParseOpenRouterError("not-a-record"); ok {
		t.Fatal("ParseOpenRouterError should reject non-record")
	}
}

func TestClassifierAPIFunctionBuiltinProviderPersonalizeContextAndRadiusOAuthCredential(t *testing.T) {
	t.Parallel()
	var fn ClassifierAPIFunction = func(_ context.Context, model ClassifierModel, _ ClassifierContext, _ ClassifierOptions) ClassifierResult {
		return ClassifierResult{API: model.API, Provider: model.Provider, Model: model.ID, StopReason: ClassifierStopReasonStop}
	}
	res := fn(t.Context(), ClassifierModel{API: ClassifierAPIPiDecision, Provider: string(KnownProviderRadius), ID: "d1"}, ClassifierContext{}, ClassifierOptions{})
	if res.Provider != "radius" || res.Model != "d1" {
		t.Fatalf("ClassifierAPIFunction result = %+v", res)
	}

	var pctx PersonalizeContext
	out, err := PersonalizeOpenRouterCatalog([]AnyModel{}, pctx)
	if err != nil || len(out) != 0 {
		t.Fatalf("PersonalizeOpenRouterCatalog empty = (%v, %v)", out, err)
	}

	cred := RadiusOAuthCredential{
		Type:          CredentialOAuth,
		Access:        "acc",
		Refresh:       "ref",
		Expires:       12345,
		Gateway:       "https://radius.pi.dev",
		GatewayConfig: &RadiusGatewayConfig{BaseURL: "https://radius.pi.dev/v1"},
	}
	raw, err := json.Marshal(cred)
	if err != nil {
		t.Fatalf("Marshal RadiusOAuthCredential: %v", err)
	}
	var decoded RadiusOAuthCredential
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("Unmarshal RadiusOAuthCredential: %v", err)
	}
	if decoded.Access != "acc" || decoded.Gateway != "https://radius.pi.dev" || decoded.GatewayConfig == nil || decoded.GatewayConfig.BaseURL != "https://radius.pi.dev/v1" {
		t.Fatalf("decoded RadiusOAuthCredential = %+v", decoded)
	}
}
