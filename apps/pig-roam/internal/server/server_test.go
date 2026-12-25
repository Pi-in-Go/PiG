package server

import (
	"context"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
)

func TestValidateBind(t *testing.T) {
	if err := ValidateBind("127.0.0.1", false); err != nil {
		t.Fatalf("expected 127.0.0.1 allowed: %v", err)
	}
	if err := ValidateBind("localhost", false); err != nil {
		t.Fatalf("expected localhost allowed: %v", err)
	}
	if err := ValidateBind("0.0.0.0", false); err == nil {
		t.Fatalf("expected 0.0.0.0 rejected without AllowRemote")
	}
	if err := ValidateBind("0.0.0.0", true); err != nil {
		t.Fatalf("expected 0.0.0.0 allowed with AllowRemote: %v", err)
	}
}

func TestServerEndpoints(t *testing.T) {
	binDir := t.TempDir()
	homeDir := t.TempDir()
	workDir := t.TempDir()

	if err := os.WriteFile(filepath.Join(binDir, "pig-codex"), []byte("#!/bin/sh\necho hi\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pigSessDir := filepath.Join(homeDir, ".pig", "agent", "sessions", "demo")
	if err := os.MkdirAll(pigSessDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		filepath.Join(pigSessDir, "s1.jsonl"),
		[]byte(`{"type":"session","id":"s1","cwd":"`+filepath.ToSlash(workDir)+`"}`+"\n"),
		0o644,
	); err != nil {
		t.Fatal(err)
	}

	srv, err := New(Config{
		Host:    "127.0.0.1",
		Port:    0,
		CWD:     workDir,
		HomeDir: homeDir,
		BinDirs: []string{binDir},
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	h := srv.Handler()

	// GET /
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/", nil))
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "<title>PiG Roam</title>") || !strings.Contains(body, "#101c1a") || !strings.Contains(body, "#25c99b") {
		t.Fatalf("GET / = %d, expected embedded PiG Roam HTML with official PiG brand tokens", rec.Code)
	}

	// GET /logo.png
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/logo.png", nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" || rec.Body.Len() == 0 {
		t.Fatalf("GET /logo.png = %d (%s, %d bytes)", rec.Code, rec.Header().Get("Content-Type"), rec.Body.Len())
	}
	// The mark stands on the page's own background in either theme: no tile behind it.
	mark, err := png.Decode(rec.Body)
	if err != nil {
		t.Fatal(err)
	}
	for _, at := range []image.Point{{}, {X: mark.Bounds().Dx() - 1}, {Y: mark.Bounds().Dy() - 1}, mark.Bounds().Max.Sub(image.Pt(1, 1))} {
		if _, _, _, alpha := mark.At(at.X, at.Y).RGBA(); alpha != 0 {
			t.Fatalf("GET /logo.png is not transparent at %v", at)
		}
	}
	// GET /api/health
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/health", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/health = %d", rec.Code)
	}
	var health map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &health); err != nil || health["ok"] != true {
		t.Fatalf("unexpected health body: %s", rec.Body.String())
	}

	// GET /api/fleet
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/fleet", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "pig-codex") {
		t.Fatalf("GET /api/fleet = %d, body=%s", rec.Code, rec.Body.String())
	}

	// GET /api/sessions
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/sessions", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"id":"s1"`) {
		t.Fatalf("GET /api/sessions = %d, body=%s", rec.Code, rec.Body.String())
	}

	// GET /api/workspace/files
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/workspace/files", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "main.go") {
		t.Fatalf("GET /api/workspace/files = %d, body=%s", rec.Code, rec.Body.String())
	}

	// GET /api/workspace/file traversal blocked
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/workspace/file?path=../etc/passwd", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for traversal, got %d", rec.Code)
	}

	// GET /api/workspace/file valid
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/workspace/file?path=main.go", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "package main") {
		t.Fatalf("GET /api/workspace/file?path=main.go = %d, body=%s", rec.Code, rec.Body.String())
	}

	// POST /api/chat/stop
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodPost, "/api/chat/stop", strings.NewReader(`{"runId":"run-999"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/chat/stop = %d", rec.Code)
	}
}

func TestDurableConversationsAndWorkersEndpoints(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	workDir := t.TempDir()
	rt, err := runtime.Start(ctx, runtime.Options{
		DataDir:      filepath.Join(t.TempDir(), "instance"),
		CWD:          workDir,
		DisableChord: true,
	})
	if err != nil {
		t.Fatalf("runtime.Start: %v", err)
	}
	t.Cleanup(func() {
		_ = rt.Close(context.Background())
	})

	srv, err := New(Config{
		Host:    "127.0.0.1",
		Port:    0,
		CWD:     workDir,
		Runtime: rt,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	h := srv.Handler()

	// GET /api/workers
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/workers", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/workers = %d, body=%s", rec.Code, rec.Body.String())
	}
	var workersResp runtime.WorkerStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &workersResp); err != nil {
		t.Fatalf("decode /api/workers: %v", err)
	}
	if workersResp.IdleMs <= 0 || workersResp.Kinds == nil {
		t.Fatalf("unexpected /api/workers payload: %+v", workersResp)
	}

	// POST /api/durable/conversations
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodPost, "/api/durable/conversations", strings.NewReader(`{"title":"API Design"}`)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/durable/conversations = %d, body=%s", rec.Code, rec.Body.String())
	}
	var createResp struct {
		Conversation runtime.DurableConversationSummary `json:"conversation"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &createResp); err != nil {
		t.Fatalf("decode create response: %v", err)
	}
	convID := createResp.Conversation.ID
	if convID == "" || createResp.Conversation.Title != "API Design" {
		t.Fatalf("unexpected created conversation: %+v", createResp.Conversation)
	}

	// POST /api/durable/conversations/{id}/entries (user + assistant)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodPost, "/api/durable/conversations/"+convID+"/entries", strings.NewReader(`{"role":"user","text":"Hello durable world"}`)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST entries user = %d, body=%s", rec.Code, rec.Body.String())
	}
	var userEntryResp struct {
		ConversationID string                   `json:"conversationId"`
		Entry          runtime.DurableEntryView `json:"entry"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &userEntryResp); err != nil {
		t.Fatalf("decode user entry response: %v", err)
	}
	if userEntryResp.Entry.ID == "" || userEntryResp.Entry.Role != "user" || userEntryResp.Entry.Text != "Hello durable world" {
		t.Fatalf("unexpected user entry: %+v", userEntryResp.Entry)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodPost, "/api/durable/conversations/"+convID+"/entries", strings.NewReader(`{"role":"assistant","text":"Hi there!"}`)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST entries assistant = %d, body=%s", rec.Code, rec.Body.String())
	}

	// GET /api/durable/conversations/{id}/entries
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/durable/conversations/"+convID+"/entries", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET entries = %d, body=%s", rec.Code, rec.Body.String())
	}
	var entriesResp struct {
		ConversationID string                     `json:"conversationId"`
		Entries        []runtime.DurableEntryView `json:"entries"`
		Count          int                        `json:"count"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &entriesResp); err != nil {
		t.Fatalf("decode entries response: %v", err)
	}
	if entriesResp.Count != 2 || len(entriesResp.Entries) != 2 || entriesResp.Entries[0].Text != "Hello durable world" || entriesResp.Entries[1].Text != "Hi there!" {
		t.Fatalf("unexpected entries: %+v", entriesResp)
	}

	// POST /api/durable/conversations/{id}/fork
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodPost, "/api/durable/conversations/"+convID+"/fork", strings.NewReader(`{"entryId":"`+userEntryResp.Entry.ID+`"}`)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST fork = %d, body=%s", rec.Code, rec.Body.String())
	}
	var forkResp struct {
		Conversation runtime.DurableConversationSummary `json:"conversation"`
		ParentID     string                             `json:"parentId"`
		ForkEntryID  string                             `json:"forkEntryId"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &forkResp); err != nil {
		t.Fatalf("decode fork response: %v", err)
	}
	if forkResp.Conversation.ID == "" || forkResp.ParentID != convID || forkResp.ForkEntryID != userEntryResp.Entry.ID {
		t.Fatalf("unexpected fork response: %+v", forkResp)
	}

	// GET /api/durable/conversations/{forkId}/entries inherits only up to fork entry
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/durable/conversations/"+forkResp.Conversation.ID+"/entries", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET fork entries = %d, body=%s", rec.Code, rec.Body.String())
	}
	var forkEntriesResp struct {
		Entries []runtime.DurableEntryView `json:"entries"`
		Count   int                        `json:"count"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &forkEntriesResp); err != nil {
		t.Fatalf("decode fork entries response: %v", err)
	}
	if forkEntriesResp.Count != 1 || forkEntriesResp.Entries[0].ID != userEntryResp.Entry.ID {
		t.Fatalf("expected 1 inherited entry on fork, got %+v", forkEntriesResp)
	}

	// GET /api/durable/conversations lists both original and forked conversations
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/durable/conversations", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/durable/conversations = %d, body=%s", rec.Code, rec.Body.String())
	}
	var listResp struct {
		Conversations []runtime.DurableConversationSummary `json:"conversations"`
		Count         int                                  `json:"count"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decode list response: %v", err)
	}
	if listResp.Count < 2 {
		t.Fatalf("expected at least 2 conversations in list, got %+v", listResp)
	}
}

func TestM2SecretsProvidersBackupAndSignInEndpoints(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	workDir := t.TempDir()
	rt, err := runtime.Start(ctx, runtime.Options{
		Name:         "m2-http",
		DataDir:      filepath.Join(t.TempDir(), "instance"),
		CWD:          workDir,
		DisableChord: true,
	})
	if err != nil {
		t.Fatalf("runtime.Start: %v", err)
	}
	t.Cleanup(func() {
		_ = rt.Close(context.Background())
	})

	srv, err := New(Config{
		Host:    "127.0.0.1",
		Port:    0,
		CWD:     workDir,
		Runtime: rt,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	h := srv.Handler()

	// 1. /api/secrets POST -> GET (verify plaintext absent) -> DELETE
	const secretVal = "sk-live-http-secret-value-7788"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodPost, "/api/secrets", strings.NewReader(`{"key":"TEST_HTTP_KEY","value":"`+secretVal+`"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/secrets = %d, body=%s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), secretVal) {
		t.Fatalf("POST /api/secrets leaked plaintext: %s", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/secrets", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/secrets = %d, body=%s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), secretVal) {
		t.Fatalf("GET /api/secrets leaked plaintext: %s", rec.Body.String())
	}
	var secretsResp struct {
		Secrets []runtime.SecretMeta `json:"secrets"`
		Backend string               `json:"backend"`
		Count   int                  `json:"count"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &secretsResp); err != nil {
		t.Fatalf("decode GET /api/secrets: %v", err)
	}
	if secretsResp.Backend != "aes-256-gcm" || secretsResp.Count < 1 {
		t.Fatalf("unexpected GET /api/secrets payload: %+v", secretsResp)
	}
	found := false
	for _, item := range secretsResp.Secrets {
		if item.Key == "TEST_HTTP_KEY" && item.Source == "vault" && strings.HasSuffix(item.MaskedValue, "7788") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected TEST_HTTP_KEY in GET /api/secrets, got %+v", secretsResp.Secrets)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodDelete, "/api/secrets?key=TEST_HTTP_KEY", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE /api/secrets = %d, body=%s", rec.Code, rec.Body.String())
	}

	// 2. /api/providers GET -> PUT -> GET
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/providers", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/providers = %d, body=%s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodPut, "/api/providers", strings.NewReader(`{"defaultModel":"claude-sonnet-4-5","defaultHarness":"pi","defaultThinking":"high","slots":[{"role":"coding","provider":"anthropic","model":"claude-sonnet-4-5","thinking":"high"}]}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/providers = %d, body=%s", rec.Code, rec.Body.String())
	}
	var provResp struct {
		DefaultModel         string                 `json:"defaultModel"`
		DefaultHarness       string                 `json:"defaultHarness"`
		DefaultThinking      string                 `json:"defaultThinking"`
		Slots                []runtime.ProviderSlot `json:"slots"`
		AvailableModelsCount int                    `json:"availableModelsCount"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &provResp); err != nil {
		t.Fatalf("decode PUT /api/providers: %v", err)
	}
	if provResp.DefaultModel != "claude-sonnet-4-5" || provResp.DefaultHarness != "pi" || provResp.DefaultThinking != "high" || len(provResp.Slots) != 4 {
		t.Fatalf("unexpected PUT /api/providers response: %+v", provResp)
	}

	// 3. /api/backup/export -> /api/backup/import
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/backup/export", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/backup/export = %d, body=%s", rec.Code, rec.Body.String())
	}
	if disp := rec.Header().Get("Content-Disposition"); !strings.Contains(disp, `filename="pig-roam-backup.json"`) {
		t.Fatalf("expected pig-roam-backup.json Content-Disposition, got %q", disp)
	}
	exportedBody := rec.Body.String()
	if strings.Contains(exportedBody, secretVal) {
		t.Fatalf("GET /api/backup/export leaked plaintext secret")
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodPost, "/api/backup/import", strings.NewReader(exportedBody)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/backup/import = %d, body=%s", rec.Code, rec.Body.String())
	}
	var importResp runtime.BackupImportResult
	if err := json.Unmarshal(rec.Body.Bytes(), &importResp); err != nil {
		t.Fatalf("decode POST /api/backup/import: %v", err)
	}
	if !importResp.OK || len(importResp.ImportedKeys) == 0 {
		t.Fatalf("unexpected import response: %+v", importResp)
	}

	// 4. /api/signin
	rec = httptest.NewRecorder()
	req := newLoopbackRequest(http.MethodGet, "/api/signin", nil)
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/signin = %d, body=%s", rec.Code, rec.Body.String())
	}
	var signInResp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &signInResp); err != nil {
		t.Fatalf("decode GET /api/signin: %v", err)
	}
	if signInResp["principal"] != "owner" || signInResp["authMode"] != "local-owner" || signInResp["signedIn"] != true {
		t.Fatalf("unexpected /api/signin payload: %+v", signInResp)
	}
	if _, leaked := signInResp["ownerLink"]; leaked {
		t.Fatalf("expected ownerLink redacted without ?reveal=1, got %+v", signInResp)
	}
}

func TestFallbackIndexSecurityHeaders(t *testing.T) {
	srv, err := New(Config{
		Host: "127.0.0.1",
		Port: 0,
		CWD:  t.TempDir(),
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	h := srv.Handler()

	for _, path := range []string{"/", "/index.html", "/classic", "/p4", "/p4/", "/w/pi/view/things.what"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", path, rec.Code)
		}
		csp := rec.Header().Get("Content-Security-Policy")
		if csp == "" {
			t.Fatalf("GET %s missing Content-Security-Policy", path)
		}
		if strings.Contains(csp, scriptEval) || strings.Contains(csp, "unsafe-inline") {
			t.Fatalf("GET %s unsafe CSP %q", path, csp)
		}
		for _, want := range []string{
			"script-src 'self'",
			"style-src 'self'",
			"img-src 'self' data:",
			"font-src 'self'",
			"frame-ancestors 'none'",
			"base-uri 'none'",
			"form-action 'self'",
		} {
			if !strings.Contains(csp, want) {
				t.Fatalf("GET %s CSP %q missing %q", path, csp, want)
			}
		}
		if got := rec.Header().Get("X-Frame-Options"); got != "DENY" {
			t.Fatalf("GET %s X-Frame-Options = %q, want DENY", path, got)
		}
		if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Fatalf("GET %s X-Content-Type-Options = %q, want nosniff", path, got)
		}
	}

	for _, asset := range []struct {
		path string
		want string
	}{
		{"/classic.css", "text/css"},
		{"/classic.js", "application/javascript"},
		{"/terminal-input.js", "application/javascript"},
		{"/terminal-screen.js", "application/javascript"},
		{"/terminal-pane.js", "application/javascript"},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, asset.path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", asset.path, rec.Code)
		}
		if !strings.Contains(rec.Header().Get("Content-Type"), asset.want) {
			t.Fatalf("GET %s Content-Type = %q, want %q", asset.path, rec.Header().Get("Content-Type"), asset.want)
		}
		if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("GET %s missing nosniff", asset.path)
		}
	}
}

func TestChordProxyStripsInternalWebSocketOriginFromCSP(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self' http://127.0.0.1:43210/_chord/web/ 'nonce-abc'; connect-src 'self' ws://127.0.0.1:43210; base-uri 'none'")
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()

	// Point a test proxy at upstream via the same ModifyResponse logic by simulating a ChordURL.
	wsUpstream := strings.Replace(upstream.URL, "http", "ws", 1)
	upstreamCSP := "default-src 'none'; script-src 'self' " + upstream.URL + "/_chord/web/ 'nonce-abc'; connect-src 'self' " + wsUpstream + "; base-uri 'none'"
	resp := &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Security-Policy": []string{upstreamCSP}},
	}
	// Exercise the exact rewrite logic on getChordProxy via a helper or direct check.
	csp := rewriteChordProxyCSP(resp.Header.Get("Content-Security-Policy"), upstream.URL)
	if strings.Contains(csp, wsUpstream) || strings.Contains(csp, upstream.URL) {
		t.Fatalf("CSP leaked internal chord origin: %q", csp)
	}
	if !strings.Contains(csp, "connect-src 'self';") || !strings.Contains(csp, "script-src 'self' 'self' 'nonce-abc'") {
		t.Fatalf("unexpected rewritten CSP: %q", csp)
	}
}
