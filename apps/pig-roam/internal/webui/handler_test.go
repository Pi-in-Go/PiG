package webui

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const (
	forbiddenInlineStyle  = "style" + "="
	forbiddenUnsafeInline = "'unsafe-" + "inline'"
	forbiddenUnsafeEval   = "'unsafe-" + "eval'"
	forbiddenWasmEval     = "'wasm-unsafe-" + "eval'"
	forbiddenNewFunction  = "new " + "Function"
)

var (
	cspNonceRe = regexp.MustCompile(`'nonce-([A-Za-z0-9_-]+)'`)
	cssLayerRe = regexp.MustCompile(`^@layer\s+reset\s*,\s*elanor\s*,\s*katex\s*;`)
)

func TestEmbeddedDistAssetsPresentAndCSPCompliant(t *testing.T) {
	manifest, err := LoadManifest()
	if err != nil {
		t.Fatalf("LoadManifest: %v", err)
	}
	if manifest.EntryScript != "app.js" || manifest.EntryStyle != "app.css" || manifest.IndexHTML != "index.html" {
		t.Fatalf("unexpected manifest entrypoints: %+v", manifest)
	}

	requiredFiles := []string{"dist/index.html", "dist/app.js", "dist/app.css", "dist/manifest.json"}
	for _, f := range requiredFiles {
		raw, err := DistFS.ReadFile(f)
		if err != nil {
			t.Fatalf("missing embedded asset %s: %v", f, err)
		}
		if len(raw) == 0 {
			t.Fatalf("embedded asset %s is empty", f)
		}
	}

	cssRaw, err := DistFS.ReadFile("dist/app.css")
	if err != nil {
		t.Fatalf("read dist/app.css: %v", err)
	}
	if !cssLayerRe.Match(cssRaw) {
		t.Fatalf("dist/app.css must begin with @layer reset, elanor, katex; got prefix %q", string(cssRaw[:min(64, len(cssRaw))]))
	}

	err = fs.WalkDir(DistFS, "dist", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, rerr := DistFS.ReadFile(p)
		if rerr != nil {
			return rerr
		}
		text := string(raw)
		if strings.Contains(text, forbiddenInlineStyle) {
			t.Errorf("embedded asset %s contains forbidden inline style attribute", p)
		}
		lower := strings.ToLower(text)
		for _, tok := range []string{forbiddenUnsafeInline, forbiddenUnsafeEval, forbiddenWasmEval} {
			if strings.Contains(lower, tok) {
				t.Errorf("embedded asset %s contains forbidden CSP token %s", p, tok)
			}
		}
		if strings.Contains(text, forbiddenNewFunction) {
			t.Errorf("embedded asset %s contains forbidden %s", p, forbiddenNewFunction)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk DistFS: %v", err)
	}
}

func TestHandlerPerRequestCSPNonceAndHeaders(t *testing.T) {
	h := NewHandler()

	seenNonces := make(map[string]bool)
	for i := range 5 {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("request %d: expected 200, got %d", i, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
			t.Fatalf("request %d: unexpected Content-Type %q", i, ct)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
			t.Fatalf("request %d: unexpected Cache-Control %q", i, cc)
		}
		if xfo := rec.Header().Get("X-Frame-Options"); xfo != "DENY" {
			t.Fatalf("request %d: unexpected X-Frame-Options %q", i, xfo)
		}
		if xcto := rec.Header().Get("X-Content-Type-Options"); xcto != "nosniff" {
			t.Fatalf("request %d: unexpected X-Content-Type-Options %q", i, xcto)
		}

		csp := rec.Header().Get("Content-Security-Policy")
		if err := ValidateCSP(csp); err != nil {
			t.Fatalf("request %d: ValidateCSP(%q) failed: %v", i, csp, err)
		}
		m := cspNonceRe.FindStringSubmatch(csp)
		if len(m) != 2 {
			t.Fatalf("request %d: failed to extract nonce from CSP %q", i, csp)
		}
		nonce := m[1]
		if seenNonces[nonce] {
			t.Fatalf("request %d: duplicate CSP nonce %q", i, nonce)
		}
		seenNonces[nonce] = true

		body := rec.Body.String()
		if strings.Contains(body, noncePlaceholder) {
			t.Fatalf("request %d: unreplaced nonce placeholder in HTML", i)
		}
		expectedScript := `<script type="module" nonce="` + nonce + `" src="./app.js"></script>`
		if !strings.Contains(body, expectedScript) {
			t.Fatalf("request %d: HTML missing nonce-tagged script %q", i, expectedScript)
		}
		if strings.Contains(body, forbiddenInlineStyle) {
			t.Fatalf("request %d: rendered HTML contains forbidden inline style attribute", i)
		}
	}
}

func TestValidateCSPRejectsUnsafeDirectives(t *testing.T) {
	valid := BuildCSP("testNonce1234567890")
	if err := ValidateCSP(valid); err != nil {
		t.Fatalf("expected valid CSP to pass, got %v", err)
	}

	cases := []struct {
		name string
		csp  string
	}{
		{
			name: "unsafe-inline in style-src",
			csp:  strings.Replace(valid, "style-src 'self'", "style-src 'self' "+forbiddenUnsafeInline, 1),
		},
		{
			name: "unsafe-inline in script-src",
			csp:  strings.Replace(valid, "'nonce-testNonce1234567890'", forbiddenUnsafeInline, 1),
		},
		{
			name: "wasm-unsafe-eval",
			csp:  strings.Replace(valid, "script-src 'self'", "script-src 'self' "+forbiddenWasmEval, 1),
		},
		{
			name: "unsafe-eval",
			csp:  strings.Replace(valid, "script-src 'self'", "script-src 'self' "+forbiddenUnsafeEval, 1),
		},
		{
			name: "missing nonce",
			csp:  "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self' ws: wss:; base-uri 'none'; frame-ancestors 'none'",
		},
		{
			name: "missing frame-ancestors",
			csp:  "default-src 'none'; script-src 'self' 'nonce-abc'; style-src 'self'; base-uri 'none'",
		},
		{
			name: "missing base-uri",
			csp:  "default-src 'none'; script-src 'self' 'nonce-abc'; style-src 'self'; frame-ancestors 'none'",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := ValidateCSP(tc.csp); err == nil {
				t.Fatalf("expected ValidateCSP to reject %s (%q)", tc.name, tc.csp)
			}
		})
	}
}

func TestHandlerServesEmbeddedAssetsAndAliases(t *testing.T) {
	h := NewHandler()

	assetPaths := []struct {
		path        string
		contentType string
	}{
		{"/app.js", "application/javascript; charset=utf-8"},
		{"/app.css", "text/css; charset=utf-8"},
		{"/manifest.json", "application/json; charset=utf-8"},
		{"/_pi-roam/web/app.js", "application/javascript; charset=utf-8"},
		{"/_p4/web/app.css", "text/css; charset=utf-8"},
	}

	for _, tc := range assetPaths {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s: expected 200, got %d", tc.path, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); ct != tc.contentType {
			t.Fatalf("GET %s: expected Content-Type %q, got %q", tc.path, tc.contentType, ct)
		}
		if err := ValidateCSP(rec.Header().Get("Content-Security-Policy")); err != nil {
			t.Fatalf("GET %s: invalid CSP: %v", tc.path, err)
		}
		if rec.Body.Len() == 0 {
			t.Fatalf("GET %s: empty body", tc.path)
		}
	}

	// 404 on missing asset.
	req404 := httptest.NewRequest(http.MethodGet, "/does-not-exist.js", nil)
	rec404 := httptest.NewRecorder()
	h.ServeHTTP(rec404, req404)
	if rec404.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing asset, got %d", rec404.Code)
	}

	// 405 on POST.
	req405 := httptest.NewRequest(http.MethodPost, "/", nil)
	rec405 := httptest.NewRecorder()
	h.ServeHTTP(rec405, req405)
	if rec405.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 for POST, got %d", rec405.Code)
	}

	// Path traversal rejected.
	reqTrav := httptest.NewRequest(http.MethodGet, "/../embed.go", nil)
	recTrav := httptest.NewRecorder()
	h.ServeHTTP(recTrav, reqTrav)
	if recTrav.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for path traversal, got %d", recTrav.Code)
	}
}

func TestTripleNamespacePluginHostResolution(t *testing.T) {
	manifest, err := LoadManifest()
	if err != nil {
		t.Fatalf("LoadManifest: %v", err)
	}

	expectedNamespaces := []string{
		"@earendil-works/pi-roam/v1",
		"@earendil-works/p4/v1",
		"@pig-roam/app/v1",
	}
	if len(manifest.HostNamespaces) != len(expectedNamespaces) {
		t.Fatalf("expected %d host namespaces, got %v", len(expectedNamespaces), manifest.HostNamespaces)
	}
	for i, want := range expectedNamespaces {
		if manifest.HostNamespaces[i] != want {
			t.Fatalf("namespace[%d]: expected %q, got %q", i, want, manifest.HostNamespaces[i])
		}
	}

	// Verify all three namespaces are compiled into the embedded app.js bundle.
	jsRaw, err := DistFS.ReadFile("dist/app.js")
	if err != nil {
		t.Fatalf("read dist/app.js: %v", err)
	}
	jsText := string(jsRaw)
	for _, ns := range expectedNamespaces {
		if !strings.Contains(jsText, ns) {
			t.Fatalf("dist/app.js missing host namespace %q", ns)
		}
	}

	// If Node is available in the test environment, also execute resolve.ts directly
	// to verify runtime triple-namespace singleton identity.
	nodeBin, err := exec.LookPath("node")
	if err != nil {
		return
	}
	resolvePath, err := filepath.Abs(filepath.Join("..", "..", "web", "src", "plugin-host", "resolve.ts"))
	if err != nil {
		t.Fatalf("abs resolve.ts: %v", err)
	}
	script := `
import assert from "node:assert/strict";
import {
  canonicalizeHostSpecifier,
  createHostModuleRegistry,
  isHostPackage,
} from "file://` + filepath.ToSlash(resolvePath) + `";

const webApi = { kind: "canonical-web" };
const legacyApi = { kind: "legacy-web" };
const codingContract = { kind: "coding-contract" };

const reg = createHostModuleRegistry({
  "@earendil-works/pi-roam/v1/web": webApi,
  "@pig-roam/app/v1/web": legacyApi,
});
reg.registerContract("web/coding", codingContract);

// Canonical and upstream alias resolve to the exact same singleton instance.
assert.equal(reg.resolve("@earendil-works/pi-roam/v1/web"), webApi);
assert.equal(reg.resolve("@earendil-works/p4/v1/web"), webApi);

// Legacy namespace resolves to legacy adapter, while subpath contracts fall back to canonical.
assert.equal(reg.resolve("@pig-roam/app/v1/web"), legacyApi);
assert.equal(reg.resolve("@earendil-works/pi-roam/v1/web/coding"), codingContract);
assert.equal(reg.resolve("@earendil-works/p4/v1/web/coding"), codingContract);
assert.equal(reg.resolve("@pig-roam/app/v1/web/coding"), codingContract);

// Host package detection across all three namespaces + core React.
assert.equal(isHostPackage("@earendil-works/pi-roam/v1"), true);
assert.equal(isHostPackage("@earendil-works/p4/v1/web"), true);
assert.equal(isHostPackage("@pig-roam/app/v1/web"), true);
assert.equal(isHostPackage("react"), true);
assert.equal(isHostPackage("some-third-party-lib"), false);

const parsedAlias = canonicalizeHostSpecifier("@earendil-works/p4/v1/web/kit");
assert.equal(parsedAlias.namespace, "upstream-alias");
assert.equal(parsedAlias.canonical, "@earendil-works/pi-roam/v1/web/kit");
`
	cmd := exec.Command(nodeBin, "--input-type=module", "-e", script)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("node resolve.ts check failed: %v\n%s", err, string(out))
	}
}
