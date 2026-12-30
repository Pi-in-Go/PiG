package plugins

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	chordctx "github.com/Pi-in-Go/PiG/chord/context"
	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins/build"
	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins/model"
)

func TestSelectApplyOnlyAndAcceptInstall(t *testing.T) {
	t.Parallel()
	root := tempRoot(t)
	writePlugin(t, root, "alpha", "@test/alpha", map[string]string{
		"server.ts": `export default { v: 1 };`,
	}, nil)
	writePlugin(t, root, "beta", "@test/beta", map[string]string{
		"server.ts": `export default { v: 1 };`,
	}, nil)

	excludeBeta := true
	p := CreatePlugins(PluginsOptions{
		Build: build.BuildFacet,
		Roots: plainRoots(root),
		Kinds: []KindEntry{{Name: "server", Definition: KindDefinition{Platform: model.PlatformNode}}},
		Select: func(found model.Discovery, _ context.Context) (map[string]model.PluginChoice, error) {
			if excludeBeta {
				return map[string]model.PluginChoice{
					"@test/beta": {Kind: model.PluginChoiceExclude, Reason: "disabled by policy"},
				}, nil
			}
			return nil, nil
		},
	}, context.Background())
	defer p.Close()

	// Initial build sees only @test/alpha; @test/beta is in PluginsDiscovery().Excluded.
	built, err := p.Build(nil, background)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if len(built.Plugins) != 1 || built.Plugins["@test/alpha"].Name != "@test/alpha" {
		t.Fatalf("built.Plugins = %+v, want only @test/alpha", built.Plugins)
	}
	pd := p.PluginsDiscovery()
	if len(pd.Excluded) != 1 || pd.Excluded[0].Plugin.Name != "@test/beta" || pd.Excluded[0].Reason != "disabled by policy" {
		t.Fatalf("Excluded = %+v", pd.Excluded)
	}

	// Enable @test/beta, edit @test/alpha too, and ApplyOnly for @test/beta alone: only @test/beta is built!
	excludeBeta = false
	if err := os.WriteFile(filepath.Join(root, "alpha", "server.ts"), []byte(`export default { v: 2 };`), 0o644); err != nil {
		t.Fatal(err)
	}
	var rolledBuilt *Built
	step := RolloutStep{
		Name:  "capture",
		Kinds: []string{"server"},
		Reload: func(b *Built, _ map[string][]PluginScript, _ context.Context) (StepResult, error) {
			rolledBuilt = b
			return StepResult{}, nil
		},
	}
	if _, err := p.ApplyOnly(func(name string) bool { return name == "@test/beta" }, []RolloutStep{step}, background); err != nil {
		t.Fatalf("ApplyOnly: %v", err)
	}
	if rolledBuilt == nil || len(rolledBuilt.Plugins) != 1 || rolledBuilt.Plugins["@test/beta"].Name != "@test/beta" {
		t.Fatalf("ApplyOnly built = %+v, want only @test/beta", rolledBuilt)
	}

	// AcceptInstall runs one discovery, calls accept per top, and honours cancellation.
	var seenTops []string
	if err := p.AcceptInstall(func(top string, sharers []model.Plugin, _ context.Context) (bool, error) {
		seenTops = append(seenTops, top)
		return len(sharers) > 0, nil
	}, background); err != nil {
		t.Fatalf("AcceptInstall: %v", err)
	}
	if len(seenTops) != 2 {
		t.Fatalf("seenTops = %v, want 2", seenTops)
	}

	cancelled, cancel := chordctx.WithCancel(background)
	stop := errors.New("cancelled")
	cancel(stop)
	if err := p.AcceptInstall(func(string, []model.Plugin, context.Context) (bool, error) {
		t.Fatal("accept called on cancelled context")
		return true, nil
	}, cancelled); !errors.Is(err, stop) {
		t.Fatalf("AcceptInstall(cancelled) = %v, want %v", err, stop)
	}
}

func TestBuildFailureFormatting(t *testing.T) {
	t.Parallel()
	err := BuildFailure(model.BuiltFacet{
		Kind:   model.BuiltFacetFailed,
		Plugin: "@test/p",
		Facet:  "server",
		Errors: []string{"line 1: bad", "line 2: worse"},
	})
	want := "plugin \"@test/p\": its server facet failed to build:\nline 1: bad\nline 2: worse"
	if err == nil || err.Error() != want {
		t.Fatalf("BuildFailure = %v, want %q", err, want)
	}
	// PluginError.Error uses data.ThrownMessage and never panics on hostile errors.
	pe := NewPluginError(nil, nil, model.DiscoveryProblem{Path: "/p", Error: "broken"})
	if !strings.Contains(pe.Error(), "/p: broken") {
		t.Fatalf("PluginError.Error = %q", pe.Error())
	}
}
