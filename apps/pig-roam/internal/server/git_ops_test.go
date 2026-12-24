package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/fleet"
)

func initTestGitRepo(t *testing.T) (string, *Server) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available in PATH")
	}
	repoDir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repoDir}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
	run("init")
	run("config", "user.name", "PiG Roam Test")
	run("config", "user.email", "pig-roam@example.com")
	run("config", "commit.gpgsign", "false")
	run("config", "core.autocrlf", "false")

	srv, err := New(Config{
		Host:    "127.0.0.1",
		Port:    0,
		CWD:     repoDir,
		HomeDir: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	return repoDir, srv
}

func doGitJSONRequest(t *testing.T, srv *Server, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req := newLoopbackRequest(method, target, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	return rec
}

func findStatusFile(files []fleet.GitStatusFile, rel string) (fleet.GitStatusFile, bool) {
	for _, f := range files {
		if f.Path == rel {
			return f, true
		}
	}
	return fleet.GitStatusFile{}, false
}

func TestWorkspaceGitStageUnstageCommitLog(t *testing.T) {
	repoDir, srv := initTestGitRepo(t)

	// Unborn repo log should return empty commits array.
	rec := doGitJSONRequest(t, srv, http.MethodGet, "/api/workspace/git/log", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("unborn git log status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var logResp struct {
		Commits []gitLogCommit `json:"commits"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &logResp); err != nil {
		t.Fatalf("decode unborn log: %v", err)
	}
	if logResp.Commits == nil || len(logResp.Commits) != 0 {
		t.Fatalf("expected empty commits slice for unborn repo, got %#v", logResp.Commits)
	}

	// Create two files.
	if err := os.WriteFile(filepath.Join(repoDir, "a.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, "b.txt"), []byte("world\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Stage a.txt on unborn repo.
	rec = doGitJSONRequest(t, srv, http.MethodPost, "/api/workspace/git/stage", map[string]any{"path": "a.txt"})
	if rec.Code != http.StatusOK {
		t.Fatalf("stage a.txt status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var opResp struct {
		OK     bool                  `json:"ok"`
		Status fleet.GitStatusResult `json:"status"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &opResp); err != nil {
		t.Fatalf("decode stage resp: %v", err)
	}
	if !opResp.OK || !opResp.Status.Dirty {
		t.Fatalf("expected ok=true and dirty=true, got %+v", opResp)
	}
	fa, ok := findStatusFile(opResp.Status.Files, "a.txt")
	if !ok || !fa.Staged {
		t.Fatalf("expected a.txt staged, got %+v", opResp.Status.Files)
	}

	// Unstage a.txt on unborn repo (falls back to git rm --cached).
	rec = doGitJSONRequest(t, srv, http.MethodPost, "/api/workspace/git/unstage", map[string]any{"path": "a.txt"})
	if rec.Code != http.StatusOK {
		t.Fatalf("unstage unborn a.txt status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &opResp); err != nil {
		t.Fatalf("decode unstage resp: %v", err)
	}
	fa, ok = findStatusFile(opResp.Status.Files, "a.txt")
	if !ok || fa.Staged {
		t.Fatalf("expected a.txt unstaged after unborn unstage, got %+v", opResp.Status.Files)
	}

	// Reject empty commit message.
	rec = doGitJSONRequest(t, srv, http.MethodPost, "/api/workspace/git/commit", map[string]any{"message": "   "})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty commit message, got %d (%s)", rec.Code, rec.Body.String())
	}

	// Commit with stageAll=true.
	rec = doGitJSONRequest(t, srv, http.MethodPost, "/api/workspace/git/commit", map[string]any{
		"message":  "Initial commit\n\nDetailed body",
		"stageAll": true,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("commit stageAll status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var commitResp struct {
		OK      bool                  `json:"ok"`
		Hash    string                `json:"hash"`
		Summary string                `json:"summary"`
		Status  fleet.GitStatusResult `json:"status"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &commitResp); err != nil {
		t.Fatalf("decode commit resp: %v", err)
	}
	if !commitResp.OK || commitResp.Hash == "" || commitResp.Summary != "Initial commit" || commitResp.Status.Dirty {
		t.Fatalf("unexpected commit resp: %+v", commitResp)
	}

	// Modify a.txt, stage all, then unstage all (with HEAD present).
	if err := os.WriteFile(filepath.Join(repoDir, "a.txt"), []byte("hello v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rec = doGitJSONRequest(t, srv, http.MethodPost, "/api/workspace/git/stage", map[string]any{"path": ""})
	if rec.Code != http.StatusOK {
		t.Fatalf("stage all status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &opResp); err != nil {
		t.Fatalf("decode stage all: %v", err)
	}
	fa, ok = findStatusFile(opResp.Status.Files, "a.txt")
	if !ok || !fa.Staged {
		t.Fatalf("expected a.txt staged after stage all, got %+v", opResp.Status.Files)
	}

	rec = doGitJSONRequest(t, srv, http.MethodPost, "/api/workspace/git/unstage", map[string]any{"path": ""})
	if rec.Code != http.StatusOK {
		t.Fatalf("unstage all status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &opResp); err != nil {
		t.Fatalf("decode unstage all: %v", err)
	}
	fa, ok = findStatusFile(opResp.Status.Files, "a.txt")
	if !ok || fa.Staged {
		t.Fatalf("expected a.txt unstaged after unstage all, got %+v", opResp.Status.Files)
	}

	// Stage a.txt and make a second commit.
	rec = doGitJSONRequest(t, srv, http.MethodPost, "/api/workspace/git/stage", map[string]any{"path": "a.txt"})
	if rec.Code != http.StatusOK {
		t.Fatalf("stage a.txt status = %d, body = %s", rec.Code, rec.Body.String())
	}
	rec = doGitJSONRequest(t, srv, http.MethodPost, "/api/workspace/git/commit", map[string]any{
		"message": "Update a.txt",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("second commit status = %d, body = %s", rec.Code, rec.Body.String())
	}

	// Check git log with limit=1 and default limit.
	rec = doGitJSONRequest(t, srv, http.MethodGet, "/api/workspace/git/log?limit=1", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("git log limit=1 status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &logResp); err != nil {
		t.Fatalf("decode log limit=1: %v", err)
	}
	if len(logResp.Commits) != 1 || logResp.Commits[0].Subject != "Update a.txt" || logResp.Commits[0].Author != "PiG Roam Test" || logResp.Commits[0].Hash == "" || logResp.Commits[0].Date == "" {
		t.Fatalf("unexpected log limit=1: %+v", logResp.Commits)
	}

	rec = doGitJSONRequest(t, srv, http.MethodGet, "/api/workspace/git/log", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("git log default status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &logResp); err != nil {
		t.Fatalf("decode log default: %v", err)
	}
	if len(logResp.Commits) != 2 || logResp.Commits[0].Subject != "Update a.txt" || logResp.Commits[1].Subject != "Initial commit" {
		t.Fatalf("unexpected log default: %+v", logResp.Commits)
	}
}

func TestWorkspaceGitDiscardTrackedAndUntracked(t *testing.T) {
	repoDir, srv := initTestGitRepo(t)

	trackedPath := filepath.Join(repoDir, "tracked.txt")
	if err := os.WriteFile(trackedPath, []byte("original\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rec := doGitJSONRequest(t, srv, http.MethodPost, "/api/workspace/git/commit", map[string]any{
		"message":  "Add tracked",
		"stageAll": true,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("initial commit failed: %d %s", rec.Code, rec.Body.String())
	}

	// Modify tracked file and create an untracked file.
	if err := os.WriteFile(trackedPath, []byte("modified\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	untrackedPath := filepath.Join(repoDir, "scratch.txt")
	if err := os.WriteFile(untrackedPath, []byte("temp\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Discard tracked file -> restores original content.
	rec = doGitJSONRequest(t, srv, http.MethodPost, "/api/workspace/git/discard", map[string]any{"path": "tracked.txt"})
	if rec.Code != http.StatusOK {
		t.Fatalf("discard tracked status = %d, body = %s", rec.Code, rec.Body.String())
	}
	got, err := os.ReadFile(trackedPath)
	if err != nil {
		t.Fatalf("read tracked.txt: %v", err)
	}
	if string(got) != "original\n" {
		t.Fatalf("tracked.txt = %q, want %q", string(got), "original\n")
	}

	// Discard untracked file -> removes it.
	rec = doGitJSONRequest(t, srv, http.MethodPost, "/api/workspace/git/discard", map[string]any{"path": "scratch.txt"})
	if rec.Code != http.StatusOK {
		t.Fatalf("discard untracked status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(untrackedPath); !os.IsNotExist(err) {
		t.Fatalf("expected untracked file removed, stat err = %v", err)
	}

	var opResp struct {
		OK     bool                  `json:"ok"`
		Status fleet.GitStatusResult `json:"status"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &opResp); err != nil {
		t.Fatalf("decode discard resp: %v", err)
	}
	if !opResp.OK || opResp.Status.Dirty {
		t.Fatalf("expected clean repo after discards, got %+v", opResp)
	}
}

func TestWorkspaceGitPathTraversalRejected(t *testing.T) {
	repoDir, srv := initTestGitRepo(t)

	// Create a file outside repoDir to ensure discard cannot touch it.
	outsideFile := filepath.Join(filepath.Dir(repoDir), "escape.txt")
	if err := os.WriteFile(outsideFile, []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(outsideFile) })

	badPaths := []string{
		"../escape",
		"../escape.txt",
		"sub/../../escape.txt",
		outsideFile,
		".git/config",
		".git",
	}

	endpoints := []string{
		"/api/workspace/git/stage",
		"/api/workspace/git/unstage",
		"/api/workspace/git/discard",
	}

	for _, ep := range endpoints {
		for _, p := range badPaths {
			rec := doGitJSONRequest(t, srv, http.MethodPost, ep, map[string]any{"path": p})
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("%s with path %q: got status %d (%s), want 400", ep, p, rec.Code, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), `"ok":false`) {
				t.Fatalf("%s with path %q: expected ok:false in body %s", ep, p, rec.Body.String())
			}
		}
	}

	// Empty path must also be rejected on discard.
	rec := doGitJSONRequest(t, srv, http.MethodPost, "/api/workspace/git/discard", map[string]any{"path": ""})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("discard empty path: got %d, want 400", rec.Code)
	}

	// Outside file must still exist intact.
	data, err := os.ReadFile(outsideFile)
	if err != nil || string(data) != "keep\n" {
		t.Fatalf("outside file was modified or removed: err=%v data=%q", err, string(data))
	}
}

func TestWorkspaceGitDiscardDotGitVariantsAndSymlinkRefused(t *testing.T) {
	repoDir, srv := initTestGitRepo(t)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// Nested .git segment and HFS+/NTFS .git variants must be refused (400).
	for _, p := range []string{"sub/.git/config", "sub/.GIT/HEAD", "git~1/config", ".git./config", ".git::$DATA/config"} {
		body, _ := json.Marshal(map[string]any{"path": p})
		req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/workspace/git/discard", bytes.NewReader(body))
		if err != nil {
			t.Fatalf("new req: %v", err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", ts.URL)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("discard %q: %v", p, err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("discard %q: got %d, want 400", p, resp.StatusCode)
		}
	}

	// Symlink pointing to .git must be refused (400) and .git/config must remain intact.
	linkPath := filepath.Join(repoDir, "dotgit-link")
	if err := os.Symlink(filepath.Join(repoDir, ".git"), linkPath); err == nil {
		body, _ := json.Marshal(map[string]any{"path": "dotgit-link/config"})
		req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/workspace/git/discard", bytes.NewReader(body))
		if err != nil {
			t.Fatalf("new symlink req: %v", err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", ts.URL)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("discard symlink: %v", err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("discard dotgit-link/config: got %d, want 400", resp.StatusCode)
		}
		if _, err := os.Stat(filepath.Join(repoDir, ".git", "config")); err != nil {
			t.Fatalf(".git/config damaged: %v", err)
		}
	}

	// Legitimate untracked file discard through running test server still succeeds.
	scratch := filepath.Join(repoDir, "legit-untracked.txt")
	if err := os.WriteFile(scratch, []byte("ok\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{"path": "legit-untracked.txt"})
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/workspace/git/discard", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", ts.URL)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("legit discard: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("legit discard = %d, want 200", resp.StatusCode)
	}
	if _, err := os.Stat(scratch); !os.IsNotExist(err) {
		t.Fatalf("legit-untracked.txt not removed: %v", err)
	}
}
