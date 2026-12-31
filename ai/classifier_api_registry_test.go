package ai

import (
	"context"
	"testing"
)

func TestClassifierCustomProviderNotOverwrittenByBuiltIns(t *testing.T) {
	// Register a custom provider for a built-in API before any lookup.
	// Restore the built-in provider in t.Cleanup without doing a prior
	// GetClassifierAPIProvider lookup that would mask lazy-init bugs.
	t.Cleanup(func() {
		RegisterClassifierAPIProvider(ClassifierAPIProvider{
			API:      ClassifierAPIOpenAIDecisions,
			Classify: ClassifyOpenAIDecisions,
		})
	})

	called := false
	RegisterClassifierAPIProvider(ClassifierAPIProvider{
		API: ClassifierAPIOpenAIDecisions,
		Classify: func(ctx context.Context, model ClassifierModel, classifierCtx ClassifierContext, options ClassifierOptions) ClassifierResult {
			called = true
			return ClassifierResult{
				API:        model.API,
				ResponseID: "custom-openai-decisions",
				StopReason: ClassifierStopReasonStop,
			}
		},
	})

	provider, ok := GetClassifierAPIProvider(ClassifierAPIOpenAIDecisions)
	if !ok {
		t.Fatal("GetClassifierAPIProvider(ClassifierAPIOpenAIDecisions) returned ok=false")
	}

	got := provider.Classify(t.Context(), ClassifierModel{API: ClassifierAPIOpenAIDecisions}, ClassifierContext{}, ClassifierOptions{})
	if !called || got.ResponseID != "custom-openai-decisions" {
		t.Fatalf("custom provider was overwritten or not invoked: called=%v result=%+v", called, got)
	}
}
