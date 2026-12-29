package runtime

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins/build"
	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins/model"
)

func TestSeedWorkspaceP4Plugins(t *testing.T) {
	wantNames := []string{
		"@pig-roam/tools",
		"@pig-roam/things",
		"@pig-roam/notes",
		"@pig-roam/host-bridge",
	}
	if got := WorkspaceP4PluginNames(); !reflect.DeepEqual(got, wantNames) {
		t.Fatalf("WorkspaceP4PluginNames() = %v, want %v", got, wantNames)
	}
	if specs := WorkspaceP4Plugins(); len(specs) != len(wantNames) {
		t.Fatalf("len(WorkspaceP4Plugins()) = %d, want %d", len(specs), len(wantNames))
	}

	root := t.TempDir()
	if realRoot, err := filepath.EvalSymlinks(root); err == nil {
		root = realRoot
	}
	if err := SeedWorkspaceP4Plugins(root); err != nil {
		t.Fatalf("SeedWorkspaceP4Plugins: %v", err)
	}

	type expectation struct {
		id         string
		pkg        string
		serverNeed []string
		webNeed    []string
	}
	expectations := []expectation{
		{
			id:         "tools",
			pkg:        "@pig-roam/tools",
			serverNeed: []string{`@pig-roam/app/v1`, `pig-roam.tools.registry`, `builtinCount`, `mcpEnabled`, `status`},
			webNeed:    []string{`@pig-roam/app/v1/web`, `slot: "inspector"`, `order: 80`, `title: "Tools"`, `/api/tools`, `method: "PUT"`, `Agent Tool Policy`, `Capability Schema`, `pig-roam.tools.ticks.v1`},
		},
		{
			id:         "things",
			pkg:        "@pig-roam/things",
			serverNeed: []string{`@pig-roam/app/v1`, `pig-roam.things.registry`, `defaultApp`, `home.app`, `kindCount`, `status`},
			webNeed:    []string{`@pig-roam/app/v1/web`, `slot: "inspector"`, `order: 90`, `title: "Things"`, `"Home"`, `"Coding"`, `"Sessions"`, `"Notes"`, `"Plugins"`, `/api/things`, `+ New Thing`, `method: "POST"`, `method: "PATCH"`, `method: "DELETE"`, `pig-roam.things.v1`},
		},
		{
			id:         "notes",
			pkg:        "@pig-roam/notes",
			serverNeed: []string{`@pig-roam/app/v1`, `pig-roam.notes.store`, `localStorage`, `status`},
			webNeed:    []string{`@pig-roam/app/v1/web`, `slot: "inspector"`, `order: 100`, `title: "Notes"`, `pig-roam.notes.v2`},
		},
		{
			id:         "host-bridge",
			pkg:        "@pig-roam/host-bridge",
			serverNeed: []string{`@pig-roam/app/v1`, `pig-roam.hostbridge.info`, `mygo`, `safeArea`, `floatingControls`},
			webNeed: []string{
				`@pig-roam/app/v1/web`,
				`dataset.hostShell`,
				`--safe-area-inset-top`,
				`--titlebar-area-x`,
				`pi-host`,
				`piHost`,
				`TitlebarControls`,
				`readHostBridgeMessage`,
				`isHostBridgeRouteKey`,
				`pig-roam:host-title`,
				`pig-roam:host-shortcut`,
			},
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	apiDef := &model.AppApi{
		Name:     "@pig-roam/app",
		Versions: []string{"v1"},
	}

	for _, exp := range expectations {
		dir := filepath.Join(root, exp.id)
		rawPkg, err := os.ReadFile(filepath.Join(dir, "package.json"))
		if err != nil {
			t.Fatalf("%s: read package.json: %v", exp.id, err)
		}
		var pkg struct {
			Name    string `json:"name"`
			Private bool   `json:"private"`
			Type    string `json:"type"`
		}
		if err := json.Unmarshal(rawPkg, &pkg); err != nil {
			t.Fatalf("%s: parse package.json: %v", exp.id, err)
		}
		if pkg.Name != exp.pkg || !pkg.Private || pkg.Type != "module" {
			t.Fatalf("%s: unexpected package.json: %+v", exp.id, pkg)
		}

		serverPath := filepath.Join(dir, "server.ts")
		rawServer, err := os.ReadFile(serverPath)
		if err != nil {
			t.Fatalf("%s: read server.ts: %v", exp.id, err)
		}
		serverText := string(rawServer)
		if strings.Contains(serverText, "\t\tstate:") || strings.Contains(serverText, " state:") {
			t.Errorf("%s/server.ts must not declare reserved Chord member 'state'", exp.id)
		}
		for _, needle := range exp.serverNeed {
			if !strings.Contains(serverText, needle) {
				t.Errorf("%s/server.ts missing %q", exp.id, needle)
			}
		}

		webPath := filepath.Join(dir, "web.ts")
		rawWeb, err := os.ReadFile(webPath)
		if err != nil {
			t.Fatalf("%s: read web.ts: %v", exp.id, err)
		}
		webText := string(rawWeb)
		if strings.Contains(webText, `"react"`) || strings.Contains(webText, `'react'`) {
			t.Errorf("%s/web.ts must not import react", exp.id)
		}
		for _, needle := range exp.webNeed {
			if !strings.Contains(webText, needle) {
				t.Errorf("%s/web.ts missing %q", exp.id, needle)
			}
		}

		plugin := model.Plugin{
			Name: exp.pkg,
			Dir:  dir,
			Facets: map[string]string{
				"server": serverPath,
				"web":    webPath,
			},
		}

		builtServer, err := build.BuildFacet(plugin, "server", model.BuildOptions{
			Platform:     model.PlatformNode,
			Api:          apiDef,
			HostPackages: []string{"@pig-roam/app/v1"},
			Kinds:        []string{"server", "web"},
		}, ctx)
		if err != nil {
			t.Fatalf("%s server facet build error: %v", exp.id, err)
		}
		if builtServer.Kind != model.BuiltFacetScript {
			t.Fatalf("%s server facet failed esbuild: %v", exp.id, builtServer.Errors)
		}

		builtWeb, err := build.BuildFacet(plugin, "web", model.BuildOptions{
			Platform:     model.PlatformBrowser,
			Api:          apiDef,
			HostPackages: []string{"@pig-roam/app/v1", "@pig-roam/app/v1/web"},
			Kinds:        []string{"server", "web"},
		}, ctx)
		if err != nil {
			t.Fatalf("%s web facet build error: %v", exp.id, err)
		}
		if builtWeb.Kind != model.BuiltFacetScript {
			t.Fatalf("%s web facet failed esbuild: %v", exp.id, builtWeb.Errors)
		}
	}

	// Verify idempotency: existing user edits inside a seeded plugin directory are preserved.
	markerPath := filepath.Join(root, "notes", "custom.txt")
	if err := os.WriteFile(markerPath, []byte("keep-notes"), 0o644); err != nil {
		t.Fatalf("write marker: %v", err)
	}
	if err := SeedWorkspaceP4Plugins(root); err != nil {
		t.Fatalf("second SeedWorkspaceP4Plugins: %v", err)
	}
	gotMarker, err := os.ReadFile(markerPath)
	if err != nil || string(gotMarker) != "keep-notes" {
		t.Fatalf("expected existing plugin dir preserved, got %q err=%v", string(gotMarker), err)
	}
}
