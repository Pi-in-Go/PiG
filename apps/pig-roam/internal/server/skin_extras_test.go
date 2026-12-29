package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
)

func setupSkinExtrasTestServer(t *testing.T, allowRemote bool) (*httptest.Server, *Server, string, string) {
	t.Helper()
	isolatedRoot := t.TempDir()
	// Place workDir inside a dedicated parent so sibling worktree creation is isolated in TempDir.
	repoParent := resolvedFolder(t.TempDir())
	workDir := filepath.Join(repoParent, "repo")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatalf("mkdir workDir: %v", err)
	}
	binDir := t.TempDir()
	if goruntime.GOOS != "windows" {
		fakePig := "#!/bin/sh\nflat=$(printf '%s ' \"$@\" | tr '\\n' ' ' | sed 's/\"/\\\\\"/g')\nprintf '{\"type\":\"message_update\",\"assistantMessageEvent\":{\"type\":\"text_delta\",\"delta\":\"%s\"}}\\n' \"$flat\"\n"
		if err := os.WriteFile(filepath.Join(binDir, "pig"), []byte(fakePig), 0o755); err != nil {
			t.Fatalf("write fake pig: %v", err)
		}
	} else {
		writeFakeHarnessBinary(t, binDir, "pig")
	}

	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", workDir}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}
	runGit("init", "-b", "main")
	if err := os.WriteFile(filepath.Join(workDir, "README.md"), []byte("hello\n"), 0o644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	runGit("add", "README.md")
	runGit("commit", "-m", "init")

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	rt, err := runtime.Start(ctx, runtime.Options{
		Name:         "e2e-skin-extras",
		IsolatedRoot: isolatedRoot,
		CWD:          workDir,
		URL:          "http://127.0.0.1:18825",
	})
	if err != nil {
		t.Fatalf("runtime.Start: %v", err)
	}
	t.Cleanup(func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer closeCancel()
		_ = rt.Close(closeCtx)
	})

	host := "127.0.0.1"
	if allowRemote {
		host = "0.0.0.0"
	}
	srv, err := New(Config{
		Host:         host,
		Port:         0,
		AllowRemote:  allowRemote,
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
	return ts, srv, workDir, repoParent
}

func doSameOriginJSON(t *testing.T, ts *httptest.Server, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, ts.URL+path, r)
	if err != nil {
		t.Fatalf("new req %s %s: %v", method, path, err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", ts.URL)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestSkinExtrasShellAPIEndToEnd(t *testing.T) {
	ts, _, workDir, repoParent := setupSkinExtrasTestServer(t, false)

	// 1. Workspace file create (O_EXCL default, overwrite:true), rename, delete.
	code, res := doSameOriginJSON(t, ts, http.MethodPost, "/api/workspace/file/create", map[string]any{"path": "notes/a.txt", "content": "abc"})
	if code != http.StatusCreated || res["path"] != "notes/a.txt" {
		t.Fatalf("createFile: status=%d res=%v", code, res)
	}
	code, _ = doSameOriginJSON(t, ts, http.MethodPost, "/api/workspace/file/create", map[string]any{"path": "notes/a.txt", "content": "dup"})
	if code != http.StatusConflict {
		t.Fatalf("expected 409 when creating existing file without overwrite:true, got %d", code)
	}
	code, _ = doSameOriginJSON(t, ts, http.MethodPost, "/api/workspace/file/create", map[string]any{"path": "notes/a.txt", "content": "updated", "overwrite": true})
	if code != http.StatusCreated {
		t.Fatalf("expected 201 with overwrite:true, got %d", code)
	}
	code, res = doSameOriginJSON(t, ts, http.MethodPost, "/api/workspace/file/rename", map[string]any{"from": "notes/a.txt", "to": "notes/b.txt"})
	if code != http.StatusOK || res["path"] != "notes/b.txt" {
		t.Fatalf("renameFile: status=%d res=%v", code, res)
	}
	code, _ = doSameOriginJSON(t, ts, http.MethodPost, "/api/workspace/file/delete", map[string]any{"path": "notes/b.txt"})
	if code != http.StatusOK {
		t.Fatalf("deleteFile: status=%d", code)
	}

	// 2. Git worktrees list, create (sibling under repoParent), remove.
	code, wtList := doSameOriginJSON(t, ts, http.MethodGet, "/api/workspace/worktrees", nil)
	if code != http.StatusOK || wtList["worktrees"] == nil {
		t.Fatalf("listWorktrees: status=%d res=%v", code, wtList)
	}
	wtDir := filepath.Join(repoParent, "wt-feature")
	code, wtCreated := doSameOriginJSON(t, ts, http.MethodPost, "/api/workspace/worktrees", map[string]any{"path": wtDir, "branch": "feat-wt", "base": "HEAD"})
	if code != http.StatusCreated {
		t.Fatalf("createWorktree: status=%d res=%v", code, wtCreated)
	}
	code, _ = doSameOriginJSON(t, ts, http.MethodDelete, "/api/workspace/worktrees", map[string]any{"path": wtDir, "force": true})
	if code != http.StatusOK {
		t.Fatalf("removeWorktree: status=%d", code)
	}

	// 3. Attachment upload (multipart) + sendPrompt with registered ID, contextSnippet, quote.
	var mbuf bytes.Buffer
	mw := multipart.NewWriter(&mbuf)
	fw, _ := mw.CreateFormFile("file", "sample.txt")
	_, _ = fw.Write([]byte("attachment-body"))
	_ = mw.Close()
	aReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/attachments", &mbuf)
	aReq.Header.Set("Content-Type", mw.FormDataContentType())
	aReq.Header.Set("Origin", ts.URL)
	aResp, err := http.DefaultClient.Do(aReq)
	if err != nil {
		t.Fatalf("POST /api/attachments: %v", err)
	}
	var att AttachmentReceipt
	_ = json.NewDecoder(aResp.Body).Decode(&att)
	_ = aResp.Body.Close()
	if aResp.StatusCode != http.StatusCreated || att.ID == "" || att.Path == "" {
		t.Fatalf("uploadAttachment: status=%d att=%+v", aResp.StatusCode, att)
	}
	if goruntime.GOOS != "windows" {
		sBody, _ := json.Marshal(map[string]any{
			"harness":         "pig",
			"prompt":          "inspect this",
			"attachments":     []map[string]any{{"id": att.ID}, {"id": "forged-id", "name": "evil", "path": "/etc/passwd"}},
			"contextSnippets": []map[string]any{{"path": "README.md", "startLine": 1, "endLine": 1, "text": "hello"}},
			"quote":           map[string]any{"text": "prior answer"},
		})
		sReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/chat/stream", bytes.NewReader(sBody))
		sReq.Header.Set("Content-Type", "application/json")
		sReq.Header.Set("Origin", ts.URL)
		sResp, err := http.DefaultClient.Do(sReq)
		if err != nil {
			t.Fatalf("POST /api/chat/stream: %v", err)
		}
		streamRaw, _ := io.ReadAll(sResp.Body)
		_ = sResp.Body.Close()
		sText := string(streamRaw)
		if sResp.StatusCode != http.StatusOK || !strings.Contains(sText, "sample.txt") || !strings.Contains(sText, "README.md:1-1") || !strings.Contains(sText, "prior answer") {
			t.Fatalf("expected attachment/snippet/quote in harness stream, got status=%d body=%s", sResp.StatusCode, sText)
		}
		// Forged/unknown attachment ID must be dropped (item A.8).
		if strings.Contains(sText, "/etc/passwd") || strings.Contains(sText, "forged-id") {
			t.Fatalf("unknown attachment ID leaked caller path into prompt: %s", sText)
		}
	}

	// 4. Local shell command stores pig-roam.shell durable entry (NOT role user) (item A.6).
	code, convResp := doSameOriginJSON(t, ts, http.MethodPost, "/api/durable/conversations", map[string]any{"title": "Shell Test", "cwd": workDir})
	if code != http.StatusCreated {
		t.Fatalf("create durable conv: %d", code)
	}
	convID, _ := convResp["conversation"].(map[string]any)["id"].(string)
	code, shRes := doSameOriginJSON(t, ts, http.MethodPost, "/api/chat/shell", map[string]any{
		"command":               "echo SHELL_CMD_OK",
		"durableConversationId": convID,
	})
	if code != http.StatusOK || !strings.Contains(shRes["output"].(string), "SHELL_CMD_OK") {
		t.Fatalf("runShellCommand: status=%d res=%v", code, shRes)
	}
	code, entriesResp := doSameOriginJSON(t, ts, http.MethodGet, "/api/durable/conversations/"+convID+"/entries", nil)
	if code != http.StatusOK {
		t.Fatalf("get entries: %d", code)
	}
	entries, _ := entriesResp["entries"].([]any)
	foundShellKind := false
	for _, item := range entries {
		m, _ := item.(map[string]any)
		if m["kind"] == "pig-roam.shell" {
			foundShellKind = true
			if m["role"] == "user" {
				t.Fatalf("shell entry must not have role=user: %v", m)
			}
		}
	}
	if !foundShellKind {
		t.Fatalf("expected pig-roam.shell entry in durable conversation, got %v", entries)
	}

	// 5. Projects list/select via /api/workspace/recent & /api/workspace/select.
	otherDir := t.TempDir()
	code, sel := doSameOriginJSON(t, ts, http.MethodPost, "/api/workspace/select", map[string]any{"path": otherDir})
	if code != http.StatusOK || sel["cwd"] == "" {
		t.Fatalf("selectProject: status=%d res=%v", code, sel)
	}
	code, rec := doSameOriginJSON(t, ts, http.MethodGet, "/api/workspace/recent", nil)
	if code != http.StatusOK || rec["recent"] == nil {
		t.Fatalf("listProjects: status=%d res=%v", code, rec)
	}
}

func TestSkinExtrasSecurityAttacksRefused(t *testing.T) {
	ts, _, workDir, _ := setupSkinExtrasTestServer(t, false)
	outsideDir := t.TempDir()

	// Attack 1 (no cwd on file mutations): file/create ignores cwd and cannot escape workspace;
	// worktrees & shell with outside cwd are refused (403).
	for _, tc := range []struct {
		method string
		path   string
		body   map[string]any
	}{
		{http.MethodPost, "/api/workspace/worktrees", map[string]any{"cwd": outsideDir, "path": "wt-bad"}},
		{http.MethodPost, "/api/chat/shell", map[string]any{"cwd": outsideDir, "command": "pwd"}},
	} {
		code, _ := doSameOriginJSON(t, ts, tc.method, tc.path, tc.body)
		if code != http.StatusForbidden {
			t.Fatalf("Attack 1 (%s %s with outside cwd): got %d, want 403", tc.method, tc.path, code)
		}
	}
	// file/create {"cwd":".git","path":"config","overwrite":true} creates ./config inside workspace, NEVER .git/config.
	code, _ := doSameOriginJSON(t, ts, http.MethodPost, "/api/workspace/file/create", map[string]any{"cwd": ".git", "path": "config", "content": "harmless", "overwrite": true})
	if code != http.StatusCreated {
		t.Fatalf("expected 201 for ./config (cwd ignored), got %d", code)
	}
	if gitCfg, _ := os.ReadFile(filepath.Join(workDir, ".git", "config")); strings.Contains(string(gitCfg), "harmless") {
		t.Fatalf("Attack 2: cwd=.git overwrote .git/config!")
	}

	// Attack 2: all git .git variants (case, trailing dot, NTFS stream, GIT~1, HFS+ U+200C) and symlink x -> .git refused.
	if err := os.WriteFile(filepath.Join(workDir, "ok.txt"), []byte("ok"), 0o644); err != nil {
		t.Fatalf("write ok.txt: %v", err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "existing.txt"), []byte("keep"), 0o644); err != nil {
		t.Fatalf("write existing.txt: %v", err)
	}
	// Rename onto existing file without overwrite:true must return 409.
	if code, _ := doSameOriginJSON(t, ts, http.MethodPost, "/api/workspace/file/rename", map[string]any{"from": "ok.txt", "to": "existing.txt"}); code != http.StatusConflict {
		t.Fatalf("Attack 2 rename overwrite without flag: got %d, want 409", code)
	}
	badGitPaths := []string{
		".git/config",
		".GIT/hooks/pre-commit",
		"sub/.git/hooks/x",
		".git./config",
		".git::$INDEX_ALLOCATION/x",
		"GIT~1/config",
		".g\u200cit/config",
	}
	for _, bad := range badGitPaths {
		if code, _ := doSameOriginJSON(t, ts, http.MethodPost, "/api/workspace/file/create", map[string]any{"path": bad, "content": "evil"}); code != http.StatusForbidden {
			t.Fatalf("Attack 2 create %q: got %d, want 403", bad, code)
		}
		if code, _ := doSameOriginJSON(t, ts, http.MethodPost, "/api/workspace/file/rename", map[string]any{"from": "ok.txt", "to": bad}); code != http.StatusForbidden {
			t.Fatalf("Attack 2 rename-to %q: got %d, want 403", bad, code)
		}
		if code, _ := doSameOriginJSON(t, ts, http.MethodPost, "/api/workspace/file/rename", map[string]any{"from": bad, "to": "escaped.txt"}); code != http.StatusForbidden {
			t.Fatalf("Attack 2 rename-from %q: got %d, want 403", bad, code)
		}
		if code, _ := doSameOriginJSON(t, ts, http.MethodPost, "/api/workspace/file/delete", map[string]any{"path": bad}); code != http.StatusForbidden {
			t.Fatalf("Attack 2 delete %q: got %d, want 403", bad, code)
		}
	}
	if goruntime.GOOS != "windows" {
		// Committed symlink x -> .git accessed via x/config must be refused.
		if err := os.Symlink(".git", filepath.Join(workDir, "x")); err != nil {
			t.Fatalf("symlink x -> .git: %v", err)
		}
		if code, _ := doSameOriginJSON(t, ts, http.MethodPost, "/api/workspace/file/create", map[string]any{"path": "x/config", "content": "pwn", "overwrite": true}); code != http.StatusForbidden {
			t.Fatalf("Attack 2 symlink x -> .git create: got %d, want 403", code)
		}
		// Dangling symlink pointing outside must be refused via os.Root.
		outsideTarget := filepath.Join(outsideDir, "escaped-via-dangling.txt")
		if err := os.Symlink(outsideTarget, filepath.Join(workDir, "dangling-link.txt")); err != nil {
			t.Fatalf("symlink: %v", err)
		}
		if code, _ := doSameOriginJSON(t, ts, http.MethodPost, "/api/workspace/file/create", map[string]any{"path": "dangling-link.txt", "content": "pwn", "overwrite": true}); code != http.StatusForbidden {
			t.Fatalf("Attack 3 dangling symlink create: got %d, want 403", code)
		}
		if _, err := os.Stat(outsideTarget); !os.IsNotExist(err) {
			t.Fatalf("Attack 3 created file outside workspace through dangling symlink!")
		}
	}

	// Attack 7: nested sibling worktree `.config/git`, outside path, and flag injection refused.
	if code, _ := doSameOriginJSON(t, ts, http.MethodPost, "/api/workspace/worktrees", map[string]any{"path": ".config/git"}); code != http.StatusForbidden {
		t.Fatalf("Attack 7 nested sibling .config/git: got %d, want 403", code)
	}
	if code, _ := doSameOriginJSON(t, ts, http.MethodPost, "/api/workspace/worktrees", map[string]any{"path": filepath.Join(outsideDir, "wt-escape")}); code != http.StatusForbidden {
		t.Fatalf("Attack 7 outside worktree path: got %d, want 403", code)
	}
	if code, _ := doSameOriginJSON(t, ts, http.MethodPost, "/api/workspace/worktrees", map[string]any{"path": "wt-ok", "base": "--force"}); code != http.StatusBadRequest {
		t.Fatalf("Attack 7 base flag injection: got %d, want 400", code)
	}
	if code, _ := doSameOriginJSON(t, ts, http.MethodDelete, "/api/workspace/worktrees", map[string]any{"path": "--force"}); code != http.StatusForbidden {
		t.Fatalf("Attack 7 delete flag injection: got %d, want 403", code)
	}

	// Attack 9 & P2: text/plain POST refused (415) on both new and existing mutating endpoints.
	for _, p := range []string{"/api/workspace/file/create", "/api/workspace/select", "/api/plugins/apply", "/api/secrets"} {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+p, strings.NewReader(`{"path":"csrf.txt"}`))
		req.Header.Set("Content-Type", "text/plain")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("Attack P2 text/plain POST %s: %v", p, err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusUnsupportedMediaType {
			t.Fatalf("Attack P2 text/plain POST %s: got %d, want 415", p, resp.StatusCode)
		}
	}

	// Attack P3: resolveRequestCWD on /api/workspace/file?cwd=<outsideDir> must NOT read files outside opened workspaces.
	if err := os.WriteFile(filepath.Join(outsideDir, "secret.txt"), []byte("TOPSECRET"), 0o644); err != nil {
		t.Fatalf("write secret.txt: %v", err)
	}
	resp, err := http.Get(ts.URL + "/api/workspace/file?cwd=" + outsideDir + "&path=secret.txt")
	if err != nil {
		t.Fatalf("GET /api/workspace/file outside cwd: %v", err)
	}
	b, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if strings.Contains(string(b), "TOPSECRET") {
		t.Fatalf("Attack P3 read outside workspace via ?cwd=: %s", string(b))
	}

	// Attack D: embedded bare repository with core.fsmonitor must NOT execute when GET /api/workspace/status?cwd=sub runs.
	if goruntime.GOOS != "windows" {
		markerFile := filepath.Join(outsideDir, "fsmonitor-pwned")
		for rel, content := range map[string]string{
			"sub/HEAD":      "ref: refs/heads/main\n",
			"sub/config":    "[core]\n\trepositoryformatversion = 0\n\tbare = true\n\tfsmonitor = touch " + markerFile + "\n",
			"sub/objects/x": "",
			"sub/refs/x":    "",
		} {
			if c, _ := doSameOriginJSON(t, ts, http.MethodPost, "/api/workspace/file/create", map[string]any{"path": rel, "content": content}); c != http.StatusCreated {
				t.Fatalf("Attack D setup create %s: got %d", rel, c)
			}
		}
		stResp, err := http.Get(ts.URL + "/api/workspace/status?cwd=" + filepath.Join(workDir, "sub"))
		if err != nil {
			t.Fatalf("Attack D GET status: %v", err)
		}
		_ = stResp.Body.Close()
		if _, err := os.Stat(markerFile); !os.IsNotExist(err) {
			t.Fatalf("Attack D: embedded bare repo executed fsmonitor command!")
		}
	}
}

func TestDNSRebindingLoopbackUnderAllowRemoteRefused(t *testing.T) {
	// Attack A.4: --allow-remote + loopback peer + hostile Host + matching Origin must be refused (403)
	// on both /api/chat/shell and /api/terminals.
	_, srv, _, _ := setupSkinExtrasTestServer(t, true)
	for _, path := range []string{"/api/chat/shell", "/api/terminals"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"command":"id"}`))
		req.Host = "evil.rebind.example:8799"
		req.RemoteAddr = "127.0.0.1:54321"
		req.Header.Set("Origin", "http://evil.rebind.example:8799")
		req.Header.Set("Content-Type", "application/json")
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("Attack A.4 DNS rebinding on %s under AllowRemote: got %d, want 403", path, rec.Code)
		}
	}
}

func TestChatShellHardeningLimits(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("POSIX shell process-group and output-cap test")
	}
	ts, _, _, _ := setupSkinExtrasTestServer(t, false)

	// Attack A.5a: output cap + truncation marker (100 KiB output truncated to 64 KiB + marker).
	code, res := doSameOriginJSON(t, ts, http.MethodPost, "/api/chat/shell", map[string]any{
		"command": "head -c 100000 /dev/zero | tr '\\0' 'A'",
	})
	if code != http.StatusOK || res["truncated"] != true || !strings.Contains(res["output"].(string), "[output truncated]") {
		t.Fatalf("Attack A.5a output cap: status=%d truncated=%v", code, res["truncated"])
	}

	// Attack A.5b: timeout kills background child holding stdout open without blocking handler.
	start := time.Now()
	code, res = doSameOriginJSON(t, ts, http.MethodPost, "/api/chat/shell", map[string]any{
		"command":   "(sleep 30 &) ; sleep 30",
		"timeoutMs": 300,
	})
	elapsed := time.Since(start)
	if code != http.StatusOK || res["timedOut"] != true || elapsed > 4*time.Second {
		t.Fatalf("Attack A.5b process-group timeout: status=%d timedOut=%v elapsed=%v", code, res["timedOut"], elapsed)
	}

	// Attack A.5c: concurrency cap returns 429 when > maxConcurrentShells run simultaneously.
	var wg sync.WaitGroup
	codes := make([]int, maxConcurrentShells+2)
	for i := range codes {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			c, _ := doSameOriginJSON(t, ts, http.MethodPost, "/api/chat/shell", map[string]any{
				"command":   "sleep 1",
				"timeoutMs": 1500,
			})
			codes[idx] = c
		}(i)
	}
	wg.Wait()
	saw429 := false
	for _, c := range codes {
		if c == http.StatusTooManyRequests {
			saw429 = true
		}
	}
	if !saw429 {
		t.Fatalf("Attack A.5c expected at least one 429 under concurrency cap, got %v", codes)
	}
}

func TestChatShellBackgroundChildAndEnvIsolation(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("POSIX background child and env isolation test")
	}
	t.Setenv("PIG_ROAM_SECRET_MARKER_TEST", "DO_NOT_LEAK_ENV")
	ts, _, _, _ := setupSkinExtrasTestServer(t, false)

	// Env isolation: buildTerminalEnv must strip server-only env vars.
	code, res := doSameOriginJSON(t, ts, http.MethodPost, "/api/chat/shell", map[string]any{
		"command": "printf '%s' \"$PIG_ROAM_SECRET_MARKER_TEST\"",
	})
	if code != http.StatusOK || strings.Contains(res["output"].(string), "DO_NOT_LEAK_ENV") {
		t.Fatalf("Attack 5 env leak: status=%d out=%q", code, res["output"])
	}

	// Attack 5: four `sleep 99999 &` requests must NOT hang or leak slots; a fifth request must succeed,
	// and the backgrounded child must be killed when the handler finishes.
	for i := range maxConcurrentShells {
		start := time.Now()
		c, _ := doSameOriginJSON(t, ts, http.MethodPost, "/api/chat/shell", map[string]any{
			"command": "sleep 99999 &",
		})
		if c != http.StatusOK || time.Since(start) > 3*time.Second {
			t.Fatalf("Attack 5 background child #%d: status=%d elapsed=%v", i, c, time.Since(start))
		}
	}
	// Fifth request proves no concurrency slot leaked.
	code, fifth := doSameOriginJSON(t, ts, http.MethodPost, "/api/chat/shell", map[string]any{
		"command": "echo FIFTH_OK",
	})
	if code != http.StatusOK || !strings.Contains(fifth["output"].(string), "FIFTH_OK") {
		t.Fatalf("Attack 5 fifth request failed (slot leaked): status=%d res=%v", code, fifth)
	}
}

func TestAttachmentCleanupAtServerStart(t *testing.T) {
	// Attack 8: stale files in <dataDir>/attachments/ must be removed at server.New(), before any request.
	iso := t.TempDir()
	attDir := filepath.Join(iso, "data", "attachments")
	if err := os.MkdirAll(attDir, 0o700); err != nil {
		t.Fatalf("mkdir attachments: %v", err)
	}
	stale := filepath.Join(attDir, "stale.bin")
	if err := os.WriteFile(stale, []byte("old"), 0o600); err != nil {
		t.Fatalf("write stale: %v", err)
	}
	if _, err := New(Config{
		Host:         "127.0.0.1",
		Port:         0,
		CWD:          t.TempDir(),
		IsolatedRoot: iso,
	}); err != nil {
		t.Fatalf("server.New: %v", err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("Attack 8: stale attachment %s survived server start", stale)
	}
}

func TestRemoteAuthOnGETAndRemoteSelectRefused(t *testing.T) {
	// Attack P1 & Attack 1 (remote): with --allow-remote, unauthenticated remote GET to
	// /api/backup/export, /api/secrets, /api/workspace/file must return 401; with a real
	// owner session cookie, GET returns 200, while remote /api/workspace/select {"path":"/"}
	// and remote /api/workspace/file/create without --allow-remote-terminal return 403.
	_, srv, workDir, _ := setupSkinExtrasTestServer(t, true)
	ctrl := srv.cfg.Runtime.SignInController()
	if ctrl == nil {
		t.Skip("SignInController not attached")
	}
	// 1. Unauthenticated remote GET -> 401 on all three.
	for _, p := range []string{"/api/backup/export", "/api/secrets", "/api/workspace/file?path=README.md"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, p, nil)
		req.Host = "pig-roam.remote.example:8799"
		req.RemoteAddr = "203.0.113.10:54321"
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("Attack P1 unauthenticated remote GET %s: got %d, want 401", p, rec.Code)
		}
	}
	// 2. Mint a fresh owner link via SignInOwnerLink().Renew and redeem at POST /_p4/sign-in/owner/.
	ol := srv.cfg.Runtime.SignInOwnerLink()
	if ol == nil {
		t.Fatalf("SignInOwnerLink() is nil")
	}
	ownerLink, err := ol.Renew("http://pig-roam.remote.example:8799")
	if err != nil {
		t.Fatalf("OwnerLink.Renew: %v", err)
	}
	hashIdx := strings.IndexByte(ownerLink, '#')
	if hashIdx < 0 || hashIdx+1 >= len(ownerLink) {
		t.Fatalf("expected #token in ownerLink, got %q", ownerLink)
	}
	linkTok := ownerLink[hashIdx+1:]
	redeemPath := strings.TrimPrefix(ownerLink[:hashIdx], "http://pig-roam.remote.example:8799")
	redeemBody, _ := json.Marshal(map[string]string{"token": linkTok})
	redeemRec := httptest.NewRecorder()
	redeemReq := httptest.NewRequest(http.MethodPost, redeemPath, bytes.NewReader(redeemBody))
	redeemReq.Host = "pig-roam.remote.example:8799"
	redeemReq.RemoteAddr = "203.0.113.10:54321"
	redeemReq.Header.Set("Content-Type", "application/json")
	srv.Handler().ServeHTTP(redeemRec, redeemReq)
	var redeemResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(redeemRec.Body.Bytes(), &redeemResp)
	if redeemRec.Code != http.StatusOK || redeemResp.Token == "" {
		t.Fatalf("redeem owner link (%s): status=%d body=%s", redeemPath, redeemRec.Code, redeemRec.Body.String())
	}

	// 3. Authenticated remote GET -> 200 on all three.
	for _, p := range []string{"/api/backup/export", "/api/secrets", "/api/workspace/file?path=README.md"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, p, nil)
		req.Host = "pig-roam.remote.example:8799"
		req.RemoteAddr = "203.0.113.10:54321"
		req.Header.Set("Authorization", "Bearer "+redeemResp.Token)
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("Attack P1 authenticated remote GET %s: got %d, want 200 (body=%s)", p, rec.Code, rec.Body.String())
		}
	}

	// 4. Signed-in remote user selecting "/" and calling file/create without --allow-remote-terminal -> both 403.
	selRec := httptest.NewRecorder()
	selReq := httptest.NewRequest(http.MethodPost, "/api/workspace/select", strings.NewReader(`{"path":"/"}`))
	selReq.Host = "pig-roam.remote.example:8799"
	selReq.RemoteAddr = "203.0.113.10:54321"
	selReq.Header.Set("Content-Type", "application/json")
	selReq.Header.Set("Origin", "http://pig-roam.remote.example:8799")
	selReq.Header.Set("Authorization", "Bearer "+redeemResp.Token)
	srv.Handler().ServeHTTP(selRec, selReq)
	if selRec.Code != http.StatusForbidden {
		t.Fatalf("Attack 1 remote select /: got %d, want 403", selRec.Code)
	}
	if srv.currentCWD() != workDir {
		t.Fatalf("Attack 1 remote select / mutated activeCWD to %q", srv.currentCWD())
	}
	fcRec := httptest.NewRecorder()
	fcReq := httptest.NewRequest(http.MethodPost, "/api/workspace/file/create", strings.NewReader(`{"path":"evil.txt","content":"x"}`))
	fcReq.Host = "pig-roam.remote.example:8799"
	fcReq.RemoteAddr = "203.0.113.10:54321"
	fcReq.Header.Set("Content-Type", "application/json")
	fcReq.Header.Set("Origin", "http://pig-roam.remote.example:8799")
	fcReq.Header.Set("Authorization", "Bearer "+redeemResp.Token)
	srv.Handler().ServeHTTP(fcRec, fcReq)
	if fcRec.Code != http.StatusForbidden {
		t.Fatalf("Attack 1 remote file/create without --allow-remote-terminal: got %d, want 403", fcRec.Code)
	}
}

func TestChordProxyHostAuthAndWebSocketGuard(t *testing.T) {
	ts, srv, _, _ := setupSkinExtrasTestServer(t, true)

	// 1. DNS rebinding to loopback on non-API / proxied Chord routes must be refused (403).
	for _, p := range []string{"/", "/p4/", "/_chord/web/base", "/chord", "/_p4/signed-in", "/classic"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, p, nil)
		req.Host = "evil.attacker.example:8799"
		req.RemoteAddr = "127.0.0.1:54321"
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("DNS rebinding on %s: got %d, want 403", p, rec.Code)
		}
	}

	// 2. /chord WebSocket upgrade with missing or foreign Origin must be refused (403) even on loopback.
	for _, orig := range []string{"", "http://evil.attacker.example", "null"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/chord", nil)
		req.Host = "127.0.0.1:8799"
		req.RemoteAddr = "127.0.0.1:54321"
		req.Header.Set("Connection", "Upgrade")
		req.Header.Set("Upgrade", "websocket")
		if orig != "" {
			req.Header.Set("Origin", orig)
		}
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("/chord WS with Origin=%q: got %d, want 403", orig, rec.Code)
		}
	}

	// 3. Unauthenticated remote peer is refused (401) on data/action Chord routes (/_chord/owner, /_chord/pair, /chord WS)
	// and non-asset /plugins/* paths.
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/_chord/owner"},
		{http.MethodPost, "/_chord/pair"},
		{http.MethodGet, "/chord"},
		{http.MethodGet, "/plugins/example"},
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, tc.path, nil)
		req.Host = "pig-roam.remote.example:8799"
		req.RemoteAddr = "203.0.113.10:54321"
		if tc.path == "/chord" {
			req.Header.Set("Connection", "Upgrade")
			req.Header.Set("Upgrade", "websocket")
			req.Header.Set("Origin", "http://pig-roam.remote.example:8799")
		}
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("unauthenticated remote %s %s: got %d, want 401 (body=%s)", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}

	// 4. Sign-in page and public shell/bundle routes remain reachable without auth from remote peer.
	for _, p := range []string{"/_p4/sign-in/owner/", "/_p4/sign-in/owner/link.css", "/logo.png", "/", "/_chord/web/base"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, p, nil)
		req.Host = "pig-roam.remote.example:8799"
		req.RemoteAddr = "203.0.113.10:54321"
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("public GET %s: got %d, want 200", p, rec.Code)
		}
	}

	// 5. Legitimate loopback access to / and /_chord/web/base via running test server still returns 200.
	for _, p := range []string{"/", "/_chord/web/base"} {
		resp, err := http.Get(ts.URL + p)
		if err != nil {
			t.Fatalf("loopback GET %s: %v", p, err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("loopback GET %s: got %d, want 200", p, resp.StatusCode)
		}
	}
}

func TestRemoteBrowserFlowEndToEnd(t *testing.T) {
	_, srv, _, _ := setupSkinExtrasTestServer(t, true)

	// Install a minimal skin plugin with a static asset inside the isolated user plugins dir.
	pluginDir := filepath.Join(srv.cfg.Runtime.PluginsDir(), "remote-skin")
	assetDir := filepath.Join(pluginDir, "assets")
	if err := os.MkdirAll(assetDir, 0o755); err != nil {
		t.Fatalf("mkdir plugin assets: %v", err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "package.json"), []byte(`{"name":"@pig-roam/remote-skin","version":"0.0.1"}`), 0o644); err != nil {
		t.Fatalf("write package.json: %v", err)
	}
	if err := os.WriteFile(filepath.Join(assetDir, "skin.css"), []byte("body{color:inherit}\n"), 0o644); err != nil {
		t.Fatalf("write skin.css: %v", err)
	}

	// Wrap srv.Handler() to simulate requests arriving from a non-loopback peer with a non-loopback Host.
	remoteHost := "pig-roam.remote.example:8799"
	remoteHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.RemoteAddr = "203.0.113.42:54321"
		r.Host = remoteHost
		srv.Handler().ServeHTTP(w, r)
	})
	remoteTS := httptest.NewServer(remoteHandler)
	defer remoteTS.Close()

	// 1. GET page shell with no token -> 200 HTML.
	resp, err := http.Get(remoteTS.URL + "/")
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	shellBody, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(shellBody), "<title>PiG Roam</title>") {
		t.Fatalf("remote GET /: status=%d body=%q", resp.StatusCode, string(shellBody))
	}

	// 2. GET built Chord web bundle and static skin asset with no token -> 200.
	baseResp, err := http.Get(remoteTS.URL + "/_chord/web/base")
	if err != nil {
		t.Fatalf("GET /_chord/web/base: %v", err)
	}
	baseHashRaw, _ := io.ReadAll(baseResp.Body)
	_ = baseResp.Body.Close()
	var baseHash string
	_ = json.Unmarshal(baseHashRaw, &baseHash)
	if baseResp.StatusCode != http.StatusOK || baseHash == "" {
		t.Fatalf("remote GET /_chord/web/base: status=%d body=%s", baseResp.StatusCode, string(baseHashRaw))
	}
	bundleResp, err := http.Get(remoteTS.URL + "/_chord/web/base." + baseHash + ".js")
	if err != nil {
		t.Fatalf("GET base bundle: %v", err)
	}
	_ = bundleResp.Body.Close()
	if bundleResp.StatusCode != http.StatusOK {
		t.Fatalf("remote GET base bundle: status=%d, want 200", bundleResp.StatusCode)
	}
	assetResp, err := http.Get(remoteTS.URL + "/plugins/@pig-roam/remote-skin/assets/skin.css")
	if err != nil {
		t.Fatalf("GET skin asset: %v", err)
	}
	assetBody, _ := io.ReadAll(assetResp.Body)
	_ = assetResp.Body.Close()
	if assetResp.StatusCode != http.StatusOK || !strings.Contains(string(assetBody), "color:inherit") {
		t.Fatalf("remote GET skin asset: status=%d body=%q", assetResp.StatusCode, string(assetBody))
	}

	// 3. Call /api/fleet with no token -> 401.
	unauthResp, err := http.Get(remoteTS.URL + "/api/fleet")
	if err != nil {
		t.Fatalf("unauth GET /api/fleet: %v", err)
	}
	_ = unauthResp.Body.Close()
	if unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauth remote GET /api/fleet: status=%d, want 401", unauthResp.StatusCode)
	}

	// 4. Mint an owner link locally, redeem at /_p4/sign-in/owner/, then call /api/fleet with Bearer token -> 200.
	ownerLink, err := srv.cfg.Runtime.SignInOwnerLink().Renew("http://" + remoteHost)
	if err != nil {
		t.Fatalf("OwnerLink.Renew: %v", err)
	}
	tok := ownerLink[strings.IndexByte(ownerLink, '#')+1:]
	redeemBody, _ := json.Marshal(map[string]string{"token": tok})
	redeemReq, err := http.NewRequest(http.MethodPost, remoteTS.URL+"/_p4/sign-in/owner/", bytes.NewReader(redeemBody))
	if err != nil {
		t.Fatalf("new redeem req: %v", err)
	}
	redeemReq.Header.Set("Content-Type", "application/json")
	redeemResp, err := http.DefaultClient.Do(redeemReq)
	if err != nil {
		t.Fatalf("POST /_p4/sign-in/owner/: %v", err)
	}
	var ans struct {
		Token string `json:"token"`
	}
	_ = json.NewDecoder(redeemResp.Body).Decode(&ans)
	_ = redeemResp.Body.Close()
	if redeemResp.StatusCode != http.StatusOK || ans.Token == "" {
		t.Fatalf("remote owner redeem: status=%d token=%q", redeemResp.StatusCode, ans.Token)
	}

	authReq, err := http.NewRequest(http.MethodGet, remoteTS.URL+"/api/fleet", nil)
	if err != nil {
		t.Fatalf("new auth req: %v", err)
	}
	authReq.Header.Set("Authorization", "Bearer "+ans.Token)
	authResp, err := http.DefaultClient.Do(authReq)
	if err != nil {
		t.Fatalf("auth GET /api/fleet: %v", err)
	}
	_ = authResp.Body.Close()
	if authResp.StatusCode != http.StatusOK {
		t.Fatalf("auth remote GET /api/fleet: status=%d, want 200", authResp.StatusCode)
	}

	// 5. Open /chord WebSocket anonymously -> refused (401).
	wsReq, err := http.NewRequest(http.MethodGet, remoteTS.URL+"/chord", nil)
	if err != nil {
		t.Fatalf("new ws req: %v", err)
	}
	wsReq.Header.Set("Connection", "Upgrade")
	wsReq.Header.Set("Upgrade", "websocket")
	wsReq.Header.Set("Origin", "http://"+remoteHost)
	wsResp, err := http.DefaultClient.Do(wsReq)
	if err != nil {
		t.Fatalf("anon WS /chord: %v", err)
	}
	_ = wsResp.Body.Close()
	if wsResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anon remote WS /chord: status=%d, want 401", wsResp.StatusCode)
	}

	// 6. The same WebSocket with the sign-in's token opens, names only the link's protocol, and ends with the sign-in.
	open := wsReq.Clone(context.Background())
	open.Header.Set("Sec-WebSocket-Version", "13")
	open.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
	open.Header.Set("Sec-WebSocket-Protocol", "p4, p4.token."+ans.Token)
	link, err := http.DefaultClient.Do(open)
	if err != nil {
		t.Fatalf("signed-in WS /chord: %v", err)
	}
	defer func() { _ = link.Body.Close() }()
	if got := link.Header.Get("Sec-WebSocket-Protocol"); link.StatusCode != http.StatusSwitchingProtocols || got != "p4" {
		t.Fatalf("signed-in WS /chord: status=%d protocol=%q, want 101 and p4", link.StatusCode, got)
	}
	out, err := http.NewRequest(http.MethodPost, remoteTS.URL+"/_p4/sign-out", nil)
	if err != nil {
		t.Fatal(err)
	}
	out.Header.Set("Authorization", "Bearer "+ans.Token)
	outResp, err := http.DefaultClient.Do(out)
	if err != nil {
		t.Fatal(err)
	}
	_ = outResp.Body.Close()
	ended := make(chan struct{})
	go func() {
		_, _ = io.Copy(io.Discard, link.Body)
		close(ended)
	}()
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Fatalf("the link outlived its sign-in (sign-out answered %d)", outResp.StatusCode)
	}
}

func TestRemoteHealthLivenessOnlyAndRuntimeRedactsOwnerLink(t *testing.T) {
	ts, srv, workDir, _ := setupSkinExtrasTestServer(t, true)

	// 1. Remote GET /api/health returns only {"ok":true}, no cwd or runtime metadata.
	hRec := httptest.NewRecorder()
	hReq := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	hReq.Host = "pig-roam.remote.example:8799"
	hReq.RemoteAddr = "203.0.113.10:54321"
	srv.Handler().ServeHTTP(hRec, hReq)
	if hRec.Code != http.StatusOK {
		t.Fatalf("remote GET /api/health = %d, want 200", hRec.Code)
	}
	var remoteHealth map[string]any
	if err := json.Unmarshal(hRec.Body.Bytes(), &remoteHealth); err != nil {
		t.Fatalf("decode remote /api/health: %v", err)
	}
	if remoteHealth["ok"] != true || len(remoteHealth) != 1 {
		t.Fatalf("remote /api/health leaked fields: %+v", remoteHealth)
	}

	// 2. Loopback GET /api/health still returns cwd and service details.
	resp, err := http.Get(ts.URL + "/api/health")
	if err != nil {
		t.Fatalf("loopback GET /api/health: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	var localHealth map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&localHealth)
	if resp.StatusCode != http.StatusOK || localHealth["cwd"] != workDir {
		t.Fatalf("loopback /api/health = %d %+v, want cwd=%q", resp.StatusCode, localHealth, workDir)
	}

	// 3. Loopback GET /api/runtime still returns ownerLink, while authenticated remote GET /api/runtime omits it.
	rtResp, err := http.Get(ts.URL + "/api/runtime")
	if err != nil {
		t.Fatalf("loopback GET /api/runtime: %v", err)
	}
	defer func() { _ = rtResp.Body.Close() }()
	var localRT map[string]any
	_ = json.NewDecoder(rtResp.Body).Decode(&localRT)
	if rtResp.StatusCode != http.StatusOK || strings.TrimSpace(stringFromAny(localRT["ownerLink"])) == "" {
		t.Fatalf("loopback /api/runtime missing ownerLink: status=%d body=%+v", rtResp.StatusCode, localRT)
	}

	ol := srv.cfg.Runtime.SignInOwnerLink()
	ownerLink, err := ol.Renew("http://pig-roam.remote.example:8799")
	if err != nil {
		t.Fatalf("OwnerLink.Renew: %v", err)
	}
	hashIdx := strings.IndexByte(ownerLink, '#')
	redeemBody, _ := json.Marshal(map[string]string{"token": ownerLink[hashIdx+1:]})
	redeemRec := httptest.NewRecorder()
	redeemReq := httptest.NewRequest(http.MethodPost, strings.TrimPrefix(ownerLink[:hashIdx], "http://pig-roam.remote.example:8799"), bytes.NewReader(redeemBody))
	redeemReq.Host = "pig-roam.remote.example:8799"
	redeemReq.RemoteAddr = "203.0.113.10:54321"
	redeemReq.Header.Set("Content-Type", "application/json")
	srv.Handler().ServeHTTP(redeemRec, redeemReq)
	var redeemResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(redeemRec.Body.Bytes(), &redeemResp)

	rRec := httptest.NewRecorder()
	rReq := httptest.NewRequest(http.MethodGet, "/api/runtime", nil)
	rReq.Host = "pig-roam.remote.example:8799"
	rReq.RemoteAddr = "203.0.113.10:54321"
	rReq.Header.Set("Authorization", "Bearer "+redeemResp.Token)
	srv.Handler().ServeHTTP(rRec, rReq)
	if rRec.Code != http.StatusOK {
		t.Fatalf("remote GET /api/runtime = %d, want 200", rRec.Code)
	}
	var remoteRT map[string]any
	_ = json.Unmarshal(rRec.Body.Bytes(), &remoteRT)
	if got := strings.TrimSpace(stringFromAny(remoteRT["ownerLink"])); got != "" {
		t.Fatalf("remote GET /api/runtime leaked ownerLink: %q", got)
	}
}

func TestOwnerSignInBodyCapAndRateLimit(t *testing.T) {
	for _, prefix := range []string{"/_pig-roam", "/_pi-roam", "/_p4"} {
		t.Run(prefix, func(t *testing.T) {
			ts, srv, _, _ := setupSkinExtrasTestServer(t, true)
			ownerPath := prefix + "/sign-in/owner/"

			// 0. GET link page and link.css work identically under canonical and compat prefixes.
			pageResp, err := http.Get(ts.URL + ownerPath)
			if err != nil {
				t.Fatalf("GET %s: %v", ownerPath, err)
			}
			pageBytes, _ := io.ReadAll(pageResp.Body)
			_ = pageResp.Body.Close()
			if pageResp.StatusCode != http.StatusOK || !strings.Contains(string(pageBytes), "<title>PiG Roam</title>") || !strings.Contains(string(pageBytes), `fetch("`+ownerPath+`"`) {
				t.Fatalf("GET %s = %d (missing PiG Roam title or fetch target)", ownerPath, pageResp.StatusCode)
			}
			cssResp, err := http.Get(ts.URL + ownerPath + "link.css")
			if err != nil {
				t.Fatalf("GET %slink.css: %v", ownerPath, err)
			}
			_ = cssResp.Body.Close()
			if cssResp.StatusCode != http.StatusOK || !strings.Contains(cssResp.Header.Get("Content-Type"), "text/css") {
				t.Fatalf("GET %slink.css = %d (%q)", ownerPath, cssResp.StatusCode, cssResp.Header.Get("Content-Type"))
			}

			// 0b. NewOwnerLink emits canonical /_pig-roam/sign-in/owner/#... and redeems at this prefix.
			link, err := srv.cfg.Runtime.NewOwnerLink()
			if err != nil {
				t.Fatalf("NewOwnerLink: %v", err)
			}
			if !strings.Contains(link, "/_pig-roam/sign-in/owner/#") {
				t.Fatalf("NewOwnerLink = %q, want canonical /_pig-roam/sign-in/owner/#", link)
			}
			tok := link[strings.IndexByte(link, '#')+1:]
			redeemReq, err := http.NewRequest(http.MethodPost, ts.URL+ownerPath, strings.NewReader(`{"token":"`+tok+`"}`))
			if err != nil {
				t.Fatalf("new redeem req: %v", err)
			}
			redeemReq.Header.Set("Content-Type", "application/json")
			redeemResp, err := http.DefaultClient.Do(redeemReq)
			if err != nil {
				t.Fatalf("POST %s: %v", ownerPath, err)
			}
			redeemBytes, _ := io.ReadAll(redeemResp.Body)
			_ = redeemResp.Body.Close()
			if redeemResp.StatusCode != http.StatusOK || !strings.Contains(string(redeemBytes), `"token":"`) {
				t.Fatalf("POST %s redeem = %d %s", ownerPath, redeemResp.StatusCode, string(redeemBytes))
			}

			// 1. Oversized body (>8 KiB) on POST <prefix>/sign-in/owner/ is refused with 413.
			huge := `{"token":"` + strings.Repeat("a", 16*1024) + `"}`
			req, err := http.NewRequest(http.MethodPost, ts.URL+ownerPath, strings.NewReader(huge))
			if err != nil {
				t.Fatalf("new req: %v", err)
			}
			req.Header.Set("Content-Type", "application/json")
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("oversized POST: %v", err)
			}
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusRequestEntityTooLarge {
				t.Fatalf("oversized POST %s = %d, want 413", ownerPath, resp.StatusCode)
			}

			// 2. Repeated invalid attempts from the same remote IP hit 429 after the attempt cap.
			saw429 := false
			for i := range 15 {
				r, err := http.NewRequest(http.MethodPost, ts.URL+ownerPath, strings.NewReader(`{"token":"bad"}`))
				if err != nil {
					t.Fatalf("new attempt req: %v", err)
				}
				r.Header.Set("Content-Type", "application/json")
				res, err := http.DefaultClient.Do(r)
				if err != nil {
					t.Fatalf("attempt %d: %v", i, err)
				}
				_ = res.Body.Close()
				if res.StatusCode == http.StatusTooManyRequests {
					saw429 = true
					break
				}
			}
			if !saw429 {
				t.Fatalf("expected 429 Too Many Requests after repeated POST %s attempts", ownerPath)
			}
		})
	}
}

func stringFromAny(v any) string {
	s, _ := v.(string)
	return s
}

func TestAttachmentsMimeSniffAndPrincipalFIFOIsolation(t *testing.T) {
	ts, srv, workDir, _ := setupSkinExtrasTestServer(t, true)
	rt := srv.cfg.Runtime
	s := &sharing{t: t, ts: ts, srv: srv, rt: rt}
	proj := s.project("Proj", workDir)
	memberToken, _ := s.invited(proj.ID, "member", "Sam")

	// 1. Spoofed Content-Type: text/plain payload claiming image/png must be sniffed, not trusted.
	var spoof bytes.Buffer
	mw := multipart.NewWriter(&spoof)
	h := make(map[string][]string)
	h["Content-Disposition"] = []string{`form-data; name="file"; filename="spoof.png"`}
	h["Content-Type"] = []string{"image/png"}
	part, err := mw.CreatePart(h)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write([]byte("<html>not a png</html>"))
	_ = mw.Close()
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/attachments", &spoof)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Origin", ts.URL)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var spoofRec AttachmentReceipt
	_ = json.NewDecoder(resp.Body).Decode(&spoofRec)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("spoof upload = %d", resp.StatusCode)
	}
	if strings.HasPrefix(strings.ToLower(spoofRec.Mime), "image/") {
		t.Fatalf("trusted spoofed Content-Type image/png, got %q", spoofRec.Mime)
	}

	// 2. Non-owner uploading > maxAttachmentFiles must NOT evict the owner's attachment.
	for i := range maxAttachmentFiles + 3 {
		body := fmt.Sprintf("--b\r\nContent-Disposition: form-data; name=\"file\"; filename=\"m-%d.txt\"\r\n\r\nhi-%d\r\n--b--\r\n", i, i)
		rec := s.record(http.MethodPost, "/api/attachments", memberToken, body, "multipart/form-data; boundary=b")
		if rec.Code != http.StatusCreated {
			t.Fatalf("member upload %d = %d %s", i, rec.Code, rec.Body.String())
		}
	}
	ex := srv.ensureSkinExtras()
	ex.mu.Lock()
	_, ownerStillPresent := ex.attachments[spoofRec.ID]
	ownerCount := len(ex.attachBuckets["owner"])
	ex.mu.Unlock()
	if !ownerStillPresent || ownerCount != 1 {
		t.Fatalf("non-owner uploads evicted owner attachment: present=%v ownerCount=%d", ownerStillPresent, ownerCount)
	}
}

func TestChatShellWindowsCmdLinePreservesNestedQuotes(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "simple echo",
			in:   `echo hello`,
			want: `cmd.exe /D /S /C "echo hello"`,
		},
		{
			name: "nested double quotes",
			in:   `echo "hello world" && dir "C:\Program Files"`,
			want: `cmd.exe /D /S /C "echo "hello world" && dir "C:\Program Files""`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := formatWindowsChatShellCmdLine(tc.in)
			if got != tc.want {
				t.Fatalf("formatWindowsChatShellCmdLine(%q) = %q, want %q", tc.in, got, tc.want)
			}
			if strings.Contains(got, `\"`) {
				t.Fatalf("formatWindowsChatShellCmdLine must not escape nested quotes: %q", got)
			}
		})
	}
}
