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
	classifierAPIProviderMu       sync.Mutex
	classifierAPIProviderRegistry = map[ClassifierAPI]registeredClassifierAPIProvider{}
	classifierBuiltInsRegistered  bool
)

// mismatchedClassifierAPIError is thrown when a registered classifier API provider receives a model of another API.
type mismatchedClassifierAPIError struct{ model, expected ClassifierAPI }

func (e *mismatchedClassifierAPIError) Error() string {
	return fmt.Sprintf("Mismatched api: %s expected %s", e.model, e.expected)
}

func wrapClassifierAPIProvider(provider ClassifierAPIProvider) ClassifierAPIProvider {
	classify := provider.Classify
	provider.Classify = func(ctx context.Context, model ClassifierModel, classifierCtx ClassifierContext, options ClassifierOptions) ClassifierResult {
		if model.API != provider.API {
			panic(&mismatchedClassifierAPIError{model: model.API, expected: provider.API})
		}
		return classify(ctx, model, classifierCtx, options)
	}
	return provider
}

// RegisterClassifierAPIProvider registers or replaces a classifier API provider.
// The optional sourceID names the registering source.
func RegisterClassifierAPIProvider(provider ClassifierAPIProvider, sourceID ...string) {
	entry := registeredClassifierAPIProvider{provider: wrapClassifierAPIProvider(provider)}
	if len(sourceID) > 0 {
		entry.sourceID = sourceID[0]
	}
	classifierAPIProviderMu.Lock()
	classifierAPIProviderRegistry[provider.API] = entry
	classifierAPIProviderMu.Unlock()
}

// GetClassifierAPIProvider returns the registered provider for api.
func GetClassifierAPIProvider(api ClassifierAPI) (ClassifierAPIProvider, bool) {
	classifierAPIProviderMu.Lock()
	if !classifierBuiltInsRegistered {
		registerBuiltInClassifierAPIProvidersLocked(false)
	}
	entry, ok := classifierAPIProviderRegistry[api]
	classifierAPIProviderMu.Unlock()
	return entry.provider, ok
}

func registerBuiltInClassifierAPIProvidersLocked(overwrite bool) {
	classifierBuiltInsRegistered = true
	for _, provider := range [...]ClassifierAPIProvider{
		{API: ClassifierAPITypesafeSystemOne, Classify: ClassifyTypesafeSystemOne},
		{API: ClassifierAPICloudflareWorkersAISystemOne, Classify: ClassifyCloudflareWorkersAISystemOne},
		{API: ClassifierAPILlamaCppClassify, Classify: ClassifyLlamaCpp},
		{API: ClassifierAPIOpenAIDecisions, Classify: ClassifyOpenAIDecisions},
		{
			API: ClassifierAPIPiDecision,
			Classify: func(ctx context.Context, model ClassifierModel, request ClassifierContext, options ClassifierOptions) ClassifierResult {
				return ClassifyPiDecision(ctx, model, request, PiDecisionOptions{ClassifierOptions: options})
			},
		},
	} {
		if !overwrite {
			if _, exists := classifierAPIProviderRegistry[provider.API]; exists {
				continue
			}
		}
		classifierAPIProviderRegistry[provider.API] = registeredClassifierAPIProvider{
			provider: wrapClassifierAPIProvider(provider),
		}
	}
}

// RegisterBuiltInClassifierAPIProviders registers every built-in classifier API provider.
func RegisterBuiltInClassifierAPIProviders() {
	classifierAPIProviderMu.Lock()
	registerBuiltInClassifierAPIProvidersLocked(true)
	classifierAPIProviderMu.Unlock()
}
