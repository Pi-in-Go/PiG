package codingagent

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/coding/extension/host/subprocess"
)

func TestVersionedCatalogKeepsGetterOrderAndDropsStaleBuilds(t *testing.T) {
	registry := NewModelRegistry(t.TempDir())
	for _, id := range []string{"z-last", "a-first"} {
		if err := registry.RegisterExtensionProvider(id, extension.ProviderConfig{API: ai.APIOpenAICompletions, BaseURL: "https://example.test/v1", Models: []extension.ProviderModelConfig{{ID: "model"}}}); err != nil {
			t.Fatal(err)
		}
	}
	var virtual uint64
	catalog := []*ai.Model{{ID: "model", ProviderMeta: ai.ProviderMetadata{ProviderID: "a-first"}}, {ID: "model", ProviderMeta: ai.ProviderMetadata{ProviderID: "z-last"}}}
	reads := 0
	binding := ModelOperationBindings{Registry: registry, CatalogRevision: func() (uint64, uint64, bool) {
		r, ok := registry.ExtensionCatalogRevision()
		return r, virtual, ok
	}, ModelCatalog: func(...string) []*ai.Model {
		reads++
		return catalog
	}}
	bridge := subprocess.NewUIBridge(nil)
	detach := WireModelOperations(bridge, binding)
	defer detach()
	first := bridge.ModelRegistryState()["models"].(json.RawMessage)
	want, err := extension.MarshalModelObjects([]*ai.Model{catalog[1], catalog[0]})
	if err != nil || !bytes.Equal(first, want) {
		t.Fatalf("registration order: %s, %v", first, err)
	}
	first[0] = '!'
	if again := bridge.ModelRegistryState()["models"].(json.RawMessage); !bytes.Equal(again, want) || reads != 1 {
		t.Fatalf("mutated or rebuilt registry, reads=%d: %s", reads, again)
	}
	catalog = append(catalog, &ai.Model{ID: "virtual", ProviderMeta: ai.ProviderMetadata{ProviderID: "overlay"}})
	virtual++
	if after := bridge.ModelRegistryState()["models"].(json.RawMessage); !bytes.Contains(after, []byte(`"id":"virtual"`)) || reads != 2 {
		t.Fatalf("stale overlay: %s (%d reads)", after, reads)
	}
	registry.UnregisterProvider("a-first")
	if after := bridge.ModelRegistryState()["models"].(json.RawMessage); bytes.Index(after, []byte("a-first")) > bytes.Index(after, []byte("z-last")) || reads != 3 {
		t.Fatalf("stale order: %s (%d reads)", after, reads)
	}
	s := sessionCatalog{registry: registry, revision: binding.CatalogRevision, get: func(...string) []*ai.Model {
		virtual++
		return slices.Clone(catalog)
	}}
	if s.current() != nil {
		t.Fatal("published a catalog that changed during construction")
	}
}
