// SPDX-License-Identifier: MIT
package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// discardResponse keeps headers only, so the benchmark counts the handler's allocations and not a recorder's.
type discardResponse struct {
	header http.Header
	status int
	bytes  int
}

func (d *discardResponse) Header() http.Header         { return d.header }
func (d *discardResponse) WriteHeader(code int)        { d.status = code }
func (d *discardResponse) Write(p []byte) (int, error) { d.bytes += len(p); return len(p), nil }

func benchStatic(b *testing.B, path, ifNoneMatch string, want int) {
	srv, err := New(Config{Host: "127.0.0.1", CWD: b.TempDir()})
	if err != nil {
		b.Fatal(err)
	}
	h := srv.Handler()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Host, req.RemoteAddr = "127.0.0.1:8799", "127.0.0.1:5000"
	req.Header.Set("Accept-Encoding", "gzip")
	if ifNoneMatch != "" {
		first := &discardResponse{header: http.Header{}}
		h.ServeHTTP(first, req)
		req.Header.Set("If-None-Match", first.header.Get("ETag"))
	}
	b.ReportAllocs()
	var last *discardResponse
	for b.Loop() {
		last = &discardResponse{header: http.Header{}}
		h.ServeHTTP(last, req)
	}
	if last.status != want {
		b.Fatalf("status = %d, want %d", last.status, want)
	}
	b.ReportMetric(float64(last.bytes), "wire-bytes")
}

func BenchmarkStaticGzip(b *testing.B) { benchStatic(b, "/classic.js", "", http.StatusOK) }
func BenchmarkStaticNotModified(b *testing.B) {
	benchStatic(b, "/classic.js", "yes", http.StatusNotModified)
}
