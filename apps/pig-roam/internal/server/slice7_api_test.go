package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"
	"testing"
)

func postLoopbackJSON(baseURL, path string, payload any, origin string) *http.Request {
	b, _ := json.Marshal(payload)
	req := httptest.NewRequest(http.MethodPost, baseURL+path, bytes.NewReader(b))
	req.RemoteAddr = "127.0.0.1:50000"
	req.Header.Set("Content-Type", "application/json")
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	return req
}

func TestSlice7MCPStatusAndCommandLineRedaction(t *testing.T) {
	workDir := t.TempDir()
	homeDir := t.TempDir()
	const (
		secretEnv    = "mcp-super-secret-token-8821"
		secretFlag   = "mcp-cli-secret-4419"
		secretURLPwd = "url-pass-secret-7731"
	)

	if err := os.MkdirAll(filepath.Join(homeDir, ".pig-roam"), 0o755); err != nil {
		t.Fatal(err)
	}
	machineJSON := `{"mcpServers":{"docs":{"command":"npx","args":["mcp-docs","--api-key","` + secretFlag + `"],"env":{"API_TOKEN":"` + secretEnv + `"}}}}`
	if err := os.WriteFile(filepath.Join(homeDir, ".pig-roam", "mcp.json"), []byte(machineJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(workDir, ".pi"), 0o755); err != nil {
		t.Fatal(err)
	}
	projectJSON := `{"mcpServers":{"localtool":{"command":"node","args":["server.js","--token=` + secretFlag + `"]}}}`
	if err := os.WriteFile(filepath.Join(workDir, ".pi", "mcp.json"), []byte(projectJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	srv, err := New(Config{
		Host:        "127.0.0.1",
		Port:        0,
		AllowRemote: true,
		CWD:         workDir,
		HomeDir:     homeDir,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	h := srv.Handler()
	baseURL := "http://127.0.0.1:8080"

	// 1. GET /api/p4/mcp/status must parse both configs and redact all secrets.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/p4/mcp/status", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/p4/mcp/status = %d body=%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, secret := range []string{secretEnv, secretFlag, "8821", "4419"} {
		if strings.Contains(body, secret) {
			t.Fatalf("/api/p4/mcp/status leaked %q: %s", secret, body)
		}
	}
	var statusResp struct {
		Plugin        string `json:"plugin"`
		HomeSandboxed bool   `json:"homeSandboxed"`
		ServerCount   int    `json:"serverCount"`
		Servers       []struct {
			Name        string            `json:"name"`
			EnvRedacted map[string]string `json:"envRedacted"`
		} `json:"servers"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &statusResp); err != nil {
		t.Fatalf("unmarshal mcp status: %v", err)
	}
	if statusResp.Plugin != "pi.mcp" || !statusResp.HomeSandboxed || statusResp.ServerCount != 2 {
		t.Fatalf("unexpected mcp status: %+v", statusResp)
	}

	// 2. POST /api/p4/mcp/command-line parses stdio command lines and redacts sensitive args.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, postLoopbackJSON(baseURL, "/api/p4/mcp/command-line", map[string]any{
		"line": `npx "my server" --token ` + secretFlag,
	}, baseURL))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/p4/mcp/command-line = %d body=%s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), secretFlag) {
		t.Fatalf("POST /api/p4/mcp/command-line leaked secret: %s", rec.Body.String())
	}

	// 3. POST /api/p4/mcp/command-line redacts URL credentials on HTTP transport draft.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, postLoopbackJSON(baseURL, "/api/p4/mcp/command-line", map[string]any{
		"transport": map[string]any{
			"kind": "http",
			"url":  "https://alice:" + secretURLPwd + "@mcp.example.com/rpc?api_key=" + secretFlag,
		},
	}, baseURL))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST transport draft = %d body=%s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), secretURLPwd) || strings.Contains(rec.Body.String(), secretFlag) {
		t.Fatalf("transport draft leaked credentials: %s", rec.Body.String())
	}

	// 4. Malformed unclosed quote -> 400; foreign Origin -> 403.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, postLoopbackJSON(baseURL, "/api/p4/mcp/command-line", map[string]any{
		"line": `npx "unclosed`,
	}, baseURL))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("malformed command line = %d, want 400", rec.Code)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, postLoopbackJSON(baseURL, "/api/p4/mcp/command-line", map[string]any{
		"line": "npx demo",
	}, "https://evil.example"))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("foreign Origin POST /api/p4/mcp/command-line = %d, want 403", rec.Code)
	}

	t.Run("fallback_reads_legacy_pi_p4_mcp_json_read_only", func(t *testing.T) {
		legacyHome := t.TempDir()
		legacyWork := t.TempDir()
		if err := os.MkdirAll(filepath.Join(legacyHome, ".pi", "p4"), 0o755); err != nil {
			t.Fatal(err)
		}
		legacyJSON := `{"mcpServers":{"legacyTool":{"command":"echo","args":["hi"]}}}`
		if err := os.WriteFile(filepath.Join(legacyHome, ".pi", "p4", "mcp.json"), []byte(legacyJSON), 0o600); err != nil {
			t.Fatal(err)
		}
		legacySrv, err := New(Config{
			Host:        "127.0.0.1",
			Port:        0,
			AllowRemote: true,
			CWD:         legacyWork,
			HomeDir:     legacyHome,
		})
		if err != nil {
			t.Fatalf("server.New legacy fallback: %v", err)
		}
		recLegacy := httptest.NewRecorder()
		legacySrv.Handler().ServeHTTP(recLegacy, newLoopbackRequest(http.MethodGet, "/api/p4/mcp/status", nil))
		if recLegacy.Code != http.StatusOK {
			t.Fatalf("GET /api/p4/mcp/status fallback = %d: %s", recLegacy.Code, recLegacy.Body.String())
		}
		if !strings.Contains(recLegacy.Body.String(), `"legacyTool"`) {
			t.Fatalf("expected legacyTool from read-only .pi/p4 fallback, got: %s", recLegacy.Body.String())
		}
		if _, err := os.Stat(filepath.Join(legacyHome, ".pig-roam")); !os.IsNotExist(err) {
			t.Fatalf("read-only fallback check should not create .pig-roam, stat err = %v", err)
		}
	})
}

func TestSlice7SSHTargetsAndParseConfigHardening(t *testing.T) {
	homeDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(homeDir, ".ssh"), 0o700); err != nil {
		t.Fatal(err)
	}
	syntheticCfg := "Host devbox staging-1\n  User deploy\nHost *\n  ServerAliveInterval 60\nHost -oProxyCommand=id\n"
	if err := os.WriteFile(filepath.Join(homeDir, ".ssh", "config"), []byte(syntheticCfg), 0o600); err != nil {
		t.Fatal(err)
	}

	srv, err := New(Config{
		Host:        "127.0.0.1",
		Port:        0,
		AllowRemote: true,
		CWD:         t.TempDir(),
		HomeDir:     homeDir,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	h := srv.Handler()
	baseURL := "http://127.0.0.1:8080"

	// 1. GET /api/p4/ssh/targets reads ONLY synthetic HomeDir and drops wildcards & leading-dash aliases.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/p4/ssh/targets", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/p4/ssh/targets = %d body=%s", rec.Code, rec.Body.String())
	}
	var targetsResp struct {
		Plugin        string   `json:"plugin"`
		HomeSandboxed bool     `json:"homeSandboxed"`
		Aliases       []string `json:"aliases"`
		Targets       []struct {
			Alias string   `json:"alias"`
			Argv  []string `json:"argv"`
		} `json:"targets"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &targetsResp); err != nil {
		t.Fatalf("unmarshal ssh targets: %v", err)
	}
	if targetsResp.Plugin != "pi.ssh" || !targetsResp.HomeSandboxed || len(targetsResp.Aliases) != 2 || len(targetsResp.Targets) != 2 {
		t.Fatalf("unexpected ssh targets: %+v", targetsResp)
	}
	// Verify `--` precedes host in generated argv.
	foundSep := false
	for i, arg := range targetsResp.Targets[0].Argv {
		if arg == "--" && i+1 < len(targetsResp.Targets[0].Argv) && targetsResp.Targets[0].Argv[i+1] == "devbox" {
			foundSep = true
		}
	}
	if !foundSep {
		t.Fatalf("expected `-- devbox` in ssh argv, got %v", targetsResp.Targets[0].Argv)
	}

	// 2. POST /api/p4/ssh/parse-config happy path with safe config, host, and identityFile.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, postLoopbackJSON(baseURL, "/api/p4/ssh/parse-config", map[string]any{
		"config":       "Host prod-web\n  Port 2222\n",
		"host":         "prod-web.example.com",
		"user":         "ops",
		"port":         2222,
		"identityFile": "keys/id_ed25519",
	}, baseURL))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/p4/ssh/parse-config = %d body=%s", rec.Code, rec.Body.String())
	}
	var parseResp struct {
		Aliases []string `json:"aliases"`
		Argv    []string `json:"argv"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &parseResp); err != nil {
		t.Fatalf("unmarshal parse-config: %v", err)
	}
	foundIdentity := false
	foundIdentitiesOnly := false
	for i := 0; i+1 < len(parseResp.Argv); i++ {
		if parseResp.Argv[i] == "-o" && parseResp.Argv[i+1] == `IdentityFile="keys/id_ed25519"` {
			foundIdentity = true
		}
		if parseResp.Argv[i] == "-o" && parseResp.Argv[i+1] == "IdentitiesOnly=yes" {
			foundIdentitiesOnly = true
		}
	}
	if !foundIdentity || !foundIdentitiesOnly {
		t.Fatalf("expected -o IdentityFile=\"keys/id_ed25519\" and -o IdentitiesOnly=yes in argv, got %v", parseResp.Argv)
	}

	// 3. Reject leading `-`, ProxyCommand, LocalCommand, PermitLocalCommand, and bad identity file.
	badPayloads := []map[string]any{
		{"host": "-oProxyCommand=sh -c id"},
		{"host": "good.host", "user": "-oProxyCommand=id"},
		{"config": "Host evil\n  ProxyCommand sh -c id\n"},
		{"config": "Host evil\n  LocalCommand touch /tmp/pwn\n"},
		{"config": "Host evil\n  PermitLocalCommand yes\n"},
		{"host": "good.host", "identityFile": "-badkey"},
	}
	for i, payload := range badPayloads {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, postLoopbackJSON(baseURL, "/api/p4/ssh/parse-config", payload, baseURL))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("bad SSH payload #%d (%v) = %d, want 400 (body=%s)", i, payload, rec.Code, rec.Body.String())
		}
	}

	// 4. Foreign Origin rejected with 403.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, postLoopbackJSON(baseURL, "/api/p4/ssh/parse-config", map[string]any{
		"config": "Host safe\n",
	}, "https://evil.example"))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("foreign Origin POST /api/p4/ssh/parse-config = %d, want 403", rec.Code)
	}
}

func TestSlice7PromptContextAndTemplateFillContainment(t *testing.T) {
	workDir := t.TempDir()
	outsideDir := t.TempDir()

	if err := os.WriteFile(filepath.Join(workDir, "AGENTS.md"), []byte("Follow workspace rules.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(workDir, ".pi", "prompts"), 0o755); err != nil {
		t.Fatal(err)
	}
	tmpl := "---\ndescription: Review helper\nargument-hint: <file>\n---\nPlease inspect $1 carefully.\n"
	if err := os.WriteFile(filepath.Join(workDir, ".pi", "prompts", "review.md"), []byte(tmpl), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(workDir, ".pi", "skills", "demo"), 0o755); err != nil {
		t.Fatal(err)
	}
	skillDoc := "---\nname: demo\ndescription: Demo skill\n---\nInstructions.\n"
	if err := os.WriteFile(filepath.Join(workDir, ".pi", "skills", "demo", "SKILL.md"), []byte(skillDoc), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(workDir, ".pig", "skills", "own"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, ".pig", "skills", "own", "SKILL.md"), []byte(strings.ReplaceAll(skillDoc, "demo", "own")), 0o644); err != nil {
		t.Fatal(err)
	}
	outsideFile := filepath.Join(outsideDir, "secret.md")
	if err := os.WriteFile(outsideFile, []byte("OUTSIDE-PROMPT-SECRET\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if goruntime.GOOS != "windows" {
		_ = os.Symlink(outsideFile, filepath.Join(workDir, ".pi", "prompts", "escape.md"))
	}

	srv, err := New(Config{
		Host:        "127.0.0.1",
		Port:        0,
		AllowRemote: true,
		CWD:         workDir,
		HomeDir:     workDir,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	h := srv.Handler()
	baseURL := "http://127.0.0.1:8080"

	// 0. A folder that is not trusted keeps its skills and templates, and says so: the agent does not load them either.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/p4/prompt/context", nil))
	var held struct {
		AgentsFiles, Skills, Templates []any
		Untrusted                      struct{ Skills, Templates []string }
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &held); err != nil {
		t.Fatal(err)
	}
	if len(held.AgentsFiles) != 1 || len(held.Skills)+len(held.Templates) != 0 ||
		!slices.Equal(held.Untrusted.Skills, []string{".pig/skills/own/SKILL.md", ".pi/skills/demo/SKILL.md"}) || !slices.Equal(held.Untrusted.Templates, []string{".pi/prompts/review.md"}) {
		t.Fatalf("a folder that is not trusted offers %s", rec.Body)
	}
	trustFolder(t, srv, workDir)

	// 1. GET /api/p4/prompt/context discovers AGENTS.md, skills, and templates inside workspace.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/p4/prompt/context", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/p4/prompt/context = %d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "AGENTS.md") || !strings.Contains(rec.Body.String(), "review") || !strings.Contains(rec.Body.String(), "demo") {
		t.Fatalf("expected AGENTS.md, review template, and demo skill, got %s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "OUTSIDE-PROMPT-SECRET") {
		t.Fatalf("prompt context leaked outside file: %s", rec.Body.String())
	}

	// 2. Traversal on GET /api/p4/prompt/context rejected with 403.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/p4/prompt/context?dir=../../etc", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("GET /api/p4/prompt/context traversal = %d, want 403", rec.Code)
	}

	// 3. POST /api/p4/prompt/template-fill fills workspace template cleanly.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, postLoopbackJSON(baseURL, "/api/p4/prompt/template-fill", map[string]any{
		"template": ".pi/prompts/review.md",
		"args":     "main.go",
	}, baseURL))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/p4/prompt/template-fill = %d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Please inspect main.go carefully.") {
		t.Fatalf("unexpected template fill result: %s", rec.Body.String())
	}

	// 4. Traversal, absolute path, and symlink escape on template-fill rejected with 403.
	for _, bad := range []string{"../secret.md", "/etc/passwd", ".git/config"} {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, postLoopbackJSON(baseURL, "/api/p4/prompt/template-fill", map[string]any{
			"template": bad,
		}, baseURL))
		if rec.Code != http.StatusForbidden {
			t.Fatalf("bad template %q = %d, want 403 (body=%s)", bad, rec.Code, rec.Body.String())
		}
	}
	if goruntime.GOOS != "windows" {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, postLoopbackJSON(baseURL, "/api/p4/prompt/template-fill", map[string]any{
			"template": ".pi/prompts/escape.md",
		}, baseURL))
		if rec.Code != http.StatusForbidden || strings.Contains(rec.Body.String(), "OUTSIDE-PROMPT-SECRET") {
			t.Fatalf("symlink escape template must be 403 without leak, got %d body=%s", rec.Code, rec.Body.String())
		}
	}

	// 5. Foreign Origin -> 403.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, postLoopbackJSON(baseURL, "/api/p4/prompt/template-fill", map[string]any{
		"body": "Hello $1",
		"args": "world",
	}, "https://evil.example"))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("foreign Origin template-fill = %d, want 403", rec.Code)
	}
}

func TestSlice7TerminalsCodingControlChromeAuthTranscript(t *testing.T) {
	srv, err := New(Config{
		Host:        "127.0.0.1",
		Port:        0,
		AllowRemote: true,
		CWD:         t.TempDir(),
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	h := srv.Handler()
	baseURL := "http://127.0.0.1:8080"

	// 1. Server-side libghostty-vt state & palette.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/p4/terminals/state?scheme=dark&sample=hello-vt", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/p4/terminals/state = %d body=%s", rec.Code, rec.Body.String())
	}
	var termState struct {
		Engine   string `json:"engine"`
		WasmUsed bool   `json:"wasmUsed"`
		Text     string `json:"text"`
		Palette  struct {
			Scheme    string `json:"scheme"`
			AnsiCount int    `json:"ansiCount"`
		} `json:"palette"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &termState); err != nil {
		t.Fatalf("unmarshal terminals state: %v", err)
	}
	if termState.Engine != "libghostty-vt" || !termState.WasmUsed || !strings.Contains(termState.Text, "hello-vt") || termState.Palette.AnsiCount != 16 {
		t.Fatalf("unexpected terminals state: %+v", termState)
	}

	// 2. Terminal key & paste encoding + foreign Origin refusal.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, postLoopbackJSON(baseURL, "/api/p4/terminals/keys", map[string]any{
		"keys":  []string{"C-c", "Enter", "Up"},
		"paste": "ls -la",
	}, baseURL))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/p4/terminals/keys = %d body=%s", rec.Code, rec.Body.String())
	}
	var keysResp struct {
		WasmUsed bool   `json:"wasmUsed"`
		PasteHex string `json:"pasteHex"`
		Keys     []struct {
			Name    string `json:"name"`
			Matched bool   `json:"matched"`
			Hex     string `json:"hex"`
		} `json:"keys"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &keysResp); err != nil {
		t.Fatalf("unmarshal terminals keys: %v", err)
	}
	if !keysResp.WasmUsed || len(keysResp.Keys) != 3 || !keysResp.Keys[0].Matched || keysResp.Keys[0].Hex != "03" || keysResp.PasteHex == "" {
		t.Fatalf("unexpected terminals keys response: %+v", keysResp)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, postLoopbackJSON(baseURL, "/api/p4/terminals/keys", map[string]any{"keys": []string{"Enter"}}, "https://evil.example"))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("foreign Origin POST /api/p4/terminals/keys = %d, want 403", rec.Code)
	}

	// 3. GET /api/p4/coding/layout
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/p4/coding/layout?panes=transcript,terminal,files", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"codingPlugin":"pi.coding"`) || !strings.Contains(rec.Body.String(), `"layoutPlugin":"pi.layout"`) {
		t.Fatalf("GET /api/p4/coding/layout = %d body=%s", rec.Code, rec.Body.String())
	}

	// 4. GET /api/p4/control/tools
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/p4/control/tools", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"plugin":"p4.control"`) {
		t.Fatalf("GET /api/p4/control/tools = %d body=%s", rec.Code, rec.Body.String())
	}

	// 5. GET /api/p4/chrome/state (AudienceSignedIn)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/p4/chrome/state", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"plugin":"pi.chrome"`) || !strings.Contains(rec.Body.String(), `"homePlugin":"pi.home"`) {
		t.Fatalf("GET /api/p4/chrome/state = %d body=%s", rec.Code, rec.Body.String())
	}

	// 6. GET /api/p4/auth/texts (AudienceSignedIn)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/p4/auth/texts?text=server+returned+HTTP+502+internal+stack&kind=public", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"plugin":"pi.auth"`) || strings.Contains(rec.Body.String(), "internal stack") {
		t.Fatalf("GET /api/p4/auth/texts = %d body=%s", rec.Code, rec.Body.String())
	}

	// 7. GET /api/p4/transcript/summary (AudienceOwner)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/p4/transcript/summary?detail=4", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"plugin":"pi.transcript"`) || !strings.Contains(rec.Body.String(), `"detail":4`) {
		t.Fatalf("GET /api/p4/transcript/summary = %d body=%s", rec.Code, rec.Body.String())
	}

	// 8. Remote unauthenticated requests rejected with 401 across all 13 Slice 7 routes.
	routes := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/p4/mcp/status"},
		{http.MethodPost, "/api/p4/mcp/command-line"},
		{http.MethodGet, "/api/p4/ssh/targets"},
		{http.MethodPost, "/api/p4/ssh/parse-config"},
		{http.MethodGet, "/api/p4/prompt/context"},
		{http.MethodPost, "/api/p4/prompt/template-fill"},
		{http.MethodGet, "/api/p4/terminals/state"},
		{http.MethodPost, "/api/p4/terminals/keys"},
		{http.MethodGet, "/api/p4/coding/layout"},
		{http.MethodGet, "/api/p4/control/tools"},
		{http.MethodGet, "/api/p4/chrome/state"},
		{http.MethodGet, "/api/p4/auth/texts"},
		{http.MethodGet, "/api/p4/transcript/summary"},
	}
	for _, rt := range routes {
		rec = httptest.NewRecorder()
		req := httptest.NewRequest(rt.method, baseURL+rt.path, nil)
		req.RemoteAddr = "198.51.100.10:50000"
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("remote unauth %s %s = %d, want 401", rt.method, rt.path, rec.Code)
		}
	}
}
