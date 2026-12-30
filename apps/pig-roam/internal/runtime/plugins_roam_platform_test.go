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

func TestSeedPlatformP4Plugins(t *testing.T) {
	wantNames := []string{
		"@pig-roam/environments",
		"@pig-roam/providers",
		"@pig-roam/secrets",
		"@pig-roam/sign-in",
	}
	if got := PlatformP4PluginNames(); !reflect.DeepEqual(got, wantNames) {
		t.Fatalf("PlatformP4PluginNames() = %v, want %v", got, wantNames)
	}
	if specs := PlatformP4Plugins(); len(specs) != 4 {
		t.Fatalf("len(PlatformP4Plugins()) = %d, want 4", len(specs))
	}

	root := t.TempDir()
	if realRoot, err := filepath.EvalSymlinks(root); err == nil {
		root = realRoot
	}
	if err := SeedPlatformP4Plugins(root); err != nil {
		t.Fatalf("SeedPlatformP4Plugins: %v", err)
	}

	type expectation struct {
		id         string
		pkg        string
		serverNeed []string
		webNeed    []string
	}
	expectations := []expectation{
		{
			id:         "environments",
			pkg:        "@pig-roam/environments",
			serverNeed: []string{`@pig-roam/app/v1`, `pig-roam.environments.list`, `defaultEnv`, `count`, `status`, `"local"`, `"ready"`},
			webNeed:    []string{`@pig-roam/app/v1/web`, `slot: "inspector"`, `order: 40`, `title: "Environments"`},
		},
		{
			id:         "providers",
			pkg:        "@pig-roam/providers",
			serverNeed: []string{`@pig-roam/app/v1`, `pig-roam.providers.catalog`, `defaultProvider`, `count`, `status`, `"pig"`, `"ready"`},
			webNeed:    []string{`@pig-roam/app/v1/web`, `slot: "inspector"`, `order: 50`, `title: "Providers"`, `/api/providers`, `/api/providers/detected`, `providersDetected`, `providersSignIn`, `providersSecretToggle`, `/api/secrets`, `/api/models`, `/api/fleet`, `PUT`, `coding`, `planning`, `review`, `fast`, `xhigh`},
		},
		{
			id:         "secrets",
			pkg:        "@pig-roam/secrets",
			serverNeed: []string{`@pig-roam/app/v1`, `pig-roam.secrets.vault`, `backend`, `locked`, `redacted`, `"local-env"`},
			webNeed:    []string{`@pig-roam/app/v1/web`, `slot: "inspector"`, `order: 60`, `title: "Secrets"`, `/api/secrets`, `AES-256-GCM vault`, `Save Secret`, `DELETE`, `redacted`},
		},
		{
			id:         "sign-in",
			pkg:        "@pig-roam/sign-in",
			serverNeed: []string{`@pig-roam/app/v1`, `pig-roam.signin.session`, `principal`, `authMode`, `signedIn`, `"owner"`, `"local-owner"`},
			webNeed:    []string{`@pig-roam/app/v1/web`, `slot: "inspector"`, `order: 70`, `title: "Sign-In"`, `/api/signin`, `/api/signin?reveal=1`, `Copy Owner Link`, `owner-link`},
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
		if strings.Contains(serverText, "\tstate:") || strings.Contains(serverText, " state:") {
			t.Errorf("%s/server.ts must not declare reserved Chord member \"state\"", exp.id)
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
	markerPath := filepath.Join(root, "environments", "custom.txt")
	if err := os.WriteFile(markerPath, []byte("keep-me"), 0o644); err != nil {
		t.Fatalf("write marker: %v", err)
	}
	staleWeb := filepath.Join(root, "secrets", "web.ts")
	if err := os.WriteFile(staleWeb, []byte("// stale"), 0o644); err != nil {
		t.Fatalf("write stale web.ts: %v", err)
	}
	if err := SeedPlatformP4Plugins(root); err != nil {
		t.Fatalf("second SeedPlatformP4Plugins: %v", err)
	}
	gotMarker, err := os.ReadFile(markerPath)
	if err != nil || string(gotMarker) != "keep-me" {
		t.Fatalf("expected extra file in plugin dir preserved, got %q err=%v", string(gotMarker), err)
	}
	refreshedWeb, err := os.ReadFile(staleWeb)
	if err != nil || !strings.Contains(string(refreshedWeb), "/api/secrets") {
		t.Fatalf("expected stale secrets/web.ts refreshed via writeFileIfChanged, got len=%d err=%v", len(refreshedWeb), err)
	}
}
