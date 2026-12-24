// SPDX-License-Identifier: MIT
package server

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

func newBareServer(t testing.TB) *Server {
	t.Helper()
	srv, err := New(Config{Host: "127.0.0.1", Port: 0, CWD: t.TempDir(), HomeDir: t.TempDir(), BinDirs: []string{t.TempDir()}})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	return srv
}

func listenAndServe(t *testing.T, srv *Server) string {
	t.Helper()
	ln, base, err := srv.Listen()
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()
	t.Cleanup(func() {
		_ = srv.http.Close()
		if err := <-served; err != nil {
			t.Errorf("Serve: %v", err)
		}
	})
	return base
}

func shutdownPromptly(t *testing.T, srv *Server) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown waited for an open request until its deadline: %v", err)
	}
}

func TestShutdownEndsOpenLogStream(t *testing.T) {
	srv := newBareServer(t)
	base := listenAndServe(t, srv)
	srv.recordLog("info", "test", "ready")
	resp, err := http.Get(base + "/api/logs/stream")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if line, err := bufio.NewReader(resp.Body).ReadString('\n'); err != nil || line != "event: log\n" {
		t.Fatalf("first line = %q, %v", line, err)
	}
	shutdownPromptly(t, srv)
}

// Browsers connect ahead of need. net/http waits five seconds for a request on such a connection.
func TestShutdownDoesNotWaitForUnusedConnections(t *testing.T) {
	srv := newBareServer(t)
	base := listenAndServe(t, srv)
	unused, err := net.Dial("tcp", strings.TrimPrefix(base, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer unused.Close()
	// Accepted in order, so the server holds the unused one once this answers.
	resp, err := http.Get(base + "/logo.png")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	shutdownPromptly(t, srv)
}

func TestShutdownEndsRunningShellCommand(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("uses /bin/sh job syntax")
	}
	srv := newBareServer(t)
	base := listenAndServe(t, srv)
	marker := filepath.Join(srv.cfg.CWD, "started")
	done := make(chan struct{})
	go func() {
		defer close(done)
		req, _ := http.NewRequest(http.MethodPost, base+"/api/chat/shell", strings.NewReader(`{"command":"touch started; sleep 25"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", base)
		if resp, err := http.DefaultClient.Do(req); err == nil {
			_ = resp.Body.Close()
		}
	}()
	deadline := time.Now().Add(10 * time.Second)
	for {
		if m, _ := filepath.Glob(marker); len(m) == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the shell command did not start")
		}
		time.Sleep(5 * time.Millisecond)
	}
	shutdownPromptly(t, srv)
	<-done
}

// Requests can still arrive between the cleanup of terminals and runs and the end of the listener.
func TestNothingStartsAfterShutdown(t *testing.T) {
	srv := newBareServer(t)
	writeFakeHarnessBinary(t, srv.cfg.BinDirs[0], "pig")
	shutdownPromptly(t, srv)
	for path, body := range map[string]string{
		"/api/terminals":   `{}`,
		"/api/chat/stream": `{"prompt":"hi"}`,
		"/api/chat/shell":  `{"command":"true"}`,
	} {
		req := newLoopbackRequest(http.MethodPost, path, strings.NewReader(body))
		req.Header.Set("Origin", "http://"+req.Host)
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusServiceUnavailable {
			t.Errorf("POST %s after shutdown = %d %s, want 503", path, rec.Code, rec.Body)
		}
	}
	if left := srv.terminals.list(); len(left) != 0 {
		t.Errorf("terminals left running: %+v", left)
		srv.terminals.closeAll()
	}
}

// An unreadable body once read as an empty run id, which stops every run.
func TestChatStopRefusesUnreadableBody(t *testing.T) {
	srv := newBareServer(t)
	for _, tc := range []struct {
		body string
		want int
	}{
		{`{"runId":"run-1`, http.StatusBadRequest},
		{`{"runId":7}`, http.StatusBadRequest},
		{`{"runId":"` + strings.Repeat("x", 65*1024) + `"}`, http.StatusRequestEntityTooLarge},
		{``, http.StatusOK},
		{`{"runId":"run-1"}`, http.StatusOK},
	} {
		req := newLoopbackRequest(http.MethodPost, "/api/chat/stop", strings.NewReader(tc.body))
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Errorf("stop with %.20q = %d, want %d", tc.body, rec.Code, tc.want)
		}
	}
}

func TestOversizedBodiesAnswer413(t *testing.T) {
	srv := newBareServer(t)
	big := `{"path":"` + strings.Repeat("x", 2<<20) + `","text":"x"}`
	for _, path := range []string{"/api/workspace/select", "/api/workspace/git/stage", "/api/chat/stream", "/api/coding/projects"} {
		req := newLoopbackRequest(http.MethodPost, path, strings.NewReader(big))
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if path == "/api/coding/projects" && rec.Code == http.StatusServiceUnavailable {
			continue // needs a runtime
		}
		if rec.Code != http.StatusRequestEntityTooLarge {
			t.Errorf("POST %s with 2 MiB = %d %s, want 413", path, rec.Code, rec.Body)
		}
	}
}

func TestServerErrorsKeepInternalPathsInTheLog(t *testing.T) {
	srv := newBareServer(t)
	err := fmt.Errorf("save prefs: %w", &fs.PathError{Op: "open", Path: "/Users/ann/.pig-roam/default/data/prefs.json", Err: syscall.EACCES})
	rec := httptest.NewRecorder()
	srv.writeError(rec, http.StatusInternalServerError, err)
	if body := rec.Body.String(); rec.Code != 500 || strings.Contains(body, "/Users/") || strings.Contains(body, "prefs.json") || !strings.Contains(body, "permission denied") {
		t.Fatalf("response = %d %s", rec.Code, body)
	}
	b := srv.ensureBatchState()
	if len(b.logs) != 1 || !strings.Contains(b.logs[0].Message, "/Users/ann/.pig-roam/default/data/prefs.json") {
		t.Fatalf("the owner's log lost the cause: %+v", b.logs)
	}
	for in, want := range map[string]string{
		`open C:\Users\ann\data\x.db: denied`:                  `open …: denied`,
		`dial tcp 127.0.0.1:53121: refused`:                    `dial tcp …: refused`,
		`proxy http://127.0.0.1:53121/_chord/x: reset`:         `proxy …: reset`,
		`could not reach the model provider and/or its models`: `could not reach the model provider and/or its models`,
	} {
		if got := redactInternal(in); got != want {
			t.Errorf("redactInternal(%q) = %q, want %q", in, got, want)
		}
	}
}

// Every script, font and page of the web app passes here, so it must not scan plugin folders or count conversations.
func TestChordProxyLookupStaysInMemory(t *testing.T) {
	_, srv, _, _ := setupSkinExtrasTestServer(t, false)
	if proxy, _ := srv.getChordProxy(); proxy == nil {
		t.Fatal("chord is not active")
	}
	if n := testing.AllocsPerRun(50, func() { srv.getChordProxy() }); n > 5 {
		t.Fatalf("getChordProxy allocates %.0f times per request, want at most 5", n)
	}
}

// The composer offers files up to upstream's ATTACH_MAX (25 MiB, transcript/uploads.ts), so the server takes them.
func TestAttachmentLimitIsTheComposers(t *testing.T) {
	srv, err := New(Config{Host: "127.0.0.1", Port: 0, CWD: t.TempDir(), HomeDir: t.TempDir(), BinDirs: []string{t.TempDir()}, IsolatedRoot: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	base := listenAndServe(t, srv)
	const attachMax = 25 * 1024 * 1024
	for _, tc := range []struct{ size, want int }{
		{attachMax, http.StatusCreated},
		{attachMax + 1, http.StatusRequestEntityTooLarge},
		{attachMax + 128*1024, http.StatusRequestEntityTooLarge},
	} {
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		part, err := form.CreateFormFile("file", "big.bin")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = part.Write(make([]byte, tc.size))
		_ = form.Close()
		req, err := http.NewRequest(http.MethodPost, base+"/api/attachments", &body)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", form.FormDataContentType())
		req.Header.Set("Origin", base)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		text, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != tc.want {
			t.Fatalf("%d bytes: status %d, want %d: %s", tc.size, resp.StatusCode, tc.want, text)
		}
	}
}
