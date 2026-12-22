package server

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
	"github.com/gorilla/websocket"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
	"time"
)

func TestSkinHermesEndToEnd(t *testing.T) {
	homeDir := t.TempDir()
	workDir := t.TempDir()
	binDir := t.TempDir()

	writeFakeHarnessBinary(t, binDir, "pig-hermes")

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	rt, err := runtime.Start(ctx, runtime.Options{
		Name:    "e2e-skin-hermes",
		HomeDir: homeDir,
		CWD:     workDir,
		URL:     "http://127.0.0.1:18821",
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

	// Copy skins/hermes into the temp user plugins dir and apply.
	skinSrc := filepath.Join(repoRootForTest(t), "skins", "hermes")
	userSkinDir := filepath.Join(rt.PluginsDir(), "hermes")
	copyDirForTest(t, skinSrc, userSkinDir)

	resp, err := http.Post(ts.URL+"/api/plugins/apply", "application/json", nil)
	if err != nil {
		t.Fatalf("POST /api/plugins/apply: %v", err)
	}
	var applyRes runtime.ApplyResult
	b, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || json.Unmarshal(b, &applyRes) != nil || !applyRes.OK {
		t.Fatalf("apply hermes skin failed (%d): %s", resp.StatusCode, string(b))
	}

	// 1. Verify /api/plugins reports @pig-roam/skin-hermes clean with harness pig-hermes.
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
		if pluginsStatus.Plugins[i].Name == "@pig-roam/skin-hermes" {
			skinPlug = &pluginsStatus.Plugins[i]
			break
		}
	}
	if skinPlug == nil || skinPlug.Source != "user" || skinPlug.Status != "clean" || skinPlug.Harness == nil || skinPlug.Harness.ID != "pig-hermes" {
		t.Fatalf("unexpected @pig-roam/skin-hermes status: %+v", skinPlug)
	}

	// 2. Verify /api/fleet exposes pig-hermes harness.
	code, fleetBody := httpGet("/api/fleet")
	if code != http.StatusOK {
		t.Fatalf("GET /api/fleet = %d", code)
	}
	if !strings.Contains(fleetBody, `"id":"pig-hermes"`) {
		t.Fatalf("expected pig-hermes in /api/fleet, got: %s", fleetBody)
	}

	// 3. Verify /api/chat/stream runs against the pig-hermes harness on Unix.
	if goruntime.GOOS != "windows" {
		chatReq := `{"harness":"pig-hermes","prompt":"hello hermes"}`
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
			t.Fatalf("expected streamed output from fake pig-hermes, got: %s", string(chatBody))
		}
	}

	// 4. Verify compiled web bundle for @pig-roam/skin-hermes carries exact nous tokens, slots, and DOM contracts.
	if applyRes.WebScripts == nil {
		t.Fatalf("expected WebScripts in ApplyResult")
	}
	var skinScriptURL string
	for _, p := range applyRes.WebScripts.Plugins {
		if p.Name == "@pig-roam/skin-hermes" {
			skinScriptURL = p.URL
			break
		}
	}
	if skinScriptURL == "" {
		t.Fatalf("expected @pig-roam/skin-hermes in WebScripts.Plugins, got %+v", applyRes.WebScripts.Plugins)
	}
	code, skinJS := httpGet(skinScriptURL)
	if code != http.StatusOK {
		t.Fatalf("GET %s = %d", skinScriptURL, code)
	}

	// Skin id, harness binding, brand mark, nous dark & light tokens, and main region DOM contracts.
	requiredTokensAndContracts := []string{
		"hermes.desktop",
		"pig-hermes",
		"renderBrandMark",
		// Exact nous dark tokens
		"#0d1117",
		"#010409",
		"#e6edf3",
		"#4a84fe",
		"#07162c",
		"#30363d",
		// Exact nous light tokens
		"#ffffff",
		"#f6f8fa",
		"#1f2328",
		"#0053fd",
		"#dae7fd",
		"#d0d7de",
		// Exact geometry tokens
		"34px",
		"237px",
		"20px",
		// Main DOM region contracts
		"data-hermes-titlebar",
		"data-hermes-shell",
		"data-hermes-sidebar",
		"data-hermes-chat",
		"data-hermes-transcript",
		"data-hermes-composer",
		"data-hermes-model-pill",
		"data-hermes-reasoning-pill",
		"data-hermes-changed-files",
		"data-hermes-clarify-card",
		"data-hermes-scroll-bottom",
		"data-hermes-right-rail",
		"data-hermes-statusbar",
		"data-hermes-palette",
		"data-hermes-settings",
		"data-hermes-switcher",
		"data-hermes-approval-stack",
		"data-hermes-review-ship-bar",
		"data-hermes-msg-usage",
		"data-hermes-tool-group",
		"data-hermes-loading-session",
		"data-hermes-parent-session",
		"data-hermes-sb-session-timer",
		"data-hermes-sb-context-usage",
		"data-hermes-quote-btn",
		"data-hermes-file-create",
		"data-hermes-worktrees-section",
		"data-hermes-projects-section",
		"thinkingLevels",
		"thinkingLevel",
		"setThinkingLevel",
		"durationMs",
		"getPendingRequests",
		"respondApproval",
		"respondClarify",
		"respondForm",
		"archiveSession",
		"deleteSession",
		"steerRun",
		"gitStage",
		"gitUnstage",
		"gitDiscard",
		"gitCommit",
		"pluginAssetUrl",
		"JetBrainsMono-Regular.woff2",
		"xterm.css",
		"xterm-helper-textarea",
		"listTerminals",
		"openTerminal",
		"resizeTerminal",
		"closeTerminal",
		"pinSession",
		"data-hermes-terminal-deck",
		"data-hermes-error-retry",
		"data-hermes-timeline-rail",
		"data-hermes-drop-overlay",
		"durableConversationId",
		"data-hermes-gateways-list",
		"data-hermes-vault-section",
		"data-hermes-toolsets-section",
		"data-hermes-backup-section",
		"data-hermes-backup-file",
		"data-hermes-shell-card",
		"data-hermes-shell-toggle",
		"data-hermes-connect-provider",
		"data-hermes-reload-server",
		"runShellCommand",
		"connectProvider",
		"reloadServer",
		"Ask anything",
	}
	for _, want := range requiredTokensAndContracts {
		if !strings.Contains(skinJS, want) {
			t.Fatalf("expected %q in served @pig-roam/skin-hermes bundle %s", want, skinScriptURL)
		}
	}
	for _, forbidden := range []string{inlineStyle, wasmEval, functionConstructor} {
		if strings.Contains(skinJS, forbidden) {
			t.Fatalf("served @pig-roam/skin-hermes bundle must not contain CSP-violating %q", forbidden)
		}
	}

	// 4b. Verify bundled JetBrains Mono font asset and its licence text are served via /plugins/<name>/assets/*.
	for _, assetPath := range []string{
		"/plugins/@pig-roam/skin-hermes/assets/JetBrainsMono-Regular.woff2",
		"/plugins/@pig-roam/skin-hermes/assets/LICENSE-JetBrainsMono.txt",
		"/plugins/@pig-roam/skin-hermes/assets/xterm.css",
		"/plugins/@pig-roam/skin-hermes/assets/LICENSE-xterm.txt",
		"/plugins/@pig-roam/skin-hermes/assets/emojibase/en/data.json",
		"/plugins/@pig-roam/skin-hermes/assets/emojibase/en/shortcodes/emojibase.json",
		"/plugins/@pig-roam/skin-hermes/assets/LICENSE-emojibase.txt",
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
	if strings.Contains(fleetAfter, "PiG Hermes") {
		t.Fatalf("expected PiG Hermes harness gone after plugin removal, got: %s", fleetAfter)
	}
	if clearRes.WebScripts != nil {
		for _, p := range clearRes.WebScripts.Plugins {
			if p.Name == "@pig-roam/skin-hermes" {
				t.Fatalf("expected @pig-roam/skin-hermes removed from WebScripts after removal")
			}
		}
	}
}

func TestSkinHermesInteractiveApprovalAndClarifyFlow(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("shell script fake harness runs on Unix")
	}
	isoRoot := t.TempDir()
	workDir := t.TempDir()
	binDir := filepath.Join(isoRoot, "home", ".local", "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatalf("mkdir binDir: %v", err)
	}

	// Fake pig-hermes harness that emits an approval_request, then a clarify_request, then structured usage.
	fakeBin := filepath.Join(binDir, "pig-hermes")
	script := `#!/bin/sh
printf '%s\n' '{"type":"approval_request","id":"hermes-appr-1","title":"Run tests","toolName":"bash","toolArgs":{"cmd":"go test"}}'
IFS= read -r line1 || exit 0
case "$line1" in
  *'"choice":"once"'*)
    printf '%s\n' '{"type":"clarify_request","id":"hermes-clar-1","title":"Format code?","options":[{"id":"yes","label":"Yes"},{"id":"no","label":"No"}]}'
    IFS= read -r line2 || exit 0
    printf '%s\n' '{"type":"tool_execution_end","toolCallId":"tc-1","toolName":"edit_file","result":{"content":[{"type":"text","text":"edited"}]},"diffStats":{"additions":3,"deletions":1}}'
    printf '%s\n' '{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"HERMES_INTERACTIVE_OK"}}'
    printf '%s\n' '{"type":"message_end","usage":{"input":42,"output":18,"cost":{"total":0.0025}}}'
    ;;
  *)
    printf '%s\n' '{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"HERMES_DENIED"}}'
    ;;
esac
`
	if err := os.WriteFile(fakeBin, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake pig-hermes: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	rt, err := runtime.Start(ctx, runtime.Options{
		Name:         "hermes-interactive",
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

	// Start interactive stream against pig-hermes in background
	streamDone := make(chan string, 1)
	go func() {
		reqBody := `{"harness":"pig-hermes","prompt":"run interactive","interactive":true}`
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

	waitPending("hermes-appr-1")
	r1, err := http.Post(ts.URL+"/api/chat/respond", "application/json", bytes.NewBufferString(`{"id":"hermes-appr-1","choice":"once"}`))
	if err != nil || r1.StatusCode != http.StatusOK {
		t.Fatalf("respond approval failed: err=%v status=%v", err, r1)
	}
	_ = r1.Body.Close()

	waitPending("hermes-clar-1")
	r2, err := http.Post(ts.URL+"/api/chat/respond", "application/json", bytes.NewBufferString(`{"id":"hermes-clar-1","answer":"yes"}`))
	if err != nil || r2.StatusCode != http.StatusOK {
		t.Fatalf("respond clarify failed: err=%v status=%v", err, r2)
	}
	_ = r2.Body.Close()

	select {
	case streamBody := <-streamDone:
		for _, want := range []string{"HERMES_INTERACTIVE_OK", `"additions":3`, `"input":42`} {
			if !strings.Contains(streamBody, want) {
				t.Fatalf("expected %q in interactive SSE stream, got: %s", want, streamBody)
			}
		}
	case <-time.After(30 * time.Second):
		t.Fatalf("timed out waiting for interactive stream completion")
	}
}

func TestSkinHermesThinkingLevelReachesHarness(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("shell script fake harness runs on Unix")
	}
	isoRoot := t.TempDir()
	workDir := t.TempDir()
	binDir := filepath.Join(isoRoot, "home", ".local", "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatalf("mkdir binDir: %v", err)
	}

	// Fake pig-hermes echoes its CLI arguments so we verify --thinking high reaches the harness.
	fakeBin := filepath.Join(binDir, "pig-hermes")
	script := "#!/bin/sh\nprintf '{\"type\":\"message_update\",\"assistantMessageEvent\":{\"type\":\"text_delta\",\"delta\":\"ARGS:%s\"}}\\n' \"$*\"\n"
	if err := os.WriteFile(fakeBin, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake pig-hermes: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	rt, err := runtime.Start(ctx, runtime.Options{
		Name:         "hermes-thinking",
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
	t.Cleanup(ts.Close)

	reqBody := `{"harness":"pig-hermes","prompt":"think hard","thinkingLevel":"high"}`
	resp, err := http.Post(ts.URL+"/api/chat/stream", "application/json", bytes.NewBufferString(reqBody))
	if err != nil {
		t.Fatalf("POST /api/chat/stream: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/chat/stream = %d body=%s", resp.StatusCode, string(body))
	}
	if !strings.Contains(string(body), "--thinking high") {
		t.Fatalf("expected --thinking high in harness args, got: %s", string(body))
	}
}

func TestSkinHermesTerminalPTYAndPinSessionEndToEnd(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("integrated PTY terminal is macOS/Linux only (ConPTY not yet implemented)")
	}

	isoRoot := t.TempDir()
	workDir := filepath.Join(isoRoot, "workspace")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatalf("mkdir workDir: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	rt, err := runtime.Start(ctx, runtime.Options{
		Name:         "e2e-hermes-term",
		IsolatedRoot: isoRoot,
		CWD:          workDir,
		URL:          "http://127.0.0.1:18824",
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
	t.Cleanup(ts.Close)

	// 1. Verify listTerminals reports supported=true on macOS/Linux loopback.
	respList, err := http.Get(ts.URL + "/api/terminals")
	if err != nil {
		t.Fatalf("GET /api/terminals: %v", err)
	}
	var listRes struct {
		Supported bool `json:"supported"`
	}
	if err := json.NewDecoder(respList.Body).Decode(&listRes); err != nil {
		_ = respList.Body.Close()
		t.Fatalf("decode /api/terminals: %v", err)
	}
	_ = respList.Body.Close()
	if !listRes.Supported {
		t.Fatalf("expected GET /api/terminals supported=true on %s", goruntime.GOOS)
	}

	// 2. Open PTY terminal via POST /api/terminals, attach WebSocket, send resize + echo, read marker back.
	respOpen, err := http.Post(ts.URL+"/api/terminals", "application/json", bytes.NewBufferString(`{"cols":80,"rows":24}`))
	if err != nil {
		t.Fatalf("POST /api/terminals: %v", err)
	}
	var openRes struct {
		ID    string `json:"id"`
		WSURL string `json:"wsUrl"`
	}
	openBody, _ := io.ReadAll(respOpen.Body)
	_ = respOpen.Body.Close()
	if respOpen.StatusCode != http.StatusCreated || json.Unmarshal(openBody, &openRes) != nil || openRes.ID == "" || openRes.WSURL == "" {
		t.Fatalf("POST /api/terminals failed (%d): %s", respOpen.StatusCode, string(openBody))
	}

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + openRes.WSURL
	hdr := http.Header{"Origin": {ts.URL}}
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, hdr)
	if err != nil {
		t.Fatalf("websocket dial %s: %v", wsURL, err)
	}
	defer func() { _ = conn.Close() }()

	if err := conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"resize","cols":100,"rows":30}`)); err != nil {
		t.Fatalf("ws resize: %v", err)
	}
	if err := conn.WriteMessage(websocket.BinaryMessage, []byte("echo HERMES_PTY_ROUND8_OK\n")); err != nil {
		t.Fatalf("ws echo write: %v", err)
	}

	deadline := time.Now().Add(8 * time.Second)
	var acc strings.Builder
	for time.Now().Before(deadline) {
		_ = conn.SetReadDeadline(time.Now().Add(1500 * time.Millisecond))
		_, data, rerr := conn.ReadMessage()
		if rerr != nil {
			break
		}
		acc.Write(data)
		if strings.Contains(acc.String(), "HERMES_PTY_ROUND8_OK") {
			break
		}
	}
	if !strings.Contains(acc.String(), "HERMES_PTY_ROUND8_OK") {
		t.Fatalf("expected HERMES_PTY_ROUND8_OK from PTY websocket, got: %q", acc.String())
	}

	delReq, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/terminals/"+openRes.ID, nil)
	delResp, err := http.DefaultClient.Do(delReq)
	if err != nil {
		t.Fatalf("DELETE /api/terminals/%s: %v", openRes.ID, err)
	}
	_ = delResp.Body.Close()
	if delResp.StatusCode != http.StatusOK && delResp.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE /api/terminals/%s = %d", openRes.ID, delResp.StatusCode)
	}

	// 3. Verify pinSession persistence round-trip on durable conversations.
	respCreate, err := http.Post(ts.URL+"/api/durable/conversations", "application/json", bytes.NewBufferString(`{"title":"Pin test"}`))
	if err != nil {
		t.Fatalf("POST /api/durable/conversations: %v", err)
	}
	var created struct {
		Conversation struct {
			ID string `json:"id"`
		} `json:"conversation"`
	}
	cb, _ := io.ReadAll(respCreate.Body)
	_ = respCreate.Body.Close()
	if respCreate.StatusCode != http.StatusOK && respCreate.StatusCode != http.StatusCreated {
		t.Fatalf("create conversation = %d: %s", respCreate.StatusCode, string(cb))
	}
	_ = json.Unmarshal(cb, &created)
	if created.Conversation.ID == "" {
		t.Fatalf("expected conversation id in %s", string(cb))
	}

	respPin, err := http.Post(ts.URL+"/api/durable/conversations/"+created.Conversation.ID+"/pin", "application/json", bytes.NewBufferString(`{"pinned":true}`))
	if err != nil {
		t.Fatalf("POST pin: %v", err)
	}
	pinBody, _ := io.ReadAll(respPin.Body)
	_ = respPin.Body.Close()
	if respPin.StatusCode != http.StatusOK || !strings.Contains(string(pinBody), `"pinned":true`) {
		t.Fatalf("expected pinned:true, got (%d): %s", respPin.StatusCode, string(pinBody))
	}
}

func TestSkinHermesEmojiCompletionsParity(t *testing.T) {
	root := repoRootForTest(t)
	dataBytes, err := os.ReadFile(filepath.Join(root, "skins", "hermes", "assets", "emojibase", "en", "data.json"))
	if err != nil {
		t.Fatalf("read emojibase data.json: %v", err)
	}
	codesBytes, err := os.ReadFile(filepath.Join(root, "skins", "hermes", "assets", "emojibase", "en", "shortcodes", "emojibase.json"))
	if err != nil {
		t.Fatalf("read emojibase shortcodes: %v", err)
	}

	type rawEmoji struct {
		Emoji   string   `json:"emoji"`
		Hexcode string   `json:"hexcode"`
		Label   string   `json:"label"`
		Tags    []string `json:"tags"`
	}
	var data []rawEmoji
	if err := json.Unmarshal(dataBytes, &data); err != nil {
		t.Fatalf("unmarshal data.json: %v", err)
	}
	var rawCodes map[string]json.RawMessage
	if err := json.Unmarshal(codesBytes, &rawCodes); err != nil {
		t.Fatalf("unmarshal shortcodes: %v", err)
	}

	type entry struct {
		emoji    string
		code     string
		haystack []string
	}
	var index []entry
	for _, item := range data {
		rc, ok := rawCodes[item.Hexcode]
		if !ok {
			continue
		}
		var shortcodes []string
		var single string
		if err := json.Unmarshal(rc, &single); err == nil {
			shortcodes = []string{single}
		} else if err := json.Unmarshal(rc, &shortcodes); err != nil || len(shortcodes) == 0 {
			continue
		}
		hay := make([]string, 0, len(shortcodes)+len(item.Tags)+1)
		hay = append(hay, shortcodes...)
		hay = append(hay, item.Tags...)
		hay = append(hay, strings.ToLower(item.Label))
		index = append(index, entry{emoji: item.Emoji, code: shortcodes[0], haystack: hay})
	}

	search := func(query string, limit int) []string {
		q := strings.ToLower(query)
		var prefix, loose []entry
		for _, e := range index {
			isPref := strings.HasPrefix(e.code, q)
			if !isPref {
				for _, h := range e.haystack {
					if strings.HasPrefix(h, q) {
						isPref = true
						break
					}
				}
			}
			if isPref {
				prefix = append(prefix, e)
			} else {
				for _, h := range e.haystack {
					if strings.Contains(h, q) {
						loose = append(loose, e)
						break
					}
				}
			}
			if len(prefix) >= limit {
				break
			}
		}
		all := append(prefix, loose...)
		if len(all) > limit {
			all = all[:limit]
		}
		out := make([]string, len(all))
		for i, e := range all {
			out[i] = e.emoji + ":" + e.code
		}
		return out
	}

	cases := map[string][]string{
		"jo":   {"🤣:rofl", "😂:joy", "🥲:smiling_face_with_tear", "😜:stuck_out_tongue_winking_eye", "🥹:face_holding_back_tears", "😹:joy_cat", "👏:clap", "🏇:horse_racing"},
		"fire": {"❤️‍🔥:heart_on_fire", "🧑‍🚒:firefighter", "👨‍🚒:man_firefighter", "👩‍🚒:woman_firefighter", "🐦‍🔥:phoenix", "🚒:fire_engine", "🔥:fire", "🎆:fireworks"},
		"th":   {"🤔:thinking", "🤒:face_with_thermometer", "🤮:face_vomiting", "💭:thought_balloon", "👌:ok_hand", "🫰:hand_with_index_finger_and_thumb_crossed", "🤟:love_you_gesture", "☝️:point_up_2"},
	}
	for q, want := range cases {
		got := search(q, 8)
		if len(got) != len(want) {
			t.Fatalf("query %q len=%d want %d: got=%v", q, len(got), len(want), got)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("query %q[%d] = %q, want %q (full got=%v)", q, i, got[i], want[i], got)
			}
		}
	}
}

// TestSkinHermesShellSection9AndRemotePeer exercises every §9 shell API endpoint newly wired
// into @pig-roam/skin-hermes (file create/rename/delete, worktree list/create/remove, attachment
// upload + sendPrompt with attachments/contextSnippets/quote, session fork/export, projects,
// and backup export) plus a non-loopback remote peer loading the skin and performing an action.
func TestSkinHermesShellSection9AndRemotePeer(t *testing.T) {
	homeDir := t.TempDir()
	parentDir := t.TempDir()
	workDir := filepath.Join(parentDir, "repo")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatalf("mkdir workDir: %v", err)
	}
	binDir := t.TempDir()
	writeFakeHarnessBinary(t, binDir, "pig-hermes")

	// Initialize a real git repo in workDir so worktree list/create/remove work end-to-end.
	if _, err := exec.LookPath("git"); err == nil {
		if err := os.WriteFile(filepath.Join(workDir, "README.md"), []byte("# demo\n"), 0o644); err != nil {
			t.Fatalf("write README: %v", err)
		}
		for _, args := range [][]string{
			{"init"},
			{"config", "user.email", "test@example.com"},
			{"config", "user.name", "Test"},
			{"add", "README.md"},
			{"commit", "-m", "init"},
		} {
			cmd := exec.Command("git", args...)
			cmd.Dir = workDir
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v (%s)", args, err, string(out))
			}
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	rt, err := runtime.Start(ctx, runtime.Options{
		Name:    "e2e-skin-hermes-s9",
		HomeDir: homeDir,
		CWD:     workDir,
		URL:     "http://127.0.0.1:18824",
	})
	if err != nil {
		t.Fatalf("runtime.Start: %v", err)
	}
	defer func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer closeCancel()
		_ = rt.Close(closeCtx)
	}()

	srv, err := New(Config{
		Host:                "127.0.0.1",
		Port:                0,
		CWD:                 workDir,
		HomeDir:             homeDir,
		BinDirs:             []string{binDir},
		Runtime:             rt,
		AllowRemote:         true,
		AllowRemoteTerminal: false,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	skinSrc := filepath.Join(repoRootForTest(t), "skins", "hermes")
	copyDirForTest(t, skinSrc, filepath.Join(rt.PluginsDir(), "hermes"))

	applyResp, err := http.Post(ts.URL+"/api/plugins/apply", "application/json", nil)
	if err != nil {
		t.Fatalf("POST /api/plugins/apply: %v", err)
	}
	applyBytes, _ := io.ReadAll(applyResp.Body)
	_ = applyResp.Body.Close()
	var applyRes runtime.ApplyResult
	if applyResp.StatusCode != http.StatusOK || json.Unmarshal(applyBytes, &applyRes) != nil || !applyRes.OK {
		t.Fatalf("apply failed (%d): %s", applyResp.StatusCode, string(applyBytes))
	}

	postJSON := func(path string, body string) (int, []byte) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, ts.URL+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", ts.URL)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("POST %s: %v", path, err)
		}
		defer func() { _ = resp.Body.Close() }()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, b
	}

	// 1. File create -> rename -> delete
	if code, b := postJSON("/api/workspace/file/create", `{"path":"notes.txt","content":"hello"}`); code != http.StatusOK && code != http.StatusCreated {
		t.Fatalf("file/create = %d body=%s", code, string(b))
	}
	if code, b := postJSON("/api/workspace/file/rename", `{"from":"notes.txt","to":"notes-renamed.txt"}`); code != http.StatusOK {
		t.Fatalf("file/rename = %d body=%s", code, string(b))
	}
	if code, b := postJSON("/api/workspace/file/delete", `{"path":"notes-renamed.txt"}`); code != http.StatusOK {
		t.Fatalf("file/delete = %d body=%s", code, string(b))
	}

	// 2. Projects list & select
	projResp, err := http.Get(ts.URL + "/api/workspace/recent")
	if err != nil {
		t.Fatalf("GET /api/workspace/recent: %v", err)
	}
	_ = projResp.Body.Close()
	if projResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/workspace/recent = %d", projResp.StatusCode)
	}
	selBody, _ := json.Marshal(map[string]string{"path": workDir})
	if code, b := postJSON("/api/workspace/select", string(selBody)); code != http.StatusOK {
		t.Fatalf("workspace/select = %d body=%s", code, string(b))
	}

	// 3. Git worktrees list -> create -> remove (when git is available)
	if _, err := exec.LookPath("git"); err == nil {
		wtResp, err := http.Get(ts.URL + "/api/workspace/worktrees")
		if err != nil {
			t.Fatalf("GET /api/workspace/worktrees: %v", err)
		}
		_ = wtResp.Body.Close()
		if wtResp.StatusCode != http.StatusOK {
			t.Fatalf("GET /api/workspace/worktrees = %d", wtResp.StatusCode)
		}
		code, b := postJSON("/api/workspace/worktrees", `{"path":"wt-hermes-e2e","branch":"wt-hermes-e2e"}`)
		if code != http.StatusOK && code != http.StatusCreated {
			t.Fatalf("POST /api/workspace/worktrees = %d body=%s", code, string(b))
		}
		var wtCreated struct {
			Path string `json:"path"`
		}
		_ = json.Unmarshal(b, &wtCreated)
		if wtCreated.Path == "" {
			t.Fatalf("expected created worktree path, got %s", string(b))
		}
		delBody, _ := json.Marshal(map[string]any{"path": wtCreated.Path, "force": true})
		delReq, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/workspace/worktrees", bytes.NewReader(delBody))
		delReq.Header.Set("Content-Type", "application/json")
		delReq.Header.Set("Origin", ts.URL)
		delResp, err := http.DefaultClient.Do(delReq)
		if err != nil {
			t.Fatalf("DELETE /api/workspace/worktrees: %v", err)
		}
		delBytes, _ := io.ReadAll(delResp.Body)
		_ = delResp.Body.Close()
		if delResp.StatusCode != http.StatusOK {
			t.Fatalf("DELETE /api/workspace/worktrees = %d body=%s", delResp.StatusCode, string(delBytes))
		}
	}

	// 4. Upload file reference attachment + sendPrompt with attachments/contextSnippets/quote + fork + export
	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	fw, err := mw.CreateFormFile("file", "spec.txt")
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	_, _ = fw.Write([]byte("attachment payload"))
	_ = mw.Close()
	attReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/attachments", &mpBuf)
	attReq.Header.Set("Content-Type", mw.FormDataContentType())
	attReq.Header.Set("Origin", ts.URL)
	attResp, err := http.DefaultClient.Do(attReq)
	if err != nil {
		t.Fatalf("POST /api/attachments: %v", err)
	}
	attBytes, _ := io.ReadAll(attResp.Body)
	_ = attResp.Body.Close()
	if attResp.StatusCode != http.StatusOK && attResp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /api/attachments = %d body=%s", attResp.StatusCode, string(attBytes))
	}
	var attMeta struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		Path string `json:"path"`
		Mime string `json:"mime"`
	}
	if err := json.Unmarshal(attBytes, &attMeta); err != nil || attMeta.ID == "" {
		t.Fatalf("unexpected /api/attachments response: %s", string(attBytes))
	}

	// Create durable conversation -> send prompt with attachment, contextSnippet, quote -> fork -> export
	code, convBytes := postJSON("/api/durable/conversations", `{"title":"Hermes S9"}`)
	if code != http.StatusOK && code != http.StatusCreated {
		t.Fatalf("create durable conversation = %d body=%s", code, string(convBytes))
	}
	var convResp struct {
		Conversation struct {
			ID string `json:"id"`
		} `json:"conversation"`
		ID string `json:"id"`
	}
	_ = json.Unmarshal(convBytes, &convResp)
	convID := convResp.Conversation.ID
	if convID == "" {
		convID = convResp.ID
	}
	if convID == "" {
		t.Fatalf("missing conversation id in %s", string(convBytes))
	}
	if goruntime.GOOS != "windows" {
		streamPayload, _ := json.Marshal(map[string]any{
			"harness":               "pig-hermes",
			"prompt":                "check attachment",
			"durableConversationId": convID,
			"attachments":           []map[string]string{{"id": attMeta.ID, "name": attMeta.Name, "path": attMeta.Path, "mime": attMeta.Mime}},
			"contextSnippets":       []map[string]any{{"path": "README.md", "startLine": 1, "endLine": 1, "text": "# demo"}},
			"quote":                 map[string]string{"messageId": "m1", "text": "quoted line"},
		})
		if sc, sb := postJSON("/api/chat/stream", string(streamPayload)); sc != http.StatusOK {
			t.Fatalf("POST /api/chat/stream with attachments/snippets/quote = %d body=%s", sc, string(sb))
		}
	}
	// Fetch entries to obtain latest entryId for fork (matches shell.forkSession default behavior).
	entResp, err := http.Get(ts.URL + "/api/durable/conversations/" + convID + "/entries")
	if err != nil {
		t.Fatalf("GET entries: %v", err)
	}
	entBytes, _ := io.ReadAll(entResp.Body)
	_ = entResp.Body.Close()
	var entList struct {
		Entries []struct {
			ID string `json:"id"`
		} `json:"entries"`
	}
	_ = json.Unmarshal(entBytes, &entList)
	if len(entList.Entries) > 0 {
		forkBody, _ := json.Marshal(map[string]string{"entryId": entList.Entries[len(entList.Entries)-1].ID})
		if fc, fb := postJSON("/api/durable/conversations/"+convID+"/fork", string(forkBody)); fc != http.StatusOK && fc != http.StatusCreated {
			t.Fatalf("POST fork = %d body=%s", fc, string(fb))
		}
	}
	expResp, err := http.Get(ts.URL + "/api/durable/conversations/" + convID + "/export?format=markdown")
	if err != nil {
		t.Fatalf("GET export: %v", err)
	}
	expBytes, _ := io.ReadAll(expResp.Body)
	_ = expResp.Body.Close()
	if expResp.StatusCode != http.StatusOK || len(expBytes) == 0 {
		t.Fatalf("GET export = %d len=%d", expResp.StatusCode, len(expBytes))
	}

	// 5. Non-loopback remote peer: public skin asset loads without auth; data/action routes require
	// Bearer sign-in token; once signed in, remote peer loads the skin bundle and performs an action.
	var skinScriptURL string
	for _, p := range applyRes.WebScripts.Plugins {
		if p.Name == "@pig-roam/skin-hermes" {
			skinScriptURL = p.URL
			break
		}
	}
	if skinScriptURL == "" {
		t.Fatalf("missing @pig-roam/skin-hermes script URL")
	}

	// Unauthenticated remote peer: jailed static plugin asset is public (200), /api/backup/export is 401.
	assetRec := httptest.NewRecorder()
	assetReq := httptest.NewRequest(http.MethodGet, "/plugins/@pig-roam/skin-hermes/assets/xterm.css", nil)
	assetReq.Host = "hermes.remote.example:8799"
	assetReq.RemoteAddr = "203.0.113.25:54321"
	srv.Handler().ServeHTTP(assetRec, assetReq)
	if assetRec.Code != http.StatusOK {
		t.Fatalf("remote GET public skin asset = %d, want 200", assetRec.Code)
	}

	unauthRec := httptest.NewRecorder()
	unauthReq := httptest.NewRequest(http.MethodGet, "/api/backup/export", nil)
	unauthReq.Host = "hermes.remote.example:8799"
	unauthReq.RemoteAddr = "203.0.113.25:54321"
	srv.Handler().ServeHTTP(unauthRec, unauthReq)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated remote GET /api/backup/export = %d, want 401", unauthRec.Code)
	}

	unauthConvRec := httptest.NewRecorder()
	unauthConvReq := httptest.NewRequest(http.MethodGet, "/api/durable/conversations", nil)
	unauthConvReq.Host = "hermes.remote.example:8799"
	unauthConvReq.RemoteAddr = "203.0.113.25:54321"
	srv.Handler().ServeHTTP(unauthConvRec, unauthConvReq)
	if unauthConvRec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated remote GET /api/durable/conversations = %d, want 401", unauthConvRec.Code)
	}

	// Sign in as remote owner via one-time owner link.
	ol := rt.SignInOwnerLink()
	if ol == nil {
		t.Fatalf("SignInOwnerLink() is nil")
	}
	ownerLink, err := ol.Renew("http://hermes.remote.example:8799")
	if err != nil {
		t.Fatalf("OwnerLink.Renew: %v", err)
	}
	hashIdx := strings.IndexByte(ownerLink, '#')
	linkTok := ownerLink[hashIdx+1:]
	redeemPath := strings.TrimPrefix(ownerLink[:hashIdx], "http://hermes.remote.example:8799")
	redeemBody, _ := json.Marshal(map[string]string{"token": linkTok})
	redeemRec := httptest.NewRecorder()
	redeemReq := httptest.NewRequest(http.MethodPost, redeemPath, bytes.NewReader(redeemBody))
	redeemReq.Host = "hermes.remote.example:8799"
	redeemReq.RemoteAddr = "203.0.113.25:54321"
	redeemReq.Header.Set("Content-Type", "application/json")
	srv.Handler().ServeHTTP(redeemRec, redeemReq)
	var redeemResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(redeemRec.Body.Bytes(), &redeemResp)
	if redeemRec.Code != http.StatusOK || redeemResp.Token == "" {
		t.Fatalf("remote sign-in redeem = %d body=%s", redeemRec.Code, redeemRec.Body.String())
	}

	// Authenticated remote peer loads the skin web bundle and performs a real action (pin session + backup export).
	bundleRec := httptest.NewRecorder()
	bundleReq := httptest.NewRequest(http.MethodGet, skinScriptURL, nil)
	bundleReq.Host = "hermes.remote.example:8799"
	bundleReq.RemoteAddr = "203.0.113.25:54321"
	bundleReq.Header.Set("Authorization", "Bearer "+redeemResp.Token)
	srv.Handler().ServeHTTP(bundleRec, bundleReq)
	if bundleRec.Code != http.StatusOK || !strings.Contains(bundleRec.Body.String(), "hermes.desktop") {
		t.Fatalf("authenticated remote GET skin bundle = %d", bundleRec.Code)
	}

	pinRec := httptest.NewRecorder()
	pinReq := httptest.NewRequest(http.MethodPost, "/api/durable/conversations/"+convID+"/pin", strings.NewReader(`{"pinned":true}`))
	pinReq.Host = "hermes.remote.example:8799"
	pinReq.RemoteAddr = "203.0.113.25:54321"
	pinReq.Header.Set("Content-Type", "application/json")
	pinReq.Header.Set("Origin", "http://hermes.remote.example:8799")
	pinReq.Header.Set("Authorization", "Bearer "+redeemResp.Token)
	srv.Handler().ServeHTTP(pinRec, pinReq)
	if pinRec.Code != http.StatusOK {
		t.Fatalf("authenticated remote POST pin = %d body=%s", pinRec.Code, pinRec.Body.String())
	}

	bakRec := httptest.NewRecorder()
	bakReq := httptest.NewRequest(http.MethodGet, "/api/backup/export", nil)
	bakReq.Host = "hermes.remote.example:8799"
	bakReq.RemoteAddr = "203.0.113.25:54321"
	bakReq.Header.Set("Authorization", "Bearer "+redeemResp.Token)
	srv.Handler().ServeHTTP(bakRec, bakReq)
	if bakRec.Code != http.StatusOK {
		t.Fatalf("authenticated remote GET /api/backup/export = %d body=%s", bakRec.Code, bakRec.Body.String())
	}

	// Remote terminal is refused (403) unless --allow-remote-terminal is set.
	termRec := httptest.NewRecorder()
	termReq := httptest.NewRequest(http.MethodPost, "/api/terminals", strings.NewReader(`{"cols":80,"rows":24}`))
	termReq.Host = "hermes.remote.example:8799"
	termReq.RemoteAddr = "203.0.113.25:54321"
	termReq.Header.Set("Content-Type", "application/json")
	termReq.Header.Set("Origin", "http://hermes.remote.example:8799")
	termReq.Header.Set("Authorization", "Bearer "+redeemResp.Token)
	srv.Handler().ServeHTTP(termRec, termReq)
	if termRec.Code != http.StatusForbidden {
		t.Fatalf("remote POST /api/terminals without --allow-remote-terminal = %d, want 403", termRec.Code)
	}
}
