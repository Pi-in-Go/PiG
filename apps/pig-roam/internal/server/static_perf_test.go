package server

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func decompressGzip(t *testing.T, raw []byte) string {
	t.Helper()
	gr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("gzip.NewReader: %v", err)
	}
	defer gr.Close()
	out, err := io.ReadAll(gr)
	if err != nil {
		t.Fatalf("gzip read: %v", err)
	}
	return string(out)
}

func assertStrictStaticIndexCSP(t *testing.T, h http.Header) {
	t.Helper()
	csp := h.Get("Content-Security-Policy")
	if csp == "" {
		t.Fatal("missing Content-Security-Policy header")
	}
	if strings.Contains(csp, "unsafe-inline") || strings.Contains(csp, scriptEval) || strings.Contains(csp, wasmEval) {
		t.Fatalf("unsafe CSP directive present: %q", csp)
	}
	for _, want := range []string{
		"default-src 'none'",
		"script-src 'self'",
		"style-src 'self'",
		"frame-ancestors 'none'",
		"base-uri 'none'",
		"form-action 'self'",
	} {
		if !strings.Contains(csp, want) {
			t.Fatalf("CSP %q missing %q", csp, want)
		}
	}
	if got := h.Get("X-Frame-Options"); got != "DENY" {
		t.Fatalf("X-Frame-Options = %q, want DENY", got)
	}
	if got := h.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q, want nosniff", got)
	}
	if got := h.Get("Referrer-Policy"); got != "no-referrer" {
		t.Fatalf("Referrer-Policy = %q, want no-referrer", got)
	}
}

func TestStaticPerfGzipCompressionAndDecompressionAndCSP(t *testing.T) {
	_, srv, _, _ := setupSkinExtrasTestServer(t, true)
	h := srv.Handler()

	// Fallback standalone server (without Chord runtime) serves immutable static / with strict #30 CSP + gzip.
	fallbackSrv, err := New(Config{Host: "127.0.0.1", Port: 0, CWD: t.TempDir()})
	if err != nil {
		t.Fatalf("fallback server.New: %v", err)
	}
	fh := fallbackSrv.Handler()

	// 1. Embedded HTML shell (/ on fallback, /classic & /?classic=1 with runtime): compressed with gzip + strict #30 CSP preserved.
	for _, tc := range []struct {
		name    string
		handler http.Handler
		path    string
	}{
		{"fallback-root", fh, "/"},
		{"classic-route", h, "/classic"},
		{"classic-query", h, "/?classic=1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reqPlain := newLoopbackRequest(http.MethodGet, tc.path, nil)
			recPlain := httptest.NewRecorder()
			tc.handler.ServeHTTP(recPlain, reqPlain)
			if recPlain.Code != http.StatusOK {
				t.Fatalf("GET %s plain = %d", tc.path, recPlain.Code)
			}
			if recPlain.Header().Get("Content-Encoding") != "" {
				t.Fatalf("GET %s without Accept-Encoding unexpectedly compressed: %q", tc.path, recPlain.Header().Get("Content-Encoding"))
			}
			if !strings.Contains(recPlain.Header().Get("Vary"), "Accept-Encoding") {
				t.Fatalf("GET %s missing Vary: Accept-Encoding, got %q", tc.path, recPlain.Header().Get("Vary"))
			}
			assertStrictStaticIndexCSP(t, recPlain.Header())

			reqGzip := newLoopbackRequest(http.MethodGet, tc.path, nil)
			reqGzip.Header.Set("Accept-Encoding", "deflate, gzip;q=0.9")
			recGzip := httptest.NewRecorder()
			tc.handler.ServeHTTP(recGzip, reqGzip)
			if recGzip.Code != http.StatusOK {
				t.Fatalf("GET %s gzip = %d", tc.path, recGzip.Code)
			}
			if recGzip.Header().Get("Content-Encoding") != "gzip" {
				t.Fatalf("GET %s Content-Encoding = %q, want gzip", tc.path, recGzip.Header().Get("Content-Encoding"))
			}
			if !strings.Contains(recGzip.Header().Get("Vary"), "Accept-Encoding") {
				t.Fatalf("GET %s gzip missing Vary: Accept-Encoding", tc.path)
			}
			assertStrictStaticIndexCSP(t, recGzip.Header())
			if got := decompressGzip(t, recGzip.Body.Bytes()); got != recPlain.Body.String() {
				t.Fatalf("decompressed HTML mismatch (got %d bytes, want %d)", len(got), recPlain.Body.Len())
			}
		})
	}

	// 2. Embedded JS and CSS assets + Accept-Encoding gzip;q=0 exclusion.
	for _, assetPath := range []string{"/classic.js", "/classic.css"} {
		plainReq := newLoopbackRequest(http.MethodGet, assetPath, nil)
		plainRec := httptest.NewRecorder()
		h.ServeHTTP(plainRec, plainReq)
		if plainRec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d", assetPath, plainRec.Code)
		}

		gzReq := newLoopbackRequest(http.MethodGet, assetPath, nil)
		gzReq.Header.Set("Accept-Encoding", "gzip")
		gzRec := httptest.NewRecorder()
		h.ServeHTTP(gzRec, gzReq)
		if gzRec.Code != http.StatusOK || gzRec.Header().Get("Content-Encoding") != "gzip" {
			t.Fatalf("GET %s gzip = %d Content-Encoding=%q", assetPath, gzRec.Code, gzRec.Header().Get("Content-Encoding"))
		}
		if got := decompressGzip(t, gzRec.Body.Bytes()); got != plainRec.Body.String() {
			t.Fatalf("decompressed %s mismatch", assetPath)
		}

		q0Req := newLoopbackRequest(http.MethodGet, assetPath, nil)
		q0Req.Header.Set("Accept-Encoding", "gzip;q=0")
		q0Rec := httptest.NewRecorder()
		h.ServeHTTP(q0Rec, q0Req)
		if q0Rec.Header().Get("Content-Encoding") != "" {
			t.Fatalf("GET %s with gzip;q=0 must not compress", assetPath)
		}
	}

	// 3. Plugin static assets (.css, .js, .svg) under /plugins/*/assets/*.
	pluginDir := filepath.Join(srv.cfg.Runtime.BuiltinPluginsDir(), "gui-chrome-shell", "assets")
	if err := os.WriteFile(filepath.Join(pluginDir, "badge.svg"), []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><circle cx="8" cy="8" r="6"/></svg>`), 0o600); err != nil {
		t.Fatalf("write svg fixture: %v", err)
	}
	for _, pluginURL := range []string{
		"/plugins/@pig-roam/gui-chrome-shell/assets/styles.css",
		"/plugins/@pig-roam/gui-chrome-shell/assets/badge.svg",
	} {
		pPlain := httptest.NewRecorder()
		h.ServeHTTP(pPlain, newLoopbackRequest(http.MethodGet, pluginURL, nil))
		if pPlain.Code != http.StatusOK {
			t.Fatalf("GET %s = %d", pluginURL, pPlain.Code)
		}

		pGzReq := newLoopbackRequest(http.MethodGet, pluginURL, nil)
		pGzReq.Header.Set("Accept-Encoding", "gzip")
		pGz := httptest.NewRecorder()
		h.ServeHTTP(pGz, pGzReq)
		if pGz.Code != http.StatusOK || pGz.Header().Get("Content-Encoding") != "gzip" {
			t.Fatalf("GET %s gzip = %d Content-Encoding=%q", pluginURL, pGz.Code, pGz.Header().Get("Content-Encoding"))
		}
		if got := decompressGzip(t, pGz.Body.Bytes()); got != pPlain.Body.String() {
			t.Fatalf("decompressed plugin asset %s mismatch", pluginURL)
		}
	}

	// 4. Binary static asset (/logo.png) gets ETag, NEVER gzipped.
	logoReq := newLoopbackRequest(http.MethodGet, "/logo.png", nil)
	logoReq.Header.Set("Accept-Encoding", "gzip")
	logoRec := httptest.NewRecorder()
	h.ServeHTTP(logoRec, logoReq)
	if logoRec.Code != http.StatusOK {
		t.Fatalf("GET /logo.png = %d", logoRec.Code)
	}
	if logoRec.Header().Get("Content-Encoding") != "" {
		t.Fatalf("GET /logo.png must not be gzipped, got %q", logoRec.Header().Get("Content-Encoding"))
	}
	if logoRec.Header().Get("ETag") == "" {
		t.Fatal("GET /logo.png missing ETag")
	}
}

func TestStaticPerfETagIfNoneMatch304AndHeaderPreservation(t *testing.T) {
	_, srv, _, _ := setupSkinExtrasTestServer(t, true)
	h := srv.Handler()

	// Initial GET /classic returns deterministic ETag + strict CSP.
	rec1 := httptest.NewRecorder()
	h.ServeHTTP(rec1, newLoopbackRequest(http.MethodGet, "/classic", nil))
	if rec1.Code != http.StatusOK {
		t.Fatalf("GET /classic = %d", rec1.Code)
	}
	etag := rec1.Header().Get("ETag")
	if etag == "" {
		t.Fatal("GET /classic missing ETag")
	}

	// Matching If-None-Match returns 304 with empty body and strict CSP preserved.
	req304 := newLoopbackRequest(http.MethodGet, "/classic", nil)
	req304.Header.Set("If-None-Match", etag)
	rec304 := httptest.NewRecorder()
	h.ServeHTTP(rec304, req304)
	if rec304.Code != http.StatusNotModified {
		t.Fatalf("GET /classic with matching If-None-Match = %d, want 304", rec304.Code)
	}
	if rec304.Body.Len() != 0 {
		t.Fatalf("304 response must have empty body, got %d bytes", rec304.Body.Len())
	}
	if rec304.Header().Get("ETag") != etag {
		t.Fatalf("304 ETag = %q, want %q", rec304.Header().Get("ETag"), etag)
	}
	assertStrictStaticIndexCSP(t, rec304.Header())

	// Weak ETag and comma-separated If-None-Match on plugin CSS also returns 304.
	cssURL := "/plugins/@pig-roam/gui-chrome-shell/assets/styles.css"
	cssReqGz := newLoopbackRequest(http.MethodGet, cssURL, nil)
	cssReqGz.Header.Set("Accept-Encoding", "gzip")
	cssRecGz := httptest.NewRecorder()
	h.ServeHTTP(cssRecGz, cssReqGz)
	if cssRecGz.Code != http.StatusOK {
		t.Fatalf("GET %s = %d", cssURL, cssRecGz.Code)
	}
	cssETag := cssRecGz.Header().Get("ETag")
	if cssETag == "" || !strings.HasSuffix(cssETag, `-gzip"`) {
		t.Fatalf("expected gzip ETag on compressed plugin CSS, got %q", cssETag)
	}

	cssReq304 := newLoopbackRequest(http.MethodGet, cssURL, nil)
	cssReq304.Header.Set("Accept-Encoding", "gzip")
	cssReq304.Header.Set("If-None-Match", `"other-tag", W/`+cssETag)
	cssRec304 := httptest.NewRecorder()
	h.ServeHTTP(cssRec304, cssReq304)
	if cssRec304.Code != http.StatusNotModified {
		t.Fatalf("plugin CSS weak/list If-None-Match = %d, want 304", cssRec304.Code)
	}

	// Mismatched If-None-Match returns 200 with full compressed payload.
	missReq := newLoopbackRequest(http.MethodGet, cssURL, nil)
	missReq.Header.Set("Accept-Encoding", "gzip")
	missReq.Header.Set("If-None-Match", `"stale-etag"`)
	missRec := httptest.NewRecorder()
	h.ServeHTTP(missRec, missReq)
	if missRec.Code != http.StatusOK || missRec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("If-None-Match miss = %d Content-Encoding=%q", missRec.Code, missRec.Header().Get("Content-Encoding"))
	}
}

func TestStaticPerfNeverCompressesAPISecretOrAuthRoutes(t *testing.T) {
	_, srv, _, _ := setupSkinExtrasTestServer(t, true)
	h := srv.Handler()

	// Dynamic secret, auth, nonce-bearing proxied HTML, and API endpoints must NEVER be gzipped (BREACH protection).
	paths := []string{
		"/",
		"/api/secrets",
		"/api/signin",
		"/api/p4/secrets/vault-selection",
		"/api/p4/host-bridge/spec",
		"/api/health",
		"/_pig-roam/signed-in",
		"/_pi-roam/signed-in",
		"/_p4/signed-in",
	}
	for _, p := range paths {
		req := newLoopbackRequest(http.MethodGet, p, nil)
		req.Header.Set("Accept-Encoding", "gzip, deflate, br")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if ce := rec.Header().Get("Content-Encoding"); ce != "" {
			t.Fatalf("route %s must NEVER be compressed (Content-Encoding=%q)", p, ce)
		}
		if vary := rec.Header().Get("Vary"); strings.Contains(strings.ToLower(vary), "accept-encoding") {
			t.Fatalf("dynamic route %s unexpectedly set Vary: %q", p, vary)
		}
	}
}

func TestStaticPerfPluginRangePassesThroughUncompressed(t *testing.T) {
	_, srv, _, _ := setupSkinExtrasTestServer(t, true)
	h := srv.Handler()

	cssURL := "/plugins/@pig-roam/gui-chrome-shell/assets/styles.css"
	req := newLoopbackRequest(http.MethodGet, cssURL, nil)
	req.Header.Set("Accept-Encoding", "gzip")
	req.Header.Set("Range", "bytes=0-15")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusPartialContent {
		t.Fatalf("Range request = %d, want 206", rec.Code)
	}
	if rec.Header().Get("Content-Encoding") != "" {
		t.Fatalf("Range response must not be gzipped, got %q", rec.Header().Get("Content-Encoding"))
	}
	if rec.Body.Len() != 16 {
		t.Fatalf("Range response len = %d, want 16", rec.Body.Len())
	}
}
