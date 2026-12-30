package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
	"github.com/gorilla/websocket"
)

// TestTerminalGuardsCrossPlatform exercises terminal guards that do not require a PTY
// so they run identically on Linux, macOS, and Windows.
func TestTerminalGuardsCrossPlatform(t *testing.T) {
	isolatedRoot := t.TempDir()
	workDir := filepath.Join(isolatedRoot, "workspace")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatalf("mkdir workspace: %v", err)
	}

	srv, err := New(Config{
		Host:         "127.0.0.1",
		Port:         0,
		CWD:          workDir,
		IsolatedRoot: isolatedRoot,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}

	// 1. Cross-origin POST /api/terminals refused (403).
	rec := httptest.NewRecorder()
	req := newLoopbackRequest(http.MethodPost, "/api/terminals", strings.NewReader(`{}`))
	req.Header.Set("Origin", "https://evil.example")
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin POST /api/terminals = %d, want 403", rec.Code)
	}

	// 2. DNS rebinding Host on GET/POST /api/terminals and WS route refused (403).
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/terminals"},
		{http.MethodPost, "/api/terminals"},
		{http.MethodGet, "/api/terminals/term-1/ws?ticket=abc"},
	} {
		rec = httptest.NewRecorder()
		r := httptest.NewRequest(tc.method, tc.path, strings.NewReader(`{}`))
		r.Host = "evil.example:8799"
		r.RemoteAddr = "127.0.0.1:54321"
		r.Header.Set("Origin", "http://evil.example:8799")
		srv.Handler().ServeHTTP(rec, r)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("DNS rebinding %s %s = %d, want 403", tc.method, tc.path, rec.Code)
		}
	}

	// 3. Remote client refused (403, supported:false) when AllowRemoteTerminal is false, even if AllowRemote is true.
	remoteNoTerm, err := New(Config{
		Host:                "0.0.0.0",
		Port:                0,
		AllowRemote:         true,
		AllowRemoteTerminal: false,
		CWD:                 workDir,
		IsolatedRoot:        isolatedRoot,
	})
	if err != nil {
		t.Fatalf("server.New remoteNoTerm: %v", err)
	}
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/terminals"},
		{http.MethodPost, "/api/terminals"},
		{http.MethodDelete, "/api/terminals/term-1"},
		{http.MethodGet, "/api/terminals/term-1/ws?ticket=abc"},
	} {
		rec = httptest.NewRecorder()
		r := httptest.NewRequest(tc.method, tc.path, strings.NewReader(`{}`))
		r.Host = "pig-roam.internal:8799"
		r.RemoteAddr = "203.0.113.55:54321"
		remoteNoTerm.Handler().ServeHTTP(rec, r)
		// Unauthenticated remote callers now receive 401 before reaching /api/terminals (P1 remote GET auth).
		if rec.Code != http.StatusUnauthorized && rec.Code != http.StatusForbidden {
			t.Fatalf("remote without AllowRemoteTerminal %s %s = %d, want 401 or 403 body=%s", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}

	// 4. With AllowRemote=true and AllowRemoteTerminal=true, GET /api/terminals passes the loopback gate,
	//    while POST still enforces authentication (401 without credentials).
	remoteWithTerm, err := New(Config{
		Host:                "0.0.0.0",
		Port:                0,
		AllowRemote:         true,
		AllowRemoteTerminal: true,
		CWD:                 workDir,
		IsolatedRoot:        isolatedRoot,
	})
	if err != nil {
		t.Fatalf("server.New remoteWithTerm: %v", err)
	}
	rec = httptest.NewRecorder()
	rGet := httptest.NewRequest(http.MethodGet, "/api/terminals", nil)
	rGet.Host = "pig-roam.internal:8799"
	rGet.RemoteAddr = "203.0.113.55:54321"
	remoteWithTerm.Handler().ServeHTTP(rec, rGet)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("AllowRemoteTerminal unauthenticated GET /api/terminals = %d, want 401 body=%s", rec.Code, rec.Body.String())
	}
	rPost := httptest.NewRequest(http.MethodPost, "/api/terminals", strings.NewReader(`{}`))
	rPost.Host = "pig-roam.internal:8799"
	rPost.RemoteAddr = "203.0.113.55:54321"
	remoteWithTerm.Handler().ServeHTTP(rec, rPost)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("AllowRemoteTerminal unauthenticated POST /api/terminals = %d, want 401", rec.Code)
	}

	// 5. Platform behavior: Windows returns supported:false + 501; Unix rejects malformed JSON with 400.
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/terminals", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/terminals = %d body=%s", rec.Code, rec.Body.String())
	}
	if goruntime.GOOS == "windows" {
		if !strings.Contains(rec.Body.String(), `"supported":false`) {
			t.Fatalf("Windows GET /api/terminals expected supported:false, got %s", rec.Body.String())
		}
		rec = httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, newLoopbackRequest(http.MethodPost, "/api/terminals", strings.NewReader(`{}`)))
		if rec.Code != http.StatusNotImplemented {
			t.Fatalf("Windows POST /api/terminals = %d, want 501", rec.Code)
		}
		return
	}

	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, newLoopbackRequest(http.MethodPost, "/api/terminals", strings.NewReader(`{not-json`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("malformed JSON POST /api/terminals = %d, want 400 body=%s", rec.Code, rec.Body.String())
	}
}

// TestTerminalPTYLifecycle exercises Unix PTY spawning, WebSocket echo/resize/read-limit,
// ticket reaping on expiry, concurrency cap, and kill-on-close.
func TestTerminalPTYLifecycle(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("Unix PTY lifecycle test skipped on Windows (ConPTY not yet implemented)")
	}

	isolatedRoot := t.TempDir()
	workDir := filepath.Join(isolatedRoot, "workspace")
	subDir := filepath.Join(workDir, "sub")
	outsideDir := t.TempDir()
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatalf("mkdir sub: %v", err)
	}

	srv, err := New(Config{
		Host:         "127.0.0.1",
		Port:         0,
		CWD:          workDir,
		IsolatedRoot: isolatedRoot,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	srv.terminals.maxOpen = 2

	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() {
		srv.terminals.closeAll()
		ts.Close()
	})

	// 1. CWD escape outside workspace root refused (403).
	for _, badCWD := range []string{outsideDir, "../", filepath.Join(workDir, "..")} {
		r, rb := doJSONRequest(t, ts.Client(), http.MethodPost, ts.URL+"/api/terminals", map[string]any{"cwd": badCWD})
		if r.StatusCode != http.StatusForbidden {
			t.Fatalf("POST /api/terminals cwd=%q = %d, want 403 body=%s", badCWD, r.StatusCode, string(rb))
		}
	}

	// 2. Open valid terminal (empty body allowed too, tested later) in subdirectory.
	resp, raw := doJSONRequest(t, ts.Client(), http.MethodPost, ts.URL+"/api/terminals", map[string]any{
		"cwd":  "sub",
		"cols": 80,
		"rows": 24,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /api/terminals = %d body=%s", resp.StatusCode, string(raw))
	}
	var opened struct {
		ID     string       `json:"id"`
		Ticket string       `json:"ticket"`
		WSURL  string       `json:"wsUrl"`
		Term   TerminalInfo `json:"terminal"`
	}
	if err := json.Unmarshal(raw, &opened); err != nil || opened.ID == "" || opened.Ticket == "" {
		t.Fatalf("decode open terminal: %v body=%s", err, string(raw))
	}
	if strings.TrimSpace(opened.Term.Shell) == "" {
		t.Fatalf("expected non-empty TerminalInfo.Shell, got %+v", opened.Term)
	}
	u, _ := url.Parse(ts.URL)
	wsBase := "ws://" + u.Host
	dialer := websocket.Dialer{HandshakeTimeout: 5 * time.Second}

	// 3. Cross-origin WS upgrade refused (403).
	_, httpResp, err := dialer.Dial(wsBase+opened.WSURL, http.Header{
		"Origin": []string{"https://evil.example"},
	})
	if err == nil || httpResp == nil || httpResp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-origin WS upgrade = %v/%v, want 403", err, httpResp)
	}

	// 4. Missing ticket refused (401).
	_, httpResp, err = dialer.Dial(wsBase+"/api/terminals/"+opened.ID+"/ws", http.Header{
		"Origin": []string{"http://" + u.Host},
	})
	if err == nil || httpResp == nil || httpResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("missing ticket WS upgrade = %v/%v, want 401", err, httpResp)
	}

	// 5. Valid same-origin WS upgrade succeeds; reused ticket refused (401).
	conn, httpResp, err := dialer.Dial(wsBase+opened.WSURL, http.Header{
		"Origin": []string{"http://" + u.Host},
	})
	if err != nil {
		t.Fatalf("valid WS upgrade failed: %v (resp=%v)", err, httpResp)
	}
	_, httpResp, err = dialer.Dial(wsBase+opened.WSURL, http.Header{
		"Origin": []string{"http://" + u.Host},
	})
	if err == nil || httpResp == nil || httpResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("reused ticket WS upgrade = %v/%v, want 401", err, httpResp)
	}

	// 6. Echo round trip + resize (WS & HTTP).
	if err := conn.WriteMessage(websocket.BinaryMessage, []byte("echo PIG_ROAM_PTY_OK\n")); err != nil {
		t.Fatalf("write to pty ws: %v", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	var out strings.Builder
	for !strings.Contains(out.String(), "PIG_ROAM_PTY_OK") {
		_, chunk, rerr := conn.ReadMessage()
		if rerr != nil {
			t.Fatalf("read from pty ws before marker: %v (got %q)", rerr, out.String())
		}
		out.Write(chunk)
	}
	if err := conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"resize","cols":100,"rows":30}`)); err != nil {
		t.Fatalf("ws resize frame: %v", err)
	}
	resp, raw = doJSONRequest(t, ts.Client(), http.MethodPost, ts.URL+"/api/terminals/"+opened.ID+"/resize", map[string]any{
		"cols": 120,
		"rows": 40,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST resize = %d body=%s", resp.StatusCode, string(raw))
	}

	// 7. Concurrent cap (empty body allowed on POST): 2nd succeeds, 3rd returns 429.
	resp2, raw2 := doJSONRequest(t, ts.Client(), http.MethodPost, ts.URL+"/api/terminals", nil)
	if resp2.StatusCode != http.StatusCreated {
		t.Fatalf("2nd POST /api/terminals (empty body) = %d body=%s", resp2.StatusCode, string(raw2))
	}
	var opened2 struct {
		ID    string `json:"id"`
		WSURL string `json:"wsUrl"`
	}
	_ = json.Unmarshal(raw2, &opened2)

	resp3, raw3 := doJSONRequest(t, ts.Client(), http.MethodPost, ts.URL+"/api/terminals", map[string]any{})
	if resp3.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("3rd POST /api/terminals = %d, want 429 body=%s", resp3.StatusCode, string(raw3))
	}

	// 8. Oversized WS frame (> 1 MiB) closes the connection without killing the server.
	conn2, _, err := dialer.Dial(wsBase+opened2.WSURL, http.Header{
		"Origin": []string{"http://" + u.Host},
	})
	if err != nil {
		t.Fatalf("2nd WS upgrade failed: %v", err)
	}
	oversized := bytes.Repeat([]byte("A"), maxTerminalWSReadBytes+1024)
	_ = conn2.WriteMessage(websocket.BinaryMessage, oversized)
	_ = conn2.SetReadDeadline(time.Now().Add(3 * time.Second))
	for {
		if _, _, rerr := conn2.ReadMessage(); rerr != nil {
			break
		}
	}
	_ = conn2.Close()
	// Server is still healthy after oversized frame.
	hResp, _ := doJSONRequest(t, ts.Client(), http.MethodGet, ts.URL+"/api/health", nil)
	if hResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/health after oversized WS frame = %d, want 200", hResp.StatusCode)
	}

	// 9. Kill on close via DELETE /api/terminals/<id>.
	resp, raw = doJSONRequest(t, ts.Client(), http.MethodDelete, ts.URL+"/api/terminals/"+opened.ID, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("DELETE terminal = %d body=%s", resp.StatusCode, string(raw))
	}
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	for {
		if _, _, rerr := conn.ReadMessage(); rerr != nil {
			break
		}
	}
	_ = conn.Close()

	// 10. Unattached session ticket expiry reaps the session and frees its slot.
	srv.terminals.ticketTTL = 80 * time.Millisecond
	rExp, rawExp := doJSONRequest(t, ts.Client(), http.MethodPost, ts.URL+"/api/terminals", map[string]any{})
	if rExp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /api/terminals for reaper test = %d body=%s", rExp.StatusCode, string(rawExp))
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if len(srv.terminals.list()) == 0 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if got := len(srv.terminals.list()); got != 0 {
		t.Fatalf("expected unattached expired terminal to be reaped, still %d open", got)
	}
}

func TestSessionPinPersistence(t *testing.T) {
	ts, _, _ := startM3TestServer(t, "pin-test", true)
	client := ts.Client()

	resp, raw := doJSONRequest(t, client, http.MethodPost, ts.URL+"/api/durable/conversations", map[string]any{
		"title": "Pin Me",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create conversation = %d body=%s", resp.StatusCode, string(raw))
	}
	var created struct {
		Conversation struct {
			ID string `json:"id"`
		} `json:"conversation"`
	}
	if err := json.Unmarshal(raw, &created); err != nil || created.Conversation.ID == "" {
		t.Fatalf("decode created: %v body=%s", err, string(raw))
	}
	convID := created.Conversation.ID

	// Pin
	resp, raw = doJSONRequest(t, client, http.MethodPost, ts.URL+"/api/durable/conversations/"+convID+"/pin", map[string]any{"pinned": true})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"pinned":true`) {
		t.Fatalf("pin = %d body=%s", resp.StatusCode, string(raw))
	}
	// Confirm persisted in list
	resp, raw = doJSONRequest(t, client, http.MethodGet, ts.URL+"/api/durable/conversations", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"pinned":true`) {
		t.Fatalf("list after pin = %d body=%s", resp.StatusCode, string(raw))
	}
	// Unpin
	resp, raw = doJSONRequest(t, client, http.MethodPost, ts.URL+"/api/durable/conversations/"+convID+"/pin", map[string]any{"pinned": false})
	if resp.StatusCode != http.StatusOK || strings.Contains(string(raw), `"pinned":true`) {
		t.Fatalf("unpin = %d body=%s", resp.StatusCode, string(raw))
	}
	// Missing conversation fails with 404 + readable error
	resp, raw = doJSONRequest(t, client, http.MethodPost, ts.URL+"/api/durable/conversations/999999/pin", map[string]any{"pinned": true})
	if resp.StatusCode != http.StatusNotFound || !strings.Contains(string(raw), "not found") {
		t.Fatalf("pin missing = %d body=%s", resp.StatusCode, string(raw))
	}
}

func TestRemoteSignOutClosesTerminalsInvalidatesTicketsAndCancelsRuns(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("Unix PTY and /bin/sh required")
	}
	isolatedRoot := t.TempDir()
	workDir := t.TempDir()
	binDir := t.TempDir()
	// Deliberately fork `sleep 30` (without exec) so the sign-out test exercises process-tree
	// cancellation of a harness that spawns child processes.
	slowPig := "#!/bin/sh\necho '{\"type\":\"message_update\",\"assistantMessageEvent\":{\"type\":\"text_delta\",\"delta\":\"START\"}}'\nsleep 30\n"
	if err := os.WriteFile(filepath.Join(binDir, "pig"), []byte(slowPig), 0o755); err != nil {
		t.Fatalf("write slow pig: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	rt, err := runtime.Start(ctx, runtime.Options{
		Name:         "revoke-term-test",
		IsolatedRoot: isolatedRoot,
		CWD:          workDir,
		URL:          "http://127.0.0.1:18829",
	})
	if err != nil {
		t.Fatalf("runtime.Start: %v", err)
	}
	t.Cleanup(func() {
		cctx, ccancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer ccancel()
		_ = rt.Close(cctx)
	})

	srv, err := New(Config{
		Host:                "0.0.0.0",
		Port:                0,
		AllowRemote:         true,
		AllowRemoteTerminal: true,
		CWD:                 workDir,
		IsolatedRoot:        isolatedRoot,
		BinDirs:             []string{binDir},
		Runtime:             rt,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}

	remoteHost := "pig-roam.remote.example:8799"
	remoteTS := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.RemoteAddr = "203.0.113.77:54321"
		r.Host = remoteHost
		srv.Handler().ServeHTTP(w, r)
	}))
	defer remoteTS.Close()

	// 1. Unknown terminal ID on WS ticket route must return 401 (never 404).
	probeReq, _ := http.NewRequest(http.MethodGet, remoteTS.URL+"/api/terminals/does-not-exist/ws?ticket=bogus", nil)
	probeReq.Header.Set("Connection", "Upgrade")
	probeReq.Header.Set("Upgrade", "websocket")
	probeReq.Header.Set("Origin", "http://"+remoteHost)
	probeResp, err := http.DefaultClient.Do(probeReq)
	if err != nil {
		t.Fatalf("probe unknown terminal: %v", err)
	}
	_ = probeResp.Body.Close()
	if probeResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unknown terminal WS probe = %d, want 401", probeResp.StatusCode)
	}

	// 2. Mint and redeem an owner link to obtain a remote bearer token.
	ownerLink, err := rt.SignInOwnerLink().Renew("http://" + remoteHost)
	if err != nil {
		t.Fatalf("OwnerLink.Renew: %v", err)
	}
	tok := ownerLink[strings.IndexByte(ownerLink, '#')+1:]
	redeemBody, _ := json.Marshal(map[string]string{"token": tok})
	redeemReq, _ := http.NewRequest(http.MethodPost, remoteTS.URL+"/_p4/sign-in/owner/", bytes.NewReader(redeemBody))
	redeemReq.Header.Set("Content-Type", "application/json")
	redeemResp, err := http.DefaultClient.Do(redeemReq)
	if err != nil {
		t.Fatalf("owner redeem: %v", err)
	}
	var ans struct {
		Token string `json:"token"`
	}
	_ = json.NewDecoder(redeemResp.Body).Decode(&ans)
	_ = redeemResp.Body.Close()
	if redeemResp.StatusCode != http.StatusOK || ans.Token == "" {
		t.Fatalf("redeem failed: %d", redeemResp.StatusCode)
	}

	// 3. Open two terminals: connect WS to term1, keep term2's ticket pre-minted.
	openTerm := func() (string, string) {
		req, _ := http.NewRequest(http.MethodPost, remoteTS.URL+"/api/terminals", strings.NewReader(`{"cols":80,"rows":24}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://"+remoteHost)
		req.Header.Set("Authorization", "Bearer "+ans.Token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("POST /api/terminals: %v", err)
		}
		var out struct {
			ID    string `json:"id"`
			WSURL string `json:"wsUrl"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&out)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusCreated || out.ID == "" {
			t.Fatalf("POST /api/terminals = %d", resp.StatusCode)
		}
		return out.ID, out.WSURL
	}
	_, wsPath1 := openTerm()
	_, wsPath2 := openTerm()

	wsURL1 := "ws" + strings.TrimPrefix(remoteTS.URL, "http") + wsPath1
	wsHeaders := http.Header{"Origin": []string{"http://" + remoteHost}}
	conn1, resp1, err := websocket.DefaultDialer.Dial(wsURL1, wsHeaders)
	if err != nil {
		t.Fatalf("dial term1 WS: %v (resp=%v)", err, resp1)
	}
	defer func() { _ = conn1.Close() }()

	// 4. Start an in-progress agent run under the same remote sign-in and wait for the first
	// observable SSE event ("START") before signing out.
	runStarted := make(chan struct{}, 1)
	runDone := make(chan error, 1)
	go func() {
		req, _ := http.NewRequest(http.MethodPost, remoteTS.URL+"/api/chat/stream", strings.NewReader(`{"harness":"pig","prompt":"hold"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://"+remoteHost)
		req.Header.Set("Authorization", "Bearer "+ans.Token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			runDone <- err
			return
		}
		defer func() { _ = resp.Body.Close() }()
		buf := make([]byte, 4096)
		signaled := false
		for {
			n, rerr := resp.Body.Read(buf)
			if n > 0 && !signaled && strings.Contains(string(buf[:n]), "START") {
				signaled = true
				runStarted <- struct{}{}
			}
			if rerr != nil {
				break
			}
		}
		runDone <- nil
	}()
	select {
	case <-runStarted:
	case err := <-runDone:
		t.Fatalf("remote agent run exited before emitting START: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for remote agent run to emit START")
	}

	// 5. Sign out via POST /_p4/sign-out.
	soReq, _ := http.NewRequest(http.MethodPost, remoteTS.URL+"/_p4/sign-out", nil)
	soReq.Header.Set("Authorization", "Bearer "+ans.Token)
	soResp, err := http.DefaultClient.Do(soReq)
	if err != nil {
		t.Fatalf("POST /_p4/sign-out: %v", err)
	}
	_ = soResp.Body.Close()
	if soResp.StatusCode != http.StatusNoContent {
		t.Fatalf("sign-out = %d, want 204", soResp.StatusCode)
	}

	// 6. term1 WebSocket must be closed by the server and input is no longer delivered.
	markerPath := filepath.Join(workDir, "should-not-exist.txt")
	_ = conn1.SetReadDeadline(time.Now().Add(2 * time.Second))
	var readErr error
	for {
		_, _, readErr = conn1.ReadMessage()
		if readErr != nil {
			break
		}
	}
	if readErr == nil {
		t.Fatalf("expected term1 WS ReadMessage to fail with close error after sign-out")
	}
	if ne, ok := readErr.(interface{ Timeout() bool }); ok && ne.Timeout() {
		t.Fatalf("term1 WS stayed open until deadline after sign-out: %v", readErr)
	}
	// Attempt to write a command after server close and verify it cannot run.
	_ = conn1.WriteMessage(websocket.BinaryMessage, []byte("touch "+markerPath+"\n"))
	time.Sleep(150 * time.Millisecond)
	if _, err := os.Stat(markerPath); !os.IsNotExist(err) {
		t.Fatalf("input was still delivered to PTY after sign-out: %s exists", markerPath)
	}
	if got := len(srv.terminals.list()); got != 0 {
		t.Fatalf("expected 0 open terminals after sign-out, got %d", got)
	}
	// 7. Pre-minted term2 ticket must be refused (401).
	wsURL2 := "ws" + strings.TrimPrefix(remoteTS.URL, "http") + wsPath2
	if c2, r2, derr := websocket.DefaultDialer.Dial(wsURL2, wsHeaders); derr == nil {
		_ = c2.Close()
		t.Fatalf("expected pre-minted ticket after sign-out to be refused")
	} else if r2 != nil && r2.StatusCode != http.StatusUnauthorized {
		t.Fatalf("pre-minted ticket after sign-out status = %d, want 401", r2.StatusCode)
	}

	// 8. In-progress remote agent run must terminate promptly on sign-out
	// (slowPig sleeps 30s; allow headroom past harness's 4s SIGTERM->SIGKILL grace under -race load).
	select {
	case <-runDone:
	case <-time.After(10 * time.Second):
		t.Fatalf("remote agent run did not cancel after sign-out")
	}
}
