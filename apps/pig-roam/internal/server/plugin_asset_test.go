package server

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
)

// A plugin's files must be removable while one of its assets is still being
// sent to a slow client. On Windows that fails if the handler keeps the file open.
func TestPluginAssetIsNotHeldOpenWhileServed(t *testing.T) {
	dir := t.TempDir()
	asset := filepath.Join(dir, "font.woff2")
	// Larger than the socket buffers, so the handler is still writing when the test removes the file.
	payload := make([]byte, 8<<20)
	for i := range payload {
		payload[i] = byte(i)
	}
	if err := os.WriteFile(asset, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		servePluginAsset(w, r, asset)
	}))
	defer ts.Close()

	resp, err := http.Get(ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	// Headers are in: the handler has read the file and is blocked sending the body.
	if err := os.Remove(asset); err != nil {
		t.Fatalf("remove the asset while it is being served: %v", err)
	}
	got, err := io.ReadAll(resp.Body)
	if err != nil || len(got) != len(payload) || got[len(got)-1] != payload[len(payload)-1] {
		t.Fatalf("body after removal: %d bytes, err %v; want %d", len(got), err, len(payload))
	}
}

func TestPluginAssetRangeAndDirectory(t *testing.T) {
	dir := t.TempDir()
	asset := filepath.Join(dir, "a.css")
	if err := os.WriteFile(asset, []byte("0123456789"), 0o600); err != nil {
		t.Fatal(err)
	}
	target := asset
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		servePluginAsset(w, r, target)
	}))
	defer ts.Close()

	req, _ := http.NewRequest(http.MethodGet, ts.URL, nil)
	req.Header.Set("Range", "bytes=2-5")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent || string(body) != "2345" {
		t.Fatalf("range request = %d %q, want 206 \"2345\"", resp.StatusCode, body)
	}

	// A directory is not an asset: no listing, no redirect.
	target = dir
	resp, err = http.Get(ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("directory = %d, want 404", resp.StatusCode)
	}
}

func TestHandlePluginAssetSetsSandboxCSPAndNosniff(t *testing.T) {
	iso := t.TempDir()
	rt, err := runtime.Start(context.Background(), runtime.Options{
		Name:         "plugin-asset-csp",
		IsolatedRoot: iso,
		CWD:          t.TempDir(),
		DisableChord: true,
	})
	if err != nil {
		t.Fatalf("runtime.Start: %v", err)
	}
	defer func() { _ = rt.Close(context.Background()) }()

	pluginDir := filepath.Join(rt.Status().PluginsDir, "widget")
	assetsDir := filepath.Join(pluginDir, "assets")
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "package.json"), []byte(`{"name":"@t/widget","version":"0.1.0"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"page.html":   "<!doctype html><script>alert(1)</script>",
		"page.htm":    "<script>alert(2)</script>",
		"page.xhtml":  `<html xmlns="http://www.w3.org/1999/xhtml"><script>alert(3)</script></html>`,
		"vector.svg":  `<svg xmlns="http://www.w3.org/2000/svg" onload="alert(4)"></svg>`,
		"styles.css":  `body { color: red; }`,
	} {
		if err := os.WriteFile(filepath.Join(assetsDir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	srv, err := New(Config{Host: "127.0.0.1", CWD: t.TempDir(), IsolatedRoot: iso, Runtime: rt})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	h := srv.Handler()

	for _, name := range []string{"page.html", "page.htm", "page.xhtml", "vector.svg", "styles.css"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/plugins/@t/widget/assets/"+name, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", name, rec.Code)
		}
		if got := rec.Header().Get("Content-Security-Policy"); got != "default-src 'none'; sandbox" {
			t.Fatalf("GET %s CSP = %q, want %q", name, got, "default-src 'none'; sandbox")
		}
		if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Fatalf("GET %s X-Content-Type-Options = %q, want nosniff", name, got)
		}
	}
}
