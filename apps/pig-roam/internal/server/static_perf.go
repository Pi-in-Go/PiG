package server

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
)

const (
	// maxStaticPerfBufferBytes bounds in-memory buffering for ETag/gzip optimization.
	// Larger assets (such as >4 MiB font bundles) stream directly without buffering.
	maxStaticPerfBufferBytes = 4 << 20
	// largeBinaryStreamThreshold streams non-compressible assets above 64 KiB immediately.
	largeBinaryStreamThreshold = 64 << 10
)

var gzipWriterPool = sync.Pool{
	New: func() any {
		gw, _ := gzip.NewWriterLevel(io.Discard, gzip.DefaultCompression)
		return gw
	},
}

// wrapStaticPerf adds deterministic ETag / If-None-Match (304 Not Modified) handling and
// safe Accept-Encoding: gzip compression for eligible static web-shell and plugin assets.
// Dynamic /api/*, auth, and proxy/WebSocket routes bypass buffering and compression entirely
// to eliminate BREACH compression side-channel risk on secret/auth payloads.
func (s *Server) wrapStaticPerf(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if (r.Method != http.MethodGet && r.Method != http.MethodHead) ||
			r.Header.Get("Range") != "" ||
			r.Header.Get("Upgrade") != "" ||
			!s.isStaticPerfEligibleRequest(r) {
			next.ServeHTTP(w, r)
			return
		}

		spw := newStaticPerfResponseWriter(w, r)
		spw.gzipped = &s.gzipped
		next.ServeHTTP(spw, r)
		spw.finish()
	})
}

func (s *Server) isStaticPerfEligibleRequest(r *http.Request) bool {
	if r == nil || r.URL == nil {
		return false
	}
	urlPath := r.URL.Path
	if urlPath == "" {
		return false
	}
	// Never compress or rewrite dynamic API, auth, or interactive proxy/WebSocket routes.
	if urlPath == "/api" || strings.HasPrefix(urlPath, "/api/") ||
		strings.HasPrefix(urlPath, "/_pig-roam/") ||
		strings.HasPrefix(urlPath, "/_pi-roam/") ||
		strings.HasPrefix(urlPath, "/_p4/") ||
		urlPath == "/chord" ||
		(strings.HasPrefix(urlPath, "/_chord/") && !strings.HasPrefix(urlPath, "/_chord/web/")) {
		return false
	}

	switch urlPath {
	case "/classic",
		"/classic.css", "/classic.js",
		"/terminal-input.js", "/terminal-screen.js", "/terminal-pane.js",
		"/logo.png", "/tokens.css":
		return true
	case "/", "/index.html":
		// Static embedded index.html is immutable; Chord-proxied HTML embeds a per-request CSP nonce.
		q := r.URL.Query()
		if q.Get("classic") == "1" || q.Get("legacy") == "1" {
			return true
		}
		proxy, _ := s.getChordProxy()
		return proxy == nil
	case "/p4", "/p4/":
		proxy, _ := s.getChordProxy()
		return proxy == nil
	}
	if strings.HasPrefix(urlPath, "/w/") {
		proxy, _ := s.getChordProxy()
		return proxy == nil
	}
	if strings.HasPrefix(urlPath, "/_chord/web/") {
		return true
	}
	if strings.HasPrefix(urlPath, "/plugins/") {
		rest := strings.TrimPrefix(urlPath, "/plugins/")
		idx := strings.Index(rest, "/assets/")
		return idx > 0 && idx+len("/assets/") < len(rest)
	}
	return false
}

func isCompressibleStaticResponse(urlPath string, contentType string) bool {
	if contentType != "" {
		mediaType, _, err := mime.ParseMediaType(contentType)
		if err == nil {
			mediaType = strings.ToLower(strings.TrimSpace(mediaType))
			if strings.HasPrefix(mediaType, "text/") {
				return true
			}
			switch mediaType {
			case "application/javascript",
				"application/x-javascript",
				"application/json",
				"image/svg+xml",
				"application/xml":
				return true
			default:
				return false
			}
		}
	}

	switch strings.ToLower(path.Ext(urlPath)) {
	case ".js", ".mjs", ".css", ".html", ".htm", ".svg", ".json", ".txt", ".md", ".map":
		return true
	default:
		return false
	}
}

func acceptsGzip(acceptEncoding string) bool {
	if acceptEncoding == "" {
		return false
	}
	for _, item := range strings.Split(acceptEncoding, ",") {
		part := strings.TrimSpace(item)
		if part == "" {
			continue
		}
		segments := strings.Split(part, ";")
		coding := strings.ToLower(strings.TrimSpace(segments[0]))
		if coding != "gzip" && coding != "*" {
			continue
		}
		q := 1.0
		validQ := true
		for _, param := range segments[1:] {
			kv := strings.SplitN(strings.TrimSpace(param), "=", 2)
			if len(kv) != 2 || !strings.EqualFold(strings.TrimSpace(kv[0]), "q") {
				continue
			}
			parsed, err := strconv.ParseFloat(strings.TrimSpace(kv[1]), 64)
			if err != nil {
				validQ = false
				break
			}
			q = parsed
		}
		if validQ && q > 0 {
			return true
		}
	}
	return false
}

func computeStaticETags(body []byte) (identityETag string, gzipETag string) {
	sum := sha256.Sum256(body)
	tag := hex.EncodeToString(sum[:16])
	return `"` + tag + `"`, `"` + tag + `-gzip"`
}

func ifNoneMatchMatches(headerVal string, candidates ...string) bool {
	raw := strings.TrimSpace(headerVal)
	if raw == "" {
		return false
	}
	if raw == "*" {
		return true
	}
	normalize := func(tag string) string {
		t := strings.TrimSpace(tag)
		if strings.HasPrefix(t, "W/") {
			t = strings.TrimSpace(t[2:])
		}
		return t
	}
	for _, token := range splitCommaHeaderRespectingQuotes(raw) {
		normToken := normalize(token)
		if normToken == "" {
			continue
		}
		if normToken == "*" {
			return true
		}
		for _, c := range candidates {
			if normToken == normalize(c) {
				return true
			}
		}
	}
	return false
}

func splitCommaHeaderRespectingQuotes(v string) []string {
	var out []string
	start := 0
	inQuote := false
	escaped := false
	for i := 0; i < len(v); i++ {
		ch := v[i]
		if escaped {
			escaped = false
			continue
		}
		if ch == '\\' && inQuote {
			escaped = true
			continue
		}
		if ch == '"' {
			inQuote = !inQuote
			continue
		}
		if ch == ',' && !inQuote {
			out = append(out, v[start:i])
			start = i + 1
		}
	}
	out = append(out, v[start:])
	return out
}

func appendVaryToken(h http.Header, token string) {
	for _, existing := range h.Values("Vary") {
		for _, part := range strings.Split(existing, ",") {
			if strings.EqualFold(strings.TrimSpace(part), token) {
				return
			}
		}
	}
	h.Add("Vary", token)
}

func gzipBytes(src []byte) ([]byte, error) {
	var buf bytes.Buffer
	gw := gzipWriterPool.Get().(*gzip.Writer)
	gw.Reset(&buf)
	_, writeErr := gw.Write(src)
	closeErr := gw.Close()
	gw.Reset(io.Discard)
	gzipWriterPool.Put(gw)
	if writeErr != nil {
		return nil, writeErr
	}
	if closeErr != nil {
		return nil, closeErr
	}
	return buf.Bytes(), nil
}

// gzipCache keeps compressed static bodies by the hash of their content, so a rebuilt bundle never matches an old one.
type gzipCache struct {
	mu     sync.Mutex
	bodies map[string][]byte
	order  []string // oldest first
	size   int
}

const maxGzipCacheBytes = 16 << 20

func (c *gzipCache) get(etag string, body []byte) ([]byte, error) {
	c.mu.Lock()
	gz, ok := c.bodies[etag]
	c.mu.Unlock()
	if ok {
		return gz, nil
	}
	gz, err := gzipBytes(body)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.bodies[etag]; ok || len(gz) > maxGzipCacheBytes {
		return gz, nil
	}
	if c.bodies == nil {
		c.bodies = make(map[string][]byte)
	}
	c.bodies[etag] = gz
	c.order = append(c.order, etag)
	c.size += len(gz)
	for c.size > maxGzipCacheBytes {
		c.size -= len(c.bodies[c.order[0]])
		delete(c.bodies, c.order[0])
		c.order = c.order[1:]
	}
	return gz, nil
}

type staticPerfResponseWriter struct {
	gzipped   *gzipCache
	w         http.ResponseWriter
	r         *http.Request
	header    http.Header
	buf       bytes.Buffer
	status    int
	wroteHead bool
	spilled   bool
}

func newStaticPerfResponseWriter(w http.ResponseWriter, r *http.Request) *staticPerfResponseWriter {
	return &staticPerfResponseWriter{
		w:      w,
		r:      r,
		header: make(http.Header),
	}
}

func (spw *staticPerfResponseWriter) Header() http.Header {
	if spw.spilled {
		return spw.w.Header()
	}
	return spw.header
}

func (spw *staticPerfResponseWriter) WriteHeader(code int) {
	if spw.spilled {
		spw.w.WriteHeader(code)
		return
	}
	if spw.wroteHead {
		return
	}
	spw.wroteHead = true
	spw.status = code

	// Stream immediately on non-200 responses, pre-encoded responses, or large binary assets.
	if code != http.StatusOK || spw.header.Get("Content-Encoding") != "" {
		spw.spillToUnderlying()
		return
	}
	ct := spw.header.Get("Content-Type")
	if !isCompressibleStaticResponse(spw.r.URL.Path, ct) {
		if cl, err := strconv.ParseInt(spw.header.Get("Content-Length"), 10, 64); err == nil && cl > largeBinaryStreamThreshold {
			spw.spillToUnderlying()
		}
	}
}

func (spw *staticPerfResponseWriter) Write(p []byte) (int, error) {
	if spw.spilled {
		return spw.w.Write(p)
	}
	if !spw.wroteHead {
		spw.WriteHeader(http.StatusOK)
		if spw.spilled {
			return spw.w.Write(p)
		}
	}
	if spw.buf.Len()+len(p) > maxStaticPerfBufferBytes {
		spw.spillToUnderlying()
		return spw.w.Write(p)
	}
	return spw.buf.Write(p)
}

func (spw *staticPerfResponseWriter) Flush() {
	if !spw.spilled {
		spw.spillToUnderlying()
	}
	if fl, ok := spw.w.(http.Flusher); ok {
		fl.Flush()
	}
}

func (spw *staticPerfResponseWriter) Unwrap() http.ResponseWriter {
	return spw.w
}

func (spw *staticPerfResponseWriter) copyHeadersToUnderlying() {
	dst := spw.w.Header()
	for k, vals := range spw.header {
		cp := make([]string, len(vals))
		copy(cp, vals)
		dst[k] = cp
	}
}

func (spw *staticPerfResponseWriter) spillToUnderlying() {
	if spw.spilled {
		return
	}
	spw.spilled = true
	spw.copyHeadersToUnderlying()
	if spw.status == 0 {
		spw.status = http.StatusOK
	}
	spw.w.WriteHeader(spw.status)
	if spw.buf.Len() > 0 && spw.r.Method != http.MethodHead {
		_, _ = spw.w.Write(spw.buf.Bytes())
	}
	spw.buf.Reset()
}

func (spw *staticPerfResponseWriter) finish() {
	if spw.spilled {
		return
	}
	if !spw.wroteHead {
		spw.status = http.StatusOK
	}
	if spw.status != http.StatusOK || spw.header.Get("Content-Encoding") != "" {
		spw.spillToUnderlying()
		return
	}
	// If a HEAD handler (such as http.ServeContent) emitted headers without writing body bytes,
	// flush headers without synthesizing an empty-body ETag or gzip Content-Length.
	if spw.r.Method == http.MethodHead && spw.buf.Len() == 0 {
		spw.spillToUnderlying()
		return
	}

	raw := spw.buf.Bytes()
	compressible := isCompressibleStaticResponse(spw.r.URL.Path, spw.header.Get("Content-Type"))
	identityETag, gzipETag := computeStaticETags(raw)
	content := gzipETag
	wantGzip := compressible && acceptsGzip(spw.r.Header.Get("Accept-Encoding"))

	spw.copyHeadersToUnderlying()
	dst := spw.w.Header()
	if compressible {
		appendVaryToken(dst, "Accept-Encoding")
	}

	existingETag := dst.Get("ETag")
	if existingETag != "" {
		identityETag = existingETag
	}

	if ifNoneMatchMatches(spw.r.Header.Get("If-None-Match"), identityETag, gzipETag) {
		if wantGzip && existingETag == "" {
			dst.Set("ETag", gzipETag)
		} else {
			dst.Set("ETag", identityETag)
		}
		dst.Del("Content-Length")
		dst.Del("Content-Encoding")
		dst.Del("Accept-Ranges")
		spw.w.WriteHeader(http.StatusNotModified)
		return
	}

	if wantGzip {
		if gz, err := spw.gzipped.get(content, raw); err == nil {
			if existingETag == "" {
				dst.Set("ETag", gzipETag)
			} else {
				dst.Set("ETag", existingETag)
			}
			dst.Set("Content-Encoding", "gzip")
			dst.Set("Content-Length", strconv.Itoa(len(gz)))
			dst.Del("Accept-Ranges")
			spw.w.WriteHeader(http.StatusOK)
			if spw.r.Method != http.MethodHead {
				_, _ = spw.w.Write(gz)
			}
			return
		}
	}

	dst.Set("ETag", identityETag)
	dst.Set("Content-Length", strconv.Itoa(len(raw)))
	spw.w.WriteHeader(http.StatusOK)
	if spw.r.Method != http.MethodHead {
		_, _ = spw.w.Write(raw)
	}
}
