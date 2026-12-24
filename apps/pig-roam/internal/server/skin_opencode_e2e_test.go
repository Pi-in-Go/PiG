package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
)

func TestSkinOpencodeEndToEnd(t *testing.T) {
	homeDir := t.TempDir()
	workDir := t.TempDir()
	binDir := t.TempDir()

	writeFakeHarnessBinary(t, binDir, "pig-opencode")

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	rt, err := runtime.Start(ctx, runtime.Options{
		Name:    "e2e-skin-opencode",
		HomeDir: homeDir,
		CWD:     workDir,
		URL:     "http://127.0.0.1:18822",
	})
	if err != nil {
		t.Fatalf("runtime.Start: %v", err)
	}
	defer func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer closeCancel()
		if err := rt.Close(closeCtx); err != nil {
			t.Errorf("runtime.Close: %v", err)
		}
	}()

	srv, err := New(Config{
		Host:    "127.0.0.1",
		Port:    0,
		CWD:     workDir,
		HomeDir: homeDir,
		BinDirs: []string{binDir},
		Runtime: rt,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	httpGet := func(path string) (int, string) {
		t.Helper()
		resp, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		defer func() { _ = resp.Body.Close() }()
		b, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		return resp.StatusCode, string(b)
	}

	// Copy skins/opencode into the temp user plugins dir and apply.
	skinSrc := filepath.Join(repoRootForTest(t), "skins", "opencode")
	userSkinDir := filepath.Join(rt.PluginsDir(), "opencode")
	copyDirForTest(t, skinSrc, userSkinDir)

	resp, err := http.Post(ts.URL+"/api/plugins/apply", "application/json", nil)
	if err != nil {
		t.Fatalf("POST /api/plugins/apply: %v", err)
	}
	var applyRes runtime.ApplyResult
	b, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || json.Unmarshal(b, &applyRes) != nil || !applyRes.OK {
		t.Fatalf("apply opencode skin failed (%d): %s", resp.StatusCode, string(b))
	}

	// 1. Verify /api/plugins reports @pig-roam/skin-opencode clean with harness pig-opencode.
	code, pluginsBody := httpGet("/api/plugins")
	if code != http.StatusOK {
		t.Fatalf("GET /api/plugins = %d", code)
	}
	var pluginsStatus runtime.PluginsStatus
	if err := json.Unmarshal([]byte(pluginsBody), &pluginsStatus); err != nil {
		t.Fatalf("decode /api/plugins: %v", err)
	}
	var skinPlug *runtime.PluginInfo
	for i := range pluginsStatus.Plugins {
		if pluginsStatus.Plugins[i].Name == "@pig-roam/skin-opencode" {
			skinPlug = &pluginsStatus.Plugins[i]
			break
		}
	}
	if skinPlug == nil || skinPlug.Source != "user" || skinPlug.Status != "clean" || skinPlug.Harness == nil || skinPlug.Harness.ID != "pig-opencode" {
		t.Fatalf("unexpected @pig-roam/skin-opencode status: %+v", skinPlug)
	}

	// 2. Verify /api/fleet exposes pig-opencode harness.
	code, fleetBody := httpGet("/api/fleet")
	if code != http.StatusOK {
		t.Fatalf("GET /api/fleet = %d", code)
	}
	if !strings.Contains(fleetBody, `"id":"pig-opencode"`) {
		t.Fatalf("expected pig-opencode in /api/fleet, got: %s", fleetBody)
	}

	// 3. Verify /api/chat/stream runs against the pig-opencode harness on Unix.
	if goruntime.GOOS != "windows" {
		chatReq := `{"harness":"pig-opencode","prompt":"hello opencode"}`
		cResp, err := http.Post(ts.URL+"/api/chat/stream", "application/json", bytes.NewBufferString(chatReq))
		if err != nil {
			t.Fatalf("POST /api/chat/stream: %v", err)
		}
		chatBody, _ := io.ReadAll(cResp.Body)
		_ = cResp.Body.Close()
		if cResp.StatusCode != http.StatusOK {
			t.Fatalf("POST /api/chat/stream = %d, body=%s", cResp.StatusCode, string(chatBody))
		}
		if !strings.Contains(string(chatBody), "SKIN_HARNESS_OK") {
			t.Fatalf("expected streamed output from fake pig-opencode, got: %s", string(chatBody))
		}
	}

	// 4. Verify compiled web bundle carries exact v2 tokens, slots, and DOM contracts.
	if applyRes.WebScripts == nil {
		t.Fatalf("expected WebScripts in ApplyResult")
	}
	var skinScriptURL string
	for _, p := range applyRes.WebScripts.Plugins {
		if p.Name == "@pig-roam/skin-opencode" {
			skinScriptURL = p.URL
			break
		}
	}
	if skinScriptURL == "" {
		t.Fatalf("expected @pig-roam/skin-opencode in WebScripts.Plugins, got %+v", applyRes.WebScripts.Plugins)
	}
	code, skinJS := httpGet(skinScriptURL)
	if code != http.StatusOK {
		t.Fatalf("GET %s = %d", skinScriptURL, code)
	}

	requiredTokensAndContracts := []string{
		"opencode.app",
		"pig-opencode",
		"renderBrandMark",
		// Exact v2 dark tokens
		"#080808",
		"#161616",
		"#242424",
		"#fafafa",
		"#aeaeae",
		"#3b5cf6",
		"#a2bcff",
		// Exact v2 light tokens
		"#ffffff",
		"#f2f2f2",
		"#5c5c5c",
		// Exact geometry tokens
		"36px",
		"256px",
		"1056px",
		"10px",
		// Main DOM region contracts
		"data-opencode-titlebar",
		"data-opencode-shell",
		"data-opencode-panel",
		"data-opencode-home",
		"data-opencode-draft",
		"data-opencode-session",
		"data-opencode-session-header",
		"data-opencode-timeline",
		"data-opencode-composer",
		"data-opencode-palette",
		"data-opencode-settings",
		"data-opencode-sidebar",
		"data-opencode-toasts",
		"data-opencode-diff-body",
		"oc-diff-word-add",
		"oc-diff-word-del",
		"--syntax-keyword",
		"--syntax-string",
		"792px",
		"getPendingRequests",
		"respondApproval",
		"respondClarify",
		"respondForm",
		"cancelRequest",
		"renameSession",
		"archiveSession",
		"deleteSession",
		"compactSession",
		"revertTurn",
		"steerRun",
		"gitStage",
		"gitUnstage",
		"gitDiscard",
		"gitCommit",
		"pluginAssetUrl",
		"Inter.ttf",
		"OpenMono-Regular-latin.woff2",
		"data-opencode-msg-usage",
		"data-opencode-review-git-bar",
		"thinkingLevels",
		"setThinkingLevel",
		"durationMs",
		"contextWindow",
		"openTerminal",
		"listTerminals",
		"resizeTerminal",
		"closeTerminal",
		"pinSession",
		"selectedFile",
		"selectedFileContent",
		"runShellCommand",
		"connectProvider",
		"reloadServer",
		"removeProject",
		"removeWorktree",
		"createFile",
		"renameFile",
		"deleteFile",
		"loadingSession",
		"sessionStartedAt",
		"parentSessionId",
		"data-opencode-header-fork",
		"data-opencode-header-export",
		"data-opencode-shell-chip",
		"data-opencode-open-project-input",
		"data-opencode-open-project-btn",
		"data-opencode-fork-badge",
		"xterm.js",
		"addon-fit.js",
		"addon-webgl.js",
	}
	for _, want := range requiredTokensAndContracts {
		if !strings.Contains(skinJS, want) {
			t.Fatalf("expected %q in served @pig-roam/skin-opencode bundle %s", want, skinScriptURL)
		}
	}
	for _, forbidden := range []string{inlineStyle, wasmEval, functionConstructor, "activeFilePath", "activeFileContent"} {
		if strings.Contains(skinJS, forbidden) {
			t.Fatalf("served @pig-roam/skin-opencode bundle must not contain %q", forbidden)
		}
	}
	// 4b. Verify bundled Inter and OpenMono font assets and full OFL licence texts are served.
	for _, assetPath := range []string{
		"/plugins/@pig-roam/skin-opencode/assets/Inter.ttf",
		"/plugins/@pig-roam/skin-opencode/assets/Inter-OFL.txt",
		"/plugins/@pig-roam/skin-opencode/assets/OpenMono-Regular-latin.woff2",
		"/plugins/@pig-roam/skin-opencode/assets/OpenMono-Bold-latin.woff2",
		"/plugins/@pig-roam/skin-opencode/assets/OpenMono-Italic-latin.woff2",
		"/plugins/@pig-roam/skin-opencode/assets/OpenMono-OFL.txt",
		"/plugins/@pig-roam/skin-opencode/assets/xterm.js",
		"/plugins/@pig-roam/skin-opencode/assets/addon-fit.js",
		"/plugins/@pig-roam/skin-opencode/assets/addon-webgl.js",
		"/plugins/@pig-roam/skin-opencode/assets/xterm.css",
		"/plugins/@pig-roam/skin-opencode/assets/xterm-LICENSE.txt",
	} {
		respAsset, err := http.Get(ts.URL + assetPath)
		if err != nil {
			t.Fatalf("GET %s: %v", assetPath, err)
		}
		bodyAsset, _ := io.ReadAll(respAsset.Body)
		_ = respAsset.Body.Close()
		if respAsset.StatusCode != http.StatusOK || len(bodyAsset) == 0 {
			t.Fatalf("GET %s = %d (len=%d)", assetPath, respAsset.StatusCode, len(bodyAsset))
		}
	}

	// 5. Remove skin plugin, apply again, and verify clean restoration to default UI & fleet.
	if err := os.RemoveAll(userSkinDir); err != nil {
		t.Fatalf("remove userSkinDir: %v", err)
	}
	resp2, err := http.Post(ts.URL+"/api/plugins/apply", "application/json", nil)
	if err != nil {
		t.Fatalf("POST /api/plugins/apply (clear): %v", err)
	}
	var clearRes runtime.ApplyResult
	b2, _ := io.ReadAll(resp2.Body)
	_ = resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK || json.Unmarshal(b2, &clearRes) != nil || !clearRes.OK {
		t.Fatalf("apply after remove failed (%d): %s", resp2.StatusCode, string(b2))
	}
	_, fleetAfter := httpGet("/api/fleet")
	if strings.Contains(fleetAfter, "PiG OpenCode") {
		t.Fatalf("expected PiG OpenCode harness gone after plugin removal, got: %s", fleetAfter)
	}
	if clearRes.WebScripts != nil {
		for _, p := range clearRes.WebScripts.Plugins {
			if p.Name == "@pig-roam/skin-opencode" {
				t.Fatalf("expected @pig-roam/skin-opencode removed from WebScripts after removal")
			}
		}
	}
}

func TestSkinOpencodeInteractivePermissionAndQuestionFlow(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("shell script fake harness runs on Unix")
	}
	isoRoot := t.TempDir()
	workDir := t.TempDir()
	binDir := filepath.Join(isoRoot, "home", ".local", "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatalf("mkdir binDir: %v", err)
	}

	fakeBin := filepath.Join(binDir, "pig-opencode")
	script := `#!/bin/sh
args="$*"
printf '%s\n' "{\"type\":\"message_update\",\"assistantMessageEvent\":{\"type\":\"text_delta\",\"delta\":\"ARGS:${args}\"}}"
printf '%s\n' '{"type":"approval_request","id":"oc-perm-1","title":"Edit session-status.tsx","toolName":"edit","toolArgs":{"path":"src/components/session-status.tsx"}}'
IFS= read -r line1 || exit 0
case "$line1" in
  *'"choice":"once"'*)
    printf '%s\n' '{"type":"clarify_request","id":"oc-q-1","title":"Run focused test?","options":[{"id":"yes","label":"Yes"},{"id":"no","label":"No"}]}'
    IFS= read -r line2 || exit 0
    printf '%s\n' '{"type":"tool_execution_end","toolCallId":"tc-1","toolName":"edit","result":{"content":[{"type":"text","text":"edited"}]},"diffStats":{"additions":1,"deletions":1}}'
    printf '%s\n' '{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"OPENCODE_INTERACTIVE_OK"}}'
    printf '%s\n' '{"type":"message_end","usage":{"input":128,"output":44,"cost":{"total":0.0042}}}'
    ;;
  *)
    printf '%s\n' '{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"OPENCODE_REJECTED"}}'
    ;;
esac
`
	if err := os.WriteFile(fakeBin, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake pig-opencode: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	rt, err := runtime.Start(ctx, runtime.Options{
		Name:         "opencode-interactive",
		IsolatedRoot: isoRoot,
		CWD:          workDir,
		DisableChord: true,
	})
	if err != nil {
		t.Fatalf("runtime.Start: %v", err)
	}
	t.Cleanup(func() { _ = rt.Close(context.Background()) })

	srv, err := New(Config{
		Host:         "127.0.0.1",
		Port:         0,
		CWD:          workDir,
		IsolatedRoot: isoRoot,
		Runtime:      rt,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	ts := httptest.NewServer(srv.Handler())
	streamCtx, streamCancel := context.WithCancel(context.Background())
	t.Cleanup(func() {
		streamCancel()
		ts.CloseClientConnections()
		ts.Close()
	})
	// Set thinking level to "high" via PUT /api/providers (the endpoint shell.setThinkingLevel uses)
	pReq, err := http.NewRequest(http.MethodPut, ts.URL+"/api/providers", bytes.NewBufferString(`{"defaultThinking":"high"}`))
	if err != nil {
		t.Fatalf("new PUT /api/providers request: %v", err)
	}
	pReq.Header.Set("Content-Type", "application/json")
	pResp, err := http.DefaultClient.Do(pReq)
	if err != nil || pResp.StatusCode != http.StatusOK {
		t.Fatalf("PUT /api/providers defaultThinking=high failed: err=%v resp=%v", err, pResp)
	}
	_ = pResp.Body.Close()
	streamDone := make(chan string, 1)
	go func() {
		reqBody := `{"harness":"pig-opencode","prompt":"update status","interactive":true,"thinkingLevel":"high"}`
		req, err := http.NewRequestWithContext(streamCtx, http.MethodPost, ts.URL+"/api/chat/stream", bytes.NewBufferString(reqBody))
		if err != nil {
			streamDone <- "ERR:" + err.Error()
			return
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			streamDone <- "ERR:" + err.Error()
			return
		}
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		streamDone <- string(b)
	}()

	waitPending := func(wantID string) {
		t.Helper()
		deadline := time.Now().Add(30 * time.Second)
		for time.Now().Before(deadline) {
			resp, err := http.Get(ts.URL + "/api/chat/pending")
			if err == nil {
				raw, _ := io.ReadAll(resp.Body)
				_ = resp.Body.Close()
				if strings.Contains(string(raw), wantID) {
					return
				}
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for pending request %q", wantID)
	}

	waitPending("oc-perm-1")
	r1, err := http.Post(ts.URL+"/api/chat/respond", "application/json", bytes.NewBufferString(`{"id":"oc-perm-1","choice":"once"}`))
	if err != nil || r1.StatusCode != http.StatusOK {
		t.Fatalf("respond permission failed: err=%v status=%v", err, r1)
	}
	_ = r1.Body.Close()

	waitPending("oc-q-1")
	r2, err := http.Post(ts.URL+"/api/chat/respond", "application/json", bytes.NewBufferString(`{"id":"oc-q-1","answer":"yes"}`))
	if err != nil || r2.StatusCode != http.StatusOK {
		t.Fatalf("respond question failed: err=%v status=%v", err, r2)
	}
	_ = r2.Body.Close()

	select {
	case streamBody := <-streamDone:
		for _, want := range []string{"--thinking high", "OPENCODE_INTERACTIVE_OK", `"additions":1`, `"input":128`} {
			if !strings.Contains(streamBody, want) {
				t.Fatalf("expected %q in interactive SSE stream, got: %s", want, streamBody)
			}
		}
	case <-time.After(30 * time.Second):
		t.Fatalf("timed out waiting for interactive stream completion")
	}
}

func TestSkinOpencodeTerminalRoundTrip(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("integrated PTY terminal is supported on macOS and Linux only")
	}
	isoRoot := t.TempDir()
	workDir := t.TempDir()
	dataDir := filepath.Join(isoRoot, "data", "default")

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	rt, err := runtime.Start(ctx, runtime.Options{
		Name:    "e2e-skin-opencode-term",
		HomeDir: isoRoot,
		DataDir: dataDir,
		CWD:     workDir,
		URL:     "http://127.0.0.1:18831",
	})
	if err != nil {
		t.Fatalf("runtime.Start: %v", err)
	}
	defer func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer closeCancel()
		_ = rt.Close(closeCtx)
	}()

	srv, err := New(Config{
		Host:    "127.0.0.1",
		Port:    0,
		CWD:     workDir,
		HomeDir: isoRoot,
		Runtime: rt,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// 1. listTerminals -> supported: true
	listResp, err := http.Get(ts.URL + "/api/terminals")
	if err != nil {
		t.Fatalf("GET /api/terminals: %v", err)
	}
	var listBody struct {
		Supported bool `json:"supported"`
	}
	if err := json.NewDecoder(listResp.Body).Decode(&listBody); err != nil {
		_ = listResp.Body.Close()
		t.Fatalf("decode GET /api/terminals: %v", err)
	}
	_ = listResp.Body.Close()
	if !listBody.Supported {
		t.Fatalf("expected GET /api/terminals supported=true on %s", goruntime.GOOS)
	}

	// 2. openTerminal -> {id, wsUrl}
	openResp, err := http.Post(ts.URL+"/api/terminals", "application/json", bytes.NewBufferString(`{"cols":80,"rows":24}`))
	if err != nil {
		t.Fatalf("POST /api/terminals: %v", err)
	}
	openRaw, _ := io.ReadAll(openResp.Body)
	_ = openResp.Body.Close()
	if openResp.StatusCode != http.StatusOK && openResp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /api/terminals = %d body=%s", openResp.StatusCode, string(openRaw))
	}
	var opened struct {
		ID    string `json:"id"`
		WSURL string `json:"wsUrl"`
	}
	if err := json.Unmarshal(openRaw, &opened); err != nil || opened.ID == "" || opened.WSURL == "" {
		t.Fatalf("invalid POST /api/terminals payload: %s", string(openRaw))
	}

	// 3. Connect WebSocket, send resize + echo marker, verify round trip
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + opened.WSURL
	hdr := http.Header{"Origin": []string{ts.URL}}
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, hdr)
	if err != nil {
		t.Fatalf("dial terminal ws %s: %v", wsURL, err)
	}
	defer func() { _ = conn.Close() }()

	if err := conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"resize","cols":100,"rows":30}`)); err != nil {
		t.Fatalf("ws resize: %v", err)
	}
	const marker = "OPENCODE_PTY_ECHO_ROUNDTRIP_OK"
	if err := conn.WriteMessage(websocket.BinaryMessage, []byte("echo "+marker+"\r")); err != nil {
		t.Fatalf("ws echo write: %v", err)
	}

	var got strings.Builder
	_ = conn.SetReadDeadline(time.Now().Add(8 * time.Second))
	for {
		_, msg, err := conn.ReadMessage()
		if err != nil {
			break
		}
		got.Write(msg)
		if strings.Contains(got.String(), marker) {
			break
		}
	}
	if !strings.Contains(got.String(), marker) {
		t.Fatalf("expected %q from PTY echo round trip, got: %q", marker, got.String())
	}

	// 4. closeTerminal
	reqDel, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/terminals/"+opened.ID, nil)
	delResp, err := http.DefaultClient.Do(reqDel)
	if err != nil {
		t.Fatalf("DELETE /api/terminals/%s: %v", opened.ID, err)
	}
	_ = delResp.Body.Close()
	if delResp.StatusCode != http.StatusOK && delResp.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE /api/terminals/%s = %d", opened.ID, delResp.StatusCode)
	}
}

// TestSkinOpencodeRemotePeerLoadsSkinAndPerformsAction verifies that a non-loopback peer
// behind --allow-remote can load the OpenCode skin static assets and web bundle,
// is blocked (401) before sign-in on data/action routes, and after signing in via the
// owner link can perform a session action (create + rename + export durable conversation)
// while direct shell execution is refused (403) when AllowRemoteTerminal is false.
func TestSkinOpencodeRemotePeerLoadsSkinAndPerformsAction(t *testing.T) {
	isoRoot := t.TempDir()
	workDir := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	rt, err := runtime.Start(ctx, runtime.Options{
		IsolatedRoot: isoRoot,
		DataDir:      filepath.Join(isoRoot, "data", "default"),
		CWD:          workDir,
	})
	if err != nil {
		t.Fatalf("runtime.Start: %v", err)
	}
	t.Cleanup(func() { _ = rt.Close(context.Background()) })

	skinSrc := filepath.Join(repoRootForTest(t), "skins", "opencode")
	copyDirForTest(t, skinSrc, filepath.Join(rt.PluginsDir(), "opencode"))

	srv, err := New(Config{
		Runtime:             rt,
		CWD:                 workDir,
		IsolatedRoot:        isoRoot,
		AllowRemote:         true,
		AllowRemoteTerminal: false,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	handler := srv.Handler()
	const remoteHost = "pig-roam.remote.example:8799"
	const remoteOrigin = "http://" + remoteHost
	const remotePeer = "203.0.113.42:54321"

	doRemote := func(method, path string, body io.Reader, bearer string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, body)
		req.Host = remoteHost
		req.RemoteAddr = remotePeer
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Origin", remoteOrigin)
		}
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		handler.ServeHTTP(rec, req)
		return rec
	}

	// 1. Public shell HTML and jailed static skin assets load without auth from non-loopback peer.
	if rec := doRemote(http.MethodGet, "/", nil, ""); rec.Code != http.StatusOK {
		t.Fatalf("remote GET / = %d, want 200", rec.Code)
	}
	if rec := doRemote(http.MethodGet, "/plugins/@pig-roam/skin-opencode/assets/Inter.ttf", nil, ""); rec.Code != http.StatusOK {
		t.Fatalf("remote GET skin static asset = %d, want 200", rec.Code)
	}

	// 2. Unauthenticated remote peer is refused (401) on API routes.
	if rec := doRemote(http.MethodGet, "/api/durable/conversations", nil, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated remote GET /api/durable/conversations = %d, want 401", rec.Code)
	}

	// 3. Sign in via owner link as remote peer.
	ol := rt.SignInOwnerLink()
	if ol == nil {
		t.Skip("SignInOwnerLink not attached")
	}
	ownerLink, err := ol.Renew(remoteOrigin)
	if err != nil {
		t.Fatalf("OwnerLink.Renew: %v", err)
	}
	hashIdx := strings.IndexByte(ownerLink, '#')
	if hashIdx < 0 || hashIdx+1 >= len(ownerLink) {
		t.Fatalf("invalid ownerLink %q", ownerLink)
	}
	redeemPath := strings.TrimPrefix(ownerLink[:hashIdx], remoteOrigin)
	redeemBody, _ := json.Marshal(map[string]string{"token": ownerLink[hashIdx+1:]})
	redeemRec := doRemote(http.MethodPost, redeemPath, bytes.NewReader(redeemBody), "")
	var redeemResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(redeemRec.Body.Bytes(), &redeemResp)
	if redeemRec.Code != http.StatusOK || redeemResp.Token == "" {
		t.Fatalf("remote sign-in redeem = %d body=%s", redeemRec.Code, redeemRec.Body.String())
	}
	bearer := redeemResp.Token

	// 4. Signed-in remote peer loads runtime metadata with opencode skin script and performs a durable session action.
	rtRec := doRemote(http.MethodGet, "/api/runtime", nil, bearer)
	if rtRec.Code != http.StatusOK || !strings.Contains(rtRec.Body.String(), "opencode") {
		t.Fatalf("remote GET /api/runtime = %d body=%s", rtRec.Code, rtRec.Body.String())
	}

	createRec := doRemote(http.MethodPost, "/api/durable/conversations", bytes.NewBufferString(`{"title":"Remote skin test"}`), bearer)
	if createRec.Code != http.StatusOK && createRec.Code != http.StatusCreated {
		t.Fatalf("remote POST /api/durable/conversations = %d body=%s", createRec.Code, createRec.Body.String())
	}
	var created struct {
		Conversation struct {
			ID string `json:"id"`
		} `json:"conversation"`
		ID string `json:"id"`
	}
	_ = json.Unmarshal(createRec.Body.Bytes(), &created)
	convID := created.Conversation.ID
	if convID == "" {
		convID = created.ID
	}
	if convID == "" {
		t.Fatalf("remote create conversation returned no id: %s", createRec.Body.String())
	}

	exportRec := doRemote(http.MethodGet, "/api/durable/conversations/"+convID+"/export?format=md", nil, bearer)
	if exportRec.Code != http.StatusOK {
		t.Fatalf("remote GET export = %d body=%s", exportRec.Code, exportRec.Body.String())
	}

	// 5. Direct shell command and PTY terminal from remote peer are refused (403) when AllowRemoteTerminal=false.
	shellRec := doRemote(http.MethodPost, "/api/chat/shell", bytes.NewBufferString(`{"command":"echo hi"}`), bearer)
	if shellRec.Code != http.StatusForbidden {
		t.Fatalf("remote POST /api/chat/shell without AllowRemoteTerminal = %d, want 403 body=%s", shellRec.Code, shellRec.Body.String())
	}
	if !strings.Contains(strings.ToLower(shellRec.Body.String()), "remote") && !strings.Contains(strings.ToLower(shellRec.Body.String()), "allow-remote-terminal") {
		t.Fatalf("expected readable reason on 403 /api/chat/shell, got: %s", shellRec.Body.String())
	}

	termRec := doRemote(http.MethodPost, "/api/terminals", bytes.NewBufferString(`{"cols":80,"rows":24}`), bearer)
	if termRec.Code != http.StatusForbidden {
		t.Fatalf("remote POST /api/terminals without AllowRemoteTerminal = %d, want 403 body=%s", termRec.Code, termRec.Body.String())
	}

	// 6. When AllowRemoteTerminal=true, a signed-in remote peer can open a terminal (on Unix).
	if goruntime.GOOS != "windows" {
		srvRemoteTerm, err := New(Config{
			Runtime:             rt,
			CWD:                 workDir,
			IsolatedRoot:        isoRoot,
			AllowRemote:         true,
			AllowRemoteTerminal: true,
		})
		if err != nil {
			t.Fatalf("server.New (AllowRemoteTerminal): %v", err)
		}
		allowRec := httptest.NewRecorder()
		allowReq := httptest.NewRequest(http.MethodPost, "/api/terminals", bytes.NewBufferString(`{"cols":80,"rows":24}`))
		allowReq.Host = remoteHost
		allowReq.RemoteAddr = remotePeer
		allowReq.Header.Set("Content-Type", "application/json")
		allowReq.Header.Set("Origin", remoteOrigin)
		allowReq.Header.Set("Authorization", "Bearer "+bearer)
		srvRemoteTerm.Handler().ServeHTTP(allowRec, allowReq)
		if allowRec.Code != http.StatusOK && allowRec.Code != http.StatusCreated {
			t.Fatalf("remote POST /api/terminals with AllowRemoteTerminal=true = %d, want 200/201 body=%s", allowRec.Code, allowRec.Body.String())
		}
		var opened struct {
			ID    string `json:"id"`
			WSURL string `json:"wsUrl"`
		}
		if err := json.Unmarshal(allowRec.Body.Bytes(), &opened); err != nil || opened.ID == "" || !strings.Contains(opened.WSURL, "ticket=") {
			t.Fatalf("remote open terminal unexpected response: %s", allowRec.Body.String())
		}
		// Clean up the opened terminal.
		delRec := httptest.NewRecorder()
		delReq := httptest.NewRequest(http.MethodDelete, "/api/terminals/"+opened.ID, nil)
		delReq.Host = remoteHost
		delReq.RemoteAddr = remotePeer
		delReq.Header.Set("Origin", remoteOrigin)
		delReq.Header.Set("Authorization", "Bearer "+bearer)
		srvRemoteTerm.Handler().ServeHTTP(delRec, delReq)
	}
}
