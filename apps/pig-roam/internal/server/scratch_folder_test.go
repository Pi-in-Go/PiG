// SPDX-License-Identifier: MIT

package server

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
)

// Upstream start-location.ts: a session with no project starts in an empty folder of its own.
func TestChatWithoutAProjectGetsItsOwnEmptyFolder(t *testing.T) {
	ts, rt, workDir := startM3TestServer(t, "scratch", true)
	client := ts.Client()
	call := func(method, path string, body any, want int, into any) {
		t.Helper()
		resp, raw := doJSONRequest(t, client, method, ts.URL+path, body)
		if resp.StatusCode != want {
			t.Fatalf("%s %s = %d, want %d: %s", method, path, resp.StatusCode, want, raw)
		}
		if into != nil {
			if err := json.Unmarshal(raw, into); err != nil {
				t.Fatal(err)
			}
		}
	}
	type made struct {
		Conversation runtime.DurableConversationSummary `json:"conversation"`
	}
	var first, second, plain made
	call(http.MethodPost, "/api/durable/conversations", map[string]any{"title": "a", "scratch": true}, http.StatusCreated, &first)
	call(http.MethodPost, "/api/durable/conversations", map[string]any{"title": "b", "scratch": true}, http.StatusCreated, &second)
	call(http.MethodPost, "/api/durable/conversations", map[string]any{"title": "c", "cwd": workDir}, http.StatusCreated, &plain)
	folder := first.Conversation.CWD
	if folder == second.Conversation.CWD || !first.Conversation.Scratch || !second.Conversation.Scratch || plain.Conversation.Scratch {
		t.Fatalf("folders: %+v %+v %+v", first, second, plain)
	}
	if entries, err := os.ReadDir(folder); err != nil || len(entries) != 0 {
		t.Fatalf("folder %s: %v, %v", folder, entries, err)
	}

	// The chat's files, and a terminal in it, are read where it works.
	if err := os.WriteFile(filepath.Join(folder, "note.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	var files struct {
		CWD string `json:"cwd"`
	}
	call(http.MethodGet, "/api/workspace/files?cwd="+url.QueryEscape(folder), nil, http.StatusOK, &files)
	if files.CWD != folder {
		t.Errorf("files are read in %q, want %q", files.CWD, folder)
	}
	srv := &Server{cfg: Config{Runtime: rt, CWD: workDir}, activeCWD: workDir}
	if got, err := srv.resolveTerminalCWD(folder); err != nil || got != folder {
		t.Errorf("terminal folder = %q, %v", got, err)
	}
	// The root that holds them all, and a way out of one, stay closed.
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(folder, "out")); err != nil {
		t.Skip("no symlinks here")
	}
	for _, dir := range []string{rt.ScratchRoot(), rt.DataDir(), filepath.Join(folder, ".."), filepath.Join(folder, "out")} {
		if got, ok := srv.resolveStrictRequestCWD(dir); ok {
			t.Errorf("%s opened as %s", dir, got)
		}
		if got, err := srv.resolveTerminalCWD(dir); err == nil {
			t.Errorf("terminal opened in %s", got)
		}
	}
}
