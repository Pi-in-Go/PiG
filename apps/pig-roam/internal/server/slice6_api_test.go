package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
)

func TestSlice6I18nDEAndPreferencesViews(t *testing.T) {
	workDir := t.TempDir()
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

	// 1. Summary of all 29 German catalogs (1,565 keys).
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/i18n/de", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/i18n/de = %d body=%s", rec.Code, rec.Body.String())
	}
	var summary struct {
		Locale       string `json:"locale"`
		CatalogCount int    `json:"catalogCount"`
		TotalKeys    int    `json:"totalKeys"`
		Namespaces   []struct {
			Namespace string `json:"namespace"`
			KeyCount  int    `json:"keyCount"`
		} `json:"namespaces"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &summary); err != nil {
		t.Fatalf("unmarshal i18n summary: %v", err)
	}
	if summary.Locale != "de" || summary.CatalogCount != 29 || summary.TotalKeys != 1565 || len(summary.Namespaces) != 29 {
		t.Fatalf("unexpected i18n summary: %+v", summary)
	}

	// 2. Namespace summary lookup (both pi.* and p4.* alias).
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/i18n/de?namespace=p4.preferences", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/i18n/de?namespace=p4.preferences = %d body=%s", rec.Code, rec.Body.String())
	}
	var nsResp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &nsResp); err != nil {
		t.Fatalf("unmarshal ns summary: %v", err)
	}
	if nsResp["keyCount"] != float64(1) {
		t.Fatalf("expected 1 key in p4.preferences, got %+v", nsResp)
	}

	// 3. Key lookup & interpolation.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, `/api/i18n/de?namespace=pi.auth&key=openProvider&arg=OpenAI`, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/i18n/de key lookup = %d body=%s", rec.Code, rec.Body.String())
	}
	var keyResp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &keyResp); err != nil {
		t.Fatalf("unmarshal key lookup: %v", err)
	}
	if keyResp["value"] != "OpenAI zur Anmeldung öffnen" {
		t.Fatalf("unexpected translation: %+v", keyResp)
	}

	// JSON args array interpolation.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, `/api/i18n/de?namespace=pi.tools&key=readLines&args=%5B10%2C20%5D`, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/i18n/de args JSON = %d body=%s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &keyResp); err != nil {
		t.Fatalf("unmarshal readLines: %v", err)
	}
	if keyResp["value"] != "Zeilen 10–20" {
		t.Fatalf("unexpected interpolated value: %+v", keyResp)
	}

	// Missing key -> 404, invalid args JSON -> 400, missing namespace -> 400.
	for _, tc := range []struct {
		url      string
		wantCode int
	}{
		{"/api/i18n/de?key=openProvider", http.StatusBadRequest},
		{"/api/i18n/de?namespace=pi.auth&key=openProvider&args=not-json", http.StatusBadRequest},
		{"/api/i18n/de?namespace=pi.auth&key=noSuchKey", http.StatusNotFound},
		{"/api/i18n/de?namespace=pi.unknown", http.StatusNotFound},
	} {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, tc.url, nil))
		if rec.Code != tc.wantCode {
			t.Fatalf("GET %s = %d, want %d (body=%s)", tc.url, rec.Code, tc.wantCode, rec.Body.String())
		}
	}

	// 4. Preferences views metadata endpoint.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/preferences/views", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/preferences/views = %d body=%s", rec.Code, rec.Body.String())
	}
	var viewsResp struct {
		Plugin  string           `json:"plugin"`
		Version int              `json:"version"`
		Views   []map[string]any `json:"views"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &viewsResp); err != nil {
		t.Fatalf("unmarshal preferences views: %v", err)
	}
	if viewsResp.Plugin != "p4.preferences" || viewsResp.Version != 1 || len(viewsResp.Views) != 4 {
		t.Fatalf("unexpected preferences views: %+v", viewsResp)
	}

	// Remote unauthenticated requests rejected with 401.
	for _, path := range []string{"/api/i18n/de", "/api/preferences/views"} {
		rec = httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080"+path, nil)
		req.RemoteAddr = "198.51.100.10:50000"
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("remote unauth GET %s = %d, want 401", path, rec.Code)
		}
	}
}

func TestSlice6FilesEndpointsAndContainment(t *testing.T) {
	workDir := t.TempDir()
	outsideDir := t.TempDir()

	if err := os.MkdirAll(filepath.Join(workDir, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(workDir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, ".git", "config"), []byte("[core]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "README.md"), []byte("# PiG Roam\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "src", "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "src", "photo.png"), []byte("\x89PNG\r\n\x1a\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	outsideFile := filepath.Join(outsideDir, "passwd")
	if err := os.WriteFile(outsideFile, []byte("root:x:0:0:\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(outsideDir, "secret-dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outsideDir, "secret-dir", "leak.txt"), []byte("leak\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if goruntime.GOOS != "windows" {
		_ = os.Symlink(outsideFile, filepath.Join(workDir, "escape.txt"))
		_ = os.Symlink(filepath.Join(outsideDir, "secret-dir"), filepath.Join(workDir, "escape-dir"))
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

	// 1. /api/files/index returns contained files and omits .git and symlink escapes.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/files/index?q=main", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/files/index = %d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "src/main.go") {
		t.Fatalf("expected src/main.go in index, got %s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "escape") || strings.Contains(rec.Body.String(), ".git") {
		t.Fatalf("unexpected escape or .git entry in index: %s", rec.Body.String())
	}

	// 2. /api/files/complete returns entries inside workspace and filters escapes.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/files/complete?prefix=", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/files/complete = %d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "README.md") || !strings.Contains(rec.Body.String(), "src") {
		t.Fatalf("expected README.md and src in complete, got %s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "escape") {
		t.Fatalf("symlink escape leaked in complete: %s", rec.Body.String())
	}

	// 3. /api/files/viewer-pick classifies png and go files accurately.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/files/viewer-pick?path=src/photo.png", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET viewer-pick photo.png = %d body=%s", rec.Code, rec.Body.String())
	}
	var vp struct {
		Path           string `json:"path"`
		DownloadMIME   string `json:"downloadMime"`
		Classification struct {
			Kind string `json:"kind"`
		} `json:"classification"`
		Viewers []struct {
			Viewer string `json:"viewer"`
		} `json:"viewers"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &vp); err != nil {
		t.Fatalf("unmarshal viewer-pick: %v", err)
	}
	if vp.Path != "src/photo.png" || vp.Classification.Kind != "image" || vp.DownloadMIME != "image/png" || len(vp.Viewers) == 0 || vp.Viewers[0].Viewer != "picture" {
		t.Fatalf("unexpected viewer-pick result: %+v", vp)
	}

	// 4. Path traversal (../etc/passwd), absolute path, .git, and symlink escapes rejected with 400/403.
	badCases := []struct {
		url      string
		wantCode int
	}{
		{"/api/files/index?dir=../etc", http.StatusForbidden},
		{"/api/files/index?dir=/etc", http.StatusForbidden},
		{"/api/files/index?dir=.git", http.StatusForbidden},
		{"/api/files/complete?dir=../../etc", http.StatusForbidden},
		{"/api/files/complete?dir=/etc", http.StatusForbidden},
		{"/api/files/viewer-pick", http.StatusBadRequest},
		{"/api/files/viewer-pick?path=../etc/passwd", http.StatusForbidden},
		{"/api/files/viewer-pick?path=../../etc/passwd", http.StatusForbidden},
		{"/api/files/viewer-pick?path=/etc/passwd", http.StatusForbidden},
		{"/api/files/viewer-pick?path=.git/config", http.StatusForbidden},
	}
	if goruntime.GOOS != "windows" {
		badCases = append(badCases,
			struct {
				url      string
				wantCode int
			}{"/api/files/index?dir=escape-dir", http.StatusForbidden},
			struct {
				url      string
				wantCode int
			}{"/api/files/complete?dir=escape-dir", http.StatusForbidden},
			struct {
				url      string
				wantCode int
			}{"/api/files/viewer-pick?path=escape.txt", http.StatusForbidden},
			struct {
				url      string
				wantCode int
			}{"/api/files/viewer-pick?path=escape-dir/leak.txt", http.StatusForbidden},
		)
	}
	for _, tc := range badCases {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, tc.url, nil))
		if rec.Code != tc.wantCode {
			t.Fatalf("GET %s = %d, want %d (body=%s)", tc.url, rec.Code, tc.wantCode, rec.Body.String())
		}
	}

	// 5. Remote unauthenticated rejected with 401.
	for _, path := range []string{"/api/files/index", "/api/files/complete", "/api/files/viewer-pick?path=README.md"} {
		rec = httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080"+path, nil)
		req.RemoteAddr = "198.51.100.10:50000"
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("remote unauth GET %s = %d, want 401", path, rec.Code)
		}
	}
}

func TestSlice6MentionsCompleteAndExpand(t *testing.T) {
	workDir := t.TempDir()
	outsideDir := t.TempDir()

	if err := os.MkdirAll(filepath.Join(workDir, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "docs", "guide.md"), []byte("Hello from guide\nLine 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	outsideFile := filepath.Join(outsideDir, "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("TOP-SECRET-OUTSIDE"), 0o644); err != nil {
		t.Fatal(err)
	}
	if goruntime.GOOS != "windows" {
		_ = os.Symlink(outsideFile, filepath.Join(workDir, "escape.txt"))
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
	baseURL := "http://127.0.0.1:8080"

	// 1. GET /api/mentions/complete with trigger text "@gui".
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/mentions/complete?text=check+@gui", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/mentions/complete = %d body=%s", rec.Code, rec.Body.String())
	}
	var compResp struct {
		Query   string `json:"query"`
		Trigger *struct {
			Query string `json:"query"`
		} `json:"trigger"`
		Items []struct {
			Label string `json:"label"`
		} `json:"items"`
		Count int `json:"count"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &compResp); err != nil {
		t.Fatalf("unmarshal mentions complete: %v", err)
	}
	if compResp.Query != "gui" || compResp.Trigger == nil || compResp.Trigger.Query != "gui" || compResp.Count == 0 {
		t.Fatalf("unexpected mentions complete: %+v", compResp)
	}
	if compResp.Items[0].Label != "docs/guide.md" {
		t.Fatalf("expected docs/guide.md top hit, got %+v", compResp.Items)
	}
	if strings.Contains(rec.Body.String(), "escape.txt") {
		t.Fatalf("symlink escape appeared in mentions complete: %s", rec.Body.String())
	}

	// 2. POST /api/mentions/complete with guardMutation (foreign Origin refused with 403).
	badReq := httptest.NewRequest(http.MethodPost, baseURL+"/api/mentions/complete", bytes.NewReader([]byte(`{"query":"guide"}`)))
	badReq.RemoteAddr = "127.0.0.1:50000"
	badReq.Header.Set("Content-Type", "application/json")
	badReq.Header.Set("Origin", "https://evil.example")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, badReq)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("foreign Origin POST /api/mentions/complete = %d, want 403", rec.Code)
	}

	// 3. POST /api/mentions/expand expands valid file & party mentions and blocks traversal/symlinks.
	expandPayload, _ := json.Marshal(map[string]any{
		"text": "Read @docs/guide.md and ask @ada",
		"mentions": []map[string]any{
			{
				"type":    "p4.files.file",
				"subject": map[string]any{"machine": "local", "path": "docs/guide.md"},
				"label":   "docs/guide.md",
			},
			{
				"type":    "p4.mentions.party",
				"subject": map[string]any{"kind": "person", "person": "ada"},
				"label":   "ada",
			},
			{
				"type":    "p4.files.file",
				"subject": map[string]any{"machine": "local", "path": "../outside/secret.txt"},
				"label":   "secret.txt",
			},
		},
	})
	expReq := httptest.NewRequest(http.MethodPost, baseURL+"/api/mentions/expand", bytes.NewReader(expandPayload))
	expReq.RemoteAddr = "127.0.0.1:50000"
	expReq.Header.Set("Content-Type", "application/json")
	expReq.Header.Set("Origin", baseURL)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, expReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/mentions/expand = %d body=%s", rec.Code, rec.Body.String())
	}
	bodyStr := rec.Body.String()
	if !strings.Contains(bodyStr, "Hello from guide") {
		t.Fatalf("expected expanded guide content, got %s", bodyStr)
	}
	if strings.Contains(bodyStr, "TOP-SECRET-OUTSIDE") {
		t.Fatalf("traversal leaked outside content: %s", bodyStr)
	}
	var expResp struct {
		Mentions []struct {
			Mention struct {
				Outcome string `json:"outcome"`
			} `json:"mention"`
		} `json:"mentions"`
		Tokens []struct {
			Label string `json:"label"`
		} `json:"tokens"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &expResp); err != nil {
		t.Fatalf("unmarshal mentions expand: %v", err)
	}
	if len(expResp.Mentions) != 3 || expResp.Mentions[0].Mention.Outcome != "expanded" || expResp.Mentions[1].Mention.Outcome != "expanded" || expResp.Mentions[2].Mention.Outcome != "unavailable" {
		t.Fatalf("unexpected mention outcomes: %+v", expResp.Mentions)
	}
	if len(expResp.Tokens) != 2 {
		t.Fatalf("expected 2 @tokens, got %+v", expResp.Tokens)
	}

	if goruntime.GOOS != "windows" {
		symPayload, _ := json.Marshal(map[string]any{
			"text": "@escape.txt",
			"mentions": []map[string]any{
				{
					"type":    "p4.files.file",
					"subject": map[string]any{"machine": "local", "path": "escape.txt"},
					"label":   "escape.txt",
				},
			},
		})
		symReq := httptest.NewRequest(http.MethodPost, baseURL+"/api/mentions/expand", bytes.NewReader(symPayload))
		symReq.RemoteAddr = "127.0.0.1:50000"
		symReq.Header.Set("Content-Type", "application/json")
		symReq.Header.Set("Origin", baseURL)
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, symReq)
		if rec.Code != http.StatusOK {
			t.Fatalf("symlink expand = %d body=%s", rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), "TOP-SECRET-OUTSIDE") || !strings.Contains(rec.Body.String(), `"outcome":"unavailable"`) {
			t.Fatalf("symlink escape must be unavailable without leaking content: %s", rec.Body.String())
		}
	}
}

func TestSlice6LoginImportAndShellEnvRedaction(t *testing.T) {
	const (
		anthSecret = "tgt_1234567890abcdef"
		openSecret = "sk-1234567890abcdef"
	)
	for _, env := range []string{
		"ANTHROPIC_API_KEY", "OPENAI_API_KEY", "GEMINI_API_KEY", "OPENROUTER_API_KEY",
		"DEEPSEEK_API_KEY", "XAI_API_KEY", "GROQ_API_KEY", "MISTRAL_API_KEY",
	} {
		t.Setenv(env, "")
	}
	t.Setenv("ANTHROPIC_API_KEY", anthSecret)

	syntheticHome := t.TempDir()
	syntheticAgentDir := filepath.Join(syntheticHome, "agent-cfg")
	if err := os.MkdirAll(syntheticAgentDir, 0o755); err != nil {
		t.Fatal(err)
	}
	authJSON := `{"openai":{"type":"api_key","key":"` + openSecret + `"}}`
	if err := os.WriteFile(filepath.Join(syntheticAgentDir, "auth.json"), []byte(authJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PI_CODING_AGENT_DIR", syntheticAgentDir)

	srv, err := New(Config{
		Host:        "127.0.0.1",
		Port:        0,
		AllowRemote: true,
		CWD:         t.TempDir(),
		HomeDir:     syntheticHome,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	h := srv.Handler()

	forbiddenSubstrings := []string{
		anthSecret, openSecret, "tgt_1234567890abcdef", "1234567890abcdef",
	}

	// 1. /api/login-import/sources
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/login-import/sources", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/login-import/sources = %d body=%s", rec.Code, rec.Body.String())
	}
	rawLogin := rec.Body.String()
	for _, bad := range forbiddenSubstrings {
		if strings.Contains(rawLogin, bad) {
			t.Fatalf("/api/login-import/sources leaked %q: %s", bad, rawLogin)
		}
	}
	var loginResp struct {
		Sources []struct {
			ProviderType string `json:"providerType"`
			Configured   bool   `json:"configured"`
			Redacted     string `json:"redacted"`
			Sources      []struct {
				Kind     string `json:"kind"`
				Variable string `json:"variable"`
			} `json:"sources"`
		} `json:"sources"`
		Count              int  `json:"count"`
		AgentDirConfigured bool `json:"agentDirConfigured"`
		HomeSandboxed      bool `json:"homeSandboxed"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &loginResp); err != nil {
		t.Fatalf("unmarshal login-import sources: %v", err)
	}
	if loginResp.Count != 2 || !loginResp.AgentDirConfigured || !loginResp.HomeSandboxed {
		t.Fatalf("unexpected login-import response: %+v", loginResp)
	}
	for _, s := range loginResp.Sources {
		if !s.Configured || s.Redacted != "***" {
			t.Fatalf("expected boolean configured + *** redaction, got %+v", s)
		}
	}

	// 2. /api/shell-env/status
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/shell-env/status", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/shell-env/status = %d body=%s", rec.Code, rec.Body.String())
	}
	rawShell := rec.Body.String()
	for _, bad := range forbiddenSubstrings {
		if strings.Contains(rawShell, bad) {
			t.Fatalf("/api/shell-env/status leaked %q: %s", bad, rawShell)
		}
	}
	var shellResp struct {
		Plugin        string          `json:"plugin"`
		HomeSandboxed bool            `json:"homeSandboxed"`
		Variables     map[string]bool `json:"variables"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &shellResp); err != nil {
		t.Fatalf("unmarshal shell-env status: %v", err)
	}
	if shellResp.Plugin != "p4.shell-env" || !shellResp.HomeSandboxed || !shellResp.Variables["ANTHROPIC_API_KEY"] || shellResp.Variables["OPENAI_API_KEY"] {
		t.Fatalf("unexpected shell-env status: %+v", shellResp)
	}

	// 3. AudienceOwner & method checks.
	for _, path := range []string{"/api/login-import/sources", "/api/shell-env/status"} {
		rec = httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080"+path, nil)
		req.RemoteAddr = "198.51.100.10:50000"
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("remote unauth GET %s = %d, want 401", path, rec.Code)
		}
	}
}
