package codingagent

import (
	"bytes"
	"encoding/json"
	"net"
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
	s := ModelOperationBindings{Registry: registry, CatalogRevision: binding.CatalogRevision, CatalogCache: new(SessionCatalogCache), ModelCatalog: func(...string) []*ai.Model {
		virtual++
		return slices.Clone(catalog)
	}}
	if s.currentCatalog() != nil {
		t.Fatal("published a catalog that changed during construction")
	}
}

// Reload rebinds the same Session after its new extensions received the activation catalog. A provider can change while the binding is detached, and a replacement Session can have the same revision counters but different models.
func TestVersionedCatalogRebindKeepsReplicaCurrent(t *testing.T) {
	server, client := net.Pipe()
	conn := subprocess.NewConn("catalog", server)
	conn.Start(t.Context())
	peer := newLivePeer(client)
	defer func() { peer.close(); _ = conn.Close("test done") }()
	bridge := subprocess.NewUIBridge(nil)
	bridge.RegisterExtConn("catalog", conn, true)
	registry := NewModelRegistry(t.TempDir())
	register := func(id string) {
		t.Helper()
		err := registry.RegisterExtensionProvider("reload", extension.ProviderConfig{
			API: ai.APIOpenAICompletions, BaseURL: "https://example.test/v1", Models: []extension.ProviderModelConfig{{ID: id}},
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	register("original")
	reads := 0
	binding := ModelOperationBindings{
		Registry:     registry,
		CatalogCache: new(SessionCatalogCache),
		CatalogRevision: func() (uint64, uint64, bool) {
			r, stable := registry.ExtensionCatalogRevision()
			return r, 0, stable
		},
		ModelCatalog: func(...string) []*ai.Model {
			reads++
			return registry.GetProviderModelData("reload")
		},
	}
	check := func(id string, updates int) {
		t.Helper()
		detach := WireModelOperations(bridge, binding)
		defer detach()
		if got := registryUpdates(t, conn, peer); got != updates {
			t.Fatalf("binding %s queued %d catalog frames, want %d", id, got, updates)
		}
		models := bridge.ModelRegistryState()["models"].(json.RawMessage)
		if !bytes.Contains(models, []byte(`"id":"`+id+`"`)) {
			t.Fatalf("binding %s exposed stale models: %s", id, models)
		}
	}
	check("original", 2) // registration and first binding
	check("original", 0)
	if reads != 1 {
		t.Fatalf("an unchanged Session read its model catalog %d times across bindings", reads)
	}
	register("edited")
	check("edited", 1)
	binding.CatalogCache = new(SessionCatalogCache)
	binding.ModelCatalog = func(...string) []*ai.Model {
		return []*ai.Model{{ID: "replacement", ProviderMeta: ai.ProviderMetadata{ProviderID: "other"}}}
	}
	check("replacement", 1)
}
