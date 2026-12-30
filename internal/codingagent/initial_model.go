package codingagent

// Ports packages/coding-agent/src/core/model-resolver.ts (findProviderDefault, findInitialModel).

import (
	"context"
	"os"
	"strings"
	"time"
)

// InitialModelRuntime keeps exact catalog lookup and the available snapshot separate. A configured provider may have models that are absent from the available snapshot.
type InitialModelRuntime interface {
	ModelResolverRuntime
	GetModel(providerID, modelID string) *RuntimeModel
	GetAvailableSnapshot() []RuntimeModel
}

// ProviderDefaultLookup is optionally implemented by an InitialModelRuntime that
// can query a provider's dynamic default chat model ID (Provider.getDefaultModelId).
type ProviderDefaultLookup interface {
	GetProviderDefaultModelID(providerID string) string
}

// DynamicProviderInfo describes a provider eligible for startup catalog discovery
// because it has both GetDefaultModelID and RefreshModels and configured auth.
type DynamicProviderInfo struct {
	ID   string
	Name string
}

// DynamicInitialModelRuntime is optionally implemented by an InitialModelRuntime
// that supports on-demand provider catalog refresh during FindInitialModel.
type DynamicInitialModelRuntime interface {
	DynamicDefaultProviders() []DynamicProviderInfo
	RefreshProviderCatalog(ctx context.Context, providerID string) (aborted bool, err error)
}

// SessionModelRef identifies a model saved in a resumed session.
type SessionModelRef struct {
	Provider string
	ModelID  string
}

// FindInitialModelOptions carries selection inputs without owning a Model Runtime, refreshing its snapshots, or resolving credentials. Empty optional thinking strings represent no selection.
type FindInitialModelOptions struct {
	ScopedModels         []ScopedModel
	IsContinuing         bool
	SessionModel         *SessionModelRef
	DefaultProvider      string
	DefaultModelId       string
	DefaultThinkingLevel string
	ModelThinkingLevels  map[string]string
	ModelRuntime         InitialModelRuntime
}

// InitialModelResult carries the selected initial model, thinking level, and any fallback/discovery warnings.
type InitialModelResult struct {
	Model           *RuntimeModel
	ThinkingLevel   string
	FallbackMessage string
}

// FindProviderDefault returns the provider's dynamically recommended default model if available,
// otherwise the built-in default model for that provider. A recommendation may name a model
// the credential doesn't allow, so the built-in default is tried next.
//
// upstream: model-resolver.ts findProviderDefault
func FindProviderDefault(runtime InitialModelRuntime, provider string, models []RuntimeModel) *RuntimeModel {
	var recommended string
	if lookup, ok := runtime.(ProviderDefaultLookup); ok {
		func() {
			defer func() { _ = recover() }()
			recommended = lookup.GetProviderDefaultModelID(provider)
		}()
	}
	if recommended != "" {
		for i := range models {
			if models[i].ID == recommended {
				m := models[i]
				return &m
			}
		}
	}
	if builtin, ok := DefaultModelPerProvider()[provider]; ok && builtin != "" {
		for i := range models {
			if models[i].ID == builtin {
				m := models[i]
				return &m
			}
		}
	}
	return nil
}

// FindInitialModel selects the initial model based on priority:
//  1. First model from scoped models (if not continuing/resuming)
//  2. Resumed session model, then saved default from settings
//  3. Provider recommendation or built-in default, then first available model
//
// upstream: model-resolver.ts findInitialModel
func FindInitialModel(options FindInitialModelOptions) (InitialModelResult, error) {
	runtime := options.ModelRuntime
	if len(options.ScopedModels) > 0 && !options.IsContinuing {
		scoped := &options.ScopedModels[0]
		level := scoped.ThinkingLevel
		if level == "" {
			level = options.ModelThinkingLevels[modelRef(scoped.Model)]
		}
		if level == "" {
			level = options.DefaultThinkingLevel
		}
		if level == "" {
			level = DefaultThinkingLevel
		}
		return InitialModelResult{Model: &scoped.Model, ThinkingLevel: level}, nil
	}

	// Only dynamic recommendations need an authenticated catalog, possibly before the
	// provider has any cached models. Share one deadline and one attempt per provider
	// across restoration, saved preferences and automatic selection.
	var pending map[string]string
	var pendingOrder []string
	dynamicRT, isDynamic := runtime.(DynamicInitialModelRuntime)
	if isDynamic {
		//perf:ok startup-only check of PI_OFFLINE during initial model selection
		if _, offline := os.LookupEnv("PI_OFFLINE"); !offline {
			for _, info := range dynamicRT.DynamicDefaultProviders() {
				if runtime.HasConfiguredAuth(info.ID) {
					if _, seen := pending[info.ID]; !seen {
						if pending == nil {
							pending = make(map[string]string)
						}
						pending[info.ID] = info.Name
						pendingOrder = append(pendingOrder, info.ID)
					}
				}
			}
		}
	}

	var warnings []string
	var discoverCtx context.Context
	var discoverCancel context.CancelFunc
	defer func() {
		if discoverCancel != nil {
			discoverCancel()
		}
	}()
	discover := func(id string) {
		name, ok := pending[id]
		if !ok || !isDynamic {
			return
		}
		if discoverCtx != nil && discoverCtx.Err() != nil {
			return
		}
		delete(pending, id)
		if discoverCtx == nil {
			//portlint:allow ctxbackground FindInitialModel has no caller context; bounded by 5s timeout and deferred cancel
			discoverCtx, discoverCancel = context.WithTimeout(context.Background(), 5*time.Second)
		}
		aborted, err := dynamicRT.RefreshProviderCatalog(discoverCtx, id)
		if aborted {
			warnings = append(warnings, "The "+name+" model catalog refresh timed out.")
		} else if err != nil {
			warnings = append(warnings, "Could not refresh the "+name+" model catalog.")
		}
	}

	restore := func(provider, id string) *RuntimeModel {
		if !runtime.HasConfiguredAuth(provider) {
			return nil
		}
		cached := runtime.GetModel(provider, id)
		if cached != nil {
			return cached
		}
		if _, isPending := pending[provider]; !isPending {
			return nil
		}
		discover(provider)
		for _, entry := range runtime.GetAvailableSnapshot() {
			if entry.Provider == provider && entry.ID == id {
				m := entry
				return &m
			}
		}
		return nil
	}

	var model *RuntimeModel
	if options.SessionModel != nil {
		model = restore(options.SessionModel.Provider, options.SessionModel.ModelID)
		if model == nil {
			warnings = append(warnings, "Could not restore model "+options.SessionModel.Provider+"/"+options.SessionModel.ModelID+".")
		}
	}
	if model == nil && options.DefaultProvider != "" && options.DefaultModelId != "" {
		model = restore(options.DefaultProvider, options.DefaultModelId)
	}

	if model == nil {
		available := runtime.GetAvailableSnapshot()
		byProvider := make(map[string][]RuntimeModel)
		var availProviders []string
		for _, entry := range available {
			if _, exists := byProvider[entry.Provider]; !exists {
				availProviders = append(availProviders, entry.Provider)
			}
			byProvider[entry.Provider] = append(byProvider[entry.Provider], entry)
		}
		seen := make(map[string]struct{})
		var providers []string
		addProvider := func(id string) {
			if _, ok := seen[id]; !ok {
				seen[id] = struct{}{}
				providers = append(providers, id)
			}
		}
		for _, entry := range DefaultModelPerProviderOrder {
			addProvider(entry.Provider)
		}
		for _, id := range availProviders {
			addProvider(id)
		}
		for _, id := range pendingOrder {
			addProvider(id)
		}
		for _, id := range providers {
			models := byProvider[id]
			if _, isPending := pending[id]; isPending {
				discover(id)
				models = nil
				for _, entry := range runtime.GetAvailableSnapshot() {
					if entry.Provider == id {
						models = append(models, entry)
					}
				}
			}
			if len(models) == 0 {
				continue
			}
			if found := FindProviderDefault(runtime, id, models); found != nil {
				model = found
				break
			}
		}
		if model == nil {
			if latest := runtime.GetAvailableSnapshot(); len(latest) > 0 {
				m := latest[0]
				model = &m
			}
		}
	}

	thinkingLevel := ""
	if model != nil {
		thinkingLevel = options.ModelThinkingLevels[model.Provider+"/"+model.ID]
	}
	if thinkingLevel == "" {
		thinkingLevel = options.DefaultThinkingLevel
	}
	if thinkingLevel == "" {
		thinkingLevel = DefaultThinkingLevel
	}
	return InitialModelResult{
		Model:           model,
		ThinkingLevel:   thinkingLevel,
		FallbackMessage: strings.Join(warnings, " "),
	}, nil
}
