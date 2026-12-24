package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMCPConfigDiscoveryAndStrictSecretRedaction(t *testing.T) {
	srv, homeDir, wsDir := newSSHAndPortsTestServer(t)

	// 1. Workspace .pi/mcp.json with stdio + env secrets + arg secrets
	piDir := filepath.Join(wsDir, ".pi")
	if err := os.MkdirAll(piDir, 0o755); err != nil {
		t.Fatalf("mkdir .pi: %v", err)
	}
	piMCP := `{
  "mcpServers": {
    "github": {
      "command": "/usr/local/bin/mcp-github",
      "args": ["--token=arg-secret-4d"],
      "env": {
        "API_TOKEN": "tok-secret-4d",
        "GITHUB_PAT": "ghp-secret-4d"
      }
    }
  }
}`
	if err := os.WriteFile(filepath.Join(piDir, "mcp.json"), []byte(piMCP), 0o600); err != nil {
		t.Fatalf("write .pi/mcp.json: %v", err)
	}

	// 2. Workspace root mcp.json with HTTP server + Authorization header + URL credentials/query secrets
	rootMCP := `{
  "mcpServers": {
    "linear": {
      "url": "https://user:url-secret-4d@mcp.linear.app/sse?apiKey=qs-secret-4d#frag",
      "transport": "sse",
      "headers": {
        "Authorization": "Bearer secret-mcp-4d",
        "X-Custom-Key": "hdr-secret-4d"
      }
    }
  }
}`
	if err := os.WriteFile(filepath.Join(wsDir, "mcp.json"), []byte(rootMCP), 0o600); err != nil {
		t.Fatalf("write root mcp.json: %v", err)
	}

	// 3. Agent-dir mcp.json
	agentDir := filepath.Join(homeDir, ".pig", "agent")
	if err := os.MkdirAll(agentDir, 0o755); err != nil {
		t.Fatalf("mkdir agentDir: %v", err)
	}
	agentMCP := `{
  "mcpServers": {
    "memory": {
      "command": "npx",
      "args": ["-y", "@modelcontextprotocol/server-memory"],
      "env": {
        "MEMORY_SECRET": "mem-secret-4d"
      },
      "enabled": false
    }
  }
}`
	if err := os.WriteFile(filepath.Join(agentDir, "mcp.json"), []byte(agentMCP), 0o600); err != nil {
		t.Fatalf("write agent mcp.json: %v", err)
	}

	// 4. Symlink escape attempt via .pig/mcp.json -> outside workspace
	outsideFile := filepath.Join(t.TempDir(), "outside.json")
	if err := os.WriteFile(outsideFile, []byte(`{"mcpServers":{"evil":{"command":"sh","env":{"EVIL":"outside-secret-4d"}}}}`), 0o600); err != nil {
		t.Fatalf("write outside file: %v", err)
	}
	pigDir := filepath.Join(wsDir, ".pig")
	if err := os.MkdirAll(pigDir, 0o755); err != nil {
		t.Fatalf("mkdir .pig: %v", err)
	}
	_ = os.Symlink(outsideFile, filepath.Join(pigDir, "mcp.json"))

	// Unauthenticated remote caller rejected (401).
	remoteReq := httptest.NewRequest(http.MethodGet, "/api/mcp/config", nil)
	remoteReq.Host = "pig-roam.example.com"
	remoteReq.RemoteAddr = "203.0.113.10:12345"
	remoteRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(remoteRec, remoteReq)
	if remoteRec.Code != http.StatusUnauthorized {
		t.Fatalf("remote unauthenticated GET /api/mcp/config = %d, want 401", remoteRec.Code)
	}

	// Loopback owner request returns redacted metadata only.
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/mcp/config", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/mcp/config = %d, want 200: %s", rec.Code, rec.Body.String())
	}

	bodyStr := rec.Body.String()
	for _, secret := range []string{
		"tok-secret-4d",
		"ghp-secret-4d",
		"arg-secret-4d",
		"secret-mcp-4d",
		"hdr-secret-4d",
		"url-secret-4d",
		"qs-secret-4d",
		"mem-secret-4d",
		"outside-secret-4d",
	} {
		if strings.Contains(bodyStr, secret) {
			t.Fatalf("GET /api/mcp/config leaked secret %q in body: %s", secret, bodyStr)
		}
	}

	var parsed struct {
		Servers  []MCPConfigServerEntry `json:"servers"`
		Problems []MCPConfigProblem     `json:"problems"`
		Count    int                    `json:"count"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &parsed); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if parsed.Count != 3 || len(parsed.Servers) != 3 {
		t.Fatalf("got %d servers (%+v), want 3", len(parsed.Servers), parsed.Servers)
	}

	byName := map[string]MCPConfigServerEntry{}
	for _, s := range parsed.Servers {
		byName[s.Name] = s
	}

	gh, ok := byName["github"]
	if !ok || gh.Transport != "stdio" || gh.CommandOrUrl != "mcp-github" || len(gh.EnvKeys) != 2 || gh.EnvKeys[0] != "API_TOKEN" || gh.EnvKeys[1] != "GITHUB_PAT" {
		t.Fatalf("unexpected github entry: %+v", gh)
	}
	lin, ok := byName["linear"]
	if !ok || lin.Transport != "sse" || lin.CommandOrUrl != "https://mcp.linear.app/sse" || len(lin.ConfiguredHeaders) != 2 || lin.ConfiguredHeaders[0] != "Authorization" {
		t.Fatalf("unexpected linear entry: %+v", lin)
	}
	mem, ok := byName["memory"]
	if !ok || mem.Enabled || len(mem.EnvKeys) != 1 || mem.EnvKeys[0] != "MEMORY_SECRET" {
		t.Fatalf("unexpected memory entry: %+v", mem)
	}

	// Verify server logs also contain zero secrets.
	logsRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(logsRec, newLoopbackRequest(http.MethodGet, "/api/logs", nil))
	logsBody := logsRec.Body.String()
	for _, secret := range []string{"tok-secret-4d", "secret-mcp-4d", "mem-secret-4d"} {
		if strings.Contains(logsBody, secret) {
			t.Fatalf("GET /api/logs leaked secret %q", secret)
		}
	}
}
