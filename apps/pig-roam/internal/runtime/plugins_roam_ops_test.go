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

func TestSeedOpsP4Plugins(t *testing.T) {
	wantNames := []string{
		"@pig-roam/admin",
		"@pig-roam/backup",
		"@pig-roam/control",
	}
	if got := OpsP4PluginNames(); !reflect.DeepEqual(got, wantNames) {
		t.Fatalf("OpsP4PluginNames() = %v, want %v", got, wantNames)
	}
	if specs := OpsP4Plugins(); len(specs) != len(wantNames) {
		t.Fatalf("len(OpsP4Plugins()) = %d, want %d", len(specs), len(wantNames))
	}

	root := t.TempDir()
	if realRoot, err := filepath.EvalSymlinks(root); err == nil {
		root = realRoot
	}
	if err := SeedOpsP4Plugins(root); err != nil {
		t.Fatalf("SeedOpsP4Plugins: %v", err)
	}

	type expectation struct {
		id         string
		pkg        string
		serverNeed []string
		webNeed    []string
	}
	expectations := []expectation{
		{
			id:         "admin",
			pkg:        "@pig-roam/admin",
			serverNeed: []string{`@pig-roam/app/v1`, `pig-roam.admin.status`, `"owner"`, `selfHosting`, `status`},
			webNeed:    []string{`@pig-roam/app/v1/web`, `slot: "inspector"`, `order: 110`, `title: "Admin"`, `PANE_OPENS`, `/api/runtime`, `/api/health`, `/api/workers`, `session`, `Active Workers`, `Idle Timeout`, `"builtin"`, `"user"`, `"clean"`, `"dirty"`, `"failed"`},
		},
		{
			id:         "backup",
			pkg:        "@pig-roam/backup",
			serverNeed: []string{`@pig-roam/app/v1`, `pig-roam.backup.status`, `"durable-sqlite"`, `exportable`, `status`},
			webNeed:    []string{`@pig-roam/app/v1/web`, `slot: "inspector"`, `order: 120`, `title: "Backup"`, `durablePath`, `Export Backup JSON`, `/api/backup/export`, `pig-roam-backup.json`, `Import Backup`, `/api/backup/import`},
		},
		{
			id:         "control",
			pkg:        "@pig-roam/control",
			serverNeed: []string{`@pig-roam/app/v1`, `pig-roam.control.status`, `applyEnabled`, `stopEnabled`, `status`},
			webNeed:    []string{`@pig-roam/app/v1/web`, `slot: "inspector"`, `order: 130`, `title: "Control"`, `/api/workers`, `server → session → web`, `Apply Plugins (pig-roam apply)`, `Refresh Fleet & Sessions`, `Stop Active Turn`, `Active Streaming Run`, `Stop Run`, `Hot-Reload Plugins`, `Refresh Runtime`, `/api/chat/stop`, `/api/ssh/config-hosts`, `/api/ssh/hosts`, `/api/ssh/test`, `/api/ports/forwards`, `/api/mcp/config`, `data-ssh-settings`, `data-ports-settings`, `data-mcp-config`, `data-terminals-pane`, `PANE_OPENS`},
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
		if strings.Contains(serverText, "state:") {
			t.Errorf("%s/server.ts must not use reserved Chord member name \"state\"", exp.id)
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

	// Verify writeFileIfChanged behavior: stale builtin source is refreshed while extra files are preserved.
	markerPath := filepath.Join(root, "admin", "custom.txt")
	if err := os.WriteFile(markerPath, []byte("keep-me"), 0o644); err != nil {
		t.Fatalf("write marker: %v", err)
	}
	staleWeb := filepath.Join(root, "backup", "web.ts")
	if err := os.WriteFile(staleWeb, []byte("// stale"), 0o644); err != nil {
		t.Fatalf("write stale web.ts: %v", err)
	}
	if err := SeedOpsP4Plugins(root); err != nil {
		t.Fatalf("second SeedOpsP4Plugins: %v", err)
	}
	gotMarker, err := os.ReadFile(markerPath)
	if err != nil || string(gotMarker) != "keep-me" {
		t.Fatalf("expected extra file in plugin dir preserved, got %q err=%v", string(gotMarker), err)
	}
	refreshedWeb, err := os.ReadFile(staleWeb)
	if err != nil || !strings.Contains(string(refreshedWeb), "/api/backup/export") {
		t.Fatalf("expected stale backup/web.ts refreshed via writeFileIfChanged, got len=%d err=%v", len(refreshedWeb), err)
	}
}
