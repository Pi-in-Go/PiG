package codingagent

import (
	"encoding/json"
	"slices"
	"sync"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/coding/extension"
)

// A binding owns one Session's immutable model projections, never its auth,
// errors, registration metadata, or the providers and their transports.
type sessionCatalog struct {
	registry *ModelRegistry
	get      func(...string) []*ai.Model
	revision func() (uint64, uint64, bool)
	mu       sync.Mutex
	last     *catalogProjection
}

type catalogProjection struct {
	registry, virtual         uint64
	getter, models, typed     json.RawMessage
	providers, typedProviders []string
}

func (s *sessionCatalog) current() *catalogProjection {
	if s.revision == nil || s.get == nil || s.registry == nil {
		return nil
	}
	r, v, stable := s.revision()
	if !stable {
		return nil
	}
	s.mu.Lock()
	previous := s.last
	s.mu.Unlock()
	if previous != nil && previous.registry == r && previous.virtual == v {
		return previous
	}
	// Never run a getter or a model encoder under a registry or binding lock.
	// Race a commit by falling back to the live path, not publishing stale data.
	next := s.build(r, v)
	if next == nil {
		return nil
	}
	if rr, vv, ok := s.revision(); !ok || rr != r || vv != v {
		return nil
	}
	s.mu.Lock()
	if s.last == previous {
		s.last = next
	}
	s.mu.Unlock()
	return next
}

func (s *sessionCatalog) build(r, v uint64) *catalogProjection {
	catalog := s.get()
	projection := &catalogProjection{registry: r, virtual: v}
	for _, model := range catalog {
		if model == nil || model.ProviderMeta.ProviderID == "" {
			return nil
		}
		id := model.ProviderMeta.ProviderID
		if !slices.Contains(projection.providers, id) {
			projection.providers = append(projection.providers, id)
		}
	}
	// extensionRegistryState appends typed and configured provider IDs.
	projection.providers = slices.Clip(projection.providers)
	var err error
	projection.getter, err = extension.MarshalModelObjects(catalog)
	if err != nil {
		return nil
	}
	projection.models = projection.getter
	if compare := s.registry.extensionModelOrder(); compare != nil && !slices.IsSortedFunc(catalog, func(a, b *ai.Model) int {
		return compare(a.ProviderMeta.ProviderID, a.ID, b.ProviderMeta.ProviderID, b.ID)
	}) {
		ordered := slices.Clone(catalog)
		s.registry.orderExtensionModels(ordered)
		projection.models, err = extension.MarshalModelObjects(ordered)
		if err != nil {
			return nil
		}
	}
	typed := s.registry.extensionTypedModels()
	projection.typed, err = extension.MarshalModelObjects(typed)
	if err != nil {
		return nil
	}
	projection.typedProviders = typedModelProviders(typed)
	return projection
}
