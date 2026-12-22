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
	bridge.SetHostAction("getModels", func() []json.RawMessage {
		return modelJSONs(map[string]any{"provider": "fixture", "id": "current", "name": "current"})
	})
	h.SetUIBridge(bridge)
	var mu sync.Mutex
	wire := map[string][]string{}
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
			wire[name] = append(wire[name], "catalog")
		case env.Ready != nil:
			if len(env.Ready.Models) != 0 {
				t.Errorf("duplicate catalog on ready for %s", name)
			}
			wire[name] = append(wire[name], "ready")
		}
	})
	var configs []ExtConfig
	for _, name := range []string{"first", "second"} {
		entry := filepath.Join(t.TempDir(), name+".mjs")
		write(t, entry, `export default pi => pi.registerCommand("check-`+name+`", {handler: async (_, ctx) => {
			if (ctx.modelRegistry.find("fixture", "current")?.name !== "current") throw new Error("ready cleared the replica");
		}});`)
		configs = append(configs, ExtConfig{Name: name, Source: entry, Enabled: true})
	}
	loaded, errs := h.LoadAll(t.Context(), configs)
	if len(errs) != 0 || len(loaded) != len(configs) {
		t.Fatalf("loaded %d: %v", len(loaded), errs)
	}
	for _, ext := range loaded {
		if err := ext.Commands["check-"+ext.Name].Handler(t.Context(), ""); err != nil {
			t.Fatal(err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	for _, cfg := range configs {
		if got := wire[cfg.Name]; !slices.Equal(got, []string{"catalog", "ready"}) {
			t.Errorf("%s frames: %v", cfg.Name, got)
		}
	}
}
