package runtime

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestRuntimeStartApplyAndClose(t *testing.T) {
	homeDir := t.TempDir()
	workDir := t.TempDir()

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	rt, err := Start(ctx, Options{
		Name:    "test-inst",
		HomeDir: homeDir,
		CWD:     workDir,
		URL:     "http://127.0.0.1:18799",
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

	// Verify instance.json exists and ListInstances discovers it.
	meta, err := ReadInstance("test-inst", "", homeDir)
	if err != nil {
		t.Fatalf("ReadInstance: %v", err)
	}
	if meta.Name != "test-inst" || meta.PID != os.Getpid() || meta.URL != "http://127.0.0.1:18799" {
		t.Fatalf("unexpected instance metadata: %+v", meta)
	}
	list, err := ListInstances(homeDir)
	if err != nil {
		t.Fatalf("ListInstances: %v", err)
	}
	if len(list) != 1 || !list[0].Alive || list[0].Name != "test-inst" {
		t.Fatalf("unexpected instance list: %+v", list)
	}

	st := rt.Status()
	if !st.DurableActive {
		t.Fatalf("expected DurableActive=true, err=%q", st.DurableError)
	}
	if _, err := os.Stat(st.DurablePath); err != nil {
		t.Fatalf("durable.sqlite missing at %s: %v", st.DurablePath, err)
	}
	if rt.DurableSession() == nil {
		t.Fatalf("expected non-nil DurableSession")
	}
	if len(st.Plugins) == 0 {
		t.Fatalf("expected seeded builtin plugin in status.Plugins")
	}
	if !st.ChordActive {
		t.Fatalf("expected ChordActive=true, err=%q", st.ChordError)
	}
	if st.ChordURL == "" || st.OwnerLink == "" {
		t.Fatalf("expected ChordURL and OwnerLink populated, got url=%q link=%q", st.ChordURL, st.OwnerLink)
	}

	// Edit the seeded plugin's server.ts and hot-apply via Chord without restarting.
	serverTS := filepath.Join(st.BuiltinPluginsDir, DefaultPluginDir, "server.ts")
	raw, err := os.ReadFile(serverTS)
	if err != nil {
		t.Fatalf("read seeded server.ts: %v", err)
	}
	updated := strings.Replace(string(raw), "0.1.0", "0.2.0", 1)
	if err := os.WriteFile(serverTS, []byte(updated), 0o644); err != nil {
		t.Fatalf("write updated server.ts: %v", err)
	}

	// Wait briefly for fsnotify watcher to mark @pig-roam/core dirty (or apply directly).
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if len(rt.Status().DirtyPlugins) > 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	res, err := rt.Apply(ctx)
	if err != nil {
		t.Fatalf("runtime.Apply valid edit: %v (res=%+v)", err, res)
	}
	if !res.OK || res.RolledBack || res.ApplyCount != 1 {
		t.Fatalf("unexpected apply result: %+v", res)
	}

	// Now write a syntactically broken plugin edit and verify auto-rollback keeps runtime healthy.
	if err := os.WriteFile(serverTS, []byte("export default defineFacet(( => { BROKEN SYNTAX"), 0o644); err != nil {
		t.Fatalf("write broken server.ts: %v", err)
	}
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if len(rt.Status().DirtyPlugins) > 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	badRes, badErr := rt.Apply(ctx)
	if badErr == nil || badRes.OK || !badRes.RolledBack {
		t.Fatalf("expected failed+rolledBack apply for broken edit, got err=%v res=%+v", badErr, badRes)
	}

	// Close cleanly and verify instance.json is removed and no chord goroutines leak.
	closeCtx, closeCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer closeCancel()
	if err := rt.Close(closeCtx); err != nil {
		t.Fatalf("runtime.Close: %v", err)
	}
	if _, err := ReadInstance("test-inst", "", homeDir); err == nil {
		t.Fatalf("expected instance.json removed after Close")
	}

	assertNoLeakedChordGoroutines(t)
}

func TestRuntimeAppWebServesAndHotReloadsWebPlugin(t *testing.T) {
	homeDir := t.TempDir()
	workDir := t.TempDir()

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	rt, err := Start(ctx, Options{
		Name:    "web-hot-test",
		HomeDir: homeDir,
		CWD:     workDir,
		URL:     "http://127.0.0.1:18800",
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

	st := rt.Status()
	if !st.ChordActive || st.ChordURL == "" {
		t.Fatalf("expected ChordActive=true with ChordURL, got active=%v url=%q err=%q", st.ChordActive, st.ChordURL, st.ChordError)
	}

	httpGet := func(rawURL string) (int, string) {
		t.Helper()
		resp, err := http.Get(rawURL)
		if err != nil {
			t.Fatalf("GET %s: %v", rawURL, err)
		}
		defer func() { _ = resp.Body.Close() }()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("read %s: %v", rawURL, err)
		}
		return resp.StatusCode, string(body)
	}

	// 1. Fetch GET / from Chord AppWeb and verify base + plugins script tags and title.
	code, html := httpGet(st.ChordURL + "/")
	if code != http.StatusOK {
		rt.mu.Lock()
		errs := append([]string(nil), rt.chordErrors...)
		rt.mu.Unlock()
		t.Fatalf("GET / = %d, body=%s, webBase=%q, chordErrors=%v", code, html, st.WebBase, errs)
	}
	for _, want := range []string{"<title>PiG Roam</title>", "/_chord/web/base.", "/_chord/web/plugins."} {
		if !strings.Contains(html, want) {
			t.Fatalf("GET / missing %q in HTML:\n%s", want, html)
		}
	}

	// 2. Fetch /_chord/web/plugins.<hash>.js and verify built-in web plugin code is present.
	pluginsMatch := regexp.MustCompile(`src="(/_chord/web/plugins\.[^"]+\.js)"`).FindStringSubmatch(html)
	if len(pluginsMatch) < 2 {
		t.Fatalf("could not find plugins script URL in HTML:\n%s", html)
	}
	code, pluginsJS := httpGet(st.ChordURL + pluginsMatch[1])
	if code != http.StatusOK {
		t.Fatalf("GET %s = %d", pluginsMatch[1], code)
	}
	if !strings.Contains(pluginsJS, "pig-roam-core-status") {
		t.Fatalf("expected built-in web plugin code in %s, got:\n%.400s", pluginsMatch[1], pluginsJS)
	}

	// 3. Add a user plugin with web.ts under <dataDir>/plugins/, apply, then edit web.ts and hot-reload.
	userPluginDir := filepath.Join(st.PluginsDir, "hello-web")
	if err := os.MkdirAll(userPluginDir, 0o755); err != nil {
		t.Fatalf("mkdir user plugin: %v", err)
	}
	pkgJSON := `{"name":"@pig-roam/hello-web","version":"0.1.0","private":true,"type":"module"}` + "\n"
	if err := os.WriteFile(filepath.Join(userPluginDir, "package.json"), []byte(pkgJSON), 0o644); err != nil {
		t.Fatalf("write package.json: %v", err)
	}
	webTSPath := filepath.Join(userPluginDir, "web.ts")
	webTSv1 := `import { defineFacet } from "@pig-roam/app/v1/web";
export default defineFacet(({ registerView }) => {
	registerView({
		id: "hello-web-badge",
		slot: "chrome",
		title: "Hello Web",
		render(el) { el.textContent = "HELLO_WEB_V1_TOKEN"; },
	});
});
`
	if err := os.WriteFile(webTSPath, []byte(webTSv1), 0o644); err != nil {
		t.Fatalf("write web.ts v1: %v", err)
	}

	waitDirty := func(pluginName string) {
		t.Helper()
		deadline := time.Now().Add(8 * time.Second)
		for time.Now().Before(deadline) {
			if slices.Contains(rt.Status().DirtyPlugins, pluginName) {
				// Brief settle so trailing fsnotify events land before Apply snapshots marks.
				time.Sleep(150 * time.Millisecond)
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	waitDirty("@pig-roam/hello-web")

	res1, err := rt.Apply(ctx)
	if err != nil || !res1.OK {
		t.Fatalf("Apply v1 failed: err=%v res=%+v", err, res1)
	}
	if !slices.Contains(res1.Steps, "web") {
		t.Fatalf("expected Steps to include \"web\", got %v", res1.Steps)
	}

	// Wait briefly for fs watcher to settle after v1 apply, then write v2 via atomic rename
	// (macOS FSEvents reliably emits a directory-level event on rename).
	time.Sleep(250 * time.Millisecond)
	webTSv2 := strings.ReplaceAll(webTSv1, "HELLO_WEB_V1_TOKEN", "HELLO_WEB_V2_HOT_RELOADED")
	tmpV2 := webTSPath + ".v2"
	if err := os.WriteFile(tmpV2, []byte(webTSv2), 0o644); err != nil {
		t.Fatalf("write web.ts v2 tmp: %v", err)
	}
	if err := os.Rename(tmpV2, webTSPath); err != nil {
		t.Fatalf("rename web.ts v2: %v", err)
	}
	waitDirty("@pig-roam/hello-web")
	res2, err := rt.Apply(ctx)
	if err != nil || !res2.OK {
		t.Fatalf("Apply v2 failed: err=%v res=%+v", err, res2)
	}
	if !slices.Contains(res2.Steps, "web") {
		t.Fatalf("expected Steps to include \"web\" on v2, got %v", res2.Steps)
	}

	// Verify the updated plugin bundle contains the new string.
	if res2.WebScripts == nil {
		t.Fatalf("expected WebScripts snapshot in ApplyResult")
	}
	var updatedURL string
	for _, p := range res2.WebScripts.Plugins {
		if p.Name == "@pig-roam/hello-web" {
			updatedURL = p.URL
			break
		}
	}
	if updatedURL == "" {
		t.Fatalf("expected @pig-roam/hello-web in WebScripts.Plugins, got %+v", res2.WebScripts.Plugins)
	}
	code, updatedBundle := httpGet(st.ChordURL + updatedURL)
	if code != http.StatusOK {
		t.Fatalf("GET %s = %d", updatedURL, code)
	}
	if !strings.Contains(updatedBundle, "HELLO_WEB_V2_HOT_RELOADED") {
		t.Fatalf("expected updated plugin bundle to contain HELLO_WEB_V2_HOT_RELOADED, got:\n%.500s", updatedBundle)
	}

	closeCtx, closeCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer closeCancel()
	if err := rt.Close(closeCtx); err != nil {
		t.Fatalf("runtime.Close: %v", err)
	}
	assertNoLeakedChordGoroutines(t)
}

func assertNoLeakedChordGoroutines(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		buf := make([]byte, 1<<20)
		n := runtime.Stack(buf, true)
		stack := string(buf[:n])
		if !strings.Contains(stack, "chord/nextnode/app.") &&
			!strings.Contains(stack, "chord/nextnode/http.") &&
			!strings.Contains(stack, "chord/nextnode/plugins.") {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("chord goroutines leaked after Runtime.Close:\n%s", stack)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
