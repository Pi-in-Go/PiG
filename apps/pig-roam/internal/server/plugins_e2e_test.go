package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
)

func copyDirForTest(t *testing.T, src, dst string) {
	t.Helper()
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dst, err)
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		t.Fatalf("readdir %s: %v", src, err)
	}
	for _, e := range entries {
		srcPath := filepath.Join(src, e.Name())
		dstPath := filepath.Join(dst, e.Name())
		if e.IsDir() {
			copyDirForTest(t, srcPath, dstPath)
			continue
		}
		raw, err := os.ReadFile(srcPath)
		if err != nil {
			t.Fatalf("read %s: %v", srcPath, err)
		}
		if err := os.WriteFile(dstPath, raw, 0o644); err != nil {
			t.Fatalf("write %s: %v", dstPath, err)
		}
	}
}

func repoRootForTest(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	return filepath.Clean(filepath.Join(wd, "..", ".."))
}

func writeFakeHarnessBinary(t *testing.T, dir, name string) string {
	t.Helper()
	if goruntime.GOOS == "windows" {
		p := filepath.Join(dir, name+".exe")
		if err := os.WriteFile(p, []byte("fake"), 0o755); err != nil {
			t.Fatalf("write fake windows binary %s: %v", p, err)
		}
		return p
	}
	p := filepath.Join(dir, name)
	script := "#!/bin/sh\necho '{\"type\":\"message_update\",\"assistantMessageEvent\":{\"type\":\"text_delta\",\"delta\":\"SKIN_HARNESS_OK \"}}'\necho '{\"type\":\"message_update\",\"assistantMessageEvent\":{\"type\":\"text_delta\",\"delta\":\"'\"$*\"'\"}}'\n"
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake binary %s: %v", p, err)
	}
	return p
}

func TestExternalHelloPluginEndToEnd(t *testing.T) {
	isolatedRoot := t.TempDir()
	workDir := t.TempDir()
	binDir := t.TempDir()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	rt, err := runtime.Start(ctx, runtime.Options{
		Name:         "e2e-hello",
		IsolatedRoot: isolatedRoot,
		CWD:          workDir,
		URL:          "http://127.0.0.1:18810",
	})
	if err != nil {
		t.Fatalf("runtime.Start: %v", err)
	}
	defer func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer closeCancel()
		if err := rt.Close(closeCtx); err != nil {
			t.Errorf("runtime.Close: %v", err)
		}
	}()

	srv, err := New(Config{
		Host:         "127.0.0.1",
		Port:         0,
		CWD:          workDir,
		IsolatedRoot: isolatedRoot,
		BinDirs:      []string{binDir},
		Runtime:      rt,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	httpGet := func(path string) (int, string) {
		t.Helper()
		resp, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		defer func() { _ = resp.Body.Close() }()
		b, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		return resp.StatusCode, string(b)
	}

	httpPostApply := func() (int, runtime.ApplyResult) {
		t.Helper()
		resp, err := http.Post(ts.URL+"/api/plugins/apply", "application/json", nil)
		if err != nil {
			t.Fatalf("POST /api/plugins/apply: %v", err)
		}
		defer func() { _ = resp.Body.Close() }()
		var res runtime.ApplyResult
		b, _ := io.ReadAll(resp.Body)
		if err := json.Unmarshal(b, &res); err != nil {
			t.Fatalf("decode apply result (%d): %v body=%s", resp.StatusCode, err, string(b))
		}
		return resp.StatusCode, res
	}

	// Copy checked-in examples/plugins/hello into user plugins dir and read its package name dynamically.
	exampleSrc := filepath.Join(repoRootForTest(t), "examples", "plugins", "hello")
	userHelloDir := filepath.Join(rt.PluginsDir(), "hello")
	copyDirForTest(t, exampleSrc, userHelloDir)
	var helloPkg struct {
		Name string `json:"name"`
	}
	if raw, err := os.ReadFile(filepath.Join(userHelloDir, "package.json")); err != nil || json.Unmarshal(raw, &helloPkg) != nil || helloPkg.Name == "" {
		t.Fatalf("read example hello package.json: err=%v name=%q", err, helloPkg.Name)
	}
	helloPkgName := helloPkg.Name

	code, applyRes := httpPostApply()
	if code != http.StatusOK || !applyRes.OK || applyRes.RolledBack {
		t.Fatalf("POST /api/plugins/apply (add) = %d, res=%+v", code, applyRes)
	}

	// Assert GET /api/plugins reports the example hello plugin as a clean user plugin.
	code, pluginsBody := httpGet("/api/plugins")
	if code != http.StatusOK {
		t.Fatalf("GET /api/plugins = %d", code)
	}
	var pluginsStatus runtime.PluginsStatus
	if err := json.Unmarshal([]byte(pluginsBody), &pluginsStatus); err != nil {
		t.Fatalf("decode /api/plugins: %v", err)
	}
	var foundHello *runtime.PluginInfo
	for i := range pluginsStatus.Plugins {
		if pluginsStatus.Plugins[i].Name == helloPkgName {
			foundHello = &pluginsStatus.Plugins[i]
			break
		}
	}
	if foundHello == nil {
		t.Fatalf("expected %s in /api/plugins, got %+v", helloPkgName, pluginsStatus.Plugins)
	}
	if foundHello.Source != "user" || foundHello.Status != "clean" || foundHello.Dirty {
		t.Fatalf("expected clean user plugin, got %+v", *foundHello)
	}

	// Assert served web bundle contains the example hello plugin.
	if applyRes.WebScripts == nil {
		t.Fatalf("expected WebScripts in ApplyResult")
	}
	var helloScriptURL string
	for _, p := range applyRes.WebScripts.Plugins {
		if p.Name == helloPkgName {
			helloScriptURL = p.URL
			break
		}
	}
	if helloScriptURL == "" {
		t.Fatalf("expected %s in WebScripts.Plugins, got %+v", helloPkgName, applyRes.WebScripts.Plugins)
	}
	code, bundleJS := httpGet(helloScriptURL)
	if code != http.StatusOK {
		t.Fatalf("GET %s = %d", helloScriptURL, code)
	}
	for _, want := range []string{"example.hello.panel", "example.hello.greet", "--pg-hello-accent"} {
		if !strings.Contains(bundleJS, want) {
			t.Fatalf("expected %q in served plugin bundle %s", want, helloScriptURL)
		}
	}

	// Remove plugin, apply again, and assert it is gone from /api/plugins and WebScripts.
	if err := os.RemoveAll(userHelloDir); err != nil {
		t.Fatalf("remove user hello plugin: %v", err)
	}
	code, applyRes2 := httpPostApply()
	if code != http.StatusOK || !applyRes2.OK {
		t.Fatalf("POST /api/plugins/apply (remove) = %d, res=%+v", code, applyRes2)
	}

	code, pluginsBody2 := httpGet("/api/plugins")
	if code != http.StatusOK {
		t.Fatalf("GET /api/plugins after remove = %d", code)
	}
	if strings.Contains(pluginsBody2, helloPkgName) {
		t.Fatalf("expected %s removed from /api/plugins, got: %s", helloPkgName, pluginsBody2)
	}
	if applyRes2.WebScripts != nil {
		for _, p := range applyRes2.WebScripts.Plugins {
			if p.Name == helloPkgName {
				t.Fatalf("expected %s removed from WebScripts.Plugins", helloPkgName)
			}
		}
	}
}

func TestSkinPluginAndHarnessManifestEndToEnd(t *testing.T) {
	isolatedRoot := t.TempDir()
	workDir := t.TempDir()
	binDir := t.TempDir()

	writeFakeHarnessBinary(t, binDir, "pig-example-skin")

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	rt, err := runtime.Start(ctx, runtime.Options{
		Name:         "e2e-skin",
		IsolatedRoot: isolatedRoot,
		CWD:          workDir,
		URL:          "http://127.0.0.1:18811",
	})
	if err != nil {
		t.Fatalf("runtime.Start: %v", err)
	}
	defer func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer closeCancel()
		if err := rt.Close(closeCtx); err != nil {
			t.Errorf("runtime.Close: %v", err)
		}
	}()

	srv, err := New(Config{
		Host:         "127.0.0.1",
		Port:         0,
		CWD:          workDir,
		IsolatedRoot: isolatedRoot,
		BinDirs:      []string{binDir},
		Runtime:      rt,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	httpGet := func(path string) (int, string) {
		t.Helper()
		resp, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		defer func() { _ = resp.Body.Close() }()
		b, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		return resp.StatusCode, string(b)
	}

	// Copy examples/plugins/skin-example into user plugins dir and read its package name dynamically.
	skinSrc := filepath.Join(repoRootForTest(t), "examples", "plugins", "skin-example")
	userSkinDir := filepath.Join(rt.PluginsDir(), "skin-example")
	copyDirForTest(t, skinSrc, userSkinDir)
	var skinPkg struct {
		Name string `json:"name"`
	}
	if raw, err := os.ReadFile(filepath.Join(userSkinDir, "package.json")); err != nil || json.Unmarshal(raw, &skinPkg) != nil || skinPkg.Name == "" {
		t.Fatalf("read example skin package.json: err=%v name=%q", err, skinPkg.Name)
	}
	skinPkgName := skinPkg.Name

	// Also add a plugin with an invalid harness.json to verify non-fatal error reporting.
	badManifestDir := filepath.Join(rt.PluginsDir(), "bad-harness")
	if err := os.MkdirAll(badManifestDir, 0o755); err != nil {
		t.Fatalf("mkdir bad-harness: %v", err)
	}
	if err := os.WriteFile(filepath.Join(badManifestDir, "package.json"), []byte(`{"name":"@pig-roam/bad-harness","version":"0.1.0","private":true,"type":"module"}`+"\n"), 0o644); err != nil {
		t.Fatalf("write bad-harness package.json: %v", err)
	}
	if err := os.WriteFile(filepath.Join(badManifestDir, "harness.json"), []byte(`{"id":"bad","label":"Bad","binary":"../evil"}`+"\n"), 0o644); err != nil {
		t.Fatalf("write bad-harness harness.json: %v", err)
	}

	resp, err := http.Post(ts.URL+"/api/plugins/apply", "application/json", nil)
	if err != nil {
		t.Fatalf("POST /api/plugins/apply: %v", err)
	}
	var applyRes runtime.ApplyResult
	b, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || json.Unmarshal(b, &applyRes) != nil || !applyRes.OK {
		t.Fatalf("apply skin plugin failed (%d): %s", resp.StatusCode, string(b))
	}

	// 1. Check /api/plugins reports the example skin plugin clean with harness decl, and @pig-roam/bad-harness with harnessError.
	code, pluginsBody := httpGet("/api/plugins")
	if code != http.StatusOK {
		t.Fatalf("GET /api/plugins = %d", code)
	}
	var pluginsStatus runtime.PluginsStatus
	if err := json.Unmarshal([]byte(pluginsBody), &pluginsStatus); err != nil {
		t.Fatalf("decode /api/plugins: %v", err)
	}
	var skinPlug, badPlug *runtime.PluginInfo
	for i := range pluginsStatus.Plugins {
		switch pluginsStatus.Plugins[i].Name {
		case skinPkgName:
			skinPlug = &pluginsStatus.Plugins[i]
		case "@pig-roam/bad-harness":
			badPlug = &pluginsStatus.Plugins[i]
		}
	}
	if skinPlug == nil || skinPlug.Source != "user" || skinPlug.Status != "clean" || skinPlug.Harness == nil || skinPlug.Harness.ID != "pig-example-skin" {
		t.Fatalf("unexpected %s status: %+v", skinPkgName, skinPlug)
	}
	if badPlug == nil || badPlug.Status != "error" || !strings.Contains(badPlug.HarnessError, "bare executable name") {
		t.Fatalf("expected non-fatal harnessError on @pig-roam/bad-harness, got: %+v", badPlug)
	}

	// 2. Check /api/fleet exposes pig-example-skin with declared label and args.
	code, fleetBody := httpGet("/api/fleet")
	if code != http.StatusOK {
		t.Fatalf("GET /api/fleet = %d", code)
	}
	var fleetResp struct {
		Harnesses []struct {
			ID     string   `json:"id"`
			Name   string   `json:"name"`
			Args   []string `json:"args"`
			Source string   `json:"source"`
		} `json:"harnesses"`
	}
	if err := json.Unmarshal([]byte(fleetBody), &fleetResp); err != nil {
		t.Fatalf("decode /api/fleet: %v", err)
	}
	foundFleet := false
	for _, h := range fleetResp.Harnesses {
		if h.ID == "pig-example-skin" {
			foundFleet = true
			if h.Name != "Example Skin Harness" || len(h.Args) != 1 || h.Args[0] != "--skin-example" {
				t.Fatalf("unexpected fleet harness metadata: %+v", h)
			}
		}
	}
	if !foundFleet {
		t.Fatalf("expected pig-example-skin in /api/fleet, got: %s", fleetBody)
	}

	// 3. Check /api/chat/stream accepts the plugin-declared harness and passes declared args (on Unix).
	if goruntime.GOOS != "windows" {
		chatReq := `{"harness":"pig-example-skin","prompt":"hello"}`
		cResp, err := http.Post(ts.URL+"/api/chat/stream", "application/json", bytes.NewBufferString(chatReq))
		if err != nil {
			t.Fatalf("POST /api/chat/stream: %v", err)
		}
		chatBody, _ := io.ReadAll(cResp.Body)
		_ = cResp.Body.Close()
		if cResp.StatusCode != http.StatusOK {
			t.Fatalf("POST /api/chat/stream = %d, body=%s", cResp.StatusCode, string(chatBody))
		}
		if !strings.Contains(string(chatBody), "SKIN_HARNESS_OK") || !strings.Contains(string(chatBody), "--skin-example") {
			t.Fatalf("expected streamed output with declared args, got: %s", string(chatBody))
		}
	}

	// 4. Verify served base shell bundle exposes skin APIs, brand mark fallback, and default UI restoration.
	if applyRes.WebScripts == nil || applyRes.WebScripts.Base == "" {
		t.Fatalf("expected WebScripts.Base in ApplyResult")
	}
	baseURL := applyRes.WebScripts.Base
	if !strings.HasPrefix(baseURL, "/") {
		baseURL = "/_chord/web/base." + baseURL + ".js"
	}
	code, baseJS := httpGet(baseURL)
	if code != http.StatusOK {
		t.Fatalf("GET %s = %d", baseURL, code)
	}
	for _, want := range []string{
		"registerSkin",
		"listSkins",
		"getActiveSkin",
		"setActiveSkin",
		"renderBrandMark",
		"data-pig-roam-brand-fallback",
		"data-pig-roam-missing-harness",
		"pig-roam.skin",
	} {
		if !strings.Contains(baseJS, want) {
			t.Fatalf("expected %q in served base shell bundle %s", want, baseURL)
		}
	}

	// 5. Verify skin plugin bundle contains slot replacements, extra route, and harnessId.
	var skinScriptURL string
	for _, p := range applyRes.WebScripts.Plugins {
		if p.Name == skinPkgName {
			skinScriptURL = p.URL
			break
		}
	}
	if skinScriptURL == "" {
		t.Fatalf("expected %s in WebScripts.Plugins, got %+v", skinPkgName, applyRes.WebScripts.Plugins)
	}
	code, skinJS := httpGet(skinScriptURL)
	if code != http.StatusOK {
		t.Fatalf("GET %s = %d", skinScriptURL, code)
	}
	for _, want := range []string{"example.skin", "skin-overview", "pig-example-skin", "data-example-skin-chrome", "data-example-skin-layout"} {
		if !strings.Contains(skinJS, want) {
			t.Fatalf("expected %q in served skin bundle %s", want, skinScriptURL)
		}
	}

	// 6. Remove skin plugin, apply again, and verify harness and web bundle revert to default state.
	_ = os.RemoveAll(userSkinDir)
	_ = os.RemoveAll(badManifestDir)
	resp2, err := http.Post(ts.URL+"/api/plugins/apply", "application/json", nil)
	if err != nil {
		t.Fatalf("POST /api/plugins/apply (clear): %v", err)
	}
	var clearRes runtime.ApplyResult
	b2, _ := io.ReadAll(resp2.Body)
	_ = resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK || json.Unmarshal(b2, &clearRes) != nil || !clearRes.OK {
		t.Fatalf("apply after remove failed (%d): %s", resp2.StatusCode, string(b2))
	}
	_, fleetAfter := httpGet("/api/fleet")
	if strings.Contains(fleetAfter, "Example Skin Harness") {
		t.Fatalf("expected plugin-declared harness label gone after plugin removal, got: %s", fleetAfter)
	}
	if clearRes.WebScripts != nil {
		for _, p := range clearRes.WebScripts.Plugins {
			if p.Name == skinPkgName {
				t.Fatalf("expected %s removed from WebScripts after removal", skinPkgName)
			}
		}
	}
}
func TestExtensiblePluginHotReloadAndRollback(t *testing.T) {
	isolatedRoot := t.TempDir()
	workDir := t.TempDir()
	binDir := t.TempDir()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	rt, err := runtime.Start(ctx, runtime.Options{
		Name:         "e2e-ext-gui",
		IsolatedRoot: isolatedRoot,
		CWD:          workDir,
		URL:          "http://127.0.0.1:18812",
	})
	if err != nil {
		t.Fatalf("runtime.Start: %v", err)
	}
	defer func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer closeCancel()
		_ = rt.Close(closeCtx)
	}()

	srv, err := New(Config{
		Host:         "127.0.0.1",
		Port:         0,
		CWD:          workDir,
		IsolatedRoot: isolatedRoot,
		BinDirs:      []string{binDir},
		Runtime:      rt,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	apply := func() runtime.ApplyResult {
		t.Helper()
		resp, err := http.Post(ts.URL+"/api/plugins/apply", "application/json", nil)
		if err != nil {
			t.Fatalf("POST /api/plugins/apply: %v", err)
		}
		defer func() { _ = resp.Body.Close() }()
		var res runtime.ApplyResult
		b, _ := io.ReadAll(resp.Body)
		if err := json.Unmarshal(b, &res); err != nil {
			t.Fatalf("decode apply: %v body=%s", err, string(b))
		}
		return res
	}
	get := func(path string) (int, string) {
		t.Helper()
		resp, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		defer func() { _ = resp.Body.Close() }()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}

	// 1. Verify base bundle has the harnessesLoaded guard against the missingHarness boot race.
	res0 := apply()
	if !res0.OK || res0.WebScripts == nil {
		t.Fatalf("initial apply failed: %+v", res0)
	}
	baseURL := res0.WebScripts.Base
	if !strings.HasPrefix(baseURL, "/") {
		baseURL = "/_chord/web/base." + baseURL + ".js"
	}
	_, baseJS := get(baseURL)
	for _, want := range []string{"data-pig-roam-missing-harness", "registerEntryRenderer", "registerSessionSidebarExt", "registerTranscriptHeaderExt"} {
		if !strings.Contains(baseJS, want) {
			t.Fatalf("expected %q in base bundle", want)
		}
	}

	// 2. Drop a third-party plugin registering a view, sidebar ext, entry renderer, command, and setting.
	plugDir := filepath.Join(rt.PluginsDir(), "third-party-ext")
	if err := os.MkdirAll(plugDir, 0o755); err != nil {
		t.Fatalf("mkdir plugin: %v", err)
	}
	if err := os.WriteFile(filepath.Join(plugDir, "package.json"), []byte(`{"name":"@acme/ext-gui","version":"0.1.0","type":"module","private":true}`+"\n"), 0o644); err != nil {
		t.Fatalf("write package.json: %v", err)
	}
	webV1 := `import { defineFacet, registerView, registerPaletteAction, getShell } from "@pig-roam/app/v1/web";
export default defineFacet(() => {
  const sh = getShell();
  const d1 = registerView({ id: "acme.top.view", slot: "inspector", title: "Acme V1", render(el) { el.textContent = "ACME_VIEW_V1"; } });
  const d2 = sh.registerSessionSidebarExt({ id: "acme.sidebar", order: 50, renderFooter(el) { el.textContent = "ACME_SIDEBAR_V1"; } });
  const d3 = sh.registerEntryRenderer({ kind: "acme.note", render(el, e) { el.textContent = "ACME_ENTRY:" + String(e?.text || ""); } });
  const d4 = registerPaletteAction({ id: "acme.cmd", label: "Acme Command V1", category: "Acme", run() {} });
  const d5 = sh.registerTranscriptHeaderExt({ id: "acme.setting", renderSettings(el) { el.textContent = "ACME_SETTING_V1"; } });
  return () => { d1(); d2(); d3(); d4(); d5(); };
});
`
	if err := os.WriteFile(filepath.Join(plugDir, "web.ts"), []byte(webV1), 0o644); err != nil {
		t.Fatalf("write web.ts v1: %v", err)
	}
	res1 := apply()
	if !res1.OK || res1.RolledBack {
		t.Fatalf("apply v1 failed: %+v", res1)
	}
	findURL := func(res runtime.ApplyResult) string {
		if res.WebScripts == nil {
			return ""
		}
		for _, p := range res.WebScripts.Plugins {
			if p.Name == "@acme/ext-gui" {
				return p.URL
			}
		}
		return ""
	}
	u1 := findURL(res1)
	if u1 == "" {
		t.Fatalf("expected @acme/ext-gui in WebScripts after v1 apply")
	}
	_, js1 := get(u1)
	for _, want := range []string{"ACME_VIEW_V1", "ACME_SIDEBAR_V1", "ACME_ENTRY:", "Acme Command V1", "ACME_SETTING_V1"} {
		if !strings.Contains(js1, want) {
			t.Fatalf("v1 bundle missing %q", want)
		}
	}

	// 3. Edit plugin source and Apply again -> hot-reloads new digest with V2 content.
	webV2 := strings.ReplaceAll(webV1, "V1", "V2")
	if err := os.WriteFile(filepath.Join(plugDir, "web.ts"), []byte(webV2), 0o644); err != nil {
		t.Fatalf("write web.ts v2: %v", err)
	}
	res2 := apply()
	if !res2.OK || res2.RolledBack {
		t.Fatalf("apply v2 failed: %+v", res2)
	}
	u2 := findURL(res2)
	if u2 == "" || u2 == u1 {
		t.Fatalf("expected new hot-reloaded bundle URL after edit, got u1=%q u2=%q", u1, u2)
	}
	_, js2 := get(u2)
	if !strings.Contains(js2, "ACME_VIEW_V2") {
		t.Fatalf("expected ACME_VIEW_V2 in hot-reloaded bundle")
	}

	// 4. Break plugin with a syntax error -> Apply reports failure / rolls back without breaking server.
	if err := os.WriteFile(filepath.Join(plugDir, "web.ts"), []byte("export default defineFacet(() => { const broken = ;\n"), 0o644); err != nil {
		t.Fatalf("write broken web.ts: %v", err)
	}
	resBad := apply()
	if resBad.OK && resBad.Error == "" {
		t.Fatalf("expected broken plugin apply to report error, got %+v", resBad)
	}
	codeHealth, _ := get("/api/runtime")
	if codeHealth != http.StatusOK {
		t.Fatalf("expected server healthy after broken plugin apply, got %d", codeHealth)
	}

	// 5. Remove plugin and Apply -> restores clean stock UI.
	_ = os.RemoveAll(plugDir)
	resClean := apply()
	if !resClean.OK {
		t.Fatalf("apply after remove failed: %+v", resClean)
	}
	if findURL(resClean) != "" {
		t.Fatalf("expected @acme/ext-gui removed from WebScripts after delete")
	}
}

func TestStockUIPrimitivesAndActionsEndToEnd(t *testing.T) {
	isolatedRoot := t.TempDir()
	workDir := t.TempDir()
	binDir := t.TempDir()
	writeFakeHarnessBinary(t, binDir, "pig")

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	rt, err := runtime.Start(ctx, runtime.Options{
		Name:         "e2e-stock-primitives",
		IsolatedRoot: isolatedRoot,
		CWD:          workDir,
		URL:          "http://127.0.0.1:18819",
	})
	if err != nil {
		t.Fatalf("runtime.Start: %v", err)
	}
	defer func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer closeCancel()
		if err := rt.Close(closeCtx); err != nil {
			t.Errorf("runtime.Close: %v", err)
		}
	}()

	srv, err := New(Config{
		Host:         "127.0.0.1",
		Port:         0,
		CWD:          workDir,
		IsolatedRoot: isolatedRoot,
		BinDirs:      []string{binDir},
		Runtime:      rt,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	reqJSON := func(method, path string, body any) (int, map[string]any) {
		t.Helper()
		var r io.Reader
		if body != nil {
			b, err := json.Marshal(body)
			if err != nil {
				t.Fatalf("marshal %s: %v", path, err)
			}
			r = bytes.NewReader(b)
		}
		req, err := http.NewRequest(method, ts.URL+path, r)
		if err != nil {
			t.Fatalf("new req %s %s: %v", method, path, err)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer func() { _ = resp.Body.Close() }()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}

	// 1. Create durable conversation -> rename via PATCH -> verify updated title, and invalid rename -> 400 error (backs RenameField + ActionError).
	code, created := reqJSON(http.MethodPost, "/api/durable/conversations", map[string]any{"title": "Initial Title", "cwd": workDir})
	if code != http.StatusCreated {
		t.Fatalf("POST /api/durable/conversations: status %d (%v)", code, created)
	}
	convObj, _ := created["conversation"].(map[string]any)
	convID, _ := convObj["id"].(string)
	if convID == "" {
		t.Fatalf("expected conversation id, got %v", created)
	}
	code, renamed := reqJSON(http.MethodPatch, "/api/durable/conversations/"+convID, map[string]any{"title": "Renamed Title"})
	if code != http.StatusOK {
		t.Fatalf("PATCH rename: status %d (%v)", code, renamed)
	}
	if got, _ := renamed["conversation"].(map[string]any)["title"].(string); got != "Renamed Title" {
		t.Fatalf("expected Renamed Title, got %q", got)
	}
	code, errResp := reqJSON(http.MethodPatch, "/api/durable/conversations/999999", map[string]any{"title": "Missing"})
	if code != http.StatusNotFound || errResp["error"] == nil {
		t.Fatalf("expected 404 with error on missing conversation rename, got %d %v", code, errResp)
	}
	code, blankRename := reqJSON(http.MethodPatch, "/api/durable/conversations/"+convID, map[string]any{"title": "   "})
	if code != http.StatusBadRequest || blankRename["error"] == nil {
		t.Fatalf("expected 400 with error on blank conversation rename, got %d %v", code, blankRename)
	}
	code, delErr := reqJSON(http.MethodDelete, "/api/durable/conversations/999999", nil)
	if code != http.StatusNotFound || delErr["error"] == nil {
		t.Fatalf("expected 404 with error on missing conversation delete, got %d %v", code, delErr)
	}

	// 2. Missing durable conversation entries -> 404 (backs transcript missing state); outside session root -> 403 (backs transcript denied state).
	code, _ = reqJSON(http.MethodGet, "/api/durable/conversations/999999/entries", nil)
	if code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing conversation entries, got %d", code)
	}
	outsideSessionPath := filepath.Join(t.TempDir(), "outside-session.jsonl")
	code, _ = reqJSON(http.MethodGet, "/api/sessions/messages?path="+url.QueryEscape(outsideSessionPath), nil)
	if code != http.StatusForbidden {
		t.Fatalf("expected 403 for outside-root session path, got %d", code)
	}

	// 3. Steer endpoint rejects unknown runId cleanly (backs QueuedRow error rollback + notice).
	code, steerErr := reqJSON(http.MethodPost, "/api/chat/steer", map[string]any{"runId": "nonexistent-run", "text": "steer msg", "mode": "steer"})
	if code < 400 || steerErr["error"] == nil {
		t.Fatalf("expected 4xx error on unknown steer runId, got %d %v", code, steerErr)
	}

	// 4. Things API create and invalid-create refusal (backs SheetFrame + ActionError in Things inspector).
	code, badThing := reqJSON(http.MethodPost, "/api/things", map[string]any{"name": ""})
	if code != http.StatusBadRequest || badThing["error"] == nil {
		t.Fatalf("expected 400 on blank thing create, got %d %v", code, badThing)
	}

	// 4b. Coding projects contract (p4.coding.coding + p4.coding.project): starter Coding workspace,
	// create project (os.Root-verified folder), rename, archive, and refusal paths.
	code, tree := reqJSON(http.MethodGet, "/api/coding/projects", nil)
	if code != http.StatusOK || tree["codingId"] == nil || tree["codingId"] == "" {
		t.Fatalf("GET /api/coding/projects: status %d (%v)", code, tree)
	}
	// Refusal: blank name -> 400
	code, blankProj := reqJSON(http.MethodPost, "/api/coding/projects", map[string]any{"name": "   ", "folder": workDir})
	if code != http.StatusBadRequest || blankProj["error"] == nil {
		t.Fatalf("expected 400 on blank project name, got %d %v", code, blankProj)
	}
	// Refusal: relative folder -> 400
	code, relProj := reqJSON(http.MethodPost, "/api/coding/projects", map[string]any{"name": "RelProj", "folder": "relative/path"})
	if code != http.StatusBadRequest || relProj["error"] == nil {
		t.Fatalf("expected 400 on relative project folder, got %d %v", code, relProj)
	}
	// Refusal: nonexistent folder (os.OpenRoot) -> 403
	code, missingDirProj := reqJSON(http.MethodPost, "/api/coding/projects", map[string]any{"name": "MissingDir", "folder": filepath.Join(workDir, "does-not-exist")})
	if code != http.StatusForbidden || missingDirProj["error"] == nil {
		t.Fatalf("expected 403 on nonexistent folder, got %d %v", code, missingDirProj)
	}
	// Refusal: wrong Content-Type on mutation -> 415
	{
		badCTBody, _ := json.Marshal(map[string]any{"name": "X", "folder": workDir})
		badCTReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/coding/projects", bytes.NewReader(badCTBody))
		badCTReq.Header.Set("Content-Type", "text/plain")
		badCTResp, err := http.DefaultClient.Do(badCTReq)
		if err != nil {
			t.Fatalf("POST bad Content-Type: %v", err)
		}
		_ = badCTResp.Body.Close()
		if badCTResp.StatusCode != http.StatusUnsupportedMediaType {
			t.Fatalf("expected 415 on text/plain Content-Type, got %d", badCTResp.StatusCode)
		}
	}
	// Refusal: unsupported method PUT -> 405
	code, _ = reqJSON(http.MethodPut, "/api/coding/projects", map[string]any{"name": "X"})
	if code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 on PUT /api/coding/projects, got %d", code)
	}
	// Happy path: create, fetch, rename, archive, then 404 after archive.
	code, createdProj := reqJSON(http.MethodPost, "/api/coding/projects", map[string]any{"name": "Alpha", "folder": workDir})
	if code != http.StatusCreated {
		t.Fatalf("POST /api/coding/projects: status %d (%v)", code, createdProj)
	}
	projObj, _ := createdProj["project"].(map[string]any)
	projID, _ := projObj["id"].(string)
	if projID == "" {
		t.Fatalf("expected project id, got %v", createdProj)
	}
	code, fetchedProj := reqJSON(http.MethodGet, "/api/coding/projects/"+projID, nil)
	if code != http.StatusOK || fetchedProj["project"].(map[string]any)["name"] != "Alpha" {
		t.Fatalf("GET /api/coding/projects/%s: status %d (%v)", projID, code, fetchedProj)
	}
	code, renamedProj := reqJSON(http.MethodPatch, "/api/coding/projects/"+projID, map[string]any{"name": "Beta"})
	if code != http.StatusOK || renamedProj["project"].(map[string]any)["name"] != "Beta" {
		t.Fatalf("PATCH /api/coding/projects/%s: status %d (%v)", projID, code, renamedProj)
	}
	code, badRenameProj := reqJSON(http.MethodPatch, "/api/coding/projects/"+projID, map[string]any{"name": "  "})
	if code != http.StatusBadRequest || badRenameProj["error"] == nil {
		t.Fatalf("expected 400 on blank project rename, got %d %v", code, badRenameProj)
	}
	code, archivedProj := reqJSON(http.MethodDelete, "/api/coding/projects/"+projID, nil)
	if code != http.StatusOK || archivedProj["ok"] != true {
		t.Fatalf("DELETE /api/coding/projects/%s: status %d (%v)", projID, code, archivedProj)
	}
	code, goneProj := reqJSON(http.MethodGet, "/api/coding/projects/"+projID, nil)
	if code != http.StatusNotFound || goneProj["error"] != "Not available" {
		t.Fatalf("expected 404 Not available for archived project, got %d %v", code, goneProj)
	}
	// Refusal: non-loopback Host header (DNS rebinding guard) -> 403; unauthenticated remote peer -> 401.
	{
		rec := httptest.NewRecorder()
		rReq := httptest.NewRequest(http.MethodGet, "http://evil.example:8080/api/coding/projects", nil)
		rReq.RemoteAddr = "10.0.0.99:54321"
		srv.Handler().ServeHTTP(rec, rReq)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for non-loopback Host on loopback server, got %d", rec.Code)
		}
		rec2 := httptest.NewRecorder()
		rReq2 := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/api/coding/projects", nil)
		rReq2.RemoteAddr = "10.0.0.99:54321"
		srv.Handler().ServeHTTP(rec2, rReq2)
		if rec2.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 for unauthenticated remote GET /api/coding/projects, got %d", rec2.Code)
		}
	}
	// 4c. Real symlink resolution: create a symlink to a subdir inside workDir, create project via symlink,
	// verify stored Folder is the resolved real path (so retargeting the symlink cannot escape).
	projSubDir := filepath.Join(workDir, "proj-real-dir")
	if err := os.MkdirAll(projSubDir, 0o755); err != nil {
		t.Fatalf("mkdir proj-real-dir: %v", err)
	}
	resolvedSubDir, err := filepath.EvalSymlinks(projSubDir)
	if err != nil {
		t.Fatalf("evalsymlinks projSubDir: %v", err)
	}
	outsideDir := t.TempDir()
	projectFolder := filepath.Clean(resolvedSubDir)
	symlinkPath := filepath.Join(workDir, "proj-link")
	if symErr := os.Symlink(projSubDir, symlinkPath); symErr == nil {
		projectFolder = symlinkPath
	}
	code, symProj := reqJSON(http.MethodPost, "/api/coding/projects", map[string]any{"name": "SymProj", "folder": projectFolder})
	if code != http.StatusCreated {
		t.Fatalf("POST symlink project: status %d (%v)", code, symProj)
	}
	symObj, _ := symProj["project"].(map[string]any)
	storedFolder, _ := symObj["folder"].(string)
	if storedFolder != filepath.Clean(resolvedSubDir) {
		t.Fatalf("expected resolved folder %q stored, got %q", filepath.Clean(resolvedSubDir), storedFolder)
	}
	symID, _ := symObj["id"].(string)
	if projectFolder == symlinkPath {
		// Retarget symlink elsewhere and verify GET still returns the resolved original path.
		_ = os.Remove(symlinkPath)
		_ = os.Symlink(outsideDir, symlinkPath)
		code, symFetched := reqJSON(http.MethodGet, "/api/coding/projects/"+symID, nil)
		if code != http.StatusOK || symFetched["project"].(map[string]any)["folder"] != filepath.Clean(resolvedSubDir) {
			t.Fatalf("expected retargeted symlink not to change stored folder, got %d %v", code, symFetched)
		}
	}

	// 4d. Project New session actually runs the fake harness in the project's folder, not server's default CWD.
	code, projConvRes := reqJSON(http.MethodPost, "/api/durable/conversations", map[string]any{"title": "SymProj session", "cwd": storedFolder})
	if code != http.StatusCreated {
		t.Fatalf("POST project conversation: status %d (%v)", code, projConvRes)
	}
	projConvObj, _ := projConvRes["conversation"].(map[string]any)
	projConvID, _ := projConvObj["id"].(string)
	if projConvObj["cwd"] != storedFolder {
		t.Fatalf("expected conversation cwd %q, got %v", storedFolder, projConvObj["cwd"])
	}
	if goruntime.GOOS != "windows" {
		cwdLogPath := filepath.Join(isolatedRoot, "harness-cwd.txt")
		pwdHarness := filepath.Join(binDir, "pig")
		pwdScript := "#!/usr/bin/env bash\n" +
			"if [[ \"$*\" == *\"--version\"* ]]; then echo \"pig 0.1.0-fake\"; exit 0; fi\n" +
			"if [[ \"$*\" == *\"--list-models\"* ]]; then echo \"fake/model\"; exit 0; fi\n" +
			"pwd > " + cwdLogPath + "\n" +
			"echo '{\"type\":\"text_delta\",\"delta\":\"CWD_OK\"}'\n" +
			"echo '{\"type\":\"turn_end\",\"stopReason\":\"end_turn\"}'\n"
		if err := os.WriteFile(pwdHarness, []byte(pwdScript), 0o755); err != nil {
			t.Fatalf("write pwd harness: %v", err)
		}
		// Stream a turn without passing explicit cwd; server must run harness in the conversation's project folder.
		bodyBytes, _ := json.Marshal(map[string]any{
			"prompt":                "check cwd",
			"harness":               "pig",
			"durableConversationId": projConvID,
		})
		sReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/chat/stream", bytes.NewReader(bodyBytes))
		sReq.Header.Set("Content-Type", "application/json")
		sResp, err := http.DefaultClient.Do(sReq)
		if err != nil {
			t.Fatalf("POST /api/chat/stream: %v", err)
		}
		_, _ = io.ReadAll(sResp.Body)
		_ = sResp.Body.Close()
		if sResp.StatusCode != http.StatusOK {
			t.Fatalf("POST /api/chat/stream status %d", sResp.StatusCode)
		}
		gotCWDRaw, err := os.ReadFile(cwdLogPath)
		if err != nil {
			t.Fatalf("read harness cwd log: %v", err)
		}
		gotCWD := strings.TrimSpace(string(gotCWDRaw))
		if resolvedGot, err := filepath.EvalSymlinks(gotCWD); err == nil {
			gotCWD = filepath.Clean(resolvedGot)
		}
		if gotCWD != filepath.Clean(resolvedSubDir) {
			t.Fatalf("expected harness CWD %q, got %q", filepath.Clean(resolvedSubDir), gotCWD)
		}
	}

	// 4e. Bounds refusals: model > 200 chars, machine > 200 chars -> 400.
	tooLong := strings.Repeat("a", runtime.MaxCodingProjectModel+1)
	code, longModel := reqJSON(http.MethodPost, "/api/coding/projects", map[string]any{"name": "M", "folder": workDir, "model": tooLong})
	if code != http.StatusBadRequest || longModel["error"] == nil {
		t.Fatalf("expected 400 on overlong model, got %d %v", code, longModel)
	}
	code, longMachine := reqJSON(http.MethodPost, "/api/coding/projects", map[string]any{"name": "M", "folder": workDir, "machine": tooLong})
	if code != http.StatusBadRequest || longMachine["error"] == nil {
		t.Fatalf("expected 400 on overlong machine, got %d %v", code, longMachine)
	}

	// 4f. Parity server contracts: /api/things/managed, /api/control/plugins, /api/coding/active-sessions + /api/coding/read-at.
	code, managed := reqJSON(http.MethodGet, "/api/things/managed", nil)
	if code != http.StatusOK || managed["workspace"] == nil {
		t.Fatalf("GET /api/things/managed: status %d (%v)", code, managed)
	}
	code, managedBad := reqJSON(http.MethodPatch, "/api/things/managed", map[string]any{})
	if code != http.StatusBadRequest || managedBad["error"] == nil {
		t.Fatalf("expected 400 on empty PATCH /api/things/managed, got %d %v", code, managedBad)
	}
	code, ctrlPlugins := reqJSON(http.MethodGet, "/api/control/plugins", nil)
	if code != http.StatusOK || ctrlPlugins["owner"] != true {
		t.Fatalf("GET /api/control/plugins: status %d (%v)", code, ctrlPlugins)
	}
	code, activeRes := reqJSON(http.MethodGet, "/api/coding/active-sessions", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/coding/active-sessions: status %d (%v)", code, activeRes)
	}
	activeRows, _ := activeRes["rows"].([]any)
	if goruntime.GOOS != "windows" && len(activeRows) == 0 {
		t.Fatalf("expected at least 1 unread active session after streaming turn, got %v", activeRes)
	}
	// Mark conversation read -> should disappear from active-sessions; invalid read-at -> 400; nonexistent conversation -> 404.
	code, badRead := reqJSON(http.MethodPost, "/api/coding/read-at", map[string]any{"conversationId": "", "answeredAt": 0})
	if code != http.StatusBadRequest || badRead["error"] == nil {
		t.Fatalf("expected 400 on invalid /api/coding/read-at, got %d %v", code, badRead)
	}
	code, missingRead := reqJSON(http.MethodPost, "/api/coding/read-at", map[string]any{"conversationId": "987654321", "answeredAt": 9223372036854775807})
	if code != http.StatusNotFound || missingRead["error"] == nil {
		t.Fatalf("expected 404 on nonexistent conversation /api/coding/read-at, got %d %v", code, missingRead)
	}
	// Far-future answeredAt is clamped to now (succeeds, clears unread now, does not store MaxInt64).
	code, okRead := reqJSON(http.MethodPost, "/api/coding/read-at", map[string]any{"conversationId": projConvID, "answeredAt": int64(9223372036854775807)})
	if code != http.StatusOK || okRead["ok"] != true {
		t.Fatalf("POST /api/coding/read-at: status %d (%v)", code, okRead)
	}
	code, activeAfter := reqJSON(http.MethodGet, "/api/coding/active-sessions", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/coding/active-sessions after read-at: status %d", code)
	}
	for _, r := range activeAfter["rows"].([]any) {
		if m, _ := r.(map[string]any); m["id"] == projConvID {
			t.Fatalf("expected conversation %s to be cleared from active-sessions after read-at", projConvID)
		}
	}
	// Strict conversation CWD refusal: creating a conversation with a folder outside opened workspaces -> 403.
	code, badCWDConv := reqJSON(http.MethodPost, "/api/durable/conversations", map[string]any{"title": "Outside", "cwd": outsideDir})
	if code != http.StatusForbidden || badCWDConv["error"] == nil {
		t.Fatalf("expected 403 on conversation cwd outside opened workspaces, got %d %v", code, badCWDConv)
	}
	// /api/things/locate: ready for existing workspace, non-oracle denied for missing, 400 for conflicting target params, 401 remote.
	code, locReady := reqJSON(http.MethodGet, "/api/things/locate?workspace="+symID, nil)
	if code != http.StatusOK || locReady["kind"] != "ready" {
		t.Fatalf("GET /api/things/locate?workspace=%s: status %d (%v)", symID, code, locReady)
	}
	code, locDenied := reqJSON(http.MethodGet, "/api/things/locate?workspace=no-such-ws", nil)
	if code != http.StatusOK || locDenied["kind"] != "denied" {
		t.Fatalf("expected non-oracle denied on missing workspace locate, got %d %v", code, locDenied)
	}
	code, locBad := reqJSON(http.MethodGet, "/api/things/locate?thing=a&person=b", nil)
	if code != http.StatusBadRequest || locBad["error"] == nil {
		t.Fatalf("expected 400 on conflicting locate selectors, got %d %v", code, locBad)
	}
	{
		rec := httptest.NewRecorder()
		rReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/api/things/locate", nil)
		rReq.RemoteAddr = "10.0.0.99:54321"
		srv.Handler().ServeHTTP(rec, rReq)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 for unauthenticated remote GET /api/things/locate, got %d", rec.Code)
		}
	}
	// 5. Verify compiled web bundles expose the shared Things primitives and newly wired states.
	code, rtInfo := reqJSON(http.MethodGet, "/api/runtime", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/runtime: status %d", code)
	}
	resp, err := http.Get(ts.URL + "/p4/")
	if err != nil {
		t.Fatalf("GET /p4/: %v", err)
	}
	pageHTML, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(pageHTML), "chordPage") {
		t.Fatalf("expected /p4/ HTML shell, got status %d", resp.StatusCode)
	}
	ws, _ := rtInfo["webScripts"].(map[string]any)
	pluginsList, _ := ws["plugins"].([]any)
	var transcriptURL string
	for _, item := range pluginsList {
		m, _ := item.(map[string]any)
		if m["name"] == "@pig-roam/transcript" {
			transcriptURL, _ = m["url"].(string)
			break
		}
	}
	if transcriptURL == "" {
		t.Fatalf("expected @pig-roam/transcript URL in webScripts.plugins")
	}
	tResp, err := http.Get(ts.URL + transcriptURL)
	if err != nil {
		t.Fatalf("GET %s: %v", transcriptURL, err)
	}
	tJS, _ := io.ReadAll(tResp.Body)
	_ = tResp.Body.Close()
	for _, marker := range []string{"openSheetFrame", "createRenameField", "createActionError", "Ran a script", "Queued (steer)", "The run ended without an answer"} {
		if !strings.Contains(string(tJS), marker) {
			t.Fatalf("@pig-roam/transcript bundle missing %q", marker)
		}
	}
}
