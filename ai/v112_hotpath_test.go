package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/internal/coding/pigidentity"
)

// v1.12.0+8af3093b hot-path upstream test ports for packages/ai/test/*.

// Ports packages/ai/test/anthropic-strict-tool-fallback.test.ts (v1.12.0 delta):
// - "strict_tool_schema_unsupported" fallback reason for non-JSON-Schema keywords
// - schema_enforcement_failed stop reason: retryable error, diagnostic, session preferred-tool downgrade, and required-only preservation.
func TestV112_AnthropicStrictToolFallback_UnsupportedKeywordAndSchemaEnforcement(t *testing.T) {
	t.Run("retries unsupported JSON Schema keyword with non-strict preferred tools and strict_tool_schema_unsupported reason", func(t *testing.T) {
		unsupportedMsg := "tools.create_ticket.input_schema: property 'x-order' at '#/properties/title' is not supported, because it is not a JSON Schema keyword. Remove it. Text for the model can go in 'description'."
		h := newStrictFallbackHarness(t, func(attempt int) strictFallbackReply {
			if attempt == 1 {
				return strictFallbackReply{status: http.StatusBadRequest, body: strictFallbackErrorBody(unsupportedMsg, "invalid_request_error")}
			}
			return strictFallbackReply{status: http.StatusOK, body: strictFallbackSuccess()}
		})
		transcript := Context{
			Messages: []Message{UserMessage{Content: UserText("Look up the value.")}},
			Tools: []ToolSchema{
				strictFallbackTool(t, "preferred", "prefer"),
				strictFallbackTool(t, "required", "require"),
				strictFallbackTool(t, "ordinary", ""),
			},
		}
		origJSON, _ := json.Marshal(transcript)

		msg, _ := strictFallbackRun(t, h.provider("sk-ant-test", ModelCompat{}), transcript, StreamOptions{SessionID: "v112-unsupported"})
		if msg.StopReason != StopReasonStop {
			t.Fatalf("stopReason = %q (err=%q), want stop", msg.StopReason, msg.ErrorMessage)
		}
		if len(msg.Diagnostics) == 0 || msg.Diagnostics[0].Type != "anthropic_strict_tools_fallback" {
			t.Fatalf("diagnostics = %+v, want anthropic_strict_tools_fallback", msg.Diagnostics)
		}
		if got := msg.Diagnostics[0].Details["reason"]; got != "strict_tool_schema_unsupported" {
			t.Fatalf("diagnostic reason = %v, want strict_tool_schema_unsupported", got)
		}
		reqs := h.requests()
		if len(reqs) != 2 {
			t.Fatalf("requests = %d, want 2", len(reqs))
		}
		attempt1 := strictFallbackTools(reqs[0])
		attempt2 := strictFallbackTools(reqs[1])
		if attempt1[0]["strict"] != true || attempt1[1]["strict"] != true || attempt1[2]["strict"] != nil {
			t.Fatalf("attempt 1 strict flags = [%v, %v, %v], want [true, true, nil]", attempt1[0]["strict"], attempt1[1]["strict"], attempt1[2]["strict"])
		}
		if attempt2[0]["strict"] != nil || attempt2[1]["strict"] != true || attempt2[2]["strict"] != nil {
			t.Fatalf("attempt 2 strict flags = [%v, %v, %v], want [nil, true, nil]", attempt2[0]["strict"], attempt2[1]["strict"], attempt2[2]["strict"])
		}
		afterJSON, _ := json.Marshal(transcript)
		if string(afterJSON) != string(origJSON) {
			t.Fatal("transcript mutated by fallback")
		}
	})

	schemaEnforcementSSE := func(stopReason string) string {
		return anthropicFixtureEvent("message_start", `{"message":{"id":"msg_test","model":"claude-haiku-4-5","usage":{"input_tokens":10,"output_tokens":0}}}`) +
			anthropicFixtureEvent("message_delta", `{"delta":{"stop_reason":"`+stopReason+`"},"usage":{"output_tokens":1}}`) +
			anthropicFixtureEvent("message_stop", `{}`)
	}

	t.Run("schema_enforcement_failed fails retryably and downgrades preferred strict tools on next request", func(t *testing.T) {
		h := newStrictFallbackHarness(t, func(attempt int) strictFallbackReply {
			if attempt == 1 {
				return strictFallbackReply{status: http.StatusOK, body: schemaEnforcementSSE("schema_enforcement_failed")}
			}
			return strictFallbackReply{status: http.StatusOK, body: schemaEnforcementSSE("end_turn")}
		})
		transcript := Context{
			Messages: []Message{UserMessage{Content: UserText("Look up the value.")}},
			Tools: []ToolSchema{
				strictFallbackTool(t, "lookup", "prefer"),
				strictFallbackTool(t, "required", "require"),
			},
		}
		provider := h.provider("sk-ant-test", ModelCompat{})
		failed, _ := strictFallbackRun(t, provider, transcript, StreamOptions{SessionID: "v112-schema-failed"})
		retried, _ := strictFallbackRun(t, provider, transcript, StreamOptions{SessionID: "v112-schema-failed"})

		if failed.StopReason != StopReasonError || failed.RawStopReason != "schema_enforcement_failed" {
			t.Fatalf("failed = (stopReason=%q, rawStopReason=%q), want (error, schema_enforcement_failed)", failed.StopReason, failed.RawStopReason)
		}
		if !strings.Contains(failed.ErrorMessage, "schema_enforcement_failed") {
			t.Fatalf("errorMessage = %q, want substring schema_enforcement_failed", failed.ErrorMessage)
		}
		if !IsRetryableAssistantError(*failed) {
			t.Fatalf("IsRetryableAssistantError(failed) = false, want true (err=%q)", failed.ErrorMessage)
		}
		if len(failed.Diagnostics) == 0 || failed.Diagnostics[0].Type != "anthropic_strict_tools_fallback" || failed.Diagnostics[0].Details["reason"] != "schema_enforcement_failed" {
			t.Fatalf("failed.Diagnostics = %+v, want reason=schema_enforcement_failed", failed.Diagnostics)
		}
		if retried.StopReason != StopReasonStop {
			t.Fatalf("retried.StopReason = %q, want stop", retried.StopReason)
		}
		reqs := h.requests()
		if len(reqs) != 2 {
			t.Fatalf("requests = %d, want 2", len(reqs))
		}
		r1 := strictFallbackTools(reqs[0])
		r2 := strictFallbackTools(reqs[1])
		if r1[0]["strict"] != true || r1[1]["strict"] != true {
			t.Fatalf("req 1 strict = [%v, %v], want [true, true]", r1[0]["strict"], r1[1]["strict"])
		}
		if r2[0]["strict"] != nil || r2[1]["strict"] != true {
			t.Fatalf("req 2 strict = [%v, %v], want [nil, true]", r2[0]["strict"], r2[1]["strict"])
		}
	})

	t.Run("schema_enforcement_failed keeps required strict tools strict when no preferred tool can be downgraded", func(t *testing.T) {
		h := newStrictFallbackHarness(t, func(attempt int) strictFallbackReply {
			if attempt == 1 {
				return strictFallbackReply{status: http.StatusOK, body: schemaEnforcementSSE("schema_enforcement_failed")}
			}
			return strictFallbackReply{status: http.StatusOK, body: schemaEnforcementSSE("end_turn")}
		})
		transcript := Context{
			Messages: []Message{UserMessage{Content: UserText("Look up the value.")}},
			Tools:    []ToolSchema{strictFallbackTool(t, "required", "require")},
		}
		provider := h.provider("sk-ant-test", ModelCompat{})
		failed, _ := strictFallbackRun(t, provider, transcript, StreamOptions{SessionID: "v112-schema-required"})
		_, _ = strictFallbackRun(t, provider, transcript, StreamOptions{SessionID: "v112-schema-required"})

		if failed.StopReason != StopReasonError {
			t.Fatalf("failed.StopReason = %q, want error", failed.StopReason)
		}
		if !IsRetryableAssistantError(*failed) {
			t.Fatal("IsRetryableAssistantError(failed) = false, want true")
		}
		if len(failed.Diagnostics) != 0 {
			t.Fatalf("failed.Diagnostics = %+v, want empty", failed.Diagnostics)
		}
		reqs := h.requests()
		if len(reqs) != 2 || strictFallbackTools(reqs[0])[0]["strict"] != true || strictFallbackTools(reqs[1])[0]["strict"] != true {
			t.Fatalf("expected required strict tool to stay strict across both attempts, got %d requests", len(reqs))
		}
	})
}

// Ports packages/ai/test/classifier-models.test.ts (v1.12.0 delta):
// - CreateProvider lists classifierAPIs, imageAPIs, and chatAPIs (map keys vs creation-time models, unchanged by refresh)
// - Built-in classifier and image APIs registered in compat registries.
func TestV112_ClassifierModels_ProviderAPIListsAndCompatRegistries(t *testing.T) {
	t.Run("lists classifier and image APIs a created provider implements", func(t *testing.T) {
		lister := CreateProvider(CreateProviderOptions{
			ID:     "lister",
			Models: nil,
			Classifiers: ProviderClassifierMap{
				ClassifierAPI("test-classifier"): &ProviderClassifier{
					Classify: func(_ context.Context, model *ClassifierModel, _ ClassifierContext, _ ClassifierOptions) (ClassifierResult, error) {
						return ClassifierResult{API: model.API, Provider: model.Provider, Model: model.ID, Answers: ClassifierAnswers{}, StopReason: "stop"}, nil
					},
				},
				ClassifierAPI("unset-classifier"): nil,
			},
		})
		if !reflect.DeepEqual(lister.ClassifierAPIs, []ClassifierAPI{"test-classifier"}) {
			t.Fatalf("lister.ClassifierAPIs = %v, want [test-classifier]", lister.ClassifierAPIs)
		}
		if len(lister.ImageAPIs) != 0 || len(lister.ChatAPIs) != 0 {
			t.Fatalf("lister unexpected ImageAPIs=%v ChatAPIs=%v", lister.ImageAPIs, lister.ChatAPIs)
		}

		painter := CreateProvider(CreateProviderOptions{
			ID:     "painter",
			Models: nil,
			Images: ProviderImageAPIMap{
				ImageAPI("test-images"):  &ProviderImages{GenerateImages: func(context.Context, *ImageModel, ImagesContext, ImagesOptions) (AssistantImages, error) { return AssistantImages{}, nil }},
				ImageAPI("unset-images"): nil,
			},
		})
		if !reflect.DeepEqual(painter.ImageAPIs, []ImageAPI{"test-images"}) {
			t.Fatalf("painter.ImageAPIs = %v, want [test-images]", painter.ImageAPIs)
		}
		if len(painter.ClassifierAPIs) != 0 || len(painter.ChatAPIs) != 0 {
			t.Fatalf("painter unexpected ClassifierAPIs=%v ChatAPIs=%v", painter.ClassifierAPIs, painter.ChatAPIs)
		}
	})

	t.Run("lists chat APIs: map keys or single implementation creation-time models unchanged by refresh", func(t *testing.T) {
		streams := &ProviderStreams{
			Stream:       func(context.Context, *Model, TranscriptContext, StreamOptions) (*AssistantMessageEventStream, error) { return NewAssistantMessageEventStream(), nil },
			StreamSimple: func(context.Context, *Model, TranscriptContext, StreamOptions) (*AssistantMessageEventStream, error) { return NewAssistantMessageEventStream(), nil },
		}
		mapped := CreateProvider(CreateProviderOptions{
			ID:  "mapped",
			API: ProviderAPIMap{API("test-chat"): streams},
		})
		if !reflect.DeepEqual(mapped.ChatAPIs, []API{"test-chat"}) {
			t.Fatalf("mapped.ChatAPIs = %v, want [test-chat]", mapped.ChatAPIs)
		}

		chatM := func(id string, api API) *Model {
			return &Model{ID: id, DisplayName: id, ProviderMeta: ProviderMetadata{ProviderID: "single", API: api}}
		}
		clsM := &ClassifierModel{ID: "c", Name: "c", API: ClassifierAPI("test-classifier"), Provider: "single"}
		single := CreateProvider(CreateProviderOptions{
			ID:     "single",
			Models: []AnyModel{chatM("a", "test-chat"), chatM("b", "test-chat"), clsM},
			API:    streams,
			FetchModels: func(RefreshModelsContext) ([]AnyModel, error) {
				return []AnyModel{chatM("d", "other-chat")}, nil
			},
		})
		if !reflect.DeepEqual(single.ChatAPIs, []API{"test-chat"}) {
			t.Fatalf("single.ChatAPIs before refresh = %v, want [test-chat]", single.ChatAPIs)
		}
		if err := single.RefreshModels(RefreshModelsContext{
			AllowNetwork: true,
			Signal:       t.Context(),
			Publish: func(pub ModelsPublication) (bool, error) {
				if pub.Update != nil {
					pub.Update()
				}
				return true, nil
			},
		}); err != nil {
			t.Fatalf("RefreshModels: %v", err)
		}
		gotModels, err := single.GetModels()
		if err != nil {
			t.Fatalf("GetModels: %v", err)
		}
		var ids []string
		for _, m := range gotModels {
			ids = append(ids, m.ID)
		}
		if !slices.Contains(ids, "d") {
			t.Fatalf("single.GetModels() after refresh = %v, want to contain d", ids)
		}
		if !reflect.DeepEqual(single.ChatAPIs, []API{"test-chat"}) {
			t.Fatalf("single.ChatAPIs after refresh = %v, want [test-chat]", single.ChatAPIs)
		}
	})

	t.Run("registers every built-in classifier and image API in compat registries", func(t *testing.T) {
		RegisterBuiltInClassifierAPIProviders()
		for _, api := range []ClassifierAPI{
			"typesafe-system-one",
			"cloudflare-workers-ai-system-one",
			"llama-cpp-classify",
			"openai-decisions",
			"pi-decision",
		} {
			got, ok := GetClassifierAPIProvider(api)
			if !ok || got.API != api {
				t.Errorf("GetClassifierAPIProvider(%q) = (%+v, %v)", api, got, ok)
			}
		}
		RegisterBuiltInImagesAPIProviders()
		for _, api := range []ImageAPI{
			"openrouter-chat-images",
			"openrouter-images",
			"pi-image",
		} {
			got, ok := GetImagesAPIProvider(api)
			if !ok || got.API != api {
				t.Errorf("GetImagesAPIProvider(%q) = (%+v, %v)", api, got, ok)
			}
		}
	})
}

// Ports packages/ai/test/cloudflare-workers-ai-system-one.test.ts (v1.12.0 delta):
// - @cf/cloudflare/clef-2 catalog pricing (0.24) and per-model image limits (clef-2: 32, clef/clef-flash/clef-omni: 4).
func TestV112_CloudflareWorkersAISystemOne_Clef2AndPerModelImageLimits(t *testing.T) {
	const clefOutput = `{"model":"clef-1.0","answers":{"is_urgent":{"type":"noul","noul":0.95},"department":{"type":"choice","choice":"billing","confidence":0.8,"probabilities":{"billing":0.87,"technical":0.13}}},"usage":{"input_tokens":426,"output_tokens":73}}`

	t.Run("runs @cf/cloudflare/clef-2 through /ai/run with 0.24 input pricing", func(t *testing.T) {
		models, _ := cloudflareClassifierSetup(t)
		clef2, _ := models.GetModelOfType(ModelTypeClassifier, "cloudflare-workers-ai", "@cf/cloudflare/clef-2").(*ClassifierModel)
		if clef2 == nil {
			t.Fatal("missing Cloudflare @cf/cloudflare/clef-2 model")
		}
		if math.Abs(clef2.Cost.Input-0.24) > 1e-9 {
			t.Fatalf("clef-2 input cost = %v, want 0.24", clef2.Cost.Input)
		}
		result := models.Classify(t.Context(), clef2, cloudflareTestContext(), cloudflareClassifierOptions(func(r *http.Request) (*http.Response, error) {
			return clsJSON(200, `{"result":`+clefOutput+`,"success":true}`), nil
		}))
		if result.StopReason != "stop" {
			t.Fatalf("result.StopReason = %q (err=%q), want stop", result.StopReason, result.ErrorMessage)
		}
		if result.Usage == nil || math.Abs(result.Usage.Cost.Input-426*0.24/1_000_000) > 1e-12 {
			t.Fatalf("usage = %+v", result.Usage)
		}
	})

	for _, tc := range []struct {
		id        string
		maxImages int
	}{
		{"@cf/cloudflare/clef-2", 32},
		{"@cf/cloudflare/clef", 4},
		{"@cf/cloudflare/clef-flash", 4},
		{"@cf/cloudflare/clef-omni", 4},
	} {
		t.Run("rejects more images than "+tc.id+" takes before sending", func(t *testing.T) {
			models, _ := cloudflareClassifierSetup(t)
			clef, _ := models.GetModelOfType(ModelTypeClassifier, "cloudflare-workers-ai", tc.id).(*ClassifierModel)
			if clef == nil {
				t.Fatalf("missing Cloudflare %s model", tc.id)
			}
			if clef.InputLimits == nil || clef.InputLimits.Images == nil || clef.InputLimits.Images.MaxPerRequest != tc.maxImages {
				t.Fatalf("maxPerRequest = %+v, want %d", clef.InputLimits, tc.maxImages)
			}
			calls := 0
			fetch := func(*http.Request) (*http.Response, error) {
				calls++
				return clsJSON(200, `{"result":`+clefOutput+`,"success":true}`), nil
			}
			img := ImageContent{MimeType: "image/png", Data: "cG5n"}
			ctxAt := cloudflareTestContext()
			ctxAt.Images = slices.Repeat([]ImageContent{img}, tc.maxImages)
			atLimit := models.Classify(t.Context(), clef, ctxAt, cloudflareClassifierOptions(fetch))
			if atLimit.StopReason != "stop" || calls != 1 {
				t.Fatalf("atLimit = (stop=%q, err=%q, calls=%d), want (stop, 1)", atLimit.StopReason, atLimit.ErrorMessage, calls)
			}

			ctxOver := cloudflareTestContext()
			ctxOver.Images = slices.Repeat([]ImageContent{img}, tc.maxImages+1)
			overLimit := models.Classify(t.Context(), clef, ctxOver, cloudflareClassifierOptions(fetch))
			wantErr := fmt.Sprintf("Cloudflare Workers AI accepts at most %d images for %s, got %d", tc.maxImages, tc.id, tc.maxImages+1)
			if calls != 1 || overLimit.StopReason != "error" || overLimit.ErrorMessage != wantErr {
				t.Fatalf("overLimit = (calls=%d, stop=%q, err=%q), want (1, error, %q)", calls, overLimit.StopReason, overLimit.ErrorMessage, wantErr)
			}
		})
	}
}

// Ports packages/ai/test/google-thinking-level-map.test.ts (v1.12.0 delta):
// - compat.thinkingConfig="level" for unversioned model ID (gemini-helium) on Google and Vertex
// - compat.thinkingConfig="budget" for gemini-4-argon regardless of model ID.
func TestV112_GoogleThinkingLevelMap_CompatOverridesModelID(t *testing.T) {
	capture := func(t *testing.T, vertex bool, model *Model, level ModelThinkingLevel, budgets *ThinkingBudgets) map[string]any {
		t.Helper()
		var provider Provider
		if vertex {
			provider = NewGoogleVertexProvider(GoogleVertexConfig{
				APIKey:           "test",
				Model:            model.ID,
				ProviderID:       "google-vertex",
				BaseURL:          "https://example.invalid/v1",
				ThinkingLevelMap: model.ThinkingLevelMap,
				ModelMetadata:    model,
			})
		} else {
			provider = NewGoogleProvider(GoogleConfig{
				APIKey:           "test",
				Model:            model.ID,
				ProviderID:       "google",
				BaseURL:          "https://example.invalid/v1beta",
				ThinkingLevelMap: model.ThinkingLevelMap,
				ModelMetadata:    model,
			})
		}
		captured := errors.New("payload captured")
		var thinkingCfg map[string]any
		opts := StreamOptions{
			IsReasoning:     true,
			Thinking:        level.ReasoningOption(),
			ThinkingBudgets: budgets,
			OnPayload: func(value any, _ *Model) (any, error) {
				req := value.(map[string]any)
				cfg := req["config"].(map[string]any)
				raw, _ := json.Marshal(cfg["thinkingConfig"])
				_ = json.Unmarshal(raw, &thinkingCfg)
				return nil, captured
			},
		}
		_, err := provider.Stream(t.Context(), NormalizeContext(Context{Messages: []Message{UserMessage{Content: UserText("Hello")}}}), opts)
		if !errors.Is(err, captured) {
			t.Fatalf("capture error = %v", err)
		}
		return thinkingCfg
	}

	t.Run("sends thinking levels for unversioned model ID when compat.thinkingConfig is level", func(t *testing.T) {
		googleHelium := &Model{
			ID:               "gemini-helium",
			ThinkingLevelMap: ThinkingLevelMap{ThinkingMinimal: new("minimal"), ThinkingXHigh: new("xhigh")},
			ProviderMeta:     ProviderMetadata{ProviderID: "google", API: APIGoogleGenerativeAI, Reasoning: true, Compat: &ModelCompat{ThinkingConfig: "level"}},
		}
		vertexHelium := &Model{
			ID:               "gemini-helium",
			ThinkingLevelMap: ThinkingLevelMap{ThinkingXHigh: new("xhigh")},
			ProviderMeta:     ProviderMetadata{ProviderID: "google-vertex", API: APIGoogleVertex, Reasoning: true, Compat: &ModelCompat{ThinkingConfig: "level"}},
		}
		gCfg := capture(t, false, googleHelium, ThinkingMinimal, nil)
		vCfg := capture(t, true, vertexHelium, ThinkingXHigh, nil)
		if gCfg["thinkingLevel"] != "MINIMAL" || gCfg["thinkingBudget"] != nil {
			t.Fatalf("google thinkingConfig = %+v, want thinkingLevel=MINIMAL and no thinkingBudget", gCfg)
		}
		if vCfg["thinkingLevel"] != "XHIGH" || vCfg["thinkingBudget"] != nil {
			t.Fatalf("vertex thinkingConfig = %+v, want thinkingLevel=XHIGH and no thinkingBudget", vCfg)
		}
	})

	t.Run("sends token budgets when compat.thinkingConfig is budget whatever the model ID", func(t *testing.T) {
		argon := &Model{
			ID:           "gemini-4-argon",
			ProviderMeta: ProviderMetadata{ProviderID: "google", API: APIGoogleGenerativeAI, Reasoning: true, Compat: &ModelCompat{ThinkingConfig: "budget"}},
		}
		cfg := capture(t, false, argon, ThinkingHigh, &ThinkingBudgets{High: 1234})
		if cfg["thinkingBudget"] != float64(1234) || cfg["thinkingLevel"] != nil {
			t.Fatalf("argon thinkingConfig = %+v, want thinkingBudget=1234 and no thinkingLevel", cfg)
		}
	})
}

// Ports packages/ai/test/identity.test.ts (v1.12.0 delta):
// - client token on first-party pi.dev and subdomains only, not notpi.dev / pi.dev.example.com / invalid URLs
// - withClientIdentity + request identity merging client on radius.pi.dev.
func TestV112_Identity_FirstPartyClientTokenAndWrapperMerge(t *testing.T) {
	ua := func(baseURL string, id *ClientIdentity) string {
		merged := MergeClientIdentity(&ClientIdentity{UserAgent: new(UserAgentShort)}, id)
		return GetIdentityHeaders(ClientIdentityTarget{Provider: "custom", BaseURL: baseURL}, merged)["User-Agent"]
	}
	prod := pigidentity.UserAgentProduct
	cases := []struct {
		baseURL string
		id      *ClientIdentity
		want    string
	}{
		{"https://pi.dev/api", nil, prod + " pi-ai"},
		{"https://radius.pi.dev/v1", &ClientIdentity{Client: new("pi-coding-agent")}, prod + " pi-coding-agent"},
		{"https://radius.pi.dev/v1", &ClientIdentity{Client: new("")}, prod},
		{"https://openrouter.ai/api/v1", &ClientIdentity{Client: new("pi-coding-agent")}, prod},
		{"https://notpi.dev/v1", &ClientIdentity{Client: new("pi-coding-agent")}, prod},
		{"https://pi.dev.example.com/v1", &ClientIdentity{Client: new("pi-coding-agent")}, prod},
		{"not a url", &ClientIdentity{Client: new("pi-coding-agent")}, prod},
	}
	for _, tc := range cases {
		if got := ua(tc.baseURL, tc.id); got != tc.want {
			t.Errorf("User-Agent(%q, %+v) = %q, want %q", tc.baseURL, tc.id, got, tc.want)
		}
	}

	// Merging request identity over Models and WithClientIdentity wrapper on openrouter provider at radius.pi.dev.
	model := &Model{
		ID:          "test-model",
		DisplayName: "test-model",
		ProviderMeta: ProviderMetadata{
			ProviderID: "openrouter",
			API:        APIOpenAICompletions,
			BaseURL:    "https://radius.pi.dev/v1",
		},
	}
	var seenHeaders map[string]string
	models := CreateModels(CreateModelsOptions{
		Identity: &ClientIdentity{
			Attribution: &ClientAttribution{Name: "models", URL: "https://acme.example"},
			UserAgent:   new(UserAgentShort),
		},
	})
	models.SetProvider(CreateProvider(CreateProviderOptions{
		ID:     "openrouter",
		Models: []AnyModel{model},
		Auth: ProviderAuth{
			APIKey: &APIKeyAuth{
				Name: "API key",
				Resolve: func(context.Context, APIKeyAuthInput) (*AuthResult, error) {
					return &AuthResult{Source: "env", Auth: ModelAuth{APIKey: "k"}}, nil
				},
			},
		},
		API: &ProviderStreams{
			Stream: func(_ context.Context, m *Model, _ TranscriptContext, opts StreamOptions) (*AssistantMessageEventStream, error) {
				seenHeaders = GetIdentityHeaders(ClientIdentityTarget{Provider: m.ProviderMeta.ProviderID, BaseURL: m.ProviderMeta.BaseURL}, opts.Identity)
				s := NewAssistantMessageEventStream()
				s.End(&AssistantMessage{StopReason: StopReasonStop})
				return s, nil
			},
			StreamSimple: func(_ context.Context, m *Model, _ TranscriptContext, opts StreamOptions) (*AssistantMessageEventStream, error) {
				seenHeaders = GetIdentityHeaders(ClientIdentityTarget{Provider: m.ProviderMeta.ProviderID, BaseURL: m.ProviderMeta.BaseURL}, opts.Identity)
				s := NewAssistantMessageEventStream()
				s.End(&AssistantMessage{StopReason: StopReasonStop})
				return s, nil
			},
		},
	}))

	send := func(m ClientIdentityModels, reqID *ClientIdentity) map[string]string {
		seenHeaders = nil
		s := m.StreamSimple(t.Context(), model, Context{Messages: []Message{UserMessage{Content: UserText("hi")}}}, StreamOptions{
			APIKey:   "k",
			Identity: reqID,
		})
		if msg := s.Result(); msg.StopReason == StopReasonError {
			t.Fatalf("StreamSimple error: %s", msg.ErrorMessage)
		}
		return seenHeaders
	}

	fromModels := send(models, nil)
	if fromModels["User-Agent"] != prod+" pi-ai" || fromModels["X-OpenRouter-Title"] != "models" {
		t.Fatalf("fromModels = %v", fromModels)
	}
	wrapped := WithClientIdentity(models, ClientIdentity{
		Attribution: &ClientAttribution{Name: "wrapper", URL: "https://acme.example"},
		Client:      new("pi-durable"),
	})
	fromWrapper := send(wrapped, nil)
	if fromWrapper["User-Agent"] != prod+" pi-durable" || fromWrapper["X-OpenRouter-Title"] != "wrapper" {
		t.Fatalf("fromWrapper = %v", fromWrapper)
	}
	fromRequest := send(wrapped, &ClientIdentity{AttributionNull: true, Client: new("pi-coding-agent")})
	if fromRequest["User-Agent"] != prod+" pi-coding-agent" || fromRequest["X-OpenRouter-Title"] != "" {
		t.Fatalf("fromRequest = %v", fromRequest)
	}
}

// Ports packages/ai/test/models-runtime.test.ts (v1.12.0 delta):
// - CreateProvider forwards GetDefaultModelID
// - CheckAuth reads credential once without refreshing expired OAuth written between reads
// - Login forwards CatchRedirect to the login flow.
func TestV112_ModelsRuntime_DefaultModelCheckAuthAndCatchRedirect(t *testing.T) {
	t.Run("forwards GetDefaultModelID through CreateProvider", func(t *testing.T) {
		p := CreateProvider(CreateProviderOptions{
			ID: "custom",
			Models: []AnyModel{
				&Model{ID: "model-a", ProviderMeta: ProviderMetadata{ProviderID: "custom", API: APIOpenAICompletions}},
				&Model{ID: "model-b", ProviderMeta: ProviderMetadata{ProviderID: "custom", API: APIOpenAICompletions}},
			},
			GetDefaultModelID: func() string { return "model-b" },
			API: &ProviderStreams{
				Stream:       func(context.Context, *Model, TranscriptContext, StreamOptions) (*AssistantMessageEventStream, error) { return NewAssistantMessageEventStream(), nil },
				StreamSimple: func(context.Context, *Model, TranscriptContext, StreamOptions) (*AssistantMessageEventStream, error) { return NewAssistantMessageEventStream(), nil },
			},
		})
		if p.GetDefaultModelID == nil {
			t.Fatal("GetDefaultModelID is nil, want non-nil")
		}
		if got := p.GetDefaultModelID(); got != "model-b" {
			t.Fatalf("GetDefaultModelID() = %q, want model-b", got)
		}
	})

	t.Run("checks API key auth with the credential it read without reading again", func(t *testing.T) {
		stored := NewInMemoryCredentialStore()
		_, _ = stored.Modify(t.Context(), "both", func(*Credential) (*Credential, error) {
			return &Credential{Type: CredentialOAuth, Access: "expired", Refresh: "refresh", Expires: 0}, nil
		})
		reads := 0
		creds := &countingCredentialStore{
			inner: stored,
			onRead: func(ctx context.Context, providerID string) (*Credential, error) {
				reads++
				if reads == 1 {
					return nil, nil
				}
				return stored.Read(ctx, providerID)
			},
		}
		refreshes := 0
		models := CreateModels(CreateModelsOptions{Credentials: creds})
		noopStreams := &ProviderStreams{
			Stream:       func(context.Context, *Model, TranscriptContext, StreamOptions) (*AssistantMessageEventStream, error) { return NewAssistantMessageEventStream(), nil },
			StreamSimple: func(context.Context, *Model, TranscriptContext, StreamOptions) (*AssistantMessageEventStream, error) { return NewAssistantMessageEventStream(), nil },
		}
		models.SetProvider(CreateProvider(CreateProviderOptions{
			ID:  "both",
			API: noopStreams,
			Auth: ProviderAuth{
				APIKey: &APIKeyAuth{
					Name: "API key",
					Resolve: func(_ context.Context, _ APIKeyAuthInput) (*AuthResult, error) {
						return &AuthResult{Source: "env", Auth: ModelAuth{APIKey: "env-key"}}, nil
					},
				},
				OAuth: &OAuthAuth{
					Name: "OAuth",
					Refresh: func(_ context.Context, c Credential) (Credential, error) {
						refreshes++
						return c, nil
					},
					ToAuth: func(c Credential) (ModelAuth, error) { return ModelAuth{APIKey: c.Access}, nil },
				},
			},
		}))
		got, err := models.CheckAuth(t.Context(), "both")
		if err != nil {
			t.Fatalf("CheckAuth: %v", err)
		}
		if got == nil || got.Source != "env" || got.Type != CredentialAPIKey {
			t.Fatalf("CheckAuth = %+v, want {Source:env, Type:api_key}", got)
		}
		if reads != 1 || refreshes != 0 {
			t.Fatalf("reads=%d refreshes=%d, want reads=1 refreshes=0", reads, refreshes)
		}
	})

	t.Run("forwards CatchRedirect to the login flow", func(t *testing.T) {
		var seen []bool
		var requests []AuthRedirectAccepts
		models := CreateModels()
		noopStreams := &ProviderStreams{
			Stream:       func(context.Context, *Model, TranscriptContext, StreamOptions) (*AssistantMessageEventStream, error) { return NewAssistantMessageEventStream(), nil },
			StreamSimple: func(context.Context, *Model, TranscriptContext, StreamOptions) (*AssistantMessageEventStream, error) { return NewAssistantMessageEventStream(), nil },
		}
		models.SetProvider(CreateProvider(CreateProviderOptions{
			ID:  "p1",
			API: noopStreams,
			Auth: ProviderAuth{
				OAuth: &OAuthAuth{
					Name: "OAuth",
					Login: func(ctx context.Context, interaction AuthInteraction, _ LoginOptions) (Credential, error) {
						seen = append(seen, interaction.CatchRedirect != nil)
						if interaction.CatchRedirect != nil {
							_, _ = interaction.CatchRedirect(ctx, AuthRedirectRequest{Accepts: AuthRedirectAccepts{Type: "loopback"}})
						}
						return Credential{Type: CredentialOAuth, Access: "a", Refresh: "r", Expires: time.Now().Add(time.Minute).UnixMilli()}, nil
					},
					Refresh: func(_ context.Context, c Credential) (Credential, error) { return c, nil },
					ToAuth:  func(c Credential) (ModelAuth, error) { return ModelAuth{APIKey: c.Access}, nil },
				},
			},
		}))

		if _, err := models.Login(t.Context(), "p1", CredentialOAuth, AuthInteraction{
			Prompt: func(context.Context, AuthPrompt) (string, error) { return "unused", nil },
			Notify: func(AuthEvent) {},
			CatchRedirect: func(_ context.Context, req AuthRedirectRequest) (*AuthRedirect, error) {
				requests = append(requests, req.Accepts)
				return nil, nil
			},
		}); err != nil {
			t.Fatalf("Login with CatchRedirect: %v", err)
		}
		if _, err := models.Login(t.Context(), "p1", CredentialOAuth, AuthInteraction{
			Prompt: func(context.Context, AuthPrompt) (string, error) { return "unused", nil },
			Notify: func(AuthEvent) {},
		}); err != nil {
			t.Fatalf("Login without CatchRedirect: %v", err)
		}
		if !reflect.DeepEqual(requests, []AuthRedirectAccepts{{Type: "loopback"}}) {
			t.Fatalf("requests = %+v, want [{Type:loopback}]", requests)
		}
		if !reflect.DeepEqual(seen, []bool{true, false}) {
			t.Fatalf("seen = %v, want [true false]", seen)
		}
	})
}

type countingCredentialStore struct {
	inner  *InMemoryCredentialStore
	onRead func(context.Context, string) (*Credential, error)
}

func (s *countingCredentialStore) Read(ctx context.Context, providerID string) (*Credential, error) {
	return s.onRead(ctx, providerID)
}
func (s *countingCredentialStore) List(ctx context.Context) ([]CredentialInfo, error) {
	return s.inner.List(ctx)
}
func (s *countingCredentialStore) Modify(ctx context.Context, providerID string, fn func(*Credential) (*Credential, error)) (*Credential, error) {
	return s.inner.Modify(ctx, providerID, fn)
}
func (s *countingCredentialStore) Delete(ctx context.Context, providerID string) error {
	return s.inner.Delete(ctx, providerID)
}

// Ports packages/ai/test/openai-completions-tool-choice.test.ts (v1.12.0 delta):
// - z.ai glm-5.3, glm-5.3-flash, glm-5.4 compat.zaiToolStream, max_tokens, and glm-5.3 reasoning_effort mapping.
func TestV112_OpenAICompletions_ZaiGLM53AndGLM54MetadataAndThinking(t *testing.T) {
	for _, id := range []string{"glm-5.3", "glm-5.3-flash", "glm-5.4"} {
		m := GetBuiltinModel("zai", id)
		if m == nil {
			t.Fatalf("missing zai/%s", id)
		}
		if m.ProviderMeta.Compat == nil || m.ProviderMeta.Compat.ZaiToolStream == nil || !*m.ProviderMeta.Compat.ZaiToolStream {
			t.Errorf("zai/%s compat.zaiToolStream = %+v, want true", id, m.ProviderMeta.Compat)
		}
	}
	for _, id := range []string{"glm-5.3-flash", "glm-5.4"} {
		m := GetBuiltinModel("zai", id)
		if m == nil || m.ProviderMeta.Compat == nil || m.ProviderMeta.Compat.MaxTokensField != "max_tokens" {
			t.Errorf("zai/%s compat.maxTokensField != max_tokens", id)
		}
	}
	// Verify glm-5.3 thinking level map and effective reasoning_effort clamping (low->low, medium->high, high->high, max->max).
	glm53 := GetBuiltinModel("zai", "glm-5.3")
	if glm53 == nil {
		t.Fatal("missing zai/glm-5.3")
	}
	for _, tc := range []struct {
		level ModelThinkingLevel
		want  string
	}{
		{ThinkingLow, "low"},
		{ThinkingMedium, "high"},
		{ThinkingHigh, "high"},
		{ThinkingMax, "max"},
	} {
		clamped := ClampThinkingLevel(glm53, tc.level)
		gotPtr, ok := glm53.ThinkingLevelMap[clamped]
		if !ok || gotPtr == nil || *gotPtr != tc.want {
			t.Errorf("glm-5.3 ClampThinkingLevel(%s)=%s -> ThinkingLevelMap = %v (ok=%v), want %q", tc.level, clamped, gotPtr, ok, tc.want)
		}
	}
}

// Ports packages/ai/test/providers.test.ts (v1.12.0 delta):
// - Every amazon-bedrock built-in model that supports image input has inputLimits.images.maxPerMessage == 20.
func TestV112_BuiltinProviders_AmazonBedrockImageModelsMaxPerMessage20(t *testing.T) {
	var imageModels []*Model
	for _, m := range GetBuiltinModels("amazon-bedrock") {
		if slices.Contains(m.Input, ModelInputModality("image")) {
			imageModels = append(imageModels, m)
		}
	}
	if len(imageModels) == 0 {
		t.Fatal("expected at least one amazon-bedrock image model")
	}
	for _, m := range imageModels {
		if m.InputLimits == nil || m.InputLimits.Images == nil || m.InputLimits.Images.MaxPerMessage != 20 {
			t.Errorf("amazon-bedrock/%s inputLimits.images.maxPerMessage = %+v, want 20", m.ID, m.InputLimits)
		}
	}
}

// Ports packages/ai/test/supports-xhigh.test.ts (v1.12.0 delta):
// - claude-opus-5-6 and claude-sonnet-5-6 pricing, contextWindow, maxTokens, compat flags, and thinking levels.
func TestV112_SupportsXHigh_ClaudeOpus56AndSonnet56(t *testing.T) {
	wantLevels := []ModelThinkingLevel{ThinkingLow, ThinkingMedium, ThinkingHigh, ThinkingXHigh, ThinkingMax}
	for _, tc := range []struct {
		id   string
		cost ModelCost
	}{
		{"claude-opus-5-6", ModelCost{Input: 4, Output: 20, CacheRead: 0.2, CacheWrite: 5}},
		{"claude-sonnet-5-6", ModelCost{Input: 2, Output: 10, CacheRead: 0.1, CacheWrite: 2.5}},
	} {
		t.Run(tc.id, func(t *testing.T) {
			m := GetBuiltinModel("anthropic", tc.id)
			if m == nil {
				t.Fatalf("missing anthropic/%s", tc.id)
			}
			gotCost := ModelCost{
				Input:      m.Capabilities.InputCostPer1M,
				Output:     m.Capabilities.OutputCostPer1M,
				CacheRead:  m.Capabilities.CacheReadCostPer1M,
				CacheWrite: m.Capabilities.CacheWriteCostPer1M,
			}
			if !reflect.DeepEqual(gotCost, tc.cost) {
				t.Errorf("cost = %+v, want %+v", gotCost, tc.cost)
			}
			if m.Capabilities.ContextWindow != 1_000_000 || m.Capabilities.MaxOutputTokens != 128_000 {
				t.Errorf("window/maxTokens = (%d, %d), want (1000000, 128000)", m.Capabilities.ContextWindow, m.Capabilities.MaxOutputTokens)
			}
			c := m.ProviderMeta.Compat
			if c == nil ||
				c.ForceAdaptiveThinking == nil || !*c.ForceAdaptiveThinking ||
				c.SupportsMidConvoEffort == nil || !*c.SupportsMidConvoEffort ||
				c.SupportsMidConvoSystemMessages == nil || !*c.SupportsMidConvoSystemMessages ||
				c.SupportsMidConvoToolChanges == nil || !*c.SupportsMidConvoToolChanges ||
				c.SupportsTemperature == nil || *c.SupportsTemperature {
				t.Errorf("unexpected compat = %+v", c)
			}
			if got := GetSupportedThinkingLevels(m); !reflect.DeepEqual(got, wantLevels) {
				t.Errorf("GetSupportedThinkingLevels = %v, want %v", got, wantLevels)
			}
		})
	}
}

// Ports packages/ai/test/radius-oauth.test.ts (v1.12.0 delta):
// - select prompt default="browser", product param on authorize & device flow, gateway mismatch refusal,
// - app CatchRedirect (catch, wrong state, decline -> own listener, cancel) and pasted redirect URL handling.
func TestV112_RadiusOAuth_BrowserDefaultProductAndCatchRedirect(t *testing.T) {
	t.Run("names browser login its method choice default", func(t *testing.T) {
		var asked []OAuthSelectPrompt
		oauth := CreateRadiusOAuth(RadiusOAuthOptions{ID: "radius", Name: "Radius", Gateway: "https://radius.example"})
		_, err := oauth.LoginContext(t.Context(), OAuthLoginCallbacks{
			OnSelect: func(prompt OAuthSelectPrompt) (string, error) {
				asked = append(asked, prompt)
				return "", errors.New("Login cancelled")
			},
		})
		if err == nil || err.Error() != "Login cancelled" {
			t.Fatalf("err = %v, want Login cancelled", err)
		}
		if len(asked) != 1 || asked[0].Default != RadiusLoginMethodBrowser || len(asked[0].Options) != 2 || asked[0].Options[0].ID != RadiusLoginMethodBrowser || asked[0].Options[1].ID != RadiusLoginMethodDeviceCode {
			t.Fatalf("asked = %+v", asked)
		}
	})

	t.Run("names app product on browser authorization request and device flow", func(t *testing.T) {
		var deviceProducts []string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/v1/oauth":
				writeRadiusJSON(w, 200, map[string]any{"authorizationEndpoint": "https://radius.example/authorize"})
			case "/v1/oauth/device":
				_ = r.ParseForm()
				deviceProducts = append(deviceProducts, r.PostForm.Get("product"))
				writeRadiusJSON(w, 400, map[string]any{"error": "invalid_request"})
			default:
				t.Errorf("unexpected path %s", r.URL.Path)
			}
		}))
		defer server.Close()
		oauth := CreateRadiusOAuth(RadiusOAuthOptions{ID: "radius", Name: "Radius", Gateway: server.URL, Product: "pi-roam"})

		ctx, cancel := context.WithCancel(t.Context())
		var authURL *url.URL
		_, err := oauth.LoginContext(ctx, OAuthLoginCallbacks{
			OnSelect: selectRadiusMethod(RadiusLoginMethodBrowser),
			OnAuth: func(info OAuthAuthInfo) {
				authURL, _ = url.Parse(info.URL)
				cancel()
			},
		})
		if err == nil {
			t.Fatal("expected aborted browser login error")
		}
		if authURL == nil || authURL.Query().Get("product") != "pi-roam" {
			t.Fatalf("authURL = %v, want product=pi-roam", authURL)
		}

		_, err = oauth.LoginContext(t.Context(), OAuthLoginCallbacks{
			OnSelect: selectRadiusMethod(RadiusLoginMethodDeviceCode),
		})
		if err == nil {
			t.Fatal("expected device flow error")
		}
		if !reflect.DeepEqual(deviceProducts, []string{"pi-roam"}) {
			t.Fatalf("deviceProducts = %v, want [pi-roam]", deviceProducts)
		}
	})

	t.Run("refuses another gateway credential without HTTP calls and accepts legacy credential in ToAuth", func(t *testing.T) {
		var calls atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			writeRadiusJSON(w, 200, map[string]any{})
		}))
		defer server.Close()

		oauth := CreateRadiusOAuth(RadiusOAuthOptions{ID: "radius", Name: "Radius", Gateway: server.URL + "/"})
		otherGW, _ := json.Marshal("https://other-radius.example")
		creds := OAuthCredentials{
			Access:  "secret-access",
			Refresh: "secret-refresh",
			Expires: time.Now().Add(time.Minute).UnixMilli(),
			Extra:   map[string]json.RawMessage{"gateway": otherGW},
		}
		cred, err := credentialFromOAuth(creds)
		if err != nil {
			t.Fatal(err)
		}
		wantMsg := fmt.Sprintf("This Radius sign-in is from https://other-radius.example, not %s. Sign in to Radius again.", radiusGatewayOrigin(server.URL))
		_, err1 := oauth.RefreshTokenContext(t.Context(), creds)
		_, err2 := oauth.ToAuth(cred)
		for i, e := range []error{err1, err2} {
			if e == nil || e.Error() != wantMsg || strings.Contains(e.Error(), "secret") {
				t.Errorf("case %d: err = %v, want %q without secret", i, e, wantMsg)
			}
		}
		if calls.Load() != 0 {
			t.Fatalf("HTTP calls = %d, want 0", calls.Load())
		}
		// Legacy credential without gateway is accepted by ToAuth.
		auth, err := oauth.ToAuth(Credential{Type: CredentialOAuth, Access: "old-access", Refresh: "r", Expires: 0})
		if err != nil || auth.APIKey != "old-access" {
			t.Fatalf("legacy ToAuth = (%+v, %v), want apiKey=old-access", auth, err)
		}
	})

	stubGateway := func(t *testing.T) (*httptest.Server, *[]url.Values) {
		t.Helper()
		var mu sync.Mutex
		var exchanges []url.Values
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/v1/oauth":
				writeRadiusJSON(w, 200, map[string]any{"authorizationEndpoint": "https://radius.example/authorize"})
			case "/v1/oauth/token":
				_ = r.ParseForm()
				mu.Lock()
				exchanges = append(exchanges, r.PostForm)
				mu.Unlock()
				writeRadiusJSON(w, 200, map[string]any{
					"access_token":  "access:" + r.PostForm.Get("code"),
					"refresh_token": "refresh",
					"expires_in":    3600,
				})
			default:
				t.Errorf("unexpected path %s", r.URL.Path)
			}
		}))
		t.Cleanup(server.Close)
		return server, &exchanges
	}

	t.Run("sends browser back to app CatchRedirect and stops catcher on completion", func(t *testing.T) {
		server, exchanges := stubGateway(t)
		const appURI = "http://127.0.0.1:8080/auth/callback"
		deliverCh := make(chan string, 1)
		var catcherCtx context.Context
		var gotReq AuthRedirectRequest
		var progress []string

		oauth := CreateRadiusOAuth(RadiusOAuthOptions{ID: "radius", Name: "Radius", Gateway: server.URL})
		creds, err := oauth.LoginContext(t.Context(), OAuthLoginCallbacks{
			OnSelect:   selectRadiusMethod(RadiusLoginMethodBrowser),
			OnProgress: func(msg string) { progress = append(progress, msg) },
			OnAuth: func(info OAuthAuthInfo) {
				u, _ := url.Parse(info.URL)
				deliverCh <- fmt.Sprintf("%s?code=app-code&state=%s", appURI, u.Query().Get("state"))
			},
			OnManualCodeInputContext: func(ctx context.Context) (string, error) {
				<-ctx.Done()
				return "", ctx.Err()
			},
			CatchRedirect: func(ctx context.Context, req AuthRedirectRequest) (*AuthRedirect, error) {
				catcherCtx = ctx
				gotReq = req
				return &AuthRedirect{
					URI: appURI,
					Wait: func(waitCtx context.Context) (string, error) {
						select {
						case redirected := <-deliverCh:
							return redirected, nil
						case <-waitCtx.Done():
							return "", waitCtx.Err()
						}
					},
				}, nil
			},
		})
		if err != nil {
			t.Fatalf("LoginContext: %v", err)
		}
		if creds.Access != "access:app-code" {
			t.Fatalf("creds.Access = %q, want access:app-code", creds.Access)
		}
		if gotReq.Accepts.Type != "loopback" || gotReq.State == nil || *gotReq.State == "" {
			t.Fatalf("gotReq = %+v", gotReq)
		}
		if len(*exchanges) != 1 || (*exchanges)[0].Get("redirect_uri") != appURI {
			t.Fatalf("exchanges = %+v, want redirect_uri=%s", *exchanges, appURI)
		}
		for _, p := range progress {
			if strings.HasPrefix(p, "Listening") {
				t.Errorf("unexpected Listening progress when app caught redirect: %q", p)
			}
		}
		if catcherCtx == nil || catcherCtx.Err() == nil {
			t.Fatal("catcher context was not cancelled after login completed")
		}
	})

	t.Run("refuses caught redirect with wrong state", func(t *testing.T) {
		server, exchanges := stubGateway(t)
		const appURI = "http://127.0.0.1:8080/auth/callback"
		deliverCh := make(chan string, 1)
		oauth := CreateRadiusOAuth(RadiusOAuthOptions{ID: "radius", Name: "Radius", Gateway: server.URL})
		_, err := oauth.LoginContext(t.Context(), OAuthLoginCallbacks{
			OnSelect: selectRadiusMethod(RadiusLoginMethodBrowser),
			OnAuth: func(OAuthAuthInfo) {
				deliverCh <- appURI + "?code=app-code&state=other"
			},
			OnManualCodeInputContext: func(ctx context.Context) (string, error) {
				<-ctx.Done()
				return "", ctx.Err()
			},
			CatchRedirect: func(context.Context, AuthRedirectRequest) (*AuthRedirect, error) {
				return &AuthRedirect{
					URI:  appURI,
					Wait: func(context.Context) (string, error) { return <-deliverCh, nil },
				}, nil
			},
		})
		if err == nil || !strings.Contains(err.Error(), "State mismatch") {
			t.Fatalf("err = %v, want State mismatch", err)
		}
		if len(*exchanges) != 0 {
			t.Fatalf("exchanges = %d, want 0", len(*exchanges))
		}
	})

	t.Run("listens itself when app CatchRedirect declines", func(t *testing.T) {
		server, exchanges := stubGateway(t)
		var catcherCtx context.Context
		var gotRedirectURI string
		pageStatusCh := make(chan int, 1)

		oauth := CreateRadiusOAuth(RadiusOAuthOptions{ID: "radius", Name: "Radius", Gateway: server.URL})
		creds, err := oauth.LoginContext(t.Context(), OAuthLoginCallbacks{
			OnSelect: selectRadiusMethod(RadiusLoginMethodBrowser),
			OnAuth: func(info OAuthAuthInfo) {
				u, _ := url.Parse(info.URL)
				gotRedirectURI = u.Query().Get("redirect_uri")
				state := u.Query().Get("state")
				go func() {
					resp, reqErr := http.Get(fmt.Sprintf("%s?code=own-code&state=%s", gotRedirectURI, state))
					if reqErr == nil {
						pageStatusCh <- resp.StatusCode
						_ = resp.Body.Close()
					}
				}()
			},
			OnManualCodeInputContext: func(ctx context.Context) (string, error) {
				<-ctx.Done()
				return "", ctx.Err()
			},
			CatchRedirect: func(ctx context.Context, _ AuthRedirectRequest) (*AuthRedirect, error) {
				catcherCtx = ctx
				return nil, nil
			},
		})
		if err != nil {
			t.Fatalf("LoginContext: %v", err)
		}
		if creds.Access != "access:own-code" {
			t.Fatalf("creds.Access = %q, want access:own-code", creds.Access)
		}
		if status := <-pageStatusCh; status != http.StatusOK {
			t.Fatalf("callback page status = %d, want 200", status)
		}
		if !regexp.MustCompile(`^http://127\.0\.0\.1:\d+/oauth/callback$`).MatchString(gotRedirectURI) {
			t.Fatalf("redirectURI = %q", gotRedirectURI)
		}
		if catcherCtx == nil || catcherCtx.Err() == nil {
			t.Fatal("catcher context not cancelled")
		}
		if len(*exchanges) != 1 {
			t.Fatalf("exchanges = %d, want 1", len(*exchanges))
		}
	})

	t.Run("finishes with pasted redirect URL and refuses wrong state, non-URL, or provider error", func(t *testing.T) {
		server, exchanges := stubGateway(t)
		oauth := CreateRadiusOAuth(RadiusOAuthOptions{ID: "radius", Name: "Radius", Gateway: server.URL})
		paste := func(build func(redirectURI, state string) string) (OAuthCredentials, error) {
			authCh := make(chan [2]string, 1)
			return oauth.LoginContext(t.Context(), OAuthLoginCallbacks{
				OnSelect: selectRadiusMethod(RadiusLoginMethodBrowser),
				OnAuth: func(info OAuthAuthInfo) {
					u, _ := url.Parse(info.URL)
					authCh <- [2]string{u.Query().Get("redirect_uri"), u.Query().Get("state")}
				},
				OnManualCodeInputContext: func(ctx context.Context) (string, error) {
					select {
					case pair := <-authCh:
						return build(pair[0], pair[1]), nil
					case <-ctx.Done():
						return "", ctx.Err()
					}
				},
			})
		}

		if _, err := paste(func(uri, _ string) string { return uri + "?code=pasted-code&state=other" }); err == nil || !strings.Contains(err.Error(), "State mismatch") {
			t.Fatalf("wrong state err = %v, want State mismatch", err)
		}
		if len(*exchanges) != 0 {
			t.Fatalf("exchanges after wrong state = %d, want 0", len(*exchanges))
		}
		if _, err := paste(func(string, string) string { return "pasted-code" }); err == nil || !strings.Contains(err.Error(), "Expected the full address") {
			t.Fatalf("non-URL err = %v, want Expected the full address", err)
		}
		if _, err := paste(func(uri, state string) string { return uri + "?error=access_denied&error_description=denied&state=" + state }); err == nil || !strings.Contains(err.Error(), "Radius authorization failed: denied") {
			t.Fatalf("provider error err = %v, want Radius authorization failed: denied", err)
		}
		if len(*exchanges) != 0 {
			t.Fatalf("exchanges after provider error = %d, want 0", len(*exchanges))
		}
		creds, err := paste(func(uri, state string) string { return uri + "?code=pasted-code&state=" + state })
		if err != nil || creds.Access != "access:pasted-code" {
			t.Fatalf("valid paste = (%+v, %v), want access:pasted-code", creds, err)
		}
		if len(*exchanges) != 1 || !regexp.MustCompile(`^http://127\.0\.0\.1:\d+/oauth/callback$`).MatchString((*exchanges)[0].Get("redirect_uri")) {
			t.Fatalf("exchanges = %+v", *exchanges)
		}
	})

	t.Run("stops app catcher when login is cancelled", func(t *testing.T) {
		server, _ := stubGateway(t)
		ctx, cancel := context.WithCancel(t.Context())
		var catcherCtx context.Context
		oauth := CreateRadiusOAuth(RadiusOAuthOptions{ID: "radius", Name: "Radius", Gateway: server.URL})
		_, err := oauth.LoginContext(ctx, OAuthLoginCallbacks{
			OnSelect: selectRadiusMethod(RadiusLoginMethodBrowser),
			OnAuth:   func(OAuthAuthInfo) { cancel() },
			OnManualCodeInputContext: func(c context.Context) (string, error) {
				<-c.Done()
				return "", c.Err()
			},
			CatchRedirect: func(c context.Context, _ AuthRedirectRequest) (*AuthRedirect, error) {
				catcherCtx = c
				return &AuthRedirect{
					URI: "http://127.0.0.1:8080/auth/callback",
					Wait: func(wc context.Context) (string, error) {
						<-wc.Done()
						return "", wc.Err()
					},
				}, nil
			},
		})
		if err == nil || (!errors.Is(err, context.Canceled) && !strings.Contains(err.Error(), "Login cancelled")) {
			t.Fatalf("err = %v, want context.Canceled or Login cancelled", err)
		}
		if catcherCtx == nil || catcherCtx.Err() == nil {
			t.Fatal("catcher context not aborted on cancellation")
		}
	})
}

// Ports packages/ai/test/radius-provider.test.ts (v1.12.0 delta):
// - defaultModel recommendation lifecycle (cleared on offline refresh or failed online refresh)
// - refuses to load catalog with another gateway's credential (code="oauth")
// - gateway-scoped catalog cache (source recorded, restores only matching gateway, discards unmarked cache)
// - legacy credential with gatewayConfig restores nothing offline; first online refresh stores catalog with source.
func TestV112_RadiusProvider_DefaultModelGatewayCacheAndLegacyCredential(t *testing.T) {
	t.Run("keeps defaultModel recommendation only for a successful authenticated refresh", func(t *testing.T) {
		const configWithDefault = `{"baseUrl":"https://radius.example/v1","defaultModel":"organization-only","models":[
			{"id":"balanced","name":"Fresh Balanced","reasoning":true,"input":["text"],"cost":{"input":1,"output":2,"cacheRead":0.1,"cacheWrite":0},"contextWindow":424242,"maxTokens":32000},
			{"id":"organization-only","name":"Organization Only","reasoning":false,"input":["text"],"cost":{"input":0,"output":0,"cacheRead":0,"cacheWrite":0},"contextWindow":128000,"maxTokens":16000}
		]}`
		var failNext atomic.Bool
		routeRadiusGateway(t, func(w http.ResponseWriter, r *http.Request) {
			if failNext.Swap(false) {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			w.Header().Set("content-type", "application/json")
			_, _ = io.WriteString(w, configWithDefault)
		})

		creds := NewInMemoryCredentialStore()
		_, _ = creds.Modify(t.Context(), "radius", func(*Credential) (*Credential, error) {
			return &Credential{Type: CredentialAPIKey, Key: "first"}, nil
		})
		models := CreateModels(CreateModelsOptions{Credentials: creds, ModelsStore: NewInMemoryModelsStore()})
		provider := NewRadiusProvider()
		models.SetProvider(provider)

		if res := models.Refresh(t.Context()); len(res.Errors) != 0 {
			t.Fatalf("first refresh errors: %+v", res.Errors)
		}
		if got := provider.GetDefaultModelID(); got != "organization-only" {
			t.Fatalf("GetDefaultModelID after online refresh = %q, want organization-only", got)
		}
		if res := models.Refresh(t.Context(), ModelsRefreshOptions{AllowNetwork: new(false)}); len(res.Errors) != 0 {
			t.Fatalf("offline refresh errors: %+v", res.Errors)
		}
		if got := provider.GetDefaultModelID(); got != "" {
			t.Fatalf("GetDefaultModelID after offline refresh = %q, want empty", got)
		}
		if models.GetModel("radius", "organization-only") == nil {
			t.Fatal("expected organization-only model to remain in catalog after offline refresh")
		}

		if res := models.Refresh(t.Context()); len(res.Errors) != 0 {
			t.Fatalf("second online refresh errors: %+v", res.Errors)
		}
		_, _ = creds.Modify(t.Context(), "radius", func(*Credential) (*Credential, error) {
			return &Credential{Type: CredentialAPIKey, Key: "second"}, nil
		})
		failNext.Store(true)
		_ = models.Refresh(t.Context())
		if got := provider.GetDefaultModelID(); got != "" {
			t.Fatalf("GetDefaultModelID after failed refresh = %q, want empty", got)
		}
	})

	t.Run("refuses to load catalog with another gateway credential", func(t *testing.T) {
		requests := routeRadiusGateway(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		})
		creds := NewInMemoryCredentialStore()
		otherGW, _ := json.Marshal("https://other-radius.example")
		_, _ = creds.Modify(t.Context(), "radius", func(*Credential) (*Credential, error) {
			return &Credential{
				Type:    CredentialOAuth,
				Access:  "secret-access",
				Refresh: "secret-refresh",
				Expires: time.Now().Add(time.Hour).UnixMilli(),
				Extra:   map[string]json.RawMessage{"gateway": otherGW},
			}, nil
		})
		models := CreateModels(CreateModelsOptions{Credentials: creds})
		models.SetProvider(NewRadiusProvider(RadiusProviderOptions{Gateway: "https://radius.example"}))

		res := models.Refresh(t.Context(), ModelsRefreshOptions{Providers: []string{"radius"}})
		rerr := res.Errors["radius"]
		var modelsErr *ModelsError
		if rerr == nil || !errors.As(rerr, &modelsErr) || modelsErr.Code != ModelsErrorOAuth || !strings.Contains(rerr.Error(), "Sign in to Radius again") {
			t.Fatalf("radius refresh error = %+v, want code=oauth containing 'Sign in to Radius again'", rerr)
		}
		if len(requests()) != 0 {
			t.Fatalf("requests = %d, want 0", len(requests()))
		}
	})

	t.Run("records gateway with catalog and restores only that gateway catalog", func(t *testing.T) {
		routeRadiusGateway(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("content-type", "application/json")
			_, _ = io.WriteString(w, radiusTestConfig)
		})
		store := NewInMemoryModelsStore()
		creds := NewInMemoryCredentialStore()
		_, _ = creds.Modify(t.Context(), "radius", func(*Credential) (*Credential, error) {
			return &Credential{Type: CredentialAPIKey, Key: "radius-key"}, nil
		})

		atA := CreateModels(CreateModelsOptions{Credentials: creds, ModelsStore: store})
		atA.SetProvider(NewRadiusProvider(RadiusProviderOptions{Gateway: "https://radius-a.example/"}))
		if res := atA.Refresh(t.Context(), ModelsRefreshOptions{Providers: []string{"radius"}}); len(res.Errors) != 0 {
			t.Fatalf("atA refresh errors: %+v", res.Errors)
		}
		entry, err := store.Read(t.Context(), "radius")
		if err != nil || entry == nil || entry.Source != "https://radius-a.example" {
			t.Fatalf("stored entry = %+v (err=%v), want source=https://radius-a.example", entry, err)
		}

		// Gateway B offline: A's catalog must not be restored.
		atB := CreateModels(CreateModelsOptions{Credentials: creds, ModelsStore: store})
		atB.SetProvider(NewRadiusProvider(RadiusProviderOptions{Gateway: "https://radius-b.example"}))
		_ = atB.Refresh(t.Context(), ModelsRefreshOptions{Providers: []string{"radius"}, AllowNetwork: new(false)})
		if got := atB.GetAllModels("radius"); len(got) != 0 {
			t.Fatalf("atB offline models = %d, want 0", len(got))
		}

		// Gateway A offline: restores A's catalog.
		atAAgain := CreateModels(CreateModelsOptions{Credentials: creds, ModelsStore: store})
		atAAgain.SetProvider(NewRadiusProvider(RadiusProviderOptions{Gateway: "https://radius-a.example"}))
		_ = atAAgain.Refresh(t.Context(), ModelsRefreshOptions{Providers: []string{"radius"}, AllowNetwork: new(false)})
		var ids []string
		for _, m := range atAAgain.GetModels("radius") {
			ids = append(ids, m.ID)
		}
		if !reflect.DeepEqual(ids, []string{"balanced", "organization-only"}) {
			t.Fatalf("atAAgain models = %v, want [balanced organization-only]", ids)
		}
	})

	t.Run("discards catalog cached without its gateway", func(t *testing.T) {
		store := NewInMemoryModelsStore()
		if err := store.Write(t.Context(), "radius", ModelsStoreEntry{
			Models:    GetRadiusAllModelsFromConfig("radius", radiusTestGatewayConfig(t)),
			CheckedAt: new(float64(time.Now().UnixMilli())),
		}); err != nil {
			t.Fatal(err)
		}
		models := CreateModels(CreateModelsOptions{ModelsStore: store})
		models.SetProvider(NewRadiusProvider(RadiusProviderOptions{Gateway: "https://radius.example"}))
		_ = models.Refresh(t.Context(), ModelsRefreshOptions{Providers: []string{"radius"}, AllowNetwork: new(false)})
		if got := models.GetAllModels("radius"); len(got) != 0 {
			t.Fatalf("models = %d, want 0", len(got))
		}
	})

	t.Run("restores nothing offline from legacy credential without gateway and stores source on first online refresh", func(t *testing.T) {
		requests := routeRadiusGateway(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("content-type", "application/json")
			_, _ = io.WriteString(w, radiusTestConfig)
		})
		creds := NewInMemoryCredentialStore()
		_, _ = creds.Modify(t.Context(), "radius", func(*Credential) (*Credential, error) {
			return &Credential{
				Type:    CredentialOAuth,
				Access:  "legacy-access",
				Refresh: "legacy-refresh",
				Expires: time.Now().Add(time.Hour).UnixMilli(),
				Extra:   map[string]json.RawMessage{"gatewayConfig": json.RawMessage(radiusTestConfig)},
			}, nil
		})
		store := NewInMemoryModelsStore()
		models := CreateModels(CreateModelsOptions{Credentials: creds, ModelsStore: store})
		models.SetProvider(NewRadiusProvider(RadiusProviderOptions{Gateway: "https://radius.example"}))

		_ = models.Refresh(t.Context(), ModelsRefreshOptions{Providers: []string{"radius"}, AllowNetwork: new(false)})
		if got := models.GetAllModels("radius"); len(got) != 0 {
			t.Fatalf("offline legacy models = %d, want 0", len(got))
		}
		if entry, _ := store.Read(t.Context(), "radius"); entry != nil {
			t.Fatalf("store entry after offline legacy refresh = %+v, want nil", entry)
		}

		res := models.Refresh(t.Context(), ModelsRefreshOptions{Providers: []string{"radius"}})
		if len(res.Errors) != 0 {
			t.Fatalf("online refresh errors = %+v", res.Errors)
		}
		var ids []string
		for _, m := range models.GetModels("radius") {
			ids = append(ids, m.ID)
		}
		if !reflect.DeepEqual(ids, []string{"balanced", "organization-only"}) {
			t.Fatalf("models = %v, want [balanced organization-only]", ids)
		}
		if entry, _ := store.Read(t.Context(), "radius"); entry == nil || entry.Source != "https://radius.example" {
			t.Fatalf("store entry = %+v, want source=https://radius.example", entry)
		}
		reqs := requests()
		if len(reqs) != 1 || reqs[0].URL != "https://radius.example/v1/config" {
			t.Fatalf("requests = %+v, want 1 request to https://radius.example/v1/config", reqs)
		}
	})
}
