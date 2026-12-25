package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
	"time"
)

func TestShellBatch27MultimodalImageFileArgsAndStreamingMetrics(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("uses POSIX shell script fake harness")
	}
	ts, _, workDir, _ := setupSkinExtrasTestServer(t, false)

	// Replace fake pig harness to emit compaction split, text_delta (with small delay for decodeMs),
	// TodoWrite, todos_update, compaction_end, and message_end usage, while echoing CLI args.
	binDir := filepath.Dir(ts.URL)
	_ = binDir
	// Read the configured binDir from a fresh server setup with custom fake pig.
	isolatedRoot := t.TempDir()
	customBin := t.TempDir()
	fakePig := `#!/bin/sh
args=$(printf '%s ' "$@" | tr '\n' ' ' | sed 's/"/\\"/g')
printf '{"type":"compaction_queued","reason":"buffer"}\n'
printf '{"type":"compaction_start","reason":"threshold"}\n'
printf '{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"ARGS:%s"}}\n' "$args"
sleep 0.05
printf '{"type":"tool_execution_start","toolCallId":"tc1","toolName":"TodoWrite","args":{"todos":[{"id":"1","content":"Verify vision","status":"in_progress"}]}}\n'
printf '{"type":"todos_update","todos":[{"id":"1","content":"Verify vision","status":"completed"}]}\n'
printf '{"type":"compaction_end","result":{"summary":"compacted"}}\n'
printf '{"type":"message_end","usage":{"input":120,"output":30,"cacheRead":480}}\n'
`
	if err := os.WriteFile(filepath.Join(customBin, "pig"), []byte(fakePig), 0o755); err != nil {
		t.Fatalf("write fake pig: %v", err)
	}
	srv, err := New(Config{
		Host:         "127.0.0.1",
		Port:         0,
		CWD:          workDir,
		IsolatedRoot: isolatedRoot,
		BinDirs:      []string{customBin},
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	customTS := httptest.NewServer(srv.Handler())
	t.Cleanup(customTS.Close)

	// 1. Upload a minimal PNG attachment.
	var mp bytes.Buffer
	mw := multipart.NewWriter(&mp)
	fw, err := mw.CreateFormFile("file", "screenshot.png")
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	_, _ = fw.Write([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"))
	_ = mw.Close()

	req, err := http.NewRequest(http.MethodPost, customTS.URL+"/api/attachments", &mp)
	if err != nil {
		t.Fatalf("new attach req: %v", err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Origin", customTS.URL)
	aResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST /api/attachments: %v", err)
	}
	defer func() { _ = aResp.Body.Close() }()
	if aResp.StatusCode != http.StatusCreated {
		t.Fatalf("attachment status = %d", aResp.StatusCode)
	}
	var att AttachmentReceipt
	if err := json.NewDecoder(aResp.Body).Decode(&att); err != nil {
		t.Fatalf("decode att: %v", err)
	}
	if !strings.HasPrefix(att.Mime, "image/") {
		t.Fatalf("expected image mime, got %q", att.Mime)
	}

	// 2. Stream prompt with the uploaded image attachment.
	streamBody, _ := json.Marshal(map[string]any{
		"harness":     "pig",
		"prompt":      "describe image",
		"attachments": []map[string]any{{"id": att.ID, "name": att.Name, "mime": att.Mime}},
	})
	sReq, _ := http.NewRequest(http.MethodPost, customTS.URL+"/api/chat/stream", bytes.NewReader(streamBody))
	sReq.Header.Set("Content-Type", "application/json")
	sReq.Header.Set("Origin", customTS.URL)
	sResp, err := http.DefaultClient.Do(sReq)
	if err != nil {
		t.Fatalf("POST /api/chat/stream: %v", err)
	}
	defer func() { _ = sResp.Body.Close() }()
	rawBytes, _ := io.ReadAll(sResp.Body)
	streamText := string(rawBytes)

	if !strings.Contains(streamText, "@"+att.Path) {
		t.Fatalf("expected @%s FileArg passed to pig harness, got:\n%s", att.Path, streamText)
	}
	for _, want := range []string{
		`"compactionState":"queued"`,
		`"compactionState":"running"`,
		`"compactionState":"idle"`,
		`"todos":[{"id":"1","content":"Verify vision","status":"completed"}]`,
		`"decodeMs":`,
		`"tps":`,
		`"uncachedInput":120`,
		`"totalPromptTokens":600`,
	} {
		if !strings.Contains(streamText, want) {
			t.Fatalf("stream missing %s:\n%s", want, streamText)
		}
	}

	// 3. Test POST /api/chat/background keeps slow run alive after client SSE disconnect.
	slowBin := t.TempDir()
	goOn := filepath.Join(t.TempDir(), "go")
	slowPig := "#!/bin/sh\nuntil [ -f '" + goOn + "' ]; do sleep 0.05; done\nprintf '{\"type\":\"text_delta\",\"delta\":\"bg-done\"}\\n'\n"
	if err := os.WriteFile(filepath.Join(slowBin, "pig"), []byte(slowPig), 0o755); err != nil {
		t.Fatalf("write slow pig: %v", err)
	}
	srvBG, err := New(Config{
		Host:         "127.0.0.1",
		Port:         0,
		CWD:          workDir,
		IsolatedRoot: t.TempDir(),
		BinDirs:      []string{slowBin},
	})
	if err != nil {
		t.Fatalf("server.New bg: %v", err)
	}
	tsBG := httptest.NewServer(srvBG.Handler())
	t.Cleanup(tsBG.Close)

	bgCtx, bgCancel := context.WithCancel(context.Background())
	defer bgCancel()
	bgPayload, _ := json.Marshal(map[string]any{"harness": "pig", "prompt": "slow background"})
	bgReq, _ := http.NewRequestWithContext(bgCtx, http.MethodPost, tsBG.URL+"/api/chat/stream", bytes.NewReader(bgPayload))
	bgReq.Header.Set("Content-Type", "application/json")
	bgReq.Header.Set("Origin", tsBG.URL)
	bgResp, err := http.DefaultClient.Do(bgReq)
	if err != nil {
		t.Fatalf("start bg stream: %v", err)
	}
	bgRunID := bgResp.Header.Get("X-Pig-Roam-Run-ID")
	if bgRunID == "" {
		t.Fatal("missing X-Pig-Roam-Run-ID")
	}
	code, bgMove := doSameOriginJSON(t, tsBG, http.MethodPost, "/api/chat/background", map[string]any{"runId": bgRunID})
	if code != http.StatusOK || bgMove["ok"] != true {
		t.Fatalf("POST /api/chat/background = %d: %v", code, bgMove)
	}
	// Disconnect foreground SSE client; background run must continue and finish cleanly!
	bgCancel()
	_ = bgResp.Body.Close()
	if err := os.WriteFile(goOn, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(3 * time.Second)
	finishedDone := false
	for time.Now().Before(deadline) {
		_, runsRes := doSameOriginJSON(t, tsBG, http.MethodGet, "/api/runs", nil)
		runs, _ := runsRes["runs"].([]any)
		for _, item := range runs {
			rm, _ := item.(map[string]any)
			if rm != nil && rm["id"] == bgRunID && rm["status"] == "done" && rm["backgrounded"] == true {
				finishedDone = true
				break
			}
		}
		if finishedDone {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !finishedDone {
		t.Fatalf("expected backgrounded run %s to finish with status=done after SSE disconnect", bgRunID)
	}
}

func TestShellBatch27RoutesAndSecurityGuards(t *testing.T) {
	ts, srv, workDir, _ := setupSkinExtrasTestServer(t, true)
	agentDir := srv.agentDir()

	// Seed MCP config (including a secret env value that MUST NOT be returned by GET /api/mcp/servers).
	if err := os.MkdirAll(agentDir, 0o700); err != nil {
		t.Fatalf("mkdir agentDir: %v", err)
	}
	mcpJSON := `{
  "mcpServers": {
    "github": {
      "command": "/usr/local/bin/mcp-github",
      "args": ["--stdio"],
      "env": { "GITHUB_TOKEN": "ghp_super_secret_do_not_leak" }
    }
  }
}`
	if err := os.WriteFile(filepath.Join(agentDir, "mcp.json"), []byte(mcpJSON), 0o600); err != nil {
		t.Fatalf("write mcp.json: %v", err)
	}

	// Seed skills (global + project + a symlinked skill that must be skipped).
	globalSkillDir := filepath.Join(agentDir, "skills", "review")
	projSkillDir := filepath.Join(workDir, ".pig", "skills", "deploy")
	if err := os.MkdirAll(globalSkillDir, 0o755); err != nil {
		t.Fatalf("mkdir globalSkillDir: %v", err)
	}
	if err := os.MkdirAll(projSkillDir, 0o755); err != nil {
		t.Fatalf("mkdir projSkillDir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(globalSkillDir, "SKILL.md"), []byte("---\nname: code-review\ndescription: Review diffs safely\n---\n# Body\n"), 0o644); err != nil {
		t.Fatalf("write global skill: %v", err)
	}
	if err := os.WriteFile(filepath.Join(projSkillDir, "SKILL.md"), []byte("---\nname: deploy-check\ndescription: Pre-deploy verification\n---\n# Body\n"), 0o644); err != nil {
		t.Fatalf("write proj skill: %v", err)
	}

	// 1. MCP list & secret redaction + toggle.
	code, mcpOut := doSameOriginJSON(t, ts, http.MethodGet, "/api/mcp/servers", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/mcp/servers = %d: %v", code, mcpOut)
	}
	rawMCPBytes, _ := json.Marshal(mcpOut)
	if strings.Contains(string(rawMCPBytes), "ghp_super_secret_do_not_leak") {
		t.Fatalf("GET /api/mcp/servers leaked env secret!")
	}
	if !strings.Contains(string(rawMCPBytes), `"github"`) {
		t.Fatalf("GET /api/mcp/servers missing github: %s", string(rawMCPBytes))
	}

	code, toggleOut := doSameOriginJSON(t, ts, http.MethodPost, "/api/mcp/servers/global:github/toggle", map[string]any{"enabled": false})
	if code != http.StatusOK || toggleOut["ok"] != true {
		t.Fatalf("toggle mcp off = %d: %v", code, toggleOut)
	}
	_, mcpAfter := doSameOriginJSON(t, ts, http.MethodGet, "/api/mcp/servers", nil)
	serversAfter, _ := mcpAfter["servers"].([]any)
	if len(serversAfter) == 0 || serversAfter[0].(map[string]any)["enabled"] != false {
		t.Fatalf("expected github disabled after toggle, got %v", mcpAfter)
	}

	// 2. Skills list: the folder's own only when it is trusted, as the agent loads them.
	if _, out := doSameOriginJSON(t, ts, http.MethodGet, "/api/skills", nil); out["count"] != 1.0 || out["projectTrusted"] != false {
		t.Fatalf("a folder that is not trusted offers its skills: %v", out)
	}
	trustFolder(t, srv, workDir)
	code, skillsOut := doSameOriginJSON(t, ts, http.MethodGet, "/api/skills", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/skills = %d: %v", code, skillsOut)
	}
	if int(skillsOut["count"].(float64)) != 2 {
		t.Fatalf("skills count = %v, want 2 (%v)", skillsOut["count"], skillsOut)
	}

	// 3. Preferences GET/PUT.
	code, prefs := doSameOriginJSON(t, ts, http.MethodPut, "/api/prefs", map[string]any{"desktop": true, "sound": false, "locale": "en-US"})
	if code != http.StatusOK || prefs["desktop"] != true || prefs["locale"] != "en-US" {
		t.Fatalf("PUT /api/prefs = %d: %v", code, prefs)
	}
	code, prefsGet := doSameOriginJSON(t, ts, http.MethodGet, "/api/prefs", nil)
	if code != http.StatusOK || prefsGet["desktop"] != true {
		t.Fatalf("GET /api/prefs = %d: %v", code, prefsGet)
	}

	// 4. Feedback POST/GET + validation.
	code, _ = doSameOriginJSON(t, ts, http.MethodPost, "/api/feedback", map[string]any{"messageId": "m1", "rating": "invalid"})
	if code != http.StatusBadRequest {
		t.Fatalf("invalid rating = %d, want 400", code)
	}
	code, fbCreate := doSameOriginJSON(t, ts, http.MethodPost, "/api/feedback", map[string]any{"messageId": "m1", "conversationId": "1", "rating": "up", "comment": "nice"})
	if code != http.StatusCreated || fbCreate["ok"] != true {
		t.Fatalf("POST /api/feedback = %d: %v", code, fbCreate)
	}
	code, fbList := doSameOriginJSON(t, ts, http.MethodGet, "/api/feedback?conversationId=1", nil)
	if code != http.StatusOK || int(fbList["count"].(float64)) != 1 {
		t.Fatalf("GET /api/feedback = %d: %v", code, fbList)
	}

	// 5. Schedules CRUD + run now.
	code, schSave := doSameOriginJSON(t, ts, http.MethodPost, "/api/schedules", map[string]any{
		"name":   "Daily status",
		"cron":   "0 9 * * *",
		"prompt": "summarize repo",
		"cwd":    workDir,
	})
	if code != http.StatusOK || schSave["ok"] != true {
		t.Fatalf("POST /api/schedules = %d: %v", code, schSave)
	}
	schedObj := schSave["schedule"].(map[string]any)
	schedID := schedObj["id"].(string)

	code, schRun := doSameOriginJSON(t, ts, http.MethodPost, "/api/schedules/"+schedID+"/run", map[string]any{})
	if code != http.StatusAccepted || schRun["ok"] != true {
		t.Fatalf("POST /api/schedules/%s/run = %d: %v", schedID, code, schRun)
	}
	// The run is listed once its agent has started, which the answer does not wait for.
	for deadline := time.Now().Add(10 * time.Second); len(srv.runner.ListRuns()) == 0 && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
	}

	code, runsOut := doSameOriginJSON(t, ts, http.MethodGet, "/api/runs", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/runs = %d: %v", code, runsOut)
	}
	if runsList, _ := runsOut["runs"].([]any); len(runsList) == 0 {
		t.Fatalf("expected recorded run in GET /api/runs, got %v", runsOut)
	}

	code, _ = doSameOriginJSON(t, ts, http.MethodDelete, "/api/schedules/"+schedID, nil)
	if code != http.StatusOK {
		t.Fatalf("DELETE /api/schedules/%s = %d", schedID, code)
	}

	// 6. System resources.
	code, sysOut := doSameOriginJSON(t, ts, http.MethodGet, "/api/system/resources", nil)
	if code != http.StatusOK || int(sysOut["numCPU"].(float64)) < 1 {
		t.Fatalf("GET /api/system/resources = %d: %v", code, sysOut)
	}

	// 7. Config open / get / put.
	code, cfgOpen := doSameOriginJSON(t, ts, http.MethodPost, "/api/config/open", map[string]any{})
	if code != http.StatusOK || cfgOpen["exists"] != true {
		t.Fatalf("POST /api/config/open = %d: %v", code, cfgOpen)
	}
	code, cfgPut := doSameOriginJSON(t, ts, http.MethodPut, "/api/config", map[string]any{"parsed": map[string]any{"theme": "dark"}})
	if code != http.StatusOK || !strings.Contains(cfgPut["content"].(string), `"dark"`) {
		t.Fatalf("PUT /api/config = %d: %v", code, cfgPut)
	}

	// 8. Logs & SSE log stream.
	code, logsOut := doSameOriginJSON(t, ts, http.MethodGet, "/api/logs", nil)
	if code != http.StatusOK || int(logsOut["count"].(float64)) == 0 {
		t.Fatalf("GET /api/logs = %d: %v", code, logsOut)
	}
	logCtx, logCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer logCancel()
	lReq, _ := http.NewRequestWithContext(logCtx, http.MethodGet, ts.URL+"/api/logs/stream", nil)
	lResp, err := http.DefaultClient.Do(lReq)
	if err != nil {
		t.Fatalf("GET /api/logs/stream: %v", err)
	}
	sc := bufio.NewScanner(lResp.Body)
	gotEvent := false
	for sc.Scan() {
		if strings.HasPrefix(sc.Text(), "event: log") {
			gotEvent = true
			break
		}
	}
	_ = lResp.Body.Close()
	if !gotEvent {
		t.Fatal("expected initial log SSE event from /api/logs/stream")
	}

	// 9. Durable edit-rewind.
	code, convCreate := doSameOriginJSON(t, ts, http.MethodPost, "/api/durable/conversations", map[string]any{"title": "Rewind Test", "cwd": workDir})
	if code != http.StatusCreated {
		t.Fatalf("create durable conv = %d: %v", code, convCreate)
	}
	convID := convCreate["conversation"].(map[string]any)["id"].(string)
	_, e1 := doSameOriginJSON(t, ts, http.MethodPost, "/api/durable/conversations/"+convID+"/entries", map[string]any{"role": "user", "text": "first prompt"})
	_, e2 := doSameOriginJSON(t, ts, http.MethodPost, "/api/durable/conversations/"+convID+"/entries", map[string]any{"role": "user", "text": "second prompt"})
	e1ID := e1["entry"].(map[string]any)["id"].(string)
	e2ID := e2["entry"].(map[string]any)["id"].(string)

	code, rwOut := doSameOriginJSON(t, ts, http.MethodPost, "/api/durable/conversations/"+convID+"/rewind", map[string]any{
		"entryId": e2ID,
		"text":    "edited second prompt",
	})
	if code != http.StatusCreated {
		t.Fatalf("rewind at e2 = %d: %v", code, rwOut)
	}
	rwID := rwOut["conversation"].(map[string]any)["id"].(string)
	code, rwEntries := doSameOriginJSON(t, ts, http.MethodGet, "/api/durable/conversations/"+rwID+"/entries", nil)
	if code != http.StatusOK || int(rwEntries["count"].(float64)) != 2 {
		t.Fatalf("rewound entries = %d: %v", code, rwEntries)
	}
	entriesArr := rwEntries["entries"].([]any)
	if entriesArr[0].(map[string]any)["text"] != "first prompt" || entriesArr[1].(map[string]any)["text"] != "edited second prompt" {
		t.Fatalf("unexpected rewound entries: %v", entriesArr)
	}
	// Rewind at first entry (no parent) also succeeds.
	code, rwFirst := doSameOriginJSON(t, ts, http.MethodPost, "/api/durable/conversations/"+convID+"/rewind", map[string]any{
		"entryId": e1ID,
		"text":    "edited first prompt",
	})
	if code != http.StatusCreated {
		t.Fatalf("rewind at first entry = %d: %v", code, rwFirst)
	}

	// 10. Security checks: non-loopback 401 and foreign-Origin 403 on all new routes!
	protectedGets := []string{
		"/api/mcp/servers",
		"/api/skills",
		"/api/runs",
		"/api/logs",
		"/api/prefs",
		"/api/feedback",
		"/api/schedules",
		"/api/system/resources",
		"/api/config",
	}
	for _, p := range protectedGets {
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080"+p, nil)
		req.RemoteAddr = "203.0.113.10:5555"
		req.Host = "127.0.0.1:8080"
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("remote unauth GET %s = %d, want 401", p, rec.Code)
		}
	}

	protectedPosts := []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/api/mcp/servers/global:github/toggle"},
		{http.MethodPost, "/api/chat/background"},
		{http.MethodPut, "/api/prefs"},
		{http.MethodPost, "/api/feedback"},
		{http.MethodPost, "/api/schedules"},
		{http.MethodPut, "/api/config"},
		{http.MethodPost, "/api/config/open"},
		{http.MethodPost, "/api/durable/conversations/" + convID + "/rewind"},
	}
	for _, tc := range protectedPosts {
		// Foreign Origin -> 403
		req := newLoopbackRequest(tc.method, "http://127.0.0.1:8799"+tc.path, strings.NewReader(`{}`))
		req.Header.Set("Origin", "https://evil.example")
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("foreign origin %s %s = %d, want 403", tc.method, tc.path, rec.Code)
		}
		// Non-loopback without auth -> 401
		req2 := httptest.NewRequest(tc.method, "http://127.0.0.1:8799"+tc.path, strings.NewReader(`{}`))
		req2.RemoteAddr = "203.0.113.10:5555"
		req2.Host = "127.0.0.1:8799"
		req2.Header.Set("Origin", "http://127.0.0.1:8799")
		req2.Header.Set("Content-Type", "application/json")
		rec2 := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec2, req2)
		if rec2.Code != http.StatusUnauthorized {
			t.Fatalf("remote unauth %s %s = %d, want 401", tc.method, tc.path, rec2.Code)
		}
	}
}

func TestShellBatch27BackgroundStartupRaceDeterministic(t *testing.T) {
	c := startTurns(t)

	// Start turn 1 ("held1") and wait until it holds the conversation session lock.
	turn1Payload, _ := json.Marshal(map[string]any{"harness": "pig", "prompt": "held1", "durableConversationId": c.id})
	req1, _ := http.NewRequest(http.MethodPost, c.ts.URL+"/api/chat/stream", bytes.NewReader(turn1Payload))
	req1.Header.Set("Content-Type", "application/json")
	req1.Header.Set("Origin", c.ts.URL)
	resp1, err := http.DefaultClient.Do(req1)
	if err != nil {
		t.Fatalf("start turn 1: %v", err)
	}
	t.Cleanup(func() {
		_ = os.WriteFile(filepath.Join(c.logs, "held1.go"), []byte("go"), 0o600)
		_ = resp1.Body.Close()
	})
	c.until("turn 1 started", func() bool { return c.started("held1") })

	// Start turn 2 on the same conversation. Its goroutine is blocked in openConversationSession
	// waiting on turn 1, so turn 2 is guaranteed NOT in Runner.active when headers flush.
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	turn2Payload, _ := json.Marshal(map[string]any{"harness": "pig", "prompt": "two", "durableConversationId": c.id})
	req2, _ := http.NewRequestWithContext(ctx2, http.MethodPost, c.ts.URL+"/api/chat/stream", bytes.NewReader(turn2Payload))
	req2.Header.Set("Content-Type", "application/json")
	req2.Header.Set("Origin", c.ts.URL)
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatalf("start turn 2: %v", err)
	}
	runID2 := resp2.Header.Get("X-Pig-Roam-Run-ID")
	if runID2 == "" {
		t.Fatal("missing X-Pig-Roam-Run-ID on turn 2")
	}

	// Immediately background turn 2 while it is still pending (never 404).
	code, bgOut := doSameOriginJSON(t, c.ts, http.MethodPost, "/api/chat/background", map[string]any{"runId": runID2})
	if code != http.StatusOK || bgOut["ok"] != true {
		t.Fatalf("POST /api/chat/background on pending run = %d: %v", code, bgOut)
	}
	cancel2()
	_ = resp2.Body.Close()

	// Release turn 1 and verify turn 2 runs to completion while preserving backgrounded=true.
	if err := os.WriteFile(filepath.Join(c.logs, "held1.go"), []byte("go"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp1.Body)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		_, runsOut := doSameOriginJSON(t, c.ts, http.MethodGet, "/api/runs", nil)
		runs, _ := runsOut["runs"].([]any)
		for _, item := range runs {
			rm, _ := item.(map[string]any)
			if rm != nil && rm["id"] == runID2 && rm["status"] == "done" && rm["backgrounded"] == true {
				return
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("pending backgrounded run %s did not finish with status=done and backgrounded=true", runID2)
}
