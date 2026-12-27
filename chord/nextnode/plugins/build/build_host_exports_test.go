package build

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins/model"
)

func TestHostExportsRefusesMissingNamedImportAndAllowsPresentOnes(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	// Create a fake host package in node_modules/@acme/host with ESM exports.
	hostPkgDir := filepath.Join(dir, "node_modules", "@acme", "host")
	if err := os.MkdirAll(hostPkgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hostPkgDir, "package.json"), []byte(`{"name":"@acme/host","type":"module","exports":"./index.js"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hostPkgDir, "index.js"), []byte(`export const good = 1; export function ok() { return 2; }`), 0o644); err != nil {
		t.Fatal(err)
	}

	pluginDir := filepath.Join(dir, "plugin")
	if err := os.MkdirAll(pluginDir, 0o755); err != nil {
		t.Fatal(err)
	}
	facetFile := filepath.Join(pluginDir, "server.ts")
	if err := os.WriteFile(facetFile, []byte(`import { good, missingName } from "@acme/host"; export default { good, missingName };`), 0o644); err != nil {
		t.Fatal(err)
	}

	realPluginDir, err := filepath.EvalSymlinks(pluginDir)
	if err != nil {
		t.Fatal(err)
	}
	realFacetFile := filepath.Join(realPluginDir, "server.ts")
	plugin := model.Plugin{
		Name:   "@test/p",
		Dir:    realPluginDir,
		Root:   realPluginDir,
		Layout: model.LayoutDirectory,
		Facets: map[string]string{"server": realFacetFile},
	}

	he := NewHostExports(model.HostResolution{Dir: dir}, nil)
	built, err := BuildFacet(plugin, "server", model.BuildOptions{
		HostPackages: []string{"@acme/host"},
		Platform:     model.PlatformNode,
		HostExports:  he,
	}, context.Background())
	if err != nil {
		t.Fatalf("BuildFacet error: %v", err)
	}
	if built.Kind != model.BuiltFacetFailed {
		t.Fatalf("built.Kind = %q, want failed", built.Kind)
	}
	joined := strings.Join(built.Errors, "\n")
	if !strings.Contains(joined, "missingName") || !strings.Contains(joined, `"@acme/host"`) {
		t.Fatalf("errors = %q, want missingName and @acme/host", joined)
	}
	if strings.Contains(joined, hostStubNamespace+":") {
		t.Fatalf("errors leaked stub namespace: %q", joined)
	}

	// Valid import succeeds.
	if err := os.WriteFile(facetFile, []byte(`import { good, ok } from "@acme/host"; export default { good, ok };`), 0o644); err != nil {
		t.Fatal(err)
	}
	built, err = BuildFacet(plugin, "server", model.BuildOptions{
		HostPackages: []string{"@acme/host"},
		Platform:     model.PlatformNode,
		HostExports:  he,
	}, context.Background())
	if err != nil {
		t.Fatalf("BuildFacet error: %v", err)
	}
	if built.Kind != model.BuiltFacetScript {
		t.Fatalf("built.Kind = %q, errors = %v, want script", built.Kind, built.Errors)
	}

	// Loaded names on PlatformNode answer directly without bundling.
	loaded := NewHostExports(model.HostResolution{Dir: dir}, map[string][]string{
		"@acme/loaded": {"alpha", "beta"},
	})
	names, ok := loaded.Names("@acme/loaded", model.PlatformNode)
	if !ok || len(names) != 2 {
		t.Fatalf("loaded.Names = %v, %v, want [alpha beta], true", names, ok)
	}
}
