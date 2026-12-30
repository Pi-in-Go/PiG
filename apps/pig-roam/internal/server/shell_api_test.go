package server

import (
	"bufio"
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

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
)

// newLoopbackRequest builds an in-process test request with honest loopback RemoteAddr and Host.
func newLoopbackRequest(method, target string, body io.Reader) *http.Request {
	req := httptest.NewRequest(method, target, body)
	req.RemoteAddr = "127.0.0.1:54321"
	req.Host = "127.0.0.1:8799"
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return req
}

func TestIsolatedRootExcludesUserHomeSessionsAndHarnesses(t *testing.T) {
	// Populate a fake HOME with a PiG session and a pig-fake harness binary.
	fakeHome := t.TempDir()
	sessionDir := filepath.Join(fakeHome, ".pig", "agent", "sessions", "fake-proj")
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatalf("mkdir fake sessions: %v", err)
	}
	sessFile := filepath.Join(sessionDir, "sess-1.jsonl")
	sessBody := "{\"type\":\"session\",\"id\":\"fake-1\",\"cwd\":\"/tmp/fake-proj\",\"title\":\"Leak Session\"}\n" +
		"{\"type\":\"message\",\"id\":\"m1\",\"message\":{\"role\":\"user\",\"content\":[{\"type\":\"text\",\"text\":\"hello from fake home\"}]}}\n"
	if err := os.WriteFile(sessFile, []byte(sessBody), 0o644); err != nil {
		t.Fatalf("write fake session: %v", err)
	}
	fakeBinDir := filepath.Join(fakeHome, ".local", "bin")
	if err := os.MkdirAll(fakeBinDir, 0o755); err != nil {
		t.Fatalf("mkdir fake bin: %v", err)
	}
	binName := "pig-leak"
	if goruntime.GOOS == "windows" {
		binName += ".exe"
	}
	if err := os.WriteFile(filepath.Join(fakeBinDir, binName), []byte("#!/bin/sh\necho ok\n"), 0o755); err != nil {
		t.Fatalf("write fake harness: %v", err)
	}

	// Point HOME / USERPROFILE to fakeHome so un-isolated lookups would see them.
	t.Setenv("HOME", fakeHome)
	t.Setenv("USERPROFILE", fakeHome)

	// Start an isolated server rooted at a fresh directory.
	isolatedRoot := t.TempDir()
	workDir := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	rt, err := runtime.Start(ctx, runtime.Options{
		Name:         "iso-test",
		IsolatedRoot: isolatedRoot,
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
		Host:         "127.0.0.1",
		Port:         0,
		CWD:          workDir,
		IsolatedRoot: isolatedRoot,
		Runtime:      rt,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	// GET /api/sessions must return 0 sessions and 0 project groups.
	resp, raw := doJSONRequest(t, ts.Client(), http.MethodGet, ts.URL+"/api/sessions", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/sessions = %d body=%s", resp.StatusCode, string(raw))
	}
	var sessResp struct {
		Sessions []any `json:"sessions"`
		Groups   []any `json:"groups"`
		Count    int   `json:"count"`
	}
	if err := json.Unmarshal(raw, &sessResp); err != nil {
		t.Fatalf("decode /api/sessions: %v", err)
	}
	if sessResp.Count != 0 || len(sessResp.Sessions) != 0 || len(sessResp.Groups) != 0 {
		t.Fatalf("isolated server leaked sessions/groups from fake home: %+v", sessResp)
	}

	// GET /api/fleet must include only the built-in in-process pig harness (fakeHome's pig-leak is not discovered).
	resp, raw = doJSONRequest(t, ts.Client(), http.MethodGet, ts.URL+"/api/fleet", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/fleet = %d body=%s", resp.StatusCode, string(raw))
	}
	var fleetResp struct {
		Harnesses []struct {
			ID         string `json:"id"`
			BinaryPath string `json:"binaryPath"`
		} `json:"harnesses"`
		Count int `json:"count"`
	}
	if err := json.Unmarshal(raw, &fleetResp); err != nil {
		t.Fatalf("decode /api/fleet: %v", err)
	}
	if fleetResp.Count != 1 || len(fleetResp.Harnesses) != 1 || fleetResp.Harnesses[0].ID != "pig" || fleetResp.Harnesses[0].BinaryPath != "" {
		t.Fatalf("isolated server leaked harnesses from fake home (expected only built-in pig): %+v", fleetResp)
	}

	// GET /api/sessions/messages on fakeHome's session file must be refused (403).
	resp, _ = doJSONRequest(t, ts.Client(), http.MethodGet, ts.URL+"/api/sessions/messages?path="+sessFile, nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("GET /api/sessions/messages for fake home file = %d, want 403", resp.StatusCode)
	}
}

func TestInteractiveApprovalEndToEnd(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("shell script fake harness runs on Unix")
	}

	binDir := t.TempDir()
	workDir := t.TempDir()
	homeDir := t.TempDir()

	// Fake harness binary: emits approval_request, reads one JSON line from stdin,
	// and emits APPROVED or DENIED depending on choice.
	fakeBin := filepath.Join(binDir, "pig-approve")
	script := `#!/bin/sh
printf '%s\n' '{"type":"approval_request","id":"req-1","title":"Run shell","toolName":"bash","toolArgs":{"cmd":"ls"}}'
IFS= read -r line || exit 0
case "$line" in
  *'"choice":"once"'*)
    printf '%s\n' '{"type":"tool_execution_start","toolCallId":"tc-1","toolName":"bash","args":{"cmd":"ls"}}'
    printf '%s\n' '{"type":"tool_execution_end","toolCallId":"tc-1","toolName":"bash","result":{"content":[{"type":"text","text":"APPROVED_OK"}]},"diffStats":{"additions":2,"deletions":1}}'
    printf '%s\n' '{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"PROCEEDED"}}'
    printf '%s\n' '{"type":"message_end","usage":{"input":10,"output":5,"cost":{"total":0.001}}}'
    ;;
  *)
    printf '%s\n' '{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"STOPPED_BY_DENY"}}'
    ;;
esac
`
	if err := os.WriteFile(fakeBin, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake harness: %v", err)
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
	ts := httptest.NewServer(srv.Handler())
	streamCtx, streamCancel := context.WithCancel(context.Background())
	t.Cleanup(func() {
		streamCancel()
		ts.CloseClientConnections()
		ts.Close()
	})

	runCase := func(choice, wantText string) {
		t.Helper()
		body, _ := json.Marshal(map[string]any{
			"harness":     "pig-approve",
			"prompt":      "run ls",
			"interactive": true,
		})
		// Use a fresh client per request to avoid HTTP/1.1 connection contention with the open SSE stream.
		streamClient := &http.Client{}
		apiClient := &http.Client{}
		req, err := http.NewRequestWithContext(streamCtx, http.MethodPost, ts.URL+"/api/chat/stream", bytes.NewReader(body))
		if err != nil {
			t.Fatalf("new POST /api/chat/stream: %v", err)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := streamClient.Do(req)
		if err != nil {
			t.Fatalf("POST /api/chat/stream: %v", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("stream status = %d", resp.StatusCode)
		}
		runID := resp.Header.Get("X-Pig-Roam-Run-ID")
		if runID == "" {
			t.Fatalf("missing X-Pig-Roam-Run-ID header")
		}

		br := bufio.NewReader(resp.Body)
		var events []harness.StreamEvent
		responded := false
		respondDone := make(chan struct{})
		for {
			line, err := br.ReadString('\n')
			if len(line) > 0 {
				line = strings.TrimRight(line, "\r\n")
				if strings.HasPrefix(line, "data:") {
					var ev harness.StreamEvent
					if jerr := json.Unmarshal([]byte(strings.TrimSpace(strings.TrimPrefix(line, "data:"))), &ev); jerr == nil {
						events = append(events, ev)
						if ev.Type == "interactive_request" && !responded {
							responded = true
							go func() {
								defer close(respondDone)
								pResp, pRaw := doJSONRequest(t, apiClient, http.MethodGet, ts.URL+"/api/chat/pending?runId="+runID, nil)
								if pResp.StatusCode != http.StatusOK || !strings.Contains(string(pRaw), "req-1") {
									t.Errorf("GET /api/chat/pending = %d body=%s", pResp.StatusCode, string(pRaw))
								}
								rResp, rRaw := doJSONRequest(t, apiClient, http.MethodPost, ts.URL+"/api/chat/respond", map[string]any{
									"runId":  runID,
									"id":     "req-1",
									"choice": choice,
								})
								if rResp.StatusCode != http.StatusOK {
									t.Errorf("POST /api/chat/respond = %d body=%s", rResp.StatusCode, string(rRaw))
								}
							}()
						}
					}
				}
			}
			if err != nil {
				break
			}
		}
		if responded {
			<-respondDone
		}

		foundText := false
		foundDiffStats := false
		foundTokens := false
		foundToolTiming := false
		var sawToolStart, sawToolEnd bool
		for _, ev := range events {
			if ev.Type == "text_delta" && strings.Contains(ev.Text, wantText) {
				foundText = true
			}
			if ev.Type == "tool_start" && ev.StartedAt != "" {
				sawToolStart = true
			}
			if ev.Type == "tool_end" {
				if ev.EndedAt != "" {
					sawToolEnd = true
				}
				if ev.DiffStats != nil && ev.DiffStats.Additions == 2 && ev.DiffStats.Deletions == 1 {
					foundDiffStats = true
				}
			}
			if ev.Type == "message_end" && ev.Tokens != nil && ev.Tokens.Input == 10 && ev.Tokens.Output == 5 && ev.Cost != nil && *ev.Cost > 0 {
				foundTokens = true
			}
		}
		foundToolTiming = sawToolStart && sawToolEnd
		if !foundText {
			t.Fatalf("choice=%s: expected text %q in events: %+v", choice, wantText, events)
		}
		if choice == "once" && (!foundDiffStats || !foundTokens || !foundToolTiming) {
			t.Fatalf("expected structured diffStats=%v, tokens=%v, toolTiming=%v in stream events", foundDiffStats, foundTokens, foundToolTiming)
		}
	}

	runCase("once", "PROCEEDED")
	runCase("deny", "STOPPED_BY_DENY")
}

func TestSessionArchiveCompactAndMutationGuards(t *testing.T) {
	ts, _, _ := startM3TestServer(t, "shell-actions", true)
	client := ts.Client()

	// Create a durable conversation.
	resp, raw := doJSONRequest(t, client, http.MethodPost, ts.URL+"/api/durable/conversations", map[string]any{
		"title": "Action Test",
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
		t.Fatalf("decode created conversation: %v body=%s", err, string(raw))
	}
	convID := created.Conversation.ID

	// Archive it.
	resp, raw = doJSONRequest(t, client, http.MethodPost, ts.URL+"/api/durable/conversations/"+convID+"/archive", map[string]any{
		"archived": true,
	})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"archived":true`) {
		t.Fatalf("archive = %d body=%s", resp.StatusCode, string(raw))
	}

	// Compact it.
	resp, raw = doJSONRequest(t, client, http.MethodPost, ts.URL+"/api/durable/conversations/"+convID+"/compact", map[string]any{
		"summary": "Compacted turn 1",
	})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), "Compacted turn 1") {
		t.Fatalf("compact = %d body=%s", resp.StatusCode, string(raw))
	}

	// Cross-origin mutation must be refused (403) on /api/chat/respond, /api/chat/steer, /archive, /compact.
	for _, ep := range []string{
		"/api/chat/respond",
		"/api/chat/steer",
		"/api/durable/conversations/" + convID + "/archive",
		"/api/durable/conversations/" + convID + "/compact",
	} {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+ep, strings.NewReader(`{}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "https://evil.example")
		r, err := client.Do(req)
		if err != nil {
			t.Fatalf("cross-origin POST %s: %v", ep, err)
		}
		_ = r.Body.Close()
		if r.StatusCode != http.StatusForbidden {
			t.Fatalf("cross-origin POST %s = %d, want 403", ep, r.StatusCode)
		}
	}

	// Remote non-loopback mutation without auth must be refused (401).
	srv, err := New(Config{Host: "127.0.0.1", Port: 0, CWD: t.TempDir()})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/chat/respond", strings.NewReader(`{"id":"r1"}`))
	req.Host = "127.0.0.1:8799"
	req.RemoteAddr = "203.0.113.42:12345"
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("remote unauthenticated POST /api/chat/respond = %d, want 401", rec.Code)
	}
}

func TestPluginStaticAssetsAndCSPSafeSkinCSS(t *testing.T) {
	ts, rt, _ := startM3TestServer(t, "plugin-assets", false)
	client := ts.Client()

	// Create a user plugin with assets/font.woff2, assets/LICENSE.txt, and a secret file outside assets/.
	pluginDir := filepath.Join(rt.PluginsDir(), "demo-skin")
	assetsDir := filepath.Join(pluginDir, "assets")
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		t.Fatalf("mkdir assets: %v", err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "package.json"), []byte(`{"name":"@pig-roam/demo-skin","type":"module","private":true}`), 0o644); err != nil {
		t.Fatalf("write package.json: %v", err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "secret.txt"), []byte("DO_NOT_SERVE"), 0o644); err != nil {
		t.Fatalf("write secret.txt: %v", err)
	}
	if err := os.WriteFile(filepath.Join(assetsDir, "Inter.woff2"), []byte("wOF2FAKEFONT"), 0o644); err != nil {
		t.Fatalf("write Inter.woff2: %v", err)
	}
	if err := os.WriteFile(filepath.Join(assetsDir, "LICENSE.txt"), []byte("SIL OFL 1.1"), 0o644); err != nil {
		t.Fatalf("write LICENSE.txt: %v", err)
	}

	// Serve by scoped package name.
	resp, err := client.Get(ts.URL + "/plugins/@pig-roam/demo-skin/assets/Inter.woff2")
	if err != nil {
		t.Fatalf("GET woff2: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET woff2 = %d body=%s", resp.StatusCode, string(body))
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "font/woff2") {
		t.Fatalf("woff2 Content-Type = %q, want font/woff2", ct)
	}
	if cc := resp.Header.Get("Cache-Control"); !strings.Contains(cc, "max-age=") {
		t.Fatalf("woff2 Cache-Control = %q, want max-age", cc)
	}
	if string(body) != "wOF2FAKEFONT" {
		t.Fatalf("woff2 body = %q", string(body))
	}

	// Serve by directory name.
	resp, err = client.Get(ts.URL + "/plugins/demo-skin/assets/LICENSE.txt")
	if err != nil {
		t.Fatalf("GET LICENSE.txt: %v", err)
	}
	body, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/plain") || string(body) != "SIL OFL 1.1" {
		t.Fatalf("LICENSE.txt = %d ct=%q body=%q", resp.StatusCode, resp.Header.Get("Content-Type"), string(body))
	}

	// Path traversal out of assets/ must be refused (403 or 404, never 200).
	for _, bad := range []string{
		"/plugins/demo-skin/assets/../secret.txt",
		"/plugins/@pig-roam/demo-skin/assets/..%2Fsecret.txt",
	} {
		r, err := client.Get(ts.URL + bad)
		if err != nil {
			t.Fatalf("GET %s: %v", bad, err)
		}
		b, _ := io.ReadAll(r.Body)
		_ = r.Body.Close()
		if r.StatusCode == http.StatusOK || strings.Contains(string(b), "DO_NOT_SERVE") {
			t.Fatalf("traversal %s leaked secret: status=%d body=%q", bad, r.StatusCode, string(b))
		}
	}

	// Verify the served Chord web base bundle includes CSP-safe adoptedStyleSheets + nonce fallback
	// and the new shell API actions.
	rtResp, rtRaw := doJSONRequest(t, client, http.MethodGet, ts.URL+"/api/runtime", nil)
	if rtResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/runtime = %d body=%s", rtResp.StatusCode, string(rtRaw))
	}
	var rtInfo struct {
		WebScripts *struct {
			Base string `json:"base"`
		} `json:"webScripts"`
	}
	if err := json.Unmarshal(rtRaw, &rtInfo); err != nil || rtInfo.WebScripts == nil || rtInfo.WebScripts.Base == "" {
		t.Fatalf("expected webScripts.base in /api/runtime, got: %s", string(rtRaw))
	}
	baseURL := rtInfo.WebScripts.Base
	if !strings.HasPrefix(baseURL, "/") {
		baseURL = "/_chord/web/base." + baseURL + ".js"
	}
	resp, err = client.Get(ts.URL + baseURL)
	if err != nil {
		t.Fatalf("GET %s: %v", baseURL, err)
	}
	bundle, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s = %d", baseURL, resp.StatusCode)
	}
	bundleStr := string(bundle)
	for _, needle := range []string{
		"adoptedStyleSheets",
		"pendingRequests",
		"respondApproval",
		"respondClarify",
		"respondForm",
		"cancelRequest",
		"steerRun",
		"archiveSession",
		"compactSession",
		"pluginAssetUrl",
	} {
		if !strings.Contains(bundleStr, needle) {
			t.Errorf("served %s missing %q", baseURL, needle)
		}
	}
}

func TestSecurityGuardDNSRebindingOriginAndRemoteRules(t *testing.T) {
	srv, err := New(Config{
		Host:         "127.0.0.1",
		Port:         0,
		CWD:          t.TempDir(),
		IsolatedRoot: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}

	doReq := func(target *Server, method, path, host, origin, remoteAddr string) int {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, strings.NewReader(`{}`))
		req.Host = host
		req.RemoteAddr = remoteAddr
		req.Header.Set("Content-Type", "application/json")
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		target.Handler().ServeHTTP(rec, req)
		return rec.Code
	}

	// 1. DNS rebinding: every registered /api/ and /plugins/ route must refuse a hostile Host (403) when AllowRemote is false.
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/health"},
		{http.MethodGet, "/api/runtime"},
		{http.MethodPost, "/api/runtime/stop"},
		{http.MethodGet, "/api/plugins"},
		{http.MethodPost, "/api/plugins/apply"},
		{http.MethodGet, "/api/fleet"},
		{http.MethodGet, "/api/sessions"},
		{http.MethodGet, "/api/sessions/messages?path=/tmp/x"},
		{http.MethodGet, "/api/models"},
		{http.MethodGet, "/api/workspace/files"},
		{http.MethodGet, "/api/workspace/file?path=a"},
		{http.MethodGet, "/api/workspace/diff"},
		{http.MethodGet, "/api/workspace/status"},
		{http.MethodGet, "/api/workspace/search?q=a"},
		{http.MethodGet, "/api/workspace/recent"},
		{http.MethodPost, "/api/workspace/select"},
		{http.MethodPost, "/api/workspace/git/stage"},
		{http.MethodPost, "/api/workspace/git/unstage"},
		{http.MethodPost, "/api/workspace/git/commit"},
		{http.MethodPost, "/api/workspace/git/discard"},
		{http.MethodGet, "/api/workspace/git/log"},
		{http.MethodPost, "/api/chat/stream"},
		{http.MethodPost, "/api/chat/stop"},
		{http.MethodGet, "/api/chat/pending"},
		{http.MethodPost, "/api/chat/respond"},
		{http.MethodPost, "/api/chat/steer"},
		{http.MethodGet, "/api/durable/conversations"},
		{http.MethodPost, "/api/durable/conversations"},
		{http.MethodGet, "/api/durable/conversations/1/entries"},
		{http.MethodPost, "/api/durable/conversations/1/archive"},
		{http.MethodPost, "/api/durable/conversations/1/compact"},
		{http.MethodGet, "/api/workers"},
		{http.MethodGet, "/api/secrets"},
		{http.MethodGet, "/api/providers"},
		{http.MethodGet, "/api/things"},
		{http.MethodGet, "/api/tools"},
		{http.MethodGet, "/api/backup/export"},
		{http.MethodPost, "/api/backup/import"},
		{http.MethodGet, "/api/signin"},
		{http.MethodGet, "/plugins/demo/assets/a.txt"},
	} {
		code := doReq(srv, tc.method, tc.path, "evil.example:8799", "http://evil.example:8799", "127.0.0.1:54321")
		if code != http.StatusForbidden {
			t.Fatalf("DNS rebinding %s %s = %d, want 403", tc.method, tc.path, code)
		}
	}

	// 1b. Synthetic httptest defaults (RemoteAddr 192.0.2.1:1234 + Host example.com) must NEVER bypass guards.
	if code := doReq(srv, http.MethodPost, "/api/chat/stop", "example.com", "", "192.0.2.1:1234"); code != http.StatusForbidden {
		t.Fatalf("192.0.2.1:1234 + Host example.com on loopback server = %d, want 403", code)
	}
	if code := doReq(srv, http.MethodGet, "/api/sessions", "example.com", "", "192.0.2.1:1234"); code != http.StatusForbidden {
		t.Fatalf("192.0.2.1:1234 + Host example.com GET /api/sessions = %d, want 403", code)
	}

	// 2. Cross-origin, null origin, and non-http(s) origin schemes must be refused (403).
	for _, badOrigin := range []string{
		"https://evil.example",
		"null",
		"NULL",
		"file://127.0.0.1:8799",
		"javascript://127.0.0.1:8799",
	} {
		for _, path := range []string{"/api/plugins/apply", "/api/chat/stream"} {
			code := doReq(srv, http.MethodPost, path, "127.0.0.1:8799", badOrigin, "127.0.0.1:54321")
			if code != http.StatusForbidden {
				t.Fatalf("POST %s with Origin=%q = %d, want 403", path, badOrigin, code)
			}
		}
	}

	// 3. Same-origin loopback and no-Origin CLI/desktop loopback calls pass the guard.
	if code := doReq(srv, http.MethodPost, "/api/chat/stop", "127.0.0.1:8799", "http://127.0.0.1:8799", "127.0.0.1:54321"); code != http.StatusOK {
		t.Fatalf("same-origin POST /api/chat/stop = %d, want 200", code)
	}
	if code := doReq(srv, http.MethodPost, "/api/chat/stop", "localhost:8799", "https://localhost:8799", "[::1]:54321"); code != http.StatusOK {
		t.Fatalf("same-origin https localhost POST /api/chat/stop = %d, want 200", code)
	}
	if code := doReq(srv, http.MethodPost, "/api/chat/stop", "127.0.0.1:8799", "", "127.0.0.1:54321"); code != http.StatusOK {
		t.Fatalf("no-Origin loopback POST /api/chat/stop = %d, want 200", code)
	}

	// 4. With AllowRemote=true, non-loopback Host passes Host check, but unauthenticated remote caller still gets 401.
	remoteSrv, err := New(Config{
		Host:         "0.0.0.0",
		Port:         0,
		AllowRemote:  true,
		CWD:          t.TempDir(),
		IsolatedRoot: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("server.New remote: %v", err)
	}
	if code := doReq(remoteSrv, http.MethodPost, "/api/chat/stop", "pig-roam.internal:8799", "https://pig-roam.internal:8799", "203.0.113.99:54321"); code != http.StatusUnauthorized {
		t.Fatalf("AllowRemote unauthenticated POST /api/chat/stop = %d, want 401", code)
	}
	// Even under AllowRemote, 192.0.2.1:1234 + Host example.com must require authentication (401).
	if code := doReq(remoteSrv, http.MethodPost, "/api/chat/stop", "example.com", "", "192.0.2.1:1234"); code != http.StatusUnauthorized {
		t.Fatalf("AllowRemote 192.0.2.1:1234 + Host example.com = %d, want 401", code)
	}
	// Cross-origin on AllowRemote is still refused (403).
	if code := doReq(remoteSrv, http.MethodPost, "/api/chat/stop", "pig-roam.internal:8799", "https://evil.example", "203.0.113.99:54321"); code != http.StatusForbidden {
		t.Fatalf("AllowRemote cross-origin POST /api/chat/stop = %d, want 403", code)
	}
}

func TestThinkingLevelTurnTimingContextUsageAndActionFailures(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("shell script fake harness runs on Unix")
	}

	isolatedRoot := t.TempDir()
	workDir := t.TempDir()
	binDir := t.TempDir()

	// 1. Fake PiG harness that echoes its received --thinking flag, emits context_usage and message_end.
	pigThinkBin := filepath.Join(binDir, "pig-think")
	script := `#!/bin/sh
args="$*"
printf '%s\n' '{"type":"context_usage","used":1200,"window":200000}'
printf '%s\n' '{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"ARGS:'"$args"'"}}'
printf '%s\n' '{"type":"message_end","usage":{"input":100,"output":25}}'
`
	if err := os.WriteFile(pigThinkBin, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake pig-think: %v", err)
	}

	// 2. Non-PiG plugin harness without thinkingLevels support.
	noThinkBin := filepath.Join(binDir, "custom-plain")
	if err := os.WriteFile(noThinkBin, []byte("#!/bin/sh\necho ok\n"), 0o755); err != nil {
		t.Fatalf("write fake custom-plain: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	rt, err := runtime.Start(ctx, runtime.Options{
		Name:         "think-test",
		IsolatedRoot: isolatedRoot,
		CWD:          workDir,
		DisableChord: true,
	})
	if err != nil {
		t.Fatalf("runtime.Start: %v", err)
	}
	t.Cleanup(func() { _ = rt.Close(context.Background()) })

	// Register custom-plain via plugin harness.json without thinkingLevels.
	plainPlugDir := filepath.Join(rt.PluginsDir(), "plain-harness")
	if err := os.MkdirAll(plainPlugDir, 0o755); err != nil {
		t.Fatalf("mkdir plain-harness: %v", err)
	}
	_ = os.WriteFile(filepath.Join(plainPlugDir, "package.json"), []byte(`{"name":"@pig-roam/plain-harness","type":"module","private":true}`), 0o644)
	_ = os.WriteFile(filepath.Join(plainPlugDir, "harness.json"), []byte(`{"id":"custom-plain","label":"Plain","binary":"custom-plain"}`), 0o644)

	srv, err := New(Config{
		Host:         "127.0.0.1",
		Port:         0,
		CWD:          workDir,
		IsolatedRoot: isolatedRoot,
		BinDirs:      []string{binDir},
		Runtime:      rt,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	// Verify /api/fleet exposes thinkingLevels for pig-think and omits them for custom-plain.
	resp, raw := doJSONRequest(t, ts.Client(), http.MethodGet, ts.URL+"/api/fleet", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/fleet = %d body=%s", resp.StatusCode, string(raw))
	}
	var fleetResp struct {
		Harnesses []struct {
			ID             string   `json:"id"`
			ThinkingLevels []string `json:"thinkingLevels"`
		} `json:"harnesses"`
	}
	if err := json.Unmarshal(raw, &fleetResp); err != nil {
		t.Fatalf("decode /api/fleet: %v", err)
	}
	var gotPigThink, gotPlain bool
	for _, h := range fleetResp.Harnesses {
		if h.ID == "pig-think" {
			gotPigThink = true
			if len(h.ThinkingLevels) != 7 {
				t.Fatalf("pig-think thinkingLevels = %v, want 7 levels", h.ThinkingLevels)
			}
		}
		if h.ID == "custom-plain" {
			gotPlain = true
			if len(h.ThinkingLevels) != 0 {
				t.Fatalf("custom-plain should have no thinkingLevels, got %v", h.ThinkingLevels)
			}
		}
	}
	if !gotPigThink || !gotPlain {
		t.Fatalf("missing expected harnesses: pig-think=%v custom-plain=%v", gotPigThink, gotPlain)
	}

	// Persist thinkingLevel "high" via /api/providers, then sendPrompt with thinkingLevel "high".
	resp, raw = doJSONRequest(t, ts.Client(), http.MethodPut, ts.URL+"/api/providers", map[string]any{
		"defaultThinking": "high",
	})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"defaultThinking":"high"`) {
		t.Fatalf("PUT /api/providers = %d body=%s", resp.StatusCode, string(raw))
	}

	body, _ := json.Marshal(map[string]any{
		"harness":       "pig-think",
		"prompt":        "check thinking",
		"thinkingLevel": "high",
	})
	sResp, err := ts.Client().Post(ts.URL+"/api/chat/stream", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("POST /api/chat/stream: %v", err)
	}
	streamBytes, _ := io.ReadAll(sResp.Body)
	_ = sResp.Body.Close()
	if sResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/chat/stream = %d body=%s", sResp.StatusCode, string(streamBytes))
	}
	streamStr := string(streamBytes)
	if !strings.Contains(streamStr, "--thinking high") {
		t.Fatalf("expected --thinking high passed to harness, got stream:\n%s", streamStr)
	}
	if !strings.Contains(streamStr, `"used":1200`) || !strings.Contains(streamStr, `"window":200000`) {
		t.Fatalf("expected contextUsage {used:1200,window:200000} in stream:\n%s", streamStr)
	}
	if !strings.Contains(streamStr, `"durationMs":`) {
		t.Fatalf("expected measured durationMs on message_end in stream:\n%s", streamStr)
	}

	// Action failure cases: verify every mutating endpoint returns non-2xx with a readable JSON error message.
	failCases := []struct {
		name   string
		method string
		path   string
		body   any
		want   int
	}{
		{"archiveSession missing", http.MethodPost, "/api/durable/conversations/999999/archive", map[string]any{"archived": true}, http.StatusNotFound},
		{"deleteSession missing", http.MethodDelete, "/api/durable/conversations/999999", nil, http.StatusNotFound},
		{"renameSession missing", http.MethodPatch, "/api/durable/conversations/999999", map[string]any{"title": "X"}, http.StatusNotFound},
		{"respondApproval unknown", http.MethodPost, "/api/chat/respond", map[string]any{"id": "no-such-req", "choice": "once"}, http.StatusNotFound},
		{"respondClarify unknown", http.MethodPost, "/api/chat/respond", map[string]any{"id": "no-such-clarify", "answer": "a"}, http.StatusNotFound},
		{"respondForm unknown", http.MethodPost, "/api/chat/respond", map[string]any{"id": "no-such-form", "values": map[string]any{}}, http.StatusNotFound},
		{"gitStage invalid path", http.MethodPost, "/api/workspace/git/stage", map[string]any{"path": "../escape"}, http.StatusBadRequest},
		{"gitUnstage invalid path", http.MethodPost, "/api/workspace/git/unstage", map[string]any{"path": "../escape"}, http.StatusBadRequest},
		{"gitDiscard invalid path", http.MethodPost, "/api/workspace/git/discard", map[string]any{"path": "../escape"}, http.StatusBadRequest},
		{"gitCommit empty message", http.MethodPost, "/api/workspace/git/commit", map[string]any{"message": ""}, http.StatusBadRequest},
	}
	for _, fc := range failCases {
		r, rb := doJSONRequest(t, ts.Client(), fc.method, ts.URL+fc.path, fc.body)
		if r.StatusCode != fc.want {
			t.Errorf("%s: status = %d, want %d body=%s", fc.name, r.StatusCode, fc.want, string(rb))
			continue
		}
		var errPayload struct {
			Error string `json:"error"`
		}
		if err := json.Unmarshal(rb, &errPayload); err != nil || strings.TrimSpace(errPayload.Error) == "" {
			t.Errorf("%s: expected readable JSON error message, got %s", fc.name, string(rb))
		}
	}
}

func TestDurableTurnReplayThinkingAndTools(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("shell script harness fixture requires POSIX /bin/sh")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	iso := t.TempDir()
	workDir := t.TempDir()
	binDir := filepath.Join(iso, "home", ".local", "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatalf("mkdir binDir: %v", err)
	}
	fakePig := filepath.Join(binDir, "pig-replay")
	script := `#!/bin/sh
printf '%s\n' '{"type":"message_update","assistantMessageEvent":{"type":"thinking_delta","delta":"Inspecting scripts/build.mjs before editing."}}'
printf '%s\n' '{"type":"tool_execution_start","toolCallId":"tc-1","toolName":"edit","args":{"path":"scripts/build.mjs"}}'
printf '%s\n' '{"type":"tool_execution_end","toolCallId":"tc-1","toolName":"edit","isError":false,"result":{"content":[{"type":"text","text":"-old\n+new"}]}}'
printf '%s\n' '{"type":"tool_execution_start","toolCallId":"tc-2","toolName":"bash","args":{"command":"npm test"}}'
printf '%s\n' '{"type":"tool_execution_end","toolCallId":"tc-2","toolName":"bash","isError":false,"result":{"content":[{"type":"text","text":"PASS 3/3"}]}}'
printf '%s\n' '{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"## Fixed\n\n| File | Status |\n| --- | --- |\n| build.mjs | ok |"}}'
`
	if err := os.WriteFile(fakePig, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake pig: %v", err)
	}

	rt, err := runtime.Start(ctx, runtime.Options{
		Name:         "replay-test",
		DataDir:      filepath.Join(iso, "data"),
		IsolatedRoot: iso,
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
		IsolatedRoot: iso,
		BinDirs:      []string{binDir},
		Runtime:      rt,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// Create durable conversation
	cResp, cRaw := doJSONRequest(t, ts.Client(), http.MethodPost, ts.URL+"/api/durable/conversations", map[string]any{"title": "Replay check"})
	if cResp.StatusCode != http.StatusCreated {
		t.Fatalf("create conversation = %d body=%s", cResp.StatusCode, string(cRaw))
	}
	var created struct {
		Conversation struct {
			ID string `json:"id"`
		} `json:"conversation"`
	}
	if err := json.Unmarshal(cRaw, &created); err != nil || created.Conversation.ID == "" {
		t.Fatalf("decode created conversation: %v raw=%s", err, string(cRaw))
	}

	// Stream turn into durable conversation
	sResp, sRaw := doJSONRequest(t, ts.Client(), http.MethodPost, ts.URL+"/api/chat/stream", map[string]any{
		"harness":               "pig-replay",
		"prompt":                "Fix scripts/build.mjs",
		"durableConversationId": created.Conversation.ID,
		"cwd":                   workDir,
	})
	if sResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/chat/stream = %d body=%s", sResp.StatusCode, string(sRaw))
	}

	// The runs panel must open the saved conversation, never the process ID.
	rResp, rRaw := doJSONRequest(t, ts.Client(), http.MethodGet, ts.URL+"/api/runs", nil)
	var runList struct {
		Runs []struct{ ID, ConversationID string }
	}
	if rResp.StatusCode != http.StatusOK || json.Unmarshal(rRaw, &runList) != nil || len(runList.Runs) != 1 ||
		runList.Runs[0].ID != sResp.Header.Get("X-Pig-Roam-Run-ID") || runList.Runs[0].ConversationID != created.Conversation.ID {
		t.Fatalf("missing stream to conversation link: %s", rRaw)
	}

	// Reload entries from durable store and verify thinking, both tools, text, and timestamp survived
	eResp, eRaw := doJSONRequest(t, ts.Client(), http.MethodGet, ts.URL+"/api/durable/conversations/"+created.Conversation.ID+"/entries", nil)
	if eResp.StatusCode != http.StatusOK {
		t.Fatalf("GET entries = %d body=%s", eResp.StatusCode, string(eRaw))
	}
	var entriesPayload struct {
		Entries []runtime.DurableEntryView `json:"entries"`
	}
	if err := json.Unmarshal(eRaw, &entriesPayload); err != nil {
		t.Fatalf("decode entries: %v raw=%s", err, string(eRaw))
	}
	if len(entriesPayload.Entries) < 2 {
		t.Fatalf("expected >= 2 entries (user+assistant), got %d: %s", len(entriesPayload.Entries), string(eRaw))
	}
	asst := entriesPayload.Entries[len(entriesPayload.Entries)-1]
	if asst.Role != "assistant" {
		t.Fatalf("last entry role = %q, want assistant", asst.Role)
	}
	if !strings.Contains(asst.Thinking, "Inspecting scripts/build.mjs") {
		t.Fatalf("expected thinking preserved on reload, got %q", asst.Thinking)
	}
	if len(asst.Tools) != 2 {
		t.Fatalf("expected 2 tools preserved on reload, got %d: %+v", len(asst.Tools), asst.Tools)
	}
	if asst.Tools[0].Name != "edit" || !strings.Contains(asst.Tools[0].Result, "+new") {
		t.Fatalf("unexpected first tool: %+v", asst.Tools[0])
	}
	if asst.Tools[0].StartedAt == "" || asst.Tools[0].EndedAt == "" {
		t.Fatalf("expected startedAt and endedAt persisted on first tool, got %+v", asst.Tools[0])
	}
	if asst.Tools[1].Name != "bash" || !strings.Contains(asst.Tools[1].Result, "PASS 3/3") {
		t.Fatalf("unexpected second tool: %+v", asst.Tools[1])
	}
	if asst.Tools[1].StartedAt == "" || asst.Tools[1].EndedAt == "" {
		t.Fatalf("expected startedAt and endedAt persisted on second tool, got %+v", asst.Tools[1])
	}
	if asst.Timestamp <= 0 {
		t.Fatalf("expected positive epoch ms timestamp, got %d", asst.Timestamp)
	}
}

func TestDurableStoppedAndCompactionMarkers(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("shell script harness fixture requires POSIX /bin/sh")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	iso := t.TempDir()
	workDir := t.TempDir()
	binDir := filepath.Join(iso, "home", ".local", "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatalf("mkdir binDir: %v", err)
	}
	fakePig := filepath.Join(binDir, "pig-stop")
	script := `#!/bin/sh
printf '%s\n' '{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"Partial answer before stop."}}'
sleep 10
`
	if err := os.WriteFile(fakePig, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake pig: %v", err)
	}

	rt, err := runtime.Start(ctx, runtime.Options{
		Name:         "stop-marker-test",
		DataDir:      filepath.Join(iso, "data"),
		IsolatedRoot: iso,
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
		IsolatedRoot: iso,
		BinDirs:      []string{binDir},
		Runtime:      rt,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	cResp, cRaw := doJSONRequest(t, ts.Client(), http.MethodPost, ts.URL+"/api/durable/conversations", map[string]any{"title": "Stop & compact"})
	if cResp.StatusCode != http.StatusCreated {
		t.Fatalf("create conversation = %d body=%s", cResp.StatusCode, string(cRaw))
	}
	var created struct {
		Conversation struct {
			ID string `json:"id"`
		} `json:"conversation"`
	}
	if err := json.Unmarshal(cRaw, &created); err != nil || created.Conversation.ID == "" {
		t.Fatalf("decode conversation: %v", err)
	}
	convID := created.Conversation.ID

	// Start streaming in background and stop via /api/chat/stop once partial delta arrives.
	streamDone := make(chan string, 1)
	go func() {
		body, _ := json.Marshal(map[string]any{
			"harness":               "pig-stop",
			"prompt":                "Start a long answer",
			"durableConversationId": convID,
			"cwd":                   workDir,
		})
		resp, err := ts.Client().Post(ts.URL+"/api/chat/stream", "application/json", bytes.NewReader(body))
		if err != nil {
			streamDone <- ""
			return
		}
		raw, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		streamDone <- string(raw)
	}()

	// Poll /api/chat/stop until it stops the active run.
	deadline := time.Now().Add(5 * time.Second)
	stopped := 0
	for time.Now().Before(deadline) {
		time.Sleep(80 * time.Millisecond)
		sResp, sRaw := doJSONRequest(t, ts.Client(), http.MethodPost, ts.URL+"/api/chat/stop", map[string]any{})
		if sResp.StatusCode == http.StatusOK {
			var res struct {
				Stopped int `json:"stopped"`
			}
			_ = json.Unmarshal(sRaw, &res)
			if res.Stopped > 0 {
				stopped = res.Stopped
				break
			}
		}
	}
	if stopped == 0 {
		t.Fatalf("expected /api/chat/stop to stop active run")
	}
	sseOut := <-streamDone
	if !strings.Contains(sseOut, `"error":"cancelled"`) {
		t.Fatalf("expected cancelled done event in SSE stream, got:\n%s", sseOut)
	}

	// Compact conversation so a compaction marker entry is also persisted.
	cmpResp, cmpRaw := doJSONRequest(t, ts.Client(), http.MethodPost, ts.URL+"/api/durable/conversations/"+convID+"/compact", map[string]any{"summary": "Context compacted"})
	if cmpResp.StatusCode != http.StatusOK {
		t.Fatalf("POST compact = %d body=%s", cmpResp.StatusCode, string(cmpRaw))
	}

	// Reload entries and verify stopped assistant entry + compaction entry both survive.
	eResp, eRaw := doJSONRequest(t, ts.Client(), http.MethodGet, ts.URL+"/api/durable/conversations/"+convID+"/entries", nil)
	if eResp.StatusCode != http.StatusOK {
		t.Fatalf("GET entries = %d body=%s", eResp.StatusCode, string(eRaw))
	}
	var entriesPayload struct {
		Entries []runtime.DurableEntryView `json:"entries"`
	}
	if err := json.Unmarshal(eRaw, &entriesPayload); err != nil {
		t.Fatalf("decode entries: %v", err)
	}
	var sawStopped, sawCompaction bool
	for _, e := range entriesPayload.Entries {
		if e.Role == "assistant" && e.Stopped {
			sawStopped = true
		}
		if e.Kind == "compaction" {
			sawCompaction = true
		}
	}
	if !sawStopped {
		t.Fatalf("expected persisted assistant entry with stopped=true, got: %s", string(eRaw))
	}
	if !sawCompaction {
		t.Fatalf("expected persisted compaction entry, got: %s", string(eRaw))
	}
}
