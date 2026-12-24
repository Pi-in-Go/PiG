package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newSameOriginLoopbackRequest(method, target string, body io.Reader) *http.Request {
	req := newLoopbackRequest(method, target, body)
	req.Header.Set("Origin", "http://127.0.0.1:8799")
	return req
}

func newSSHAndPortsTestServer(t *testing.T) (*Server, string, string) {
	t.Helper()
	iso := t.TempDir()
	homeDir := filepath.Join(iso, "home")
	wsDir := filepath.Join(iso, "ws")
	if err := os.MkdirAll(homeDir, 0o755); err != nil {
		t.Fatalf("mkdir homeDir: %v", err)
	}
	if err := os.MkdirAll(wsDir, 0o755); err != nil {
		t.Fatalf("mkdir wsDir: %v", err)
	}
	srv, err := New(Config{
		Host:         "127.0.0.1",
		Port:         0,
		AllowRemote:  true,
		CWD:          wsDir,
		HomeDir:      homeDir,
		IsolatedRoot: iso,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	return srv, homeDir, wsDir
}

func TestSSHConfigHostsParserAndIsolation(t *testing.T) {
	srv, homeDir, _ := newSSHAndPortsTestServer(t)

	sshDir := filepath.Join(homeDir, ".ssh")
	if err := os.MkdirAll(sshDir, 0o700); err != nil {
		t.Fatalf("mkdir .ssh: %v", err)
	}
	privKeySentinel := "PRIVATE_KEY_MATERIAL_DO_NOT_LEAK_4D"
	if err := os.WriteFile(filepath.Join(sshDir, "id_ed25519"), []byte(privKeySentinel), 0o600); err != nil {
		t.Fatalf("write dummy key: %v", err)
	}
	cfgText := `
# Commented host should be ignored
Include ~/.ssh/conf.d/*

Host prod-web
  HostName 10.20.30.40
  User deploy
  Port 2222
  IdentityFile ~/.ssh/id_ed25519

Host staging-box alias-two
  HostName=staging.internal
  User=ops

Host *.wildcard.internal ?one !negated -badflag
  HostName 192.0.2.99
  User wilduser

Host *
  User fallbackuser
  Port 2200
`
	if err := os.WriteFile(filepath.Join(sshDir, "config"), []byte(cfgText), 0o600); err != nil {
		t.Fatalf("write ssh config: %v", err)
	}

	// Unauthenticated remote request must be rejected (401).
	remoteReq := httptest.NewRequest(http.MethodGet, "/api/ssh/config-hosts", nil)
	remoteReq.Host = "pig-roam.example.com"
	remoteReq.RemoteAddr = "203.0.113.10:12345"
	remoteRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(remoteRec, remoteReq)
	if remoteRec.Code != http.StatusUnauthorized {
		t.Fatalf("remote unauthenticated GET /api/ssh/config-hosts = %d, want 401", remoteRec.Code)
	}

	// Loopback owner request returns only literal hosts and strictly {alias, hostname, user, port}.
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/ssh/config-hosts", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/ssh/config-hosts = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	bodyStr := rec.Body.String()
	if strings.Contains(bodyStr, privKeySentinel) || strings.Contains(bodyStr, "id_ed25519") || strings.Contains(bodyStr, "identityFile") {
		t.Fatalf("SSH config response leaked private key info: %s", bodyStr)
	}

	var parsed struct {
		Hosts []map[string]any `json:"hosts"`
		Count int              `json:"count"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &parsed); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if parsed.Count != 3 || len(parsed.Hosts) != 3 {
		t.Fatalf("got %d hosts (%+v), want 3", len(parsed.Hosts), parsed.Hosts)
	}

	allowedKeys := map[string]bool{"alias": true, "hostname": true, "user": true, "port": true}
	for _, h := range parsed.Hosts {
		for k := range h {
			if !allowedKeys[k] {
				t.Fatalf("unexpected key %q in config-hosts item: %+v", k, h)
			}
		}
		alias, _ := h["alias"].(string)
		if strings.ContainsAny(alias, "*?!") || strings.HasPrefix(alias, "-") {
			t.Fatalf("wildcard/negated alias leaked: %q", alias)
		}
	}

	if parsed.Hosts[0]["alias"] != "prod-web" || parsed.Hosts[0]["hostname"] != "10.20.30.40" || parsed.Hosts[0]["user"] != "deploy" || parsed.Hosts[0]["port"] != float64(2222) {
		t.Fatalf("unexpected first host: %+v", parsed.Hosts[0])
	}
	if parsed.Hosts[1]["alias"] != "staging-box" || parsed.Hosts[1]["hostname"] != "staging.internal" || parsed.Hosts[1]["user"] != "ops" || parsed.Hosts[1]["port"] != float64(2200) {
		t.Fatalf("unexpected second host: %+v", parsed.Hosts[1])
	}
	if parsed.Hosts[2]["alias"] != "alias-two" {
		t.Fatalf("unexpected third host: %+v", parsed.Hosts[2])
	}
}

func TestSSHHostsCRUDValidationAndGuards(t *testing.T) {
	srv, _, _ := newSSHAndPortsTestServer(t)

	// Cross-origin POST refused (403).
	badOrigin := httptest.NewRequest(http.MethodPost, "/api/ssh/hosts", strings.NewReader(`{"hostname":"127.0.0.1","port":22}`))
	badOrigin.Host = "127.0.0.1:8080"
	badOrigin.RemoteAddr = "127.0.0.1:4567"
	badOrigin.Header.Set("Origin", "https://evil.example")
	badOrigin.Header.Set("Content-Type", "application/json")
	badOriginRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(badOriginRec, badOrigin)
	if badOriginRec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin POST /api/ssh/hosts = %d, want 403", badOriginRec.Code)
	}

	// Invalid payloads rejected (400).
	for _, payload := range []string{
		`{"hostname":""}`,
		`{"hostname":"-oProxyCommand=id"}`,
		`{"hostname":"bad host"}`,
		`{"hostname":"127.0.0.1;id"}`,
		`{"hostname":"127.0.0.1","port":70000}`,
		`{"hostname":"127.0.0.1","port":-1}`,
		`{"hostname":"127.0.0.1","user":"-bad"}`,
		`{"hostname":"127.0.0.1","alias":"bad alias"}`,
	} {
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, newSameOriginLoopbackRequest(http.MethodPost, "/api/ssh/hosts", strings.NewReader(payload)))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("POST /api/ssh/hosts with %s = %d, want 400 (body=%s)", payload, rec.Code, rec.Body.String())
		}
	}

	// Valid POST creates host atomically.
	createRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(createRec, newSameOriginLoopbackRequest(http.MethodPost, "/api/ssh/hosts", strings.NewReader(`{
		"alias":"dev-box",
		"hostname":"127.0.0.1",
		"user":"alice",
		"port":2222
	}`)))
	if createRec.Code != http.StatusCreated {
		t.Fatalf("POST /api/ssh/hosts = %d, want 201: %s", createRec.Code, createRec.Body.String())
	}
	var created struct {
		Host  SSHHostRecord   `json:"host"`
		Hosts []SSHHostRecord `json:"hosts"`
	}
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode create response: %v", err)
	}
	if created.Host.ID == "" || created.Host.Alias != "dev-box" || created.Host.Port != 2222 || len(created.Hosts) != 1 {
		t.Fatalf("unexpected created host: %+v", created)
	}

	// GET returns persisted host.
	listRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(listRec, newLoopbackRequest(http.MethodGet, "/api/ssh/hosts", nil))
	if listRec.Code != http.StatusOK || !strings.Contains(listRec.Body.String(), "dev-box") {
		t.Fatalf("GET /api/ssh/hosts = %d body=%s", listRec.Code, listRec.Body.String())
	}

	// DELETE removes host.
	delRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(delRec, newSameOriginLoopbackRequest(http.MethodDelete, "/api/ssh/hosts/"+created.Host.ID, nil))
	if delRec.Code != http.StatusOK {
		t.Fatalf("DELETE /api/ssh/hosts/%s = %d body=%s", created.Host.ID, delRec.Code, delRec.Body.String())
	}

	// Second DELETE returns 404.
	delMissing := httptest.NewRecorder()
	srv.Handler().ServeHTTP(delMissing, newSameOriginLoopbackRequest(http.MethodDelete, "/api/ssh/hosts/"+created.Host.ID, nil))
	if delMissing.Code != http.StatusNotFound {
		t.Fatalf("second DELETE /api/ssh/hosts = %d, want 404", delMissing.Code)
	}
}

func TestSSHTestBoundedTCPDialAndNoShellExec(t *testing.T) {
	// Ensure zero exec.Command usage in ssh_hosts.go.
	srcBytes, err := os.ReadFile("ssh_hosts.go")
	if err != nil {
		t.Fatalf("read ssh_hosts.go: %v", err)
	}
	if strings.Contains(string(srcBytes), "exec.Command") || strings.Contains(string(srcBytes), "os/exec") {
		t.Fatalf("ssh_hosts.go must never use os/exec or exec.Command")
	}

	srv, _, _ := newSSHAndPortsTestServer(t)

	// Start real loopback TCP listener to verify reachability without shelling out.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen loopback: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()

	body, _ := json.Marshal(map[string]any{"hostname": "127.0.0.1", "port": port})
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, newSameOriginLoopbackRequest(http.MethodPost, "/api/ssh/test", bytes.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/ssh/test = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var res struct {
		Reachable bool   `json:"reachable"`
		Host      string `json:"host"`
		Port      int    `json:"port"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("decode test response: %v", err)
	}
	if !res.Reachable || res.Host != "127.0.0.1" || res.Port != port {
		t.Fatalf("unexpected reachable result: %+v", res)
	}

	// Close listener and verify reachable=false.
	_ = ln.Close()
	recClosed := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recClosed, newSameOriginLoopbackRequest(http.MethodPost, "/api/ssh/test", bytes.NewReader(body)))
	if recClosed.Code != http.StatusOK {
		t.Fatalf("POST /api/ssh/test (closed) = %d, want 200: %s", recClosed.Code, recClosed.Body.String())
	}
	if err := json.Unmarshal(recClosed.Body.Bytes(), &res); err != nil {
		t.Fatalf("decode closed response: %v", err)
	}
	if res.Reachable {
		t.Fatalf("expected reachable=false after closing listener, got %+v", res)
	}

	// Command injection attempt rejected with 400.
	badRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(badRec, newSameOriginLoopbackRequest(http.MethodPost, "/api/ssh/test", strings.NewReader(`{"hostname":"127.0.0.1;whoami","port":22}`)))
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("injection payload POST /api/ssh/test = %d, want 400", badRec.Code)
	}
}
