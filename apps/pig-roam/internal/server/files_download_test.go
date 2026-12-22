package server

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
)

func TestWorkspaceFileDownloadSecurityAndHeaders(t *testing.T) {
	workDir := t.TempDir()
	outsideDir := t.TempDir()

	if err := os.WriteFile(filepath.Join(workDir, "README.md"), []byte("# Hello PiG Roam\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "pic.png"), []byte("\x89PNG\r\n\x1a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "vector.svg"), []byte("<svg onload=alert(1)></svg>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(workDir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, ".git", "config"), []byte("[core]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(workDir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	outsideFile := filepath.Join(outsideDir, "outside.txt")
	if err := os.WriteFile(outsideFile, []byte("secret-outside\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if goruntime.GOOS != "windows" {
		_ = os.Symlink(outsideFile, filepath.Join(workDir, "escape.txt"))
		_ = os.Symlink(filepath.Join(workDir, ".git"), filepath.Join(workDir, "gitlink"))
	}

	srv, err := New(Config{
		Host:        "127.0.0.1",
		Port:        0,
		AllowRemote: true,
		CWD:         workDir,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	h := srv.Handler()

	// 1. Valid text download: Content-Disposition attachment, nosniff, octet-stream.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/workspace/file/download?path=README.md", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET README.md = %d, body=%s", rec.Code, rec.Body.String())
	}
	if rec.Body.String() != "# Hello PiG Roam\n" {
		t.Fatalf("unexpected body: %q", rec.Body.String())
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q, want nosniff", got)
	}
	if got := rec.Header().Get("Content-Disposition"); !strings.Contains(got, "attachment") || !strings.Contains(got, "README.md") {
		t.Fatalf("Content-Disposition = %q, want attachment with README.md", got)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/octet-stream" {
		t.Fatalf("Content-Type = %q, want application/octet-stream", got)
	}

	// 2. Inert raster image gets image/png + attachment + nosniff; SVG gets octet-stream.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/workspace/file/download?path=pic.png", nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("pic.png = %d Content-Type=%q", rec.Code, rec.Header().Get("Content-Type"))
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/workspace/file/download?path=vector.svg", nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/octet-stream" {
		t.Fatalf("vector.svg = %d Content-Type=%q, want octet-stream", rec.Code, rec.Header().Get("Content-Type"))
	}

	// Native playback can seek without reloading the entire file.
	if err := os.WriteFile(filepath.Join(workDir, "clip.mp4"), []byte("0123456789"), 0o600); err != nil {
		t.Fatal(err)
	}
	seek := newLoopbackRequest(http.MethodGet, "/api/workspace/file/download?path=clip.mp4", nil)
	seek.Header.Set("Range", "bytes=3-6")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, seek)
	if rec.Code != http.StatusPartialContent || rec.Body.String() != "3456" || rec.Header().Get("Content-Range") != "bytes 3-6/10" || rec.Header().Get("Content-Type") != "video/mp4" {
		t.Fatalf("video range = %d, %v, %q", rec.Code, rec.Header(), rec.Body.String())
	}

	// 3. Traversal, absolute path, .git, directory, and missing path rejections.
	for _, tc := range []struct {
		url      string
		wantCode int
	}{
		{"/api/workspace/file/download", http.StatusBadRequest},
		{"/api/workspace/file/download?path=../outside.txt", http.StatusForbidden},
		{"/api/workspace/file/download?path=.git/config", http.StatusForbidden},
		{"/api/workspace/file/download?path=sub", http.StatusBadRequest},
		{"/api/workspace/file/download?path=missing.txt", http.StatusNotFound},
	} {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, tc.url, nil))
		if rec.Code != tc.wantCode {
			t.Fatalf("GET %s = %d, want %d (body=%s)", tc.url, rec.Code, tc.wantCode, rec.Body.String())
		}
	}

	// 4. Symlink escapes blocked on POSIX.
	if goruntime.GOOS != "windows" {
		for _, p := range []string{"escape.txt", "gitlink/config"} {
			rec = httptest.NewRecorder()
			h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/workspace/file/download?path="+p, nil))
			if rec.Code != http.StatusForbidden {
				t.Fatalf("symlink %s = %d, want 403", p, rec.Code)
			}
		}
	}

	// 5. Remote unauthenticated request refused (401 AudienceOwner).
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/api/workspace/file/download?path=README.md", nil)
	req.RemoteAddr = "198.51.100.10:50000"
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("remote unauth GET /api/workspace/file/download = %d, want 401", rec.Code)
	}

	// 6. Oversized file (>32 MiB) returns 413.
	bigPath := filepath.Join(workDir, "huge.bin")
	bigFile, err := os.Create(bigPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := bigFile.Truncate(maxWorkspaceDownloadBytes + 1); err != nil {
		bigFile.Close()
		t.Fatal(err)
	}
	bigFile.Close()
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/workspace/file/download?path=huge.bin", nil))
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized file = %d, want 413 (body=%s)", rec.Code, bytes.TrimSpace(rec.Body.Bytes()))
	}
}
