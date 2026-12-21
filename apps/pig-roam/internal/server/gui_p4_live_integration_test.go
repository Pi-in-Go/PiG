package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins/build"
	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins/model"
)

func TestP4GUILiveIntegration(t *testing.T) {
	ts, srv, workDir, _ := setupSkinExtrasTestServer(t, true)

	specs := runtime.P4GUIPlugins()
	if len(specs) < 17 {
		t.Fatalf("P4GUIPlugins() returned %d plugins, want at least 17", len(specs))
	}

	builtinRoot := srv.cfg.Runtime.BuiltinPluginsDir()
	if realRoot, err := filepath.EvalSymlinks(builtinRoot); err == nil {
		builtinRoot = realRoot
	}

	apiDef := &model.AppApi{
		Name:     "@pig-roam/app",
		Versions: []string{"v1"},
	}

	forbiddenInline := "styl" + "e="
	forbiddenNewFn := "new " + "Function"
	forbiddenUnsafeEval := "unsafe-" + "eval"
	forbiddenWasmEval := "wasm-" + forbiddenUnsafeEval

	forbiddenPatterns := []string{
		"innerHTML",
		"outerHTML",
		"insertAdjacentHTML",
		"document.write",
		"eval(",
		forbiddenNewFn,
		forbiddenWasmEval,
		`"react"`,
		`'react'`,
		forbiddenInline,
	}
	forbiddenSlots := []string{
		`slot: "layout"`,
		`slot: "chrome"`,
		`slot: "home"`,
		`slot: "sidebar"`,
		`slot: "transcript"`,
		`slot: "composer"`,
		`slot: "main"`,
		`slot: "settings"`,
	}

	// 1. Dynamically verify every registered P4 GUI plugin on disk, via esbuild, and over HTTP.
	for _, spec := range specs {
		spec := spec
		t.Run("plugin/"+spec.ID, func(t *testing.T) {
			pluginDir := filepath.Join(builtinRoot, spec.ID)
			webTSPath := filepath.Join(pluginDir, "web.ts")
			pkgJSONPath := filepath.Join(pluginDir, "package.json")

			webInfo, err := os.Stat(webTSPath)
			if err != nil {
				t.Fatalf("missing seeded %s/web.ts: %v", spec.ID, err)
			}
			if webInfo.Size() == 0 {
				t.Fatalf("empty seeded %s/web.ts", spec.ID)
			}

			rawPkg, err := os.ReadFile(pkgJSONPath)
			if err != nil {
				t.Fatalf("missing seeded %s/package.json: %v", spec.ID, err)
			}
			var pkg struct {
				Name    string `json:"name"`
				Private bool   `json:"private"`
				Type    string `json:"type"`
			}
			if err := json.Unmarshal(rawPkg, &pkg); err != nil {
				t.Fatalf("invalid %s/package.json: %v", spec.ID, err)
			}
			if pkg.Name != spec.PackageName || !pkg.Private || pkg.Type != "module" {
				t.Fatalf("unexpected %s/package.json: %+v (want name=%q private=true type=module)", spec.ID, pkg, spec.PackageName)
			}

			checkSource := func(label, src string) {
				t.Helper()
				for _, bad := range forbiddenPatterns {
					if strings.Contains(src, bad) {
						t.Errorf("%s/%s contains forbidden CSP/DOM pattern %q", spec.ID, label, bad)
					}
				}
			}
			checkSource("web.ts", spec.EntryTS)
			for rel, body := range spec.Files {
				checkSource(rel, body)
			}
			for _, badSlot := range forbiddenSlots {
				if strings.Contains(spec.EntryTS, badSlot) {
					t.Errorf("%s/web.ts uses colliding slot %s", spec.ID, badSlot)
				}
			}

			// Compile web.ts cleanly with esbuild targeting the browser platform.
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			built, err := build.BuildFacet(model.Plugin{
				Name:   spec.PackageName,
				Dir:    pluginDir,
				Facets: map[string]string{"web": webTSPath},
			}, "web", model.BuildOptions{
				Platform:     model.PlatformBrowser,
				Api:          apiDef,
				HostPackages: []string{"@pig-roam/app/v1", "@pig-roam/app/v1/web", "@piggy/app/v1", "@pig-roam/app/v1/web"},
				Kinds:        []string{"server", "web"},
			}, ctx)
			if err != nil {
				t.Fatalf("%s web facet esbuild error: %v", spec.ID, err)
			}
			if built.Kind != model.BuiltFacetScript {
				t.Fatalf("%s web facet esbuild failed: %v", spec.ID, built.Errors)
			}
			if len(strings.TrimSpace(built.Source)) == 0 {
				t.Fatalf("%s web facet esbuild returned empty bundle", spec.ID)
			}

			// Verify styles.css is served with 200, text/css, non-empty, and zero inline attributes.
			assetURL := ts.URL + "/plugins/@pig-roam/" + spec.ID + "/assets/styles.css"
			resp, err := http.Get(assetURL)
			if err != nil {
				t.Fatalf("GET %s: %v", assetURL, err)
			}
			body, err := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if err != nil {
				t.Fatalf("read %s: %v", assetURL, err)
			}
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("GET %s = %d, want 200 (body=%q)", assetURL, resp.StatusCode, string(body))
			}
			ct := resp.Header.Get("Content-Type")
			if !strings.Contains(ct, "text/css") {
				t.Fatalf("GET %s Content-Type = %q, want text/css", assetURL, ct)
			}
			if len(strings.TrimSpace(string(body))) == 0 {
				t.Fatalf("GET %s returned empty CSS", assetURL)
			}
			if strings.Contains(string(body), forbiddenInline) {
				t.Fatalf("GET %s contains forbidden inline attribute", assetURL)
			}
		})
	}

	// 2. Verify GET / enforces strict CSP (style-src 'self', zero eval directives).
	rootResp, err := http.Get(ts.URL + "/")
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	_, _ = io.ReadAll(rootResp.Body)
	_ = rootResp.Body.Close()
	if rootResp.StatusCode != http.StatusOK {
		t.Fatalf("GET / = %d, want 200", rootResp.StatusCode)
	}
	csp := rootResp.Header.Get("Content-Security-Policy")
	if !strings.Contains(csp, "style-src 'self'") {
		t.Fatalf("GET / CSP missing style-src 'self': %q", csp)
	}
	if strings.Contains(csp, forbiddenWasmEval) || strings.Contains(csp, forbiddenUnsafeEval) {
		t.Fatalf("GET / CSP contains forbidden eval directive: %q", csp)
	}

	// 3. Exercise live JSON HTTP routes backed by the P4 GUI plugins against srv.Handler().
	doReq := func(method, path string, payload any, origin string) (int, map[string]any, string) {
		t.Helper()
		var body io.Reader
		if payload != nil {
			b, err := json.Marshal(payload)
			if err != nil {
				t.Fatalf("marshal %s %s: %v", method, path, err)
			}
			body = bytes.NewReader(b)
		}
		req, err := http.NewRequest(method, ts.URL+path, body)
		if err != nil {
			t.Fatalf("new request %s %s: %v", method, path, err)
		}
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		raw, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		var parsed map[string]any
		_ = json.Unmarshal(raw, &parsed)
		return resp.StatusCode, parsed, string(raw)
	}

	// GET /api/p4/chrome/state
	code, chromeState, raw := doReq(http.MethodGet, "/api/p4/chrome/state", nil, "")
	if code != http.StatusOK {
		t.Fatalf("GET /api/p4/chrome/state = %d: %s", code, raw)
	}
	if entries, ok := chromeState["switcherEntries"].([]any); !ok || len(entries) == 0 {
		t.Fatalf("GET /api/p4/chrome/state missing switcherEntries: %v", chromeState)
	}
	if _, ok := chromeState["chipState"].(map[string]any); !ok {
		t.Fatalf("GET /api/p4/chrome/state missing chipState: %v", chromeState)
	}

	// GET /api/p4/coding/layout
	code, codingLayout, raw := doReq(http.MethodGet, "/api/p4/coding/layout", nil, "")
	if code != http.StatusOK {
		t.Fatalf("GET /api/p4/coding/layout = %d: %s", code, raw)
	}
	if panes, ok := codingLayout["panes"].([]any); !ok || len(panes) == 0 {
		t.Fatalf("GET /api/p4/coding/layout missing panes: %v", codingLayout)
	}
	if codingLayout["codingPlugin"] == "" || codingLayout["layoutPlugin"] == "" {
		t.Fatalf("GET /api/p4/coding/layout missing plugin ids: %v", codingLayout)
	}

	// GET /api/p4/terminals/state
	code, termState, raw := doReq(http.MethodGet, "/api/p4/terminals/state?cols=80&rows=24&sample=p4gui-ready", nil, "")
	if code != http.StatusOK {
		t.Fatalf("GET /api/p4/terminals/state = %d: %s", code, raw)
	}
	if text, _ := termState["text"].(string); !strings.Contains(text, "p4gui-ready") {
		t.Fatalf("GET /api/p4/terminals/state text = %q, want substring p4gui-ready", text)
	}
	if _, ok := termState["palette"].(map[string]any); !ok {
		t.Fatalf("GET /api/p4/terminals/state missing palette: %v", termState)
	}

	// POST /api/p4/terminals/keys with CSRF/Origin header (and verify cross-origin rejection).
	code, termKeys, raw := doReq(http.MethodPost, "/api/p4/terminals/keys", map[string]any{
		"keys":  []string{"Enter", "C-c"},
		"paste": "hello",
	}, ts.URL)
	if code != http.StatusOK {
		t.Fatalf("POST /api/p4/terminals/keys = %d: %s", code, raw)
	}
	if keys, ok := termKeys["keys"].([]any); !ok || len(keys) != 2 {
		t.Fatalf("POST /api/p4/terminals/keys unexpected keys: %v", termKeys)
	}
	if pasteHex, _ := termKeys["pasteHex"].(string); pasteHex == "" {
		t.Fatalf("POST /api/p4/terminals/keys expected non-empty pasteHex: %v", termKeys)
	}
	badCode, _, _ := doReq(http.MethodPost, "/api/p4/terminals/keys", map[string]any{
		"keys": []string{"Enter"},
	}, "http://evil.invalid")
	if badCode != http.StatusForbidden {
		t.Fatalf("cross-origin POST /api/p4/terminals/keys = %d, want 403", badCode)
	}

	// GET /api/p4/prompt/context
	code, promptCtx, raw := doReq(http.MethodGet, "/api/p4/prompt/context", nil, "")
	if code != http.StatusOK {
		t.Fatalf("GET /api/p4/prompt/context = %d: %s", code, raw)
	}
	if promptCtx["plugin"] == "" || promptCtx["headingKey"] == "" {
		t.Fatalf("GET /api/p4/prompt/context missing fields: %v", promptCtx)
	}

	// GET /api/control/plugins
	code, ctrlPlugins, raw := doReq(http.MethodGet, "/api/control/plugins", nil, "")
	if code != http.StatusOK {
		t.Fatalf("GET /api/control/plugins = %d: %s", code, raw)
	}
	if ctrlPlugins == nil {
		t.Fatalf("GET /api/control/plugins returned non-object JSON: %s", raw)
	}

	// GET /api/things/managed (root workspace & child workspace parent/parentName metadata).
	code, rootManaged, raw := doReq(http.MethodGet, "/api/things/managed", nil, "")
	if code != http.StatusOK {
		t.Fatalf("GET /api/things/managed (root) = %d: %s", code, raw)
	}
	rootWS, _ := rootManaged["workspace"].(string)
	if rootWS == "" {
		t.Fatalf("GET /api/things/managed (root) missing workspace: %v", rootManaged)
	}
	if p, _ := rootManaged["parent"].(string); p != "" {
		t.Fatalf("root /api/things/managed expected empty parent, got %q", p)
	}
	if pn, _ := rootManaged["parentName"].(string); pn != "" {
		t.Fatalf("root /api/things/managed expected empty parentName, got %q", pn)
	}

	code, createdWS, raw := doReq(http.MethodPost, "/api/things/workspaces", map[string]any{
		"parent": rootWS,
		"kind":   "p4.things.plain",
		"name":   "Live GUI Child",
	}, ts.URL)
	if code != http.StatusOK && code != http.StatusCreated {
		t.Fatalf("POST /api/things/workspaces = %d: %s", code, raw)
	}
	childWS, _ := createdWS["workspace"].(string)
	if childWS == "" {
		t.Fatalf("POST /api/things/workspaces missing workspace ID: %v", createdWS)
	}

	code, childManaged, raw := doReq(http.MethodGet, "/api/things/managed?workspace="+childWS, nil, "")
	if code != http.StatusOK {
		t.Fatalf("GET /api/things/managed (child) = %d: %s", code, raw)
	}
	if gotParent, _ := childManaged["parent"].(string); gotParent != rootWS {
		t.Fatalf("child /api/things/managed parent = %q, want %q (%v)", gotParent, rootWS, childManaged)
	}
	if gotParentName, _ := childManaged["parentName"].(string); strings.TrimSpace(gotParentName) == "" {
		t.Fatalf("child /api/things/managed expected non-empty parentName (%v)", childManaged)
	}

	// POST /api/things/workspaces/unlink-thing (non-405 route validation).
	getUnlinkCode, _, _ := doReq(http.MethodGet, "/api/things/workspaces/unlink-thing", nil, "")
	if getUnlinkCode != http.StatusMethodNotAllowed {
		t.Fatalf("GET /api/things/workspaces/unlink-thing = %d, want 405", getUnlinkCode)
	}
	code, unlinkResp, raw := doReq(http.MethodPost, "/api/things/workspaces/unlink-thing", map[string]any{
		"workspace": childWS,
		"thing":     "",
		"expect":    "remove",
	}, ts.URL)
	if code == http.StatusMethodNotAllowed || code == http.StatusNotFound {
		t.Fatalf("POST /api/things/workspaces/unlink-thing routed improperly: status=%d body=%s", code, raw)
	}
	if code != http.StatusBadRequest || unlinkResp == nil {
		t.Fatalf("POST /api/things/workspaces/unlink-thing (empty thing) = %d %v, want 400", code, unlinkResp)
	}
	code, _, raw = doReq(http.MethodPost, "/api/things/workspaces/unlink-thing", map[string]any{
		"workspace": childWS,
		"thing":     "nonexistent-live-e2e-thing",
		"expect":    "remove",
	}, ts.URL)
	if code == http.StatusMethodNotAllowed {
		t.Fatalf("POST /api/things/workspaces/unlink-thing (non-empty thing) returned 405: %s", raw)
	}

	// GET /api/workspace/files
	code, wsFiles, raw := doReq(http.MethodGet, "/api/workspace/files", nil, "")
	if code != http.StatusOK {
		t.Fatalf("GET /api/workspace/files = %d: %s", code, raw)
	}
	filesList, _ := wsFiles["files"].([]any)
	foundReadme := false
	for _, entry := range filesList {
		if m, ok := entry.(map[string]any); ok && m["path"] == "README.md" {
			foundReadme = true
			break
		}
	}
	if !foundReadme {
		t.Fatalf("GET /api/workspace/files (cwd=%s) missing README.md: %v", workDir, wsFiles)
	}

	// GET & PUT /api/preferences
	code, prefs, raw := doReq(http.MethodGet, "/api/preferences", nil, "")
	if code != http.StatusOK {
		t.Fatalf("GET /api/preferences = %d: %s", code, raw)
	}
	if prefs["theme"] == "" || prefs["locale"] == "" {
		t.Fatalf("GET /api/preferences missing defaults: %v", prefs)
	}
	code, updatedPrefs, raw := doReq(http.MethodPut, "/api/preferences", map[string]any{
		"theme":   "light",
		"density": "compact",
		"locale":  "en",
	}, ts.URL)
	if code != http.StatusOK {
		t.Fatalf("PUT /api/preferences = %d: %s", code, raw)
	}
	if updatedPrefs["theme"] != "light" || updatedPrefs["density"] != "compact" {
		t.Fatalf("PUT /api/preferences unexpected response: %v", updatedPrefs)
	}
	for _, lc := range []struct {
		put  string
		want string
	}{
		{"ja", "ja"},
		{"zh", "zh-Hans"},
		{"zh-Hant", "zh-Hant"},
		{"ko", "ko"},
		{"es", "es"},
		{"fr", "fr"},
	} {
		code, locResp, raw := doReq(http.MethodPut, "/api/preferences", map[string]any{
			"version": 1,
			"locale":  lc.put,
		}, ts.URL)
		if code != http.StatusOK || locResp["locale"] != lc.want {
			t.Fatalf("PUT /api/preferences locale=%s = (%d, %v): %s", lc.put, code, locResp["locale"], raw)
		}
	}
}
