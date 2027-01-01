package codingagent

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
	"sync"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/coding/extension"
)

// extensionCatalogEncoding caches only the model projection: the chat catalog and the typed (image and classifier) models. It compares an owned snapshot of the composed metadata and registration order for the chat catalog, and drops the typed encoding on every committed registry change (invalidateTyped, called from the registry change observer that also publishes the catalog) or chat catalog change; provider auth and errors are read on every publication. The cache is owned by one bridge binding and retains one catalog, not a history of revisions.
type extensionCatalogEncoding struct {
	mu    sync.Mutex
	input []*ai.Model
	// records is ai.CatalogRecordRefOf of each input model: the snapshot leaves unexported members out, and a model's catalog
	// record decides the member order of its model object.
	records []string
	models  json.RawMessage
	// typed is the encoding of registry.extensionTypedModels for typedRegistry, valid while typedGeneration is unchanged since it was computed.
	typed           json.RawMessage
	typedProviders  []string
	typedRegistry   *ModelRegistry
	typedGeneration uint64
}

// invalidateTyped drops the cached typed-model encoding after a committed registry change. A computation that started before the change does not store its result.
func (c *extensionCatalogEncoding) invalidateTyped() {
	c.mu.Lock()
	c.typedGeneration++
	c.typed = nil
	c.mu.Unlock()
}

// typedModels returns the encoding of the registry's typed models and their providers, composing the typed providers only when no encoding is retained for registry.
func (c *extensionCatalogEncoding) typedModels(registry *ModelRegistry) (json.RawMessage, []string) {
	if registry == nil {
		return nil, nil
	}
	c.mu.Lock()
	if c.typed != nil && c.typedRegistry == registry {
		typed, providers := json.RawMessage(bytes.Clone(c.typed)), c.typedProviders
		c.mu.Unlock()
		return typed, providers
	}
	generation := c.typedGeneration
	c.mu.Unlock()
	list := registry.extensionTypedModels()
	typed, err := extension.MarshalModelObjects(list)
	if err != nil {
		return nil, nil
	}
	providers := typedModelProviders(list)
	c.mu.Lock()
	if c.typedGeneration == generation {
		// The first publication owns its bytes just like a cache hit.
		c.typed, c.typedProviders, c.typedRegistry = bytes.Clone(typed), providers, registry
	}
	c.mu.Unlock()
	return typed, providers
}

func (c *extensionCatalogEncoding) state(registry *ModelRegistry, catalog []*ai.Model) map[string]any {
	withProvider := 0
	for _, model := range catalog {
		if model == nil {
			continue
		}
		if model.Provider != nil {
			// ModelObject owns fallback Provider.ID evaluation; a cache key must not invoke it.
			if model.ProviderMeta.ProviderID == "" {
				return c.uncached(registry, catalog)
			}
			withProvider++
		}
		if !catalogMapCacheable(model.SamplingParams) {
			return c.uncached(registry, catalog)
		}
		for _, params := range model.SamplingParamsByThinkingLevel {
			if !catalogMapCacheable(params) {
				return c.uncached(registry, catalog)
			}
		}
		if compat := model.ProviderMeta.Compat; compat != nil &&
			(!catalogMapCacheable(compat.OpenRouterRouting) || !catalogMapCacheable(compat.ChatTemplateKwargs) ||
				!catalogMapCacheable(compat.ChatTemplateArgs)) {
			return c.uncached(registry, catalog)
		}
	}
	ordered := make([]*ai.Model, 0, len(catalog))
	providers := make([]string, 0, len(catalog))
	for _, model := range catalog {
		if model == nil {
			continue
		}
		ordered = append(ordered, model)
		providers = append(providers, model.ProviderMeta.ProviderID)
	}
	if registry != nil {
		if compare := registry.extensionModelOrder(); compare != nil {
			slices.SortStableFunc(ordered, func(a, b *ai.Model) int {
				return compare(a.ProviderMeta.ProviderID, a.ID, b.ProviderMeta.ProviderID, b.ID)
			})
		}
	}
	c.mu.Lock()
	if c.models == nil || !equalCatalogModels(c.input, ordered) || !equalCatalogRecords(c.records, ordered) {
		// Only models that carry a runtime provider need a detached copy. The ordered slice is ours; the caller's models are not.
		normalized := make([]ai.Model, 0, withProvider)
		records := make([]string, len(ordered))
		for i, model := range ordered {
			if model.Provider != nil {
				normalized = append(normalized, *model)
				ordered[i] = &normalized[len(normalized)-1]
				ordered[i].Provider = nil
			}
			records[i] = ai.CatalogRecordRefOf(model)
		}
		// The snapshot and the encoding only read the models and both finish before state returns.
		var snapshot []*ai.Model
		var snapshotOK bool
		var cloned sync.WaitGroup
		cloned.Go(func() {
			var input reflect.Value
			if input, snapshotOK = cloneCatalogInput(reflect.ValueOf(ordered)); snapshotOK {
				snapshot = input.Interface().([]*ai.Model)
			}
		})
		// The original record orders each model object's members; the snapshot omits it.
		encoded, err := extension.MarshalModelObjects(ordered)
		cloned.Wait()
		if !snapshotOK || err != nil {
			c.mu.Unlock()
			return c.uncached(registry, catalog)
		}
		c.models = encoded
		c.input, c.records = snapshot, records
		c.typedGeneration++
		c.typed = nil
	}
	models := json.RawMessage(bytes.Clone(c.models))
	c.mu.Unlock()
	typed, typedProviders := c.typedModels(registry)
	return extensionRegistryState(registry, models, providers, typed, typedProviders)
}

func (c *extensionCatalogEncoding) uncached(registry *ModelRegistry, catalog []*ai.Model) map[string]any {
	c.mu.Lock()
	c.models = nil
	c.input = nil
	c.typedGeneration++
	c.typed = nil
	c.mu.Unlock()
	return ExtensionModelRegistryState(registry, catalog)
}
