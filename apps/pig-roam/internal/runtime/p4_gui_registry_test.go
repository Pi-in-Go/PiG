package runtime

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins/build"
	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins/model"
)

func TestSeedP4GUIRegistryEmptySafe(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "builtin-plugins")
	if err := SeedP4GUIPlugins(dir); err != nil {
		t.Fatalf("SeedP4GUIPlugins: %v", err)
	}
}

// VerifyP4GUIPluginCSPAndBuild verifies seeding, strict #30 CSP hygiene, zero forbidden patterns,
// and real esbuild compilation of the registered GUI plugin's web facet.
func VerifyP4GUIPluginCSPAndBuild(t *testing.T, id string) {
	t.Helper()
	var spec *P4GUIPluginSpec
	for _, s := range P4GUIPlugins() {
		if s.ID == id {
			cp := s
			spec = &cp
			break
		}
	}
	if spec == nil {
		t.Fatalf("GUI plugin %q not registered", id)
	}

	root := t.TempDir()
	if realRoot, err := filepath.EvalSymlinks(root); err == nil {
		root = realRoot
	}
	if err := SeedP4GUIPlugins(root); err != nil {
		t.Fatalf("SeedP4GUIPlugins: %v", err)
	}

	pluginDir := filepath.Join(root, spec.ID)
	rawPkg, err := os.ReadFile(filepath.Join(pluginDir, "package.json"))
	if err != nil {
		t.Fatalf("read package.json: %v", err)
	}
	var pkg struct {
		Name    string `json:"name"`
		Private bool   `json:"private"`
		Type    string `json:"type"`
	}
	if err := json.Unmarshal(rawPkg, &pkg); err != nil || pkg.Name != spec.PackageName || !pkg.Private || pkg.Type != "module" {
		t.Fatalf("unexpected package.json (%v): %+v", err, pkg)
	}

	checkContent := func(name, src string) {
		t.Helper()
		for _, bad := range []string{
			"innerHTML",
			"outerHTML",
			"insertAdjacentHTML",
			"document.write",
			"eval(",
			"new Function",
			"wasm-unsafe-eval",
			`"react"`,
			`'react'`,
		} {
			if strings.Contains(src, bad) {
				t.Errorf("%s contains forbidden pattern %q", name, bad)
			}
		}
	}
	checkContent("web.ts", spec.EntryTS)
	for rel, body := range spec.Files {
		checkContent(rel, body)
	}
	for _, forbiddenSlot := range []string{
		`slot: "layout"`,
		`slot: "chrome"`,
		`slot: "home"`,
		`slot: "sidebar"`,
		`slot: "transcript"`,
		`slot: "composer"`,
		`slot: "main"`,
		`slot: "settings"`,
	} {
		if strings.Contains(spec.EntryTS, forbiddenSlot) {
			t.Errorf("%s web.ts uses colliding or invalid slot %s; use inspector/toolbar/tab registrations instead", id, forbiddenSlot)
		}
	}

	webPath := filepath.Join(pluginDir, "web.ts")
	apiDef := &model.AppApi{
		Name:     "@pig-roam/app",
		Versions: []string{"v1"},
	}
	plugin := model.Plugin{
		Name:   spec.PackageName,
		Dir:    pluginDir,
		Facets: map[string]string{"web": webPath},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	built, err := build.BuildFacet(plugin, "web", model.BuildOptions{
		Platform:     model.PlatformBrowser,
		Api:          apiDef,
		HostPackages: []string{"@pig-roam/app/v1", "@pig-roam/app/v1/web", "@piggy/app/v1", "@pig-roam/app/v1/web"},
		Kinds:        []string{"server", "web"},
	}, ctx)
	if err != nil {
		t.Fatalf("%s web facet esbuild error: %v", id, err)
	}
	if built.Kind != model.BuiltFacetScript {
		t.Fatalf("%s web facet esbuild failed: %v", id, built.Errors)
	}
}
