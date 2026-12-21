package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
)

func TestP4GUIPluginsSeededAndStylesServedWithStrictCSP(t *testing.T) {
	_, srv, _, _ := setupSkinExtrasTestServer(t, true)

	wantPlugins := []string{
		"gui-agent-to-agent",
		"gui-auth-providers",
		"gui-chrome-shell",
		"gui-coding",
		"gui-commands-search",
		"gui-debug-context",
		"gui-docs-canvas",
		"gui-files-prompt",
		"gui-mcp-ssh-backup",
		"gui-onboarding",
		"gui-ports-addr",
		"gui-sessions-notes-tools",
		"gui-subagents-ops",
		"gui-terminals-ui",
		"gui-things",
		"gui-transcript",
		"gui-vcs-git",
	}
	builtinRoot := srv.cfg.Runtime.BuiltinPluginsDir()
	specs := runtime.P4GUIPlugins()
	if len(specs) != len(wantPlugins) {
		t.Fatalf("P4GUIPlugins() len = %d, want %d", len(specs), len(wantPlugins))
	}

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	for _, id := range wantPlugins {
		webTS := filepath.Join(builtinRoot, id, "web.ts")
		if _, err := os.Stat(webTS); err != nil {
			t.Fatalf("missing seeded %s/web.ts: %v", id, err)
		}
		assetURL := ts.URL + "/plugins/@pig-roam/" + id + "/assets/styles.css"
		resp, err := http.Get(assetURL)
		if err != nil {
			t.Fatalf("GET %s: %v", assetURL, err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", assetURL, resp.StatusCode)
		}
		ct := resp.Header.Get("Content-Type")
		if !strings.Contains(ct, "text/css") {
			t.Fatalf("GET %s Content-Type = %q, want text/css", assetURL, ct)
		}
		if len(strings.TrimSpace(string(body))) == 0 {
			t.Fatalf("GET %s returned empty CSS", assetURL)
		}
		if strings.Contains(string(body), "styl"+"e=") {
			t.Fatalf("GET %s contains forbidden inline styl"+"e attribute", assetURL)
		}
	}

	// Verify / still serves strict #30 CSP (no wasm-unsafe-eval / unsafe-eval / inline style).
	rootResp, err := http.Get(ts.URL + "/")
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	_ = rootResp.Body.Close()
	csp := rootResp.Header.Get("Content-Security-Policy")
	if !strings.Contains(csp, "style-src 'self'") || strings.Contains(csp, "wasm-unsafe-eval") || strings.Contains(csp, "unsafe-eval") {
		t.Fatalf("GET / unexpected CSP: %q", csp)
	}
}
