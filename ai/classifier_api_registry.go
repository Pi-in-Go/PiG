package ai

// Ports packages/ai/src/classifier-api-registry.ts and packages/ai/src/providers/classifiers/register-builtins.ts.

import (
	"context"
	"fmt"
	"sync"
)

// ClassifierAPIFunction is the untyped dispatch signature for a registered classifier API provider.
//
// Ports packages/ai/src/classifier-api-registry.ts (ClassifierApiFunction).
type ClassifierAPIFunction = ClassifierFunction

// ClassifierAPIProvider registers a provider implementation for a ClassifierAPI.
type ClassifierAPIProvider struct {
	API      ClassifierAPI
	Classify ClassifierAPIFunction
}

type registeredClassifierAPIProvider struct {
	provider ClassifierAPIProvider
	sourceID string
}

var (
	classifierAPIProviderMu       sync.RWMutex
	classifierAPIProviderRegistry = map[ClassifierAPI]registeredClassifierAPIProvider{}
	classifierBuiltInsOnce        sync.Once
)

// mismatchedClassifierAPIError is thrown when a registered classifier API provider receives a model of another API.
type mismatchedClassifierAPIError struct{ model, expected ClassifierAPI }

func (e *mismatchedClassifierAPIError) Error() string {
	return fmt.Sprintf("Mismatched api: %s expected %s", e.model, e.expected)
}

// RegisterClassifierAPIProvider registers or replaces a classifier API provider.
// The optional sourceID names the registering source.
func RegisterClassifierAPIProvider(provider ClassifierAPIProvider, sourceID ...string) {
	classifierAPIProviderMu.Lock()
	defer classifierAPIProviderMu.Unlock()
	classify := provider.Classify
	provider.Classify = func(ctx context.Context, model ClassifierModel, classifierCtx ClassifierContext, options ClassifierOptions) ClassifierResult {
		if model.API != provider.API {
			panic(&mismatchedClassifierAPIError{model: model.API, expected: provider.API})
		}
		return classify(ctx, model, classifierCtx, options)
	}
	entry := registeredClassifierAPIProvider{provider: provider}
	if len(sourceID) > 0 {
		entry.sourceID = sourceID[0]
	}
	classifierAPIProviderRegistry[provider.API] = entry
}

// GetClassifierAPIProvider returns the registered provider for api.
func GetClassifierAPIProvider(api ClassifierAPI) (ClassifierAPIProvider, bool) {
	classifierBuiltInsOnce.Do(RegisterBuiltInClassifierAPIProviders)
	classifierAPIProviderMu.RLock()
	defer classifierAPIProviderMu.RUnlock()
	entry, ok := classifierAPIProviderRegistry[api]
	return entry.provider, ok
}

// RegisterBuiltInClassifierAPIProviders registers every built-in classifier API provider.
func RegisterBuiltInClassifierAPIProviders() {
	RegisterClassifierAPIProvider(ClassifierAPIProvider{
		API:      ClassifierAPITypesafeSystemOne,
		Classify: ClassifyTypesafeSystemOne,
	})
	RegisterClassifierAPIProvider(ClassifierAPIProvider{
		API:      ClassifierAPICloudflareWorkersAISystemOne,
		Classify: ClassifyCloudflareWorkersAISystemOne,
	})
	RegisterClassifierAPIProvider(ClassifierAPIProvider{
		API:      ClassifierAPILlamaCppClassify,
		Classify: ClassifyLlamaCpp,
	})
	RegisterClassifierAPIProvider(ClassifierAPIProvider{
		API:      ClassifierAPIOpenAIDecisions,
		Classify: ClassifyOpenAIDecisions,
	})
	RegisterClassifierAPIProvider(ClassifierAPIProvider{
		API: ClassifierAPIPiDecision,
		Classify: func(ctx context.Context, model ClassifierModel, request ClassifierContext, options ClassifierOptions) ClassifierResult {
			return ClassifyPiDecision(ctx, model, request, PiDecisionOptions{ClassifierOptions: options})
		},
	})
}

