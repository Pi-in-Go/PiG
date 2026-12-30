package roamapi

import "sync"

// NamedContext is a page-wide context identified by name so separate plugin
// bundles share the same instance (apps/p4/src/api/v1/web/named.ts).
type NamedContext struct {
	DisplayName string
	Fallback    any
}

// NamedContextRegistry stores one NamedContext per name for a page's life.
type NamedContextRegistry struct {
	mu       sync.Mutex
	contexts map[string]*NamedContext
}

// NewNamedContextRegistry creates an isolated NamedContextRegistry.
func NewNamedContextRegistry() *NamedContextRegistry {
	return &NamedContextRegistry{
		contexts: make(map[string]*NamedContext),
	}
}

// Get returns the NamedContext for name, creating it with fallback on first ask.
func (r *NamedContextRegistry) Get(name string, fallback any) *NamedContext {
	r.mu.Lock()
	defer r.mu.Unlock()
	if found, ok := r.contexts[name]; ok {
		return found
	}
	created := &NamedContext{
		DisplayName: name,
		Fallback:    fallback,
	}
	r.contexts[name] = created
	return created
}

var defaultNamedContexts = NewNamedContextRegistry()

// GetNamedContext returns the default page-wide NamedContext for name,
// creating it with fallback on first ask.
func GetNamedContext(name string, fallback any) *NamedContext {
	return defaultNamedContexts.Get(name, fallback)
}
