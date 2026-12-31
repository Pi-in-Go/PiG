package coding

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/Pi-in-Go/PiG/ai"
)

const routingModelsJSON = `{"providers":{"native":{"baseUrl":"http://127.0.0.1:9/v1","models":[{"id":"local","api":"openai-completions"}]}}}`

var routingTestAuth = ai.ProviderAuth{APIKey: &ai.APIKeyAuth{Name: "Key", Resolve: func(context.Context, ai.APIKeyAuthInput) (*ai.AuthResult, error) {
	return &ai.AuthResult{Source: "test"}, nil
}}}

func routingRecordingStreams(calls *[]string) *ai.ProviderStreams {
	answer := func(_ context.Context, model *ai.Model, _ ai.TranscriptContext, _ ai.StreamOptions) (*ai.AssistantMessageEventStream, error) {
		*calls = append(*calls, model.ID)
		stream := ai.NewAssistantMessageEventStream()
		msg := &ai.AssistantMessage{Content: []ai.AssistantContentBlock{ai.TextContent{Text: "from base"}}, API: model.ProviderMeta.API, Provider: model.ProviderMeta.ProviderID, Model: model.ID, StopReason: ai.StopReasonStop}
		if err := stream.Push(ai.DoneEvent{Reason: ai.StopReasonStop, Message: msg}); err != nil {
			return nil, err
		}
		stream.End(msg)
		return stream, nil
	}
	return &ai.ProviderStreams{Stream: answer, StreamSimple: answer}
}

// An unlisted API must actually reach its implementation, not just refuse the request. A model on that API in the base catalog restores the base route.
func TestConfiguredChatAPIRoutesThroughTheLiveBaseCatalog(t *testing.T) {
	for _, tc := range []struct {
		api  ai.API
		body string
	}{{ai.APIOpenAICompletions, closedCompletionsOK}, {ai.APIOpenAIResponses, closedResponsesOK}} {
		t.Run(string(tc.api), func(t *testing.T) {
			server, requests := closedConnectionServer(t, closedConnectionAPI{okBody: tc.body}, 0)
			config := fmt.Sprintf(`{"providers":{"native":{"baseUrl":%q,"models":[{"id":"local","api":%q}]}}}`, server.URL, tc.api)
			services, _ := nativeCompatServices(t, config, nil)
			rt := services.ModelRuntime()
			var calls []string
			streams := routingRecordingStreams(&calls)
			var listed atomic.Bool
			base := &ai.ModelsProvider{ID: "native", Auth: routingTestAuth, Stream: streams.Stream, StreamSimple: streams.StreamSimple,
				GetModels: func() ([]*ai.Model, error) {
					if !listed.Load() {
						return nil, nil
					}
					return []*ai.Model{{ID: "sibling", ProviderMeta: ai.ProviderMetadata{ProviderID: "native", API: tc.api, BaseURL: server.URL}}}, nil
				},
			}
			if err := rt.RegisterNativeProvider(base); err != nil {
				t.Fatal(err)
			}
			model := rt.GetModel("native", "local")
			if model == nil {
				t.Fatal("configured model not found")
			}
			request := ai.Context{Messages: []ai.Message{ai.UserMessage{Content: ai.UserText("hello")}}}
			opts := ai.StreamOptions{APIKey: "test-key"}
			for _, onBase := range []bool{false, true, false} {
				listed.Store(onBase)
				before := requests.Load()
				calls = nil
				want := "recovered after retry"
				if onBase {
					want = "from base"
				}
				for _, result := range []*ai.AssistantMessage{rt.Complete(t.Context(), model, request, opts), rt.CompleteSimple(t.Context(), model, request, opts)} {
					if result.StopReason != ai.StopReasonStop || lateProviderText(result) != want {
						t.Fatalf("listed=%v: got %+v, want %q", onBase, result, want)
					}
				}
				if onBase && (!slices.Equal(calls, []string{"local", "local"}) || requests.Load() != before) || !onBase && (len(calls) != 0 || requests.Load() != before+2) {
					t.Fatalf("listed=%v: base %v, HTTP %d", onBase, calls, requests.Load()-before)
				}
			}
		})
	}
}

func TestProviderComposerResolvesEachStreamModeAtRequestTime(t *testing.T) {
	const api ai.API = "composer-live-test"
	// A provider-level transport setting must not replace the handlers of a different API.
	services, _ := nativeCompatServices(t, `{"providers":{"native":{"baseUrl":"http://127.0.0.1:9/v1","insecure":true,"models":[{"id":"local","api":"composer-live-test"}]}}}`, nil)
	runtime := services.ModelRuntime()
	fail := func(reason string) ai.ModelsStreamFunction {
		return func(context.Context, *ai.Model, ai.TranscriptContext, ai.StreamOptions) (*ai.AssistantMessageEventStream, error) {
			return nil, errors.New(reason)
		}
	}
	base := &ai.ModelsProvider{ID: "native", Auth: routingTestAuth, GetModels: func() ([]*ai.Model, error) { return nil, nil }, Stream: fail("base"), StreamSimple: fail("base simple")}
	if err := runtime.RegisterNativeProvider(base); err != nil {
		t.Fatal(err)
	}
	model := runtime.GetModel("native", "local")
	if model == nil {
		t.Fatal("configured model not found")
	}
	check := func(plain, simple string) {
		t.Helper()
		one := runtime.Complete(t.Context(), model, ai.Context{}, ai.StreamOptions{})
		two := runtime.CompleteSimple(t.Context(), model, ai.Context{})
		if one.ErrorMessage != plain || two.ErrorMessage != simple {
			t.Fatalf("plain %q, simple %q; want %q and %q", one.ErrorMessage, two.ErrorMessage, plain, simple)
		}
	}
	const missing = "No API provider registered for api: composer-live-test"
	check(missing, missing)
	ai.RegisterAPIProvider(ai.APIProvider{API: api, Stream: fail("registered plain"), StreamSimple: fail("registered simple")}, t.Name())
	t.Cleanup(func() { ai.UnregisterAPIProviders(t.Name()) })
	check("registered plain", "registered simple")
	ai.UnregisterAPIProviders(t.Name())
	check(missing, missing)
}

func TestProviderComposerChatRouting(t *testing.T) {
	// packages/coding-agent/test/provider-composer-routing.test.ts:93-110
	t.Run("uses the base provider for a chat api it lists, also before it has a model on it", func(t *testing.T) {
		services, _ := nativeCompatServices(t, routingModelsJSON, nil)
		runtime := services.ModelRuntime()
		var calls []string
		if err := runtime.RegisterNativeProvider(ai.CreateProvider(ai.CreateProviderOptions{ID: "native", Auth: routingTestAuth, Models: []ai.AnyModel{}, API: ai.ProviderAPIMap{ai.APIOpenAICompletions: routingRecordingStreams(&calls)}})); err != nil {
			t.Fatal(err)
		}
		model := runtime.GetModel("native", "local")
		if model == nil {
			t.Fatal(`GetModel("native", "local") = nil`)
		}
		result := runtime.CompleteSimple(t.Context(), model, ai.Context{Messages: []ai.Message{}})
		if result.ErrorMessage != "" || !slices.Equal(calls, []string{"local"}) {
			t.Fatalf("ErrorMessage=%q calls=%v, want empty and [local]", result.ErrorMessage, calls)
		}
	})

	// packages/coding-agent/test/provider-composer-routing.test.ts:112-123
	t.Run("routes as before for a base provider that lists no chat apis", func(t *testing.T) {
		services, _ := nativeCompatServices(t, routingModelsJSON, nil)
		runtime := services.ModelRuntime()
		var calls []string
		streams := routingRecordingStreams(&calls)
		if err := runtime.RegisterNativeProvider(&ai.ModelsProvider{ID: "native", Name: "native", Auth: routingTestAuth, GetModels: func() ([]*ai.Model, error) { return []*ai.Model{}, nil }, Stream: streams.Stream, StreamSimple: streams.StreamSimple}); err != nil {
			t.Fatal(err)
		}
		model := runtime.GetModel("native", "local")
		if model == nil {
			t.Fatal(`GetModel("native", "local") = nil`)
		}
		result := runtime.CompleteSimple(t.Context(), model, ai.Context{Messages: []ai.Message{}})
		if len(calls) != 0 || result.StopReason != ai.StopReasonError {
			t.Fatalf("calls=%v StopReason=%q, want [] and %q", calls, result.StopReason, ai.StopReasonError)
		}
	})
}
