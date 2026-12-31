package codingagent

import (
	"context"
	"errors"
	"testing"

	"github.com/Pi-in-Go/PiG/ai"
)

// packages/coding-agent/test/provider-composer-routing.test.ts:77-91
func TestProviderComposerKeepsBaseRecommendationWhenExtensionGetterThrows(t *testing.T) {
	registry := NewModelRegistry(t.TempDir())
	auth := ai.ProviderAuth{APIKey: &ai.APIKeyAuth{Name: "Key", Resolve: func(context.Context, ai.APIKeyAuthInput) (*ai.AuthResult, error) {
		return &ai.AuthResult{Source: "test"}, nil
	}}}
	base := ai.CreateProvider(ai.CreateProviderOptions{ID: "native", Auth: auth, Models: []ai.AnyModel{}, API: ai.ProviderAPIMap{ai.APIOpenAICompletions: ai.OpenAICompletionsAPI()}, GetDefaultModelID: func() string { return "account" }})
	provider, err := registry.composeNativeProvider(base, &ProviderConfigInput{GetDefaultModelID: func() string { panic("extension failed") }})
	if err != nil {
		t.Fatalf("composeNativeProvider: %v", err)
	}
	if provider.GetDefaultModelID == nil {
		t.Fatal("composed provider lost its recommendation")
	}
	if got := provider.GetDefaultModelID(); got != "account" {
		t.Fatalf("GetDefaultModelID = %q, want account", got)
	}
}

func TestProviderComposerPropagatesLiveCatalogErrors(t *testing.T) {
	registry := NewModelRegistry(t.TempDir())
	var failure error
	base := &ai.ModelsProvider{
		ID:        "catalog-errors",
		GetModels: func() ([]*ai.Model, error) { return nil, failure },
		GenerateImages: func(context.Context, *ai.ImageModel, ai.ImagesContext, ai.ImagesOptions) (ai.AssistantImages, error) {
			return ai.AssistantImages{}, errors.New("unexpected image handler")
		},
		Classify: func(context.Context, *ai.ClassifierModel, ai.ClassifierContext, ai.ClassifierOptions) (ai.ClassifierResult, error) {
			return ai.ClassifierResult{}, errors.New("unexpected classifier handler")
		},
	}
	provider, err := registry.composeNativeProvider(base, &ProviderConfigInput{APIKey: "test-key"})
	if err != nil {
		t.Fatal(err)
	}
	failure = errors.New("catalog unavailable")
	_, chatErr := provider.Stream(t.Context(), &ai.Model{}, ai.TranscriptContext{}, ai.StreamOptions{})
	_, imageErr := provider.GenerateImages(t.Context(), &ai.ImageModel{}, ai.ImagesContext{}, ai.ImagesOptions{})
	_, classifierErr := provider.Classify(t.Context(), &ai.ClassifierModel{}, ai.ClassifierContext{}, ai.ClassifierOptions{})
	if !errors.Is(chatErr, failure) || !errors.Is(imageErr, failure) || !errors.Is(classifierErr, failure) {
		t.Fatalf("catalog errors: chat=%v image=%v classifier=%v", chatErr, imageErr, classifierErr)
	}
}
