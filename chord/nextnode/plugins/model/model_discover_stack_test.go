package model

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTestPlugin(t *testing.T, root, folder, name string) string {
	t.Helper()
	dir := filepath.Join(root, folder)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"name":"`+name+`"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "server.ts"), []byte(`export default {};`), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestDiscoverPluginsStackedRootsShadowAndClaimsWork(t *testing.T) {
	t.Parallel()
	top := t.TempDir()
	shared := t.TempDir()

	writeTestPlugin(t, top, "notes", "notes")
	writeTestPlugin(t, shared, "notes", "notes")
	writeTestPlugin(t, shared, "tasks", "tasks")

	// Same stack: top shadows shared's "notes", no problem.
	d, err := DiscoverPlugins([]PluginRoot{
		{Path: top, Stack: "app"},
		{Path: shared, Stack: "app"},
	}, DiscoveryOptions{Kinds: []string{"server"}}, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Problems) != 0 {
		t.Fatalf("Problems = %+v, want none", d.Problems)
	}
	if len(d.Plugins) != 2 || d.Plugins[0].Name != "notes" || d.Plugins[1].Name != "tasks" {
		t.Fatalf("Plugins = %+v", d.Plugins)
	}
	if len(d.Shadowed) != 1 || d.Shadowed[0].Plugin.Name != "notes" {
		t.Fatalf("Shadowed = %+v, want 1 shadowed notes", d.Shadowed)
	}

	// Different stacks: duplicate name stays a problem.
	dDiff, err := DiscoverPlugins([]PluginRoot{
		{Path: top, Stack: "a"},
		{Path: shared, Stack: "b"},
	}, DiscoveryOptions{Kinds: []string{"server"}}, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(dDiff.Problems) != 1 || !strings.Contains(dDiff.Problems[0].Error, "already") {
		t.Fatalf("different stack Problems = %+v, want duplicate problem", dDiff.Problems)
	}
	if len(dDiff.Shadowed) != 0 {
		t.Fatalf("different stack Shadowed = %+v, want none", dDiff.Shadowed)
	}

	// Broken folder in earlier root of same stack claims the name and shadows later root's plugin.
	brokenTop := t.TempDir()
	if err := os.MkdirAll(filepath.Join(brokenTop, "tasks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(brokenTop, "tasks", "package.json"), []byte(`{invalid`), 0o644); err != nil {
		t.Fatal(err)
	}
	dClaim, err := DiscoverPlugins([]PluginRoot{
		{Path: brokenTop, Stack: "app"},
		{Path: shared, Stack: "app"},
	}, DiscoveryOptions{Kinds: []string{"server"}}, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(dClaim.Problems) != 1 {
		t.Fatalf("claimed Problems = %+v, want 1", dClaim.Problems)
	}
	if len(dClaim.Shadowed) != 1 || dClaim.Shadowed[0].Plugin.Name != "tasks" {
		t.Fatalf("claimed Shadowed = %+v, want tasks shadowed by broken folder", dClaim.Shadowed)
	}
}

func TestDiscoverPluginsOnlySelectsNamedFoldersAndReportsMissing(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeTestPlugin(t, root, "notes", "notes")
	writeTestPlugin(t, root, "tasks", "tasks")

	d, err := DiscoverPlugins([]PluginRoot{
		{Path: root, Only: []string{"notes", "missing"}},
	}, DiscoveryOptions{Kinds: []string{"server"}}, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Plugins) != 1 || d.Plugins[0].Name != "notes" {
		t.Fatalf("Plugins = %+v, want [notes]", d.Plugins)
	}
	if len(d.Problems) != 1 || !strings.Contains(d.Problems[0].Error, `only: "missing" is not a plugin folder of this root`) {
		t.Fatalf("Problems = %+v, want missing only problem", d.Problems)
	}
}

func TestDiscoverPluginsPluginInAnotherPluginsNodeModulesDoesNotOverlap(t *testing.T) {
	t.Parallel()
	outerRoot := t.TempDir()
	outerDir := writeTestPlugin(t, outerRoot, "outer", "outer")
	innerRoot := filepath.Join(outerDir, "node_modules", "inner-root")
	writeTestPlugin(t, innerRoot, "inner", "inner")

	d, err := DiscoverPlugins([]PluginRoot{
		{Path: outerRoot},
		{Path: innerRoot},
	}, DiscoveryOptions{Kinds: []string{"server"}}, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Problems) != 0 {
		t.Fatalf("Problems = %+v, want none (plugin inside node_modules does not overlap)", d.Problems)
	}
	if len(d.Plugins) != 2 {
		t.Fatalf("Plugins = %+v, want 2", d.Plugins)
	}
}

func TestChooseAmongAndPackageHashOf(t *testing.T) {
	t.Parallel()
	d := Discovery{
		Plugins: []Plugin{
			{Name: "a", Required: false},
			{Name: "b", Required: true},
			{Name: "c", Required: false},
		},
	}
	chosen := ChooseAmong(d, map[string]PluginChoice{
		"a": {Kind: PluginChoiceLoad, Required: true},
		"b": {Kind: PluginChoiceExclude, Reason: "disabled"},
	})
	if len(chosen.Plugins) != 2 || chosen.Plugins[0].Name != "a" || !chosen.Plugins[0].Required || chosen.Plugins[1].Name != "c" {
		t.Fatalf("chosen.Plugins = %+v", chosen.Plugins)
	}
	if len(chosen.Excluded) != 1 || chosen.Excluded[0].Plugin.Name != "b" || chosen.Excluded[0].Reason != "disabled" {
		t.Fatalf("chosen.Excluded = %+v", chosen.Excluded)
	}
	if holders := NameHolders(chosen); len(holders) != 3 {
		t.Fatalf("NameHolders = %+v, want 3", holders)
	}
	h1 := PackageHashOf([]byte(`{"name":"x"}`), nil)
	h2 := PackageHashOf([]byte(`{"name":"x"}`), []byte(`{"overrides":{}}`))
	if h1 == "" || h2 == "" || h1 == h2 {
		t.Fatalf("PackageHashOf h1=%q h2=%q", h1, h2)
	}
}
