package webui

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
)

const (
	noncePlaceholder = "{{CSP_NONCE}}"
	nonceByteLength  = 16
)

// GenerateNonce returns a fresh 128-bit cryptographic nonce encoded for CSP.
func GenerateNonce() (string, error) {
	var buf [nonceByteLength]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", fmt.Errorf("generate CSP nonce: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf[:]), nil
}

// BuildCSP constructs the strict #30 Content-Security-Policy header for a
// per-request cryptographic nonce.
func BuildCSP(nonce string) string {
	return "default-src 'none'; " +
		"script-src 'self' 'nonce-" + nonce + "'; " +
		"style-src 'self'; " +
		"img-src 'self' data:; " +
		"connect-src 'self' ws: wss:; " +
		"base-uri 'none'; " +
		"frame-ancestors 'none'"
}

// ValidateCSP enforces strict #30 CSP invariants, rejecting unsafe directives
// and verifying required nonce and framing/base-uri protections.
func ValidateCSP(csp string) error {
	lower := strings.ToLower(csp)
	for _, forbidden := range []string{
		"'unsafe-inline'",
		"'unsafe-eval'",
		"'wasm-unsafe-eval'",
	} {
		if strings.Contains(lower, forbidden) {
			return fmt.Errorf("CSP contains forbidden directive %s", forbidden)
		}
	}

	directives := parseCSPDirectives(csp)
	if directives["default-src"] != "'none'" {
		return errors.New("CSP must set default-src 'none'")
	}
	if directives["style-src"] != "'self'" {
		return errors.New("CSP must set style-src 'self'")
	}
	if directives["base-uri"] != "'none'" {
		return errors.New("CSP must set base-uri 'none'")
	}
	if directives["frame-ancestors"] != "'none'" {
		return errors.New("CSP must set frame-ancestors 'none'")
	}

	scriptSrc := directives["script-src"]
	hasSelf := false
	hasNonce := false
	for _, tok := range strings.Fields(scriptSrc) {
		if tok == "'self'" {
			hasSelf = true
		}
		if strings.HasPrefix(tok, "'nonce-") && strings.HasSuffix(tok, "'") && len(tok) > len("'nonce-'") {
			hasNonce = true
		}
	}
	if !hasSelf || !hasNonce {
		return errors.New("CSP script-src must include 'self' and a non-empty 'nonce-...' token")
	}
	return nil
}

func parseCSPDirectives(csp string) map[string]string {
	out := make(map[string]string)
	for _, part := range strings.Split(csp, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		fields := strings.Fields(part)
		if len(fields) == 0 {
			continue
		}
		name := strings.ToLower(fields[0])
		out[name] = strings.Join(fields[1:], " ")
	}
	return out
}

type handler struct {
	distFS   fs.FS
	manifest Manifest
}

// NewHandler returns an http.Handler serving the embedded PiG Roam v2 web UI
// with strict #30 per-request CSP nonces.
func NewHandler() http.Handler {
	sub, err := fs.Sub(DistFS, "dist")
	if err != nil {
		panic(fmt.Sprintf("webui dist sub-fs: %v", err))
	}
	manifest, err := LoadManifest()
	if err != nil {
		panic(fmt.Sprintf("webui manifest: %v", err))
	}
	return &handler{
		distFS:   sub,
		manifest: manifest,
	}
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	nonce, err := GenerateNonce()
	if err != nil {
		http.Error(w, "failed to generate security nonce", http.StatusInternalServerError)
		return
	}
	csp := BuildCSP(nonce)
	if err := ValidateCSP(csp); err != nil {
		http.Error(w, "invalid CSP configuration", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Security-Policy", csp)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "no-referrer")

	relPath, ok := normalizeAssetPath(r.URL.Path)
	if !ok {
		http.Error(w, "invalid path", http.StatusBadRequest)
		return
	}

	if relPath == "" || relPath == "index.html" {
		h.serveIndex(w, r, nonce)
		return
	}

	h.serveAsset(w, r, relPath)
}

func normalizeAssetPath(rawPath string) (string, bool) {
	for _, seg := range strings.Split(rawPath, "/") {
		if seg == ".." {
			return "", false
		}
	}
	trimmed := rawPath
	for _, prefix := range []string{"/_pi-roam/web/", "/_p4/web/"} {
		if strings.HasPrefix(trimmed, prefix) {
			trimmed = strings.TrimPrefix(trimmed, prefix)
			break
		}
	}
	trimmed = strings.TrimPrefix(trimmed, "/")
	if trimmed == "" {
		return "", true
	}
	cleaned := path.Clean(trimmed)
	if cleaned == "." {
		return "", true
	}
	if strings.HasPrefix(cleaned, "..") || strings.HasPrefix(cleaned, "/") {
		return "", false
	}
	return cleaned, true
}

func (h *handler) serveIndex(w http.ResponseWriter, r *http.Request, nonce string) {
	raw, err := fs.ReadFile(h.distFS, "index.html")
	if err != nil {
		http.Error(w, "embedded index missing", http.StatusInternalServerError)
		return
	}
	rendered := bytes.ReplaceAll(raw, []byte(noncePlaceholder), []byte(nonce))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(rendered)
}

func (h *handler) serveAsset(w http.ResponseWriter, r *http.Request, relPath string) {
	data, err := fs.ReadFile(h.distFS, relPath)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", contentTypeForPath(relPath))
	if meta, ok := h.manifest.Files[relPath]; ok && meta.SHA256 != "" {
		etag := `"` + meta.SHA256 + `"`
		w.Header().Set("ETag", etag)
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(data)
}

func contentTypeForPath(relPath string) string {
	switch path.Ext(relPath) {
	case ".js", ".mjs":
		return "application/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".json":
		return "application/json; charset=utf-8"
	case ".html":
		return "text/html; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".woff2":
		return "font/woff2"
	default:
		if ct := mime.TypeByExtension(path.Ext(relPath)); ct != "" {
			return ct
		}
		return "application/octet-stream"
	}
}
