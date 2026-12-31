package workers

import (
	"encoding/json"
	"maps"
	"testing"

	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins"
	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins/model"
)

// Ports packages/chord/test/node/workers/runs.test.ts (ERNDL-1309, ERNDL-1548).
func TestWorkerRunComparisonsERNDL1309(t *testing.T) {
	okA := plugins.PluginScript{
		Plugin: model.Plugin{Name: "@test/a", Dir: "/root1/a"},
		Built:  model.BuiltFacet{Kind: model.BuiltFacetScript, Plugin: "@test/a", Facet: "worker", Digest: "d1", Source: "1"},
	}
	okAOtherDir := plugins.PluginScript{
		Plugin: model.Plugin{Name: "@test/a", Dir: "/root2/a"},
		Built:  model.BuiltFacet{Kind: model.BuiltFacetScript, Plugin: "@test/a", Facet: "worker", Digest: "d1", Source: "1"},
	}
	okA2 := plugins.PluginScript{
		Plugin: model.Plugin{Name: "@test/a", Dir: "/root1/a"},
		Built:  model.BuiltFacet{Kind: model.BuiltFacetScript, Plugin: "@test/a", Facet: "worker", Digest: "d2", Source: "2"},
	}
	failB := plugins.PluginScript{
		Plugin: model.Plugin{Name: "@test/b", Dir: "/root1/b"},
		Built:  model.BuiltFacet{Kind: model.BuiltFacetFailed, Plugin: "@test/b", Facet: "worker", Errors: []string{"boom"}},
	}
	failB2 := plugins.PluginScript{
		Plugin: model.Plugin{Name: "@test/b", Dir: "/root1/b"},
		Built:  model.BuiltFacet{Kind: model.BuiltFacetFailed, Plugin: "@test/b", Facet: "worker", Errors: []string{"other"}},
	}

	start := StartSetOf([]plugins.PluginScript{okA, failB})
	wantScripts := Runs{"@test/a": {Digest: "d1", Dir: "/root1/a"}}
	if !maps.Equal(start.Scripts, wantScripts) {
		t.Fatalf("start.Scripts = %v, want %v", start.Scripts, wantScripts)
	}
	if !SameStart(start, []plugins.PluginScript{okA, failB}) {
		t.Fatal("SameStart = false for identical start set")
	}
	if SameStart(start, []plugins.PluginScript{okAOtherDir, failB}) {
		t.Fatal("SameStart = true when same digest came from another directory")
	}
	if SameStart(start, []plugins.PluginScript{okA2, failB}) {
		t.Fatal("SameStart = true when script digest changed")
	}
	if SameStart(start, []plugins.PluginScript{okA, failB2}) {
		t.Fatal("SameStart = true when failed build changed")
	}
	if SameStart(start, []plugins.PluginScript{okA}) {
		t.Fatal("SameStart = true when plugin count changed")
	}

	ranA := Runs{"@test/a": {Digest: "d1", Dir: "/root1/a"}}
	if !RunsAll(ranA, []plugins.PluginScript{okA}) {
		t.Fatal("RunsAll = false for matching script set")
	}
	if RunsAll(ranA, []plugins.PluginScript{okAOtherDir}) {
		t.Fatal("RunsAll = true when same digest came from another directory")
	}
	if RunsAll(ranA, []plugins.PluginScript{okA, failB}) {
		t.Fatal("RunsAll = true when set includes a failed build")
	}
	if RunsAll(ranA, []plugins.PluginScript{okA2}) {
		t.Fatal("RunsAll = true for mismatched digest")
	}

	// Runs round-trips across the worker control channel preserving both digest and plugin directory.
	raw, err := envelope(FromWorker{Kind: FromWorkerReady, Report: &CrossedReport{}, Runs: ranA})
	if err != nil {
		t.Fatalf("envelope(FromWorkerReady): %v", err)
	}
	decoded, ok := controlOf[FromWorker](json.RawMessage(raw))
	if !ok {
		t.Fatalf("controlOf[FromWorker] = false for %s", raw)
	}
	if !RunsAll(decoded.Runs, []plugins.PluginScript{okA}) {
		t.Fatalf("RunsAll(decoded.Runs, okA) = false, decoded.Runs = %v", decoded.Runs)
	}
	if RunsAll(decoded.Runs, []plugins.PluginScript{okAOtherDir}) {
		t.Fatalf("RunsAll(decoded.Runs, okAOtherDir) = true, decoded.Runs = %v", decoded.Runs)
	}
}
