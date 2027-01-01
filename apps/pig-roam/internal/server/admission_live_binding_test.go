package server

import (
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/transport"
)

// TestLiveAdmissionCallSitesEnforceModel exercises each live admission call-site
// class through the real HTTP server handlers with isolated fixtures:
//   - Class 1: HostGuard DNS-rebinding (shell_api.go)
//   - Class 2: RouteAudience remote auth + spoofed X-Forwarded-* (shell_api.go)
//   - Class 3: Remote terminal / shell / workspace folder opt-in (terminal.go, skin_extras.go, server.go, workspace_folders.go)
//   - Class 4: Owner link reveal loopback boundary (server.go)
func TestLiveAdmissionCallSitesEnforceModel(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	srv, err := New(Config{
		Host:                "127.0.0.1",
		Port:                0,
		CWD:                 dir,
		AllowRemote:         true,
		AllowRemoteTerminal: false,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}

	// Class 1: HostGuard refuses hostile Host from loopback peer even when AllowRemote=true.
	t.Run("HostGuard_LoopbackDNSRebindingRefused", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "http://evil.example.test/api/health", nil)
		req.RemoteAddr = "127.0.0.1:54321"
		req.Host = "evil.example.test"
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("loopback hostile Host = %d, want 403 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	// Class 2: RouteAudience refuses unauthenticated remote caller even with spoofed X-Forwarded-For: 127.0.0.1.
	t.Run("RouteAudience_RemoteSpoofedForwardedRefused", func(t *testing.T) {
		requireSignIn(t)
		req := httptest.NewRequest(http.MethodGet, "http://example.test/api/fleet", nil)
		req.RemoteAddr = "203.0.113.10:54321"
		req.Host = "example.test"
		req.Header.Set("X-Forwarded-For", "127.0.0.1")
		req.Header.Set("Forwarded", "for=127.0.0.1")
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("unauthenticated remote /api/fleet with spoofed X-Forwarded-For = %d, want 401 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	// Class 3a: Terminal opt-in refuses remote caller when AllowRemoteTerminal=false.
	t.Run("Terminal_RemoteRefusedWithoutOptIn", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "http://example.test/api/terminals", nil)
		req.RemoteAddr = "203.0.113.10:54321"
		req.Host = "example.test"
		req.Header.Set("X-Forwarded-For", "127.0.0.1")
		rec := httptest.NewRecorder()
		if srv.requireTerminalLoopbackOrOptIn(rec, req) {
			t.Fatalf("expected requireTerminalLoopbackOrOptIn to refuse remote caller without --allow-remote-terminal")
		}
		if rec.Code != http.StatusForbidden {
			t.Fatalf("terminal remote refusal status = %d, want 403", rec.Code)
		}
	})

	// Class 3b: Remote privilege opt-in (shell / file mutation) refuses remote caller when AllowRemoteTerminal=false.
	t.Run("RemotePrivilege_RefusedWithoutOptIn", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "http://example.test/api/workspace/files/create", nil)
		req.RemoteAddr = "203.0.113.10:54321"
		req.Host = "example.test"
		req.Header.Set("X-Forwarded-For", "127.0.0.1")
		rec := httptest.NewRecorder()
		if srv.requireRemoteTerminalOptIn(rec, req, "file mutations") {
			t.Fatalf("expected requireRemoteTerminalOptIn to refuse remote caller without --allow-remote-terminal")
		}
		if rec.Code != http.StatusForbidden {
			t.Fatalf("remote privilege refusal status = %d, want 403", rec.Code)
		}
	})

	// Class 3c: WorkspaceFolder refuses remote caller selecting folder outside opened workspaces.
	t.Run("WorkspaceFolder_RemoteOutsideOpenedRefused", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "http://example.test/api/workspace/select", strings.NewReader(`{"path":"`+filepath.ToSlash(outside)+`"}`))
		req.RemoteAddr = "203.0.113.10:54321"
		req.Host = "example.test"
		req.Header.Set("X-Forwarded-For", "127.0.0.1")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		srv.handleWorkspaceSelect(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("remote workspace select outside opened = %d, want 403 (body=%s)", rec.Code, rec.Body.String())
		}
		if !srv.mayUseFolder(req, resolvedFolder(dir)) {
			t.Fatalf("expected remote mayUseFolder to allow opened workspace dir %s", dir)
		}
		if srv.mayUseFolder(req, resolvedFolder(outside)) {
			t.Fatalf("expected remote mayUseFolder to refuse outside dir %s", outside)
		}
	})

	// Class 4: OwnerLink reveal reports remote-owner and hasOwnerLink=false for remote peer.
	t.Run("RevealOwnerLink_RemoteCannotReveal", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "http://example.test/api/signin", nil)
		req.RemoteAddr = "203.0.113.10:54321"
		req.Host = "example.test"
		req.Header.Set("X-Forwarded-For", "127.0.0.1")
		rec := httptest.NewRecorder()
		srv.handleSignIn(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("/api/signin = %d, want 200", rec.Code)
		}
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("unmarshal /api/signin: %v", err)
		}
		if body["authMode"] != "remote-owner" {
			t.Fatalf("authMode = %v, want remote-owner", body["authMode"])
		}
		if body["hasOwnerLink"] != false {
			t.Fatalf("hasOwnerLink = %v, want false for remote peer", body["hasOwnerLink"])
		}
	})
}

// TestLiveAdmissionLoopbackBridgeOriginAndWorkspaceNavigation verifies through the
// production LoopbackBridge and Server.Handler() with isolated synthetic fixtures that:
//   - Requests carrying a verified transport identity are classified as remote even over local TCP.
//   - Valid same-origin workspace navigation from a configured browser origin succeeds through Forward + Middleware.
//   - Cross-origin requests and client-supplied forwarding headers are refused.
//   - Local-only loopback behavior and host/audience checks are retained.
func TestLiveAdmissionLoopbackBridgeOriginAndWorkspaceNavigation(t *testing.T) {
	ts, srv, workDir, _ := setupSkinExtrasTestServer(t, false)
	requireSignIn(t)

	rt := srv.cfg.Runtime
	if err := rt.SetListening(ts.Listener.Addr().(*net.TCPAddr), ts.URL); err != nil {
		t.Fatalf("rt.SetListening: %v", err)
	}
	link, err := rt.NewOwnerLink()
	if err != nil {
		t.Fatalf("rt.NewOwnerLink: %v", err)
	}
	_, secret, ok := strings.Cut(link, "#")
	if !ok || secret == "" {
		t.Fatalf("unexpected owner link format: %q", link)
	}
	code, signInBody := call(t, ts, http.MethodPost, "/_pig-roam/sign-in/owner/", "", `{"token":"`+secret+`"}`)
	ownerToken, _ := signInBody["token"].(string)
	if code != http.StatusOK || ownerToken == "" {
		t.Fatalf("redeem owner link = %d %v", code, signInBody)
	}

	subDir := filepath.Join(workDir, "nested-workspace")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatalf("mkdir subDir: %v", err)
	}
	outsideDir := t.TempDir()

	const browserHost = "roam.studio.internal"
	const browserOrigin = "https://" + browserHost
	srv.transportBridge.SetAllowedHosts([]string{browserHost})

	bridgeID := transport.VerifiedIdentity{
		Provider: "iroh",
		Subject:  "synthetic-peer-1",
		RoleHint: "owner",
		Origin:   browserOrigin,
	}

	forwardViaBridge := func(method, path, origin, token string, payload any, extraHeaders map[string]string) *httptest.ResponseRecorder {
		t.Helper()
		var body *bytes.Reader
		if payload != nil {
			raw, err := json.Marshal(payload)
			if err != nil {
				t.Fatalf("marshal payload: %v", err)
			}
			body = bytes.NewReader(raw)
		} else {
			body = bytes.NewReader(nil)
		}
		req := httptest.NewRequest(method, browserOrigin+path, body)
		req.Host = browserHost
		req.RemoteAddr = "127.0.0.1:54321"
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		for k, v := range extraHeaders {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		srv.transportBridge.Forward(rec, req, bridgeID)
		return rec
	}

	t.Run("BridgedLocalTCP_UnauthenticatedRefusedByAudience", func(t *testing.T) {
		rec := forwardViaBridge(http.MethodGet, "/api/workspace/files", browserOrigin, "", nil, nil)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("unauthenticated bridged local TCP /api/workspace/files = %d, want 401 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("BridgedLocalTCP_PositiveSameOriginWorkspaceNavigation", func(t *testing.T) {
		recList := forwardViaBridge(http.MethodGet, "/api/workspace/files", browserOrigin, ownerToken, nil, nil)
		if recList.Code != http.StatusOK {
			t.Fatalf("bridged same-origin GET /api/workspace/files = %d, want 200 (body=%s)", recList.Code, recList.Body.String())
		}

		recSelect := forwardViaBridge(http.MethodPost, "/api/workspace/select", browserOrigin, ownerToken, map[string]string{"path": subDir}, nil)
		if recSelect.Code != http.StatusOK {
			t.Fatalf("bridged same-origin POST /api/workspace/select inside workspace = %d, want 200 (body=%s)", recSelect.Code, recSelect.Body.String())
		}
		var resp map[string]any
		if err := json.Unmarshal(recSelect.Body.Bytes(), &resp); err != nil {
			t.Fatalf("unmarshal select response: %v", err)
		}
		if gotCWD, _ := resp["cwd"].(string); resolvedFolder(gotCWD) != resolvedFolder(subDir) {
			t.Fatalf("selected cwd = %q, want %q", gotCWD, subDir)
		}
	})

	t.Run("BridgedLocalTCP_StrictMutationAndDeleteHeadersUseVerifiedOrigin", func(t *testing.T) {
		recEvilCreate := forwardViaBridge(http.MethodPost, "/api/ssh/hosts", "https://evil.example", ownerToken, map[string]any{
			"alias":    "evil-box",
			"hostname": "evil-box.internal",
		}, nil)
		if recEvilCreate.Code != http.StatusForbidden {
			t.Fatalf("bridged cross-origin POST /api/ssh/hosts = %d, want 403 (body=%s)", recEvilCreate.Code, recEvilCreate.Body.String())
		}

		recCreate := forwardViaBridge(http.MethodPost, "/api/ssh/hosts", browserOrigin, ownerToken, map[string]any{
			"alias":    "studio-box",
			"hostname": "studio-box.internal",
		}, nil)
		if recCreate.Code != http.StatusCreated {
			t.Fatalf("bridged same-origin POST /api/ssh/hosts = %d, want 201 (body=%s)", recCreate.Code, recCreate.Body.String())
		}
		var created struct {
			Host struct {
				ID string `json:"id"`
			} `json:"host"`
		}
		if err := json.Unmarshal(recCreate.Body.Bytes(), &created); err != nil || created.Host.ID == "" {
			t.Fatalf("unmarshal created ssh host: err=%v body=%s", err, recCreate.Body.String())
		}

		recEvilDel := forwardViaBridge(http.MethodDelete, "/api/ssh/hosts/"+created.Host.ID, "https://evil.example", ownerToken, nil, nil)
		if recEvilDel.Code != http.StatusForbidden {
			t.Fatalf("bridged cross-origin DELETE /api/ssh/hosts = %d, want 403 (body=%s)", recEvilDel.Code, recEvilDel.Body.String())
		}

		recDel := forwardViaBridge(http.MethodDelete, "/api/ssh/hosts/"+created.Host.ID, browserOrigin, ownerToken, nil, nil)
		if recDel.Code != http.StatusOK {
			t.Fatalf("bridged same-origin DELETE /api/ssh/hosts = %d, want 200 (body=%s)", recDel.Code, recDel.Body.String())
		}
	})

	t.Run("BridgedLocalTCP_ChordProxyRewritesVerifiedOrigin", func(t *testing.T) {
		proxy, targetStr := srv.getChordProxy()
		if proxy == nil || targetStr == "" {
			t.Fatalf("expected active chord proxy")
		}
		var rewrittenOrigin string
		var probeBridge *transport.LoopbackBridge
		inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			out := r.Clone(r.Context())
			out.Header = r.Header.Clone()
			proxy.Rewrite(&httputil.ProxyRequest{In: r, Out: out})
			rewrittenOrigin = out.Header.Get("Origin")
			w.WriteHeader(http.StatusNoContent)
		})
		var err error
		probeBridge, err = transport.NewLoopbackBridge(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			probeBridge.Middleware(inner).ServeHTTP(w, r)
		}), browserHost)
		if err != nil {
			t.Fatalf("NewLoopbackBridge: %v", err)
		}

		reqOK := httptest.NewRequest(http.MethodGet, browserOrigin+"/_chord/web/", nil)
		reqOK.Host = browserHost
		reqOK.Header.Set("Origin", browserOrigin)
		recOK := httptest.NewRecorder()
		probeBridge.Forward(recOK, reqOK, bridgeID)
		if recOK.Code != http.StatusNoContent || rewrittenOrigin != targetStr {
			t.Fatalf("bridged same-origin chord proxy rewrite = (%d, %q), want (204, %q)", recOK.Code, rewrittenOrigin, targetStr)
		}

		rewrittenOrigin = ""
		reqEvil := httptest.NewRequest(http.MethodGet, browserOrigin+"/_chord/web/", nil)
		reqEvil.Host = browserHost
		reqEvil.Header.Set("Origin", "https://evil.example")
		recEvil := httptest.NewRecorder()
		probeBridge.Forward(recEvil, reqEvil, bridgeID)
		if recEvil.Code != http.StatusNoContent || rewrittenOrigin != "" {
			t.Fatalf("bridged cross-origin chord proxy rewrite = (%d, %q), want (204, empty)", recEvil.Code, rewrittenOrigin)
		}
	})

	t.Run("BridgedLocalTCP_TreatedAsRemoteForWorkspaceAndTerminalAndOwnerLink", func(t *testing.T) {
		recOutside := forwardViaBridge(http.MethodPost, "/api/workspace/select", browserOrigin, ownerToken, map[string]string{"path": outsideDir}, nil)
		if recOutside.Code != http.StatusForbidden {
			t.Fatalf("bridged local TCP POST /api/workspace/select outside workspace = %d, want 403 (body=%s)", recOutside.Code, recOutside.Body.String())
		}

		recTerm := forwardViaBridge(http.MethodGet, "/api/terminals", browserOrigin, ownerToken, nil, nil)
		if recTerm.Code != http.StatusForbidden {
			t.Fatalf("bridged local TCP GET /api/terminals without opt-in = %d, want 403 (body=%s)", recTerm.Code, recTerm.Body.String())
		}

		recSignIn := forwardViaBridge(http.MethodGet, "/api/signin?reveal=1", browserOrigin, ownerToken, nil, nil)
		if recSignIn.Code != http.StatusOK {
			t.Fatalf("bridged local TCP GET /api/signin = %d, want 200 (body=%s)", recSignIn.Code, recSignIn.Body.String())
		}
		var body map[string]any
		if err := json.Unmarshal(recSignIn.Body.Bytes(), &body); err != nil {
			t.Fatalf("unmarshal /api/signin: %v", err)
		}
		if body["authMode"] != "remote-owner" || body["hasOwnerLink"] != false {
			t.Fatalf("bridged local TCP /api/signin = %v, want authMode=remote-owner hasOwnerLink=false", body)
		}
	})

	t.Run("CrossOriginAndSpoofedForwardingHeadersRefused", func(t *testing.T) {
		recEvil := forwardViaBridge(http.MethodPost, "/api/workspace/select", "https://evil.example", ownerToken, map[string]string{"path": subDir}, map[string]string{
			"X-Forwarded-Host": "evil.example",
		})
		if recEvil.Code != http.StatusForbidden {
			t.Fatalf("bridged cross-origin POST /api/workspace/select = %d, want 403 (body=%s)", recEvil.Code, recEvil.Body.String())
		}

		recLoopbackOrig := forwardViaBridge(http.MethodPost, "/api/workspace/select", "http://127.0.0.1", ownerToken, map[string]string{"path": subDir}, nil)
		if recLoopbackOrig.Code != http.StatusForbidden {
			t.Fatalf("bridged mismatched loopback Origin = %d, want 403 (body=%s)", recLoopbackOrig.Code, recLoopbackOrig.Body.String())
		}

		// Unbridged local loopback request cannot trust spoofed X-Forwarded-Host to satisfy Origin.
		rawBody, _ := json.Marshal(map[string]string{"path": subDir})
		req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/workspace/select", bytes.NewReader(rawBody))
		if err != nil {
			t.Fatalf("new request: %v", err)
		}
		req.Header.Set("Origin", browserOrigin)
		req.Header.Set("X-Forwarded-Host", browserHost)
		req.Header.Set("Forwarded", "host="+browserHost)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+ownerToken)
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatalf("unbridged spoofed forwarding request: %v", err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("unbridged spoofed X-Forwarded-Host with remote Origin = %d, want 403", resp.StatusCode)
		}
	})

	t.Run("LocalLoopbackBehaviorAndHostGuardRetained", func(t *testing.T) {
		rawBody, _ := json.Marshal(map[string]string{"path": outsideDir})
		code, respBody := call(t, ts, http.MethodPost, "/api/workspace/select", ownerToken, string(rawBody))
		if code != http.StatusOK {
			t.Fatalf("local loopback owner POST /api/workspace/select outside workspace = %d, want 200 (%v)", code, respBody)
		}

		hostReq := httptest.NewRequest(http.MethodGet, "http://evil.example.test/api/health", nil)
		hostReq.RemoteAddr = "127.0.0.1:54321"
		hostReq.Host = "evil.example.test"
		hostRec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(hostRec, hostReq)
		if hostRec.Code != http.StatusForbidden {
			t.Fatalf("local loopback hostile Host = %d, want 403 (body=%s)", hostRec.Code, hostRec.Body.String())
		}
	})
}
