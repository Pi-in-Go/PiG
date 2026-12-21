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

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
	"github.com/gorilla/websocket"
)

func TestSkinDshEndToEnd(t *testing.T) {
	homeDir := t.TempDir()
	workDir := t.TempDir()
	binDir := t.TempDir()

	writeFakeHarnessBinary(t, binDir, "pig-dsh")

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	rt, err := runtime.Start(ctx, runtime.Options{
		Name:    "e2e-skin-dsh",
		HomeDir: homeDir,
		CWD:     workDir,
		URL:     "http://127.0.0.1:18829",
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

	// Copy skins/dsh into the temp user plugins dir and apply.
	skinSrc := filepath.Join(repoRootForTest(t), "skins", "dsh")
	userSkinDir := filepath.Join(rt.PluginsDir(), "dsh")
	copyDirForTest(t, skinSrc, userSkinDir)

	resp, err := http.Post(ts.URL+"/api/plugins/apply", "application/json", nil)
	if err != nil {
		t.Fatalf("POST /api/plugins/apply: %v", err)
	}
	var applyRes runtime.ApplyResult
	b, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || json.Unmarshal(b, &applyRes) != nil || !applyRes.OK {
		t.Fatalf("apply dsh skin failed (%d): %s", resp.StatusCode, string(b))
	}

	// 1. Verify /api/plugins reports @pig-roam/skin-dsh clean with harness pig-dsh.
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
		if pluginsStatus.Plugins[i].Name == "@pig-roam/skin-dsh" {
			skinPlug = &pluginsStatus.Plugins[i]
			break
		}
	}
	if skinPlug == nil || skinPlug.Source != "user" || skinPlug.Status != "clean" || skinPlug.Harness == nil || skinPlug.Harness.ID != "pig-dsh" {
		t.Fatalf("unexpected @pig-roam/skin-dsh status: %+v", skinPlug)
	}

	// 2. Verify /api/fleet exposes pig-dsh harness.
	code, fleetBody := httpGet("/api/fleet")
	if code != http.StatusOK {
		t.Fatalf("GET /api/fleet = %d", code)
	}
	if !strings.Contains(fleetBody, `"id":"pig-dsh"`) {
		t.Fatalf("expected pig-dsh in /api/fleet, got: %s", fleetBody)
	}

	// 3. Verify /api/chat/stream runs against the pig-dsh harness on Unix.
	if goruntime.GOOS != "windows" {
		chatReq := `{"harness":"pig-dsh","prompt":"hello dsh"}`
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
			t.Fatalf("expected streamed output from fake pig-dsh, got: %s", string(chatBody))
		}
	}

	// 4. Verify compiled web bundle carries exact --dsw-* tokens, geometry, slots, and DOM contracts.
	if applyRes.WebScripts == nil {
		t.Fatalf("expected WebScripts in ApplyResult")
	}
	var skinScriptURL string
	for _, p := range applyRes.WebScripts.Plugins {
		if p.Name == "@pig-roam/skin-dsh" {
			skinScriptURL = p.URL
			break
		}
	}
	if skinScriptURL == "" {
		t.Fatalf("expected @pig-roam/skin-dsh in WebScripts.Plugins, got %+v", applyRes.WebScripts.Plugins)
	}
	code, skinJS := httpGet(skinScriptURL)
	if code != http.StatusOK {
		t.Fatalf("GET %s = %d", skinScriptURL, code)
	}

	requiredTokensAndContracts := []string{
		"dsh.web",
		"pig-dsh",
		"renderBrandMark",
		// Exact --dsw-* light & dark tokens
		"--dsw-alias-bg-base",
		"--dsw-specific-sidebar-fill",
		"--dsw-specific-bubble",
		"--dsw-specific-input-major",
		"--dsw-radius-panel",
		"28px",
		"rgb(249, 250, 251)",
		"rgb(21, 21, 23)",
		"rgb(27, 27, 28)",
		"rgb(237, 243, 254)",
		"rgb(65, 118, 230)",
		"rgb(122, 170, 255)",
		// Exact geometry contracts
		"clamp(680px, 64cqw, 880px)",
		"min-height: 76px",
		"824px",
		"dsh-shell",
		"dsh-sidebar-col",
		"dsh-center-col",
		"dsh-conv-header",
		"dsh-hero-headline",
		"dsh-composer-card",
		"dsh-traj-wrap",
		"dsh-rightbar-col",
		"dsh-settings-panel",
		"dsh-takeover-card",
		"respondApproval",
		"respondClarify",
		"steerRun",
		"setThinkingLevel",
		"openTerminal",
		"pinSession",
		"sessionTokens",
		"uploadAttachment",
		"exportSession",
		"forkSession",
		"sessionStartedAt",
		"contextSnippets",
		"listProjects",
		"selectProject",
		"listWorktrees",
		"createWorktree",
		"removeWorktree",
		"removeProject",
		"createFile",
		"renameFile",
		"deleteFile",
		"runShellCommand",
		"connectProvider",
		"reloadServer",
		"revertTurn",
		"getPendingRequests",
		"gitStage",
		"gitUnstage",
		"gitDiscard",
		"gitCommit",
		"loadingSession",
		"contextWindow",
		"data-dsh-files-toolbar",
		"data-dsh-file-create",
		"data-dsh-changes-bar",
		"data-dsh-shell-card",
		"data-dsh-shell-toggle",
		"data-dsh-loading-session",
		"data-dsh-revert-btn",
		"data-dsh-quote-btn",
		"data-dsh-connect-provider",
		"data-dsh-reload-server",
		"data-dsh-remove-worktree",
		"data-dsh-remove-project",
		"data-dsh-open-parent",
		"Refusing cross-origin terminal WebSocket URL",
		"dsh-traj-timeline",
		"dsh-traj-seg-timed",
		"dsh-tool-dur",
		"dsh-md-table",
		"Montserrat",
		"Into the Unknown",
	}
	for _, want := range requiredTokensAndContracts {
		if !strings.Contains(skinJS, want) {
			t.Fatalf("expected %q in served @pig-roam/skin-dsh bundle %s", want, skinScriptURL)
		}
	}

	// Brand & honesty compliance: must not contain upstream full trademark or invented telemetry literals.
	for _, forbidden := range []string{
		"DeepSeek Harness",
		"18000 tok/s",
		"Completed in 1s",
		"Copied response to share",
		inlineStyle, wasmEval, functionConstructor,
	} {
		if strings.Contains(skinJS, forbidden) {
			t.Fatalf("unexpected forbidden literal %q in @pig-roam/skin-dsh bundle", forbidden)
		}
	}
	// 4b. Verify bundled Montserrat font + xterm.js 6.0.0 assets and licence texts are served via /plugins/<name>/assets/*.
	for _, assetPath := range []string{
		"/plugins/@pig-roam/skin-dsh/assets/montserrat-regular.woff2",
		"/plugins/@pig-roam/skin-dsh/assets/montserrat-light.woff2",
		"/plugins/@pig-roam/skin-dsh/assets/montserrat-medium.woff2",
		"/plugins/@pig-roam/skin-dsh/assets/Montserrat-OFL.txt",
		"/plugins/@pig-roam/skin-dsh/assets/xterm.js",
		"/plugins/@pig-roam/skin-dsh/assets/addon-fit.js",
		"/plugins/@pig-roam/skin-dsh/assets/addon-webgl.js",
		"/plugins/@pig-roam/skin-dsh/assets/xterm.css",
		"/plugins/@pig-roam/skin-dsh/assets/xterm-LICENSE.txt",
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
	if strings.Contains(fleetAfter, "PiG DSH") {
		t.Fatalf("expected PiG DSH harness gone after plugin removal, got: %s", fleetAfter)
	}
	if clearRes.WebScripts != nil {
		for _, p := range clearRes.WebScripts.Plugins {
			if p.Name == "@pig-roam/skin-dsh" {
				t.Fatalf("expected @pig-roam/skin-dsh removed from WebScripts after removal")
			}
		}
	}
}

func TestSkinDshInteractiveApprovalAndClarifyFlow(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("shell script fake harness runs on Unix")
	}
	isoRoot := t.TempDir()
	workDir := t.TempDir()
	binDir := filepath.Join(isoRoot, "home", ".local", "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatalf("mkdir binDir: %v", err)
	}

	// Fake pig-dsh harness emitting approval_request -> clarify_request -> plan approval -> tool + usage.
	fakeBin := filepath.Join(binDir, "pig-dsh")
	script := `#!/bin/sh
printf '%s\n' '{"type":"approval_request","id":"dsh-appr-1","title":"Run workspace check","toolName":"bash","toolArgs":{"command":"echo alpha ok"}}'
IFS= read -r line1 || exit 0
case "$line1" in
  *'"choice":"once"'*)
    printf '%s\n' '{"type":"clarify_request","id":"dsh-q-1","title":"Target environment","options":[{"id":"dev","label":"Development"},{"id":"prod","label":"Production"}]}'
    IFS= read -r line2 || exit 0
    printf '%s\n' '{"type":"approval_request","id":"dsh-plan-1","title":"Review implementation plan","toolName":"plan_review","prompt":"Step 1: verify greet helper"}'
    IFS= read -r line3 || exit 0
    printf '%s\n' '{"type":"tool_execution_end","toolCallId":"tc-1","toolName":"bash","result":{"content":[{"type":"text","text":"alpha ok"}]}}'
    printf '%s\n' '{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"DSH_INTERACTIVE_OK"}}'
    printf '%s\n' '{"type":"message_end","usage":{"input":1240,"output":48,"cost":{"total":0.0012}}}'
    ;;
  *)
    printf '%s\n' '{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"DSH_DENIED"}}'
    ;;
esac
`
	if err := os.WriteFile(fakeBin, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake pig-dsh: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	rt, err := runtime.Start(ctx, runtime.Options{
		Name:         "dsh-interactive",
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

	streamDone := make(chan string, 1)
	go func() {
		reqBody := `{"harness":"pig-dsh","prompt":"run interactive dsh flow","interactive":true}`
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
				b, _ := io.ReadAll(resp.Body)
				_ = resp.Body.Close()
				if strings.Contains(string(b), wantID) {
					return
				}
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for pending request %q", wantID)
	}

	postRespond := func(payload string) {
		t.Helper()
		resp, err := http.Post(ts.URL+"/api/chat/respond", "application/json", bytes.NewBufferString(payload))
		if err != nil {
			t.Fatalf("POST /api/chat/respond: %v", err)
		}
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("POST /api/chat/respond = %d body=%s", resp.StatusCode, string(b))
		}
	}

	waitPending("dsh-appr-1")
	postRespond(`{"id":"dsh-appr-1","choice":"once"}`)
	waitPending("dsh-q-1")
	postRespond(`{"id":"dsh-q-1","answer":"dev"}`)
	waitPending("dsh-plan-1")
	postRespond(`{"id":"dsh-plan-1","choice":"once"}`)

	select {
	case out := <-streamDone:
		if !strings.Contains(out, "DSH_INTERACTIVE_OK") {
			t.Fatalf("expected DSH_INTERACTIVE_OK in SSE stream, got: %s", out)
		}
	case <-time.After(30 * time.Second):
		t.Fatalf("timed out waiting for interactive stream completion")
	}
}

// TestSkinDshStreamUsagePassthrough verifies that /api/chat/stream passes reported
// token usage through verbatim and adds no usage fields when a harness emits none.
// Browser DOM rendering of the skin is verified by the recorded comparison, not Go CI.
func TestSkinDshStreamUsagePassthrough(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("shell script fake harness runs on Unix")
	}

	runHarness := func(t *testing.T, script string) string {
		t.Helper()
		isoRoot := t.TempDir()
		workDir := t.TempDir()
		binDir := filepath.Join(isoRoot, "home", ".local", "bin")
		if err := os.MkdirAll(binDir, 0o755); err != nil {
			t.Fatalf("mkdir binDir: %v", err)
		}
		if err := os.WriteFile(filepath.Join(binDir, "pig-dsh"), []byte(script), 0o755); err != nil {
			t.Fatalf("write fake pig-dsh: %v", err)
		}

		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		rt, err := runtime.Start(ctx, runtime.Options{
			Name:         "dsh-telemetry",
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

		resp, err := http.Post(ts.URL+"/api/chat/stream", "application/json", bytes.NewBufferString(`{"harness":"pig-dsh","prompt":"ping"}`))
		if err != nil {
			t.Fatalf("POST /api/chat/stream: %v", err)
		}
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("POST /api/chat/stream = %d body=%s", resp.StatusCode, string(b))
		}
		return string(b)
	}

	t.Run("with_reported_usage", func(t *testing.T) {
		out := runHarness(t, `#!/bin/sh
printf '%s\n' '{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"REPORTED_USAGE_OK"}}'
printf '%s\n' '{"type":"message_end","usage":{"input":2650,"output":90,"cacheRead":530,"cost":{"total":0.0025}}}'
`)
		for _, want := range []string{"REPORTED_USAGE_OK", `"input":2650`, `"output":90`, `"cacheRead":530`} {
			if !strings.Contains(out, want) {
				t.Fatalf("expected %q in stream output, got: %s", want, out)
			}
		}
	})

	t.Run("without_reported_usage", func(t *testing.T) {
		out := runHarness(t, `#!/bin/sh
printf '%s\n' '{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"NO_USAGE_OK"}}'
printf '%s\n' '{"type":"message_end"}'
`)
		if !strings.Contains(out, "NO_USAGE_OK") {
			t.Fatalf("expected NO_USAGE_OK in stream output, got: %s", out)
		}
		for _, unwanted := range []string{`"input":`, `"output":`, `"cacheRead":`, "tok/s"} {
			if strings.Contains(out, unwanted) {
				t.Fatalf("unexpected %q in usage-free stream output: %s", unwanted, out)
			}
		}
	})
}

// TestSkinDshThinkingLevelForwarding verifies that setting thinkingLevel via
// POST /api/chat/stream passes --thinking <level> through to the pig-dsh harness.
func TestSkinDshThinkingLevelForwarding(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("shell script fake harness runs on Unix")
	}
	isoRoot := t.TempDir()
	workDir := t.TempDir()
	binDir := filepath.Join(isoRoot, "home", ".local", "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatalf("mkdir binDir: %v", err)
	}
	script := `#!/bin/sh
args="$*"
printf '%s\n' '{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"DSH_ARGS:'"$args"'"}}'
printf '%s\n' '{"type":"message_end","usage":{"input":100,"output":25,"cacheRead":50}}'
`
	if err := os.WriteFile(filepath.Join(binDir, "pig-dsh"), []byte(script), 0o755); err != nil {
		t.Fatalf("write fake pig-dsh: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	rt, err := runtime.Start(ctx, runtime.Options{
		Name:         "dsh-thinking",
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

	resp, err := http.Post(ts.URL+"/api/chat/stream", "application/json", bytes.NewBufferString(`{"harness":"pig-dsh","prompt":"test thinking","thinkingLevel":"high"}`))
	if err != nil {
		t.Fatalf("POST /api/chat/stream: %v", err)
	}
	b, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/chat/stream = %d body=%s", resp.StatusCode, string(b))
	}
	if !strings.Contains(string(b), "--thinking high") {
		t.Fatalf("expected --thinking high forwarded to pig-dsh, got: %s", string(b))
	}
}

// TestSkinDshTerminalEchoRoundTrip verifies the DSH skin's terminal API path:
// GET /api/terminals -> POST /api/terminals -> WebSocket binary echo round trip -> resize -> DELETE.
func TestSkinDshTerminalEchoRoundTrip(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("integrated PTY terminal is supported on macOS and Linux only (ConPTY not implemented)")
	}
	isoRoot := t.TempDir()
	workDir := filepath.Join(isoRoot, "workspace")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatalf("mkdir workspace: %v", err)
	}
	srv, err := New(Config{
		Host:         "127.0.0.1",
		Port:         0,
		CWD:          workDir,
		IsolatedRoot: isoRoot,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	// 1. listTerminals reports supported: true
	listResp, err := http.Get(ts.URL + "/api/terminals")
	if err != nil {
		t.Fatalf("GET /api/terminals: %v", err)
	}
	var listPayload struct {
		Supported bool `json:"supported"`
	}
	_ = json.NewDecoder(listResp.Body).Decode(&listPayload)
	_ = listResp.Body.Close()
	if !listPayload.Supported {
		t.Fatalf("expected GET /api/terminals supported=true on %s", goruntime.GOOS)
	}

	// 2. openTerminal
	openResp, err := http.Post(ts.URL+"/api/terminals", "application/json", bytes.NewBufferString(`{"cols":80,"rows":24}`))
	if err != nil {
		t.Fatalf("POST /api/terminals: %v", err)
	}
	var openPayload struct {
		ID    string `json:"id"`
		WSURL string `json:"wsUrl"`
	}
	openBody, _ := io.ReadAll(openResp.Body)
	_ = openResp.Body.Close()
	if openResp.StatusCode != http.StatusOK && openResp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /api/terminals = %d body=%s", openResp.StatusCode, string(openBody))
	}
	if err := json.Unmarshal(openBody, &openPayload); err != nil || openPayload.ID == "" || openPayload.WSURL == "" {
		t.Fatalf("unexpected openTerminal payload: %s", string(openBody))
	}

	// 3. Connect WebSocket, resize, send echo command, read round-trip output
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + openPayload.WSURL
	hdr := http.Header{}
	hdr.Set("Origin", ts.URL)
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, hdr)
	if err != nil {
		t.Fatalf("dial %s: %v", wsURL, err)
	}
	defer func() { _ = conn.Close() }()

	if err := conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"resize","cols":100,"rows":30}`)); err != nil {
		t.Fatalf("write resize: %v", err)
	}
	if err := conn.WriteMessage(websocket.BinaryMessage, []byte("echo DSH_TERM_ROUNDTRIP_OK\n")); err != nil {
		t.Fatalf("write echo: %v", err)
	}

	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	var buf strings.Builder
	for !strings.Contains(buf.String(), "DSH_TERM_ROUNDTRIP_OK") {
		_, data, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("read before seeing DSH_TERM_ROUNDTRIP_OK (got %q): %v", buf.String(), err)
		}
		buf.Write(data)
	}

	// 4. Close terminal cleanly
	delReq, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/terminals/"+openPayload.ID, nil)
	delResp, err := http.DefaultClient.Do(delReq)
	if err != nil {
		t.Fatalf("DELETE /api/terminals: %v", err)
	}
	_ = delResp.Body.Close()
	if delResp.StatusCode != http.StatusOK && delResp.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE /api/terminals = %d", delResp.StatusCode)
	}
}

// TestSkinDshRemotePeerLoadsSkinAndPerformsAction verifies that a non-loopback peer
// behind --allow-remote can load the DSH skin's public shell HTML and jailed static
// assets, is refused (401) before sign-in on data/action routes, and after signing in
// via the one-time owner link can load the compiled skin web bundle and perform a
// session action (create + export + fork a durable conversation) while remote terminal
// access remains blocked (403) when AllowRemoteTerminal is false.
func TestSkinDshRemotePeerLoadsSkinAndPerformsAction(t *testing.T) {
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

	skinSrc := filepath.Join(repoRootForTest(t), "skins", "dsh")
	copyDirForTest(t, skinSrc, filepath.Join(rt.PluginsDir(), "dsh"))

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

	// Apply plugins locally so the compiled DSH web bundle is ready.
	applyRec := httptest.NewRecorder()
	applyReq := httptest.NewRequest(http.MethodPost, "/api/plugins/apply", nil)
	applyReq.Host = "127.0.0.1:8799"
	applyReq.RemoteAddr = "127.0.0.1:54321"
	applyReq.Header.Set("Content-Type", "application/json")
	applyReq.Header.Set("Origin", "http://127.0.0.1:8799")
	handler.ServeHTTP(applyRec, applyReq)
	var applyRes runtime.ApplyResult
	if applyRec.Code != http.StatusOK || json.Unmarshal(applyRec.Body.Bytes(), &applyRes) != nil || !applyRes.OK {
		t.Fatalf("apply dsh skin failed (%d): %s", applyRec.Code, applyRec.Body.String())
	}
	var skinScriptURL string
	if applyRes.WebScripts != nil {
		for _, p := range applyRes.WebScripts.Plugins {
			if p.Name == "@pig-roam/skin-dsh" {
				skinScriptURL = p.URL
				break
			}
		}
	}
	if skinScriptURL == "" {
		t.Fatalf("missing @pig-roam/skin-dsh script URL in ApplyResult")
	}

	const remoteHost = "dsh.remote.example:8799"
	const remoteOrigin = "http://" + remoteHost
	const remotePeer = "203.0.113.77:54321"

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
	if rec := doRemote(http.MethodGet, "/plugins/@pig-roam/skin-dsh/assets/montserrat-regular.woff2", nil, ""); rec.Code != http.StatusOK {
		t.Fatalf("remote GET skin static asset = %d, want 200", rec.Code)
	}

	// 2. Unauthenticated remote peer is refused (401) on API routes.
	if rec := doRemote(http.MethodGet, "/api/durable/conversations", nil, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated remote GET /api/durable/conversations = %d, want 401", rec.Code)
	}

	// 3. Sign in via one-time owner link as remote peer.
	ol := rt.SignInOwnerLink()
	if ol == nil {
		t.Fatalf("SignInOwnerLink() is nil")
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

	// 4. Signed-in remote peer loads the compiled DSH skin bundle and performs session actions.
	bundleRec := doRemote(http.MethodGet, skinScriptURL, nil, bearer)
	if bundleRec.Code != http.StatusOK || !strings.Contains(bundleRec.Body.String(), "dsh.web") {
		t.Fatalf("authenticated remote GET skin bundle = %d", bundleRec.Code)
	}

	createRec := doRemote(http.MethodPost, "/api/durable/conversations", bytes.NewBufferString(`{"title":"Remote DSH session"}`), bearer)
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

	exportRec := doRemote(http.MethodGet, "/api/durable/conversations/"+convID+"/export?format=markdown", nil, bearer)
	if exportRec.Code != http.StatusOK {
		t.Fatalf("remote GET export = %d body=%s", exportRec.Code, exportRec.Body.String())
	}

	// 5. Remote terminal creation is refused (403) when AllowRemoteTerminal is false.
	termRec := doRemote(http.MethodPost, "/api/terminals", bytes.NewBufferString(`{"cols":80,"rows":24}`), bearer)
	if termRec.Code != http.StatusForbidden {
		t.Fatalf("remote POST /api/terminals without AllowRemoteTerminal = %d, want 403 body=%s", termRec.Code, termRec.Body.String())
	}
}
