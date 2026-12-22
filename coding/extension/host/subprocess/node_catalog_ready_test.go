//go:build !pig_strip_node_extensions

package subprocess

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"sync"
	"testing"
)

func TestNodeRegistryReplicaReceivesOneCatalogBeforeReady(t *testing.T) {
	nodeCellRequireNode(t)
	shortSockDir(t)
	h := NewHost(t.TempDir())
	t.Cleanup(func() { h.Shutdown("test done") })
	bridge := NewUIBridge(nil)
	model := "current"
	reads := 0
	republish := false
	bridge.SetHostAction("getModels", func() []json.RawMessage {
		reads++
		name := model
		if republish {
			// A host callback can publish a newer registry before returning its own older snapshot.
			republish = false
			model = "newer"
			bridge.PublishModelCatalog()
		}
		return modelJSONs(map[string]any{"provider": "fixture", "id": "current", "name": name})
	})
	h.SetUIBridge(bridge)
	var mu sync.Mutex
	var wire []string
	h.SetOutboundObserver(func(name string, frame []byte) {
		var env Envelope
		if err := json.Unmarshal(frame, &env); err != nil {
			t.Error(err)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		switch {
		case env.Notify != nil && env.Notify.Method == "model_registry_update":
			wire = append(wire, "catalog")
		case env.Ready != nil:
			if len(env.Ready.Models) != 0 {
				t.Errorf("duplicate catalog on ready for %s", name)
			}
			wire = append(wire, "ready:"+name)
		}
	})
	var configs []ExtConfig
	for _, name := range []string{"first", "second"} {
		entry := filepath.Join(t.TempDir(), name+".mjs")
		write(t, entry, `export default pi => pi.registerCommand("check-`+name+`", {handler: async (expected, ctx) => {
			const actual = ctx.modelRegistry.find("fixture", "current")?.name;
			if (actual !== expected) throw new Error("expected " + expected + ", got " + actual);
		}});`)
		configs = append(configs, ExtConfig{Name: name, Source: entry, Enabled: true})
	}
	loaded, errs := h.LoadAll(t.Context(), configs)
	if len(errs) != 0 || len(loaded) != len(configs) {
		t.Fatalf("loaded %d: %v", len(loaded), errs)
	}
	check := func(expected string, frames ...string) {
		t.Helper()
		for _, ext := range loaded {
			if err := ext.Commands["check-"+ext.Name].Handler(t.Context(), expected); err != nil {
				t.Fatalf("%s: %v", ext.Name, err)
			}
		}
		mu.Lock()
		defer mu.Unlock()
		// Each ready has its own writer. Both must follow the single physical catalog.
		if len(wire) > 1 {
			slices.Sort(wire[1:])
		}
		if !slices.Equal(wire, frames) {
			t.Fatalf("physical frames: %v, want %v", wire, frames)
		}
		wire = nil
	}
	check("current", "catalog", "ready:first", "ready:second")
	if reads != 1 {
		t.Fatalf("one admission read the catalog %d times", reads)
	}
	bridge.PublishModelCatalogChange()
	check("current")
	model = "changed"
	bridge.PublishModelCatalogChange()
	check("changed", "catalog")
	bridge.PublishModelCatalog()
	check("changed", "catalog")

	// The first stream in a new admission can fail before registration. Its siblings still need their own snapshot, not a cached digest from the previous admission.
	broken := filepath.Join(t.TempDir(), "broken.mjs")
	nodeCellThrowingExtension(t, broken)
	h.SetConfigLoader(func() ([]ExtConfig, error) {
		return append([]ExtConfig{{Name: "broken", Source: broken, Enabled: true}}, configs...), nil
	})
	republish = true
	loaded, err := h.Reload(t.Context())
	if err != nil || len(loaded) != len(configs) {
		t.Fatalf("reloaded %d: %v (%v)", len(loaded), err, h.LastReloadReport().Issues)
	}
	check("newer", "catalog", "ready:first", "ready:second")
	model = "older"
	republish = true
	bridge.PublishModelCatalogChange()
	check("newer", "catalog")
}
