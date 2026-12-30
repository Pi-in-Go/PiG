// SPDX-License-Identifier: MIT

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
)

func TestCounterexampleCodeColorsTrailingRequest(t *testing.T) {
	const (
		controlBody     = "{\"code\":\"return 1\",\"file\":\"a.go\"}\n"
		secondReqBody   = controlBody + "{\"code\":\"return 2\",\"file\":\"b.go\"}\n"
		minimalShrunk   = controlBody + "0\n"
		oneByteBoundary = controlBody + "\n"
	)

	callColors := func(body string) (int, string) {
		s := &Server{codeColors: make(chan struct{}, 1)}
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/code/colors", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		s.handleCodeColors(w, req)
		return w.Code, w.Body.String()
	}

	// 1. Valid control.
	controlStatus, controlResp := callColors(controlBody)
	if controlStatus != http.StatusOK {
		t.Fatalf("control: status=%d body=%q, want 200", controlStatus, controlResp)
	}
	var controlJSON struct {
		Runs []int `json:"runs"`
	}
	if err := json.Unmarshal([]byte(controlResp), &controlJSON); err != nil || len(controlJSON.Runs) == 0 {
		t.Fatalf("control: unexpected response body=%q err=%v", controlResp, err)
	}

	// 2. Appended second valid request must be refused with 400 and no answer.
	secondStatus, secondResp := callColors(secondReqBody)
	if secondStatus != http.StatusBadRequest {
		t.Errorf("second request: status=%d body=%q, want 400 (control body=%q)", secondStatus, secondResp, controlResp)
	}
	if strings.Contains(secondResp, `"runs"`) {
		t.Errorf("second request leaked answer in body=%q", secondResp)
	}

	// 3. Minimal shrunk counterexample (extra line "0\n") must be refused with 400 and no answer.
	shrunkStatus, shrunkResp := callColors(minimalShrunk)
	if shrunkStatus != http.StatusBadRequest {
		t.Errorf("minimal shrunk: status=%d body=%q, want 400 (control body=%q)", shrunkStatus, shrunkResp, controlResp)
	}
	if strings.Contains(shrunkResp, `"runs"`) {
		t.Errorf("minimal shrunk leaked answer in body=%q", shrunkResp)
	}

	// 4. 1-byte-shorter boundary (deleting '0' from "0\n" leaves "\n", trailing whitespace only)
	// is a valid single JSON request and must match the control response.
	boundaryStatus, boundaryResp := callColors(oneByteBoundary)
	if boundaryStatus != http.StatusOK || boundaryResp != controlResp {
		t.Errorf("1-byte boundary: status=%d body=%q, want 200 with %q", boundaryStatus, boundaryResp, controlResp)
	}
}

func TestCounterexampleGitStageTrailingRequest(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}

	setupRepo := func(t *testing.T) string {
		t.Helper()
		dir := t.TempDir()
		run := func(args ...string) {
			t.Helper()
			cmd := exec.Command("git", args...)
			cmd.Dir = dir
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %v failed: %v (%s)", args, err, out)
			}
		}
		run("init")
		run("config", "user.email", "test@example.com")
		run("config", "user.name", "Test")
		if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hello\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return dir
	}

	stagedFiles := func(t *testing.T, dir string) string {
		t.Helper()
		cmd := exec.Command("git", "diff", "--cached", "--name-only")
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git diff --cached failed: %v (%s)", err, out)
		}
		return strings.TrimSpace(string(out))
	}

	callStage := func(dir, body string) (int, string) {
		s := &Server{cfg: Config{CWD: dir}}
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/workspace/git/stage", bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		s.handleWorkspaceGitStage(w, req)
		return w.Code, w.Body.String()
	}

	const (
		controlBody     = "{\"path\":\"a.txt\"}\n"
		secondReqBody   = controlBody + "{\"path\":\"b.txt\"}\n"
		minimalShrunk   = controlBody + "0\n"
		oneByteBoundary = controlBody + "\n"
	)

	// 1. Valid control stages a.txt and returns 200.
	dirControl := setupRepo(t)
	if code, body := callStage(dirControl, controlBody); code != http.StatusOK || !strings.Contains(body, `"ok":true`) {
		t.Fatalf("control: status=%d body=%q, want 200 ok:true", code, body)
	}
	if staged := stagedFiles(t, dirControl); staged != "a.txt" {
		t.Fatalf("control: staged=%q, want a.txt", staged)
	}

	// 2. Appended second valid request must be refused with 400 and MUST NOT stage a.txt.
	dirSecond := setupRepo(t)
	if code, body := callStage(dirSecond, secondReqBody); code != http.StatusBadRequest || strings.Contains(body, `"ok":true`) {
		t.Errorf("second request: status=%d body=%q, want 400 without ok:true", code, body)
	}
	if staged := stagedFiles(t, dirSecond); staged != "" {
		t.Errorf("second request side-effect: staged=%q, want empty", staged)
	}

	// 3. Minimal shrunk counterexample ("0\n") must be refused with 400 and MUST NOT stage a.txt.
	dirShrunk := setupRepo(t)
	if code, body := callStage(dirShrunk, minimalShrunk); code != http.StatusBadRequest || strings.Contains(body, `"ok":true`) {
		t.Errorf("minimal shrunk: status=%d body=%q, want 400 without ok:true", code, body)
	}
	if staged := stagedFiles(t, dirShrunk); staged != "" {
		t.Errorf("minimal shrunk side-effect: staged=%q, want empty", staged)
	}

	// 4. 1-byte-shorter boundary ("\n") is valid trailing whitespace and stages a.txt.
	dirBoundary := setupRepo(t)
	if code, body := callStage(dirBoundary, oneByteBoundary); code != http.StatusOK || !strings.Contains(body, `"ok":true`) {
		t.Errorf("1-byte boundary: status=%d body=%q, want 200 ok:true", code, body)
	}
	if staged := stagedFiles(t, dirBoundary); staged != "a.txt" {
		t.Errorf("1-byte boundary: staged=%q, want a.txt", staged)
	}
}

func TestCounterexampleDecodeJSONTrailingRequest(t *testing.T) {
	type payload struct {
		Path string `json:"path"`
	}
	run := func(limit int64, body string) (bool, int, string, payload) {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/workspace/folders", strings.NewReader(body))
		var got payload
		ok := decodeJSON(w, req, limit, &got)
		return ok, w.Code, w.Body.String(), got
	}

	const (
		controlBody     = "{\"path\":\"/tmp\"}\n"
		secondReqBody   = controlBody + "{\"path\":\"/etc\"}\n"
		minimalShrunk   = controlBody + "0\n"
		oneByteBoundary = controlBody + "\n"
	)

	if ok, _, _, got := run(64*1024, controlBody); !ok || got.Path != "/tmp" {
		t.Fatalf("control: ok=%v got=%+v", ok, got)
	}
	if ok, code, resp, _ := run(64*1024, secondReqBody); ok || code != http.StatusBadRequest || !strings.Contains(resp, "invalid json request body") {
		t.Fatalf("second request: ok=%v status=%d body=%q, want false/400", ok, code, resp)
	}
	if ok, code, resp, _ := run(64*1024, minimalShrunk); ok || code != http.StatusBadRequest || !strings.Contains(resp, "invalid json request body") {
		t.Fatalf("minimal shrunk: ok=%v status=%d body=%q, want false/400", ok, code, resp)
	}
	if ok, _, _, got := run(64*1024, oneByteBoundary); !ok || got.Path != "/tmp" {
		t.Fatalf("1-byte boundary: ok=%v got=%+v", ok, got)
	}
	if ok, code, resp, _ := run(int64(len(controlBody)), controlBody+"{\"extra\":1}\n"); ok || code != http.StatusRequestEntityTooLarge || !strings.Contains(resp, "request body too large") {
		t.Fatalf("oversized trailing body: ok=%v status=%d body=%q, want false/413", ok, code, resp)
	}
}
