// SPDX-License-Identifier: MIT

package server

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/git"
)

func getGit[T any](t *testing.T, srv *Server, route string, query url.Values, status int) T {
	t.Helper()
	rec := doGitJSONRequest(t, srv, http.MethodGet, "/api/workspace/git/"+route+"?"+query.Encode(), nil)
	if rec.Code != status {
		t.Fatalf("%s: %d %s", route, rec.Code, rec.Body)
	}
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// The Changes pane's reads: the stack with its stamp, a range's files and one file's patch, of a folder in a repository.
func TestWorkspaceGitReview(t *testing.T) {
	dir, srv := initTestGitRepo(t)
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	at := url.Values{"cwd": {sub}}
	review := getGit[gitReview](t, srv, "stack", at, http.StatusOK)
	if review.Kind != "repository" || review.Stamp == "" || len(review.Stack.Revisions) != 1 || review.Stack.Revisions[0].Revision != git.Working {
		t.Fatalf("stack: %+v", review)
	}
	if again := getGit[gitReview](t, srv, "stamp", at, http.StatusOK); again.Stamp != review.Stamp {
		t.Errorf("stamp changed with nothing: %s, %s", again.Stamp, review.Stamp)
	}
	span := url.Values{"cwd": {sub}, "from": {git.Working}, "to": {git.Working}}
	changed := getGit[git.ChangedFiles](t, srv, "files", span, http.StatusOK)
	if len(changed.Files) != 1 || changed.Files[0].Path != "sub/a.txt" || changed.Files[0].Additions != 1 {
		t.Fatalf("files: %+v", changed)
	}
	span.Set("path", "sub/a.txt")
	if patch := getGit[git.FilePatch](t, srv, "patch", span, http.StatusOK); !strings.Contains(patch.Text, "\n+one\n") {
		t.Errorf("patch: %+v", patch)
	}
	for _, path := range []string{"../outside.txt", ".git/config"} {
		span.Set("path", path)
		rec := doGitJSONRequest(t, srv, http.MethodGet, "/api/workspace/git/patch?"+span.Encode(), nil)
		if strings.Contains(rec.Body.String(), "@@") {
			t.Errorf("patch of %s: %s", path, rec.Body)
		}
	}
	span.Set("from", "--output=x")
	refused := getGit[map[string]any](t, srv, "files", span, http.StatusBadRequest)
	if text, _ := refused["error"].(string); !strings.Contains(text, "isn't part of the repository's revisions") {
		t.Errorf("refusal: %v", refused)
	}
	// A repository made later shows at the next stamp.
	plain := t.TempDir()
	srv.SetCWD(plain)
	none := url.Values{"cwd": {plain}}
	if got := getGit[gitReview](t, srv, "stack", none, http.StatusOK); got.Kind != "none" || got.Stamp != "" || got.CWD == "" {
		t.Errorf("no repository: %+v", got)
	}
	if out, err := exec.Command("git", "-C", plain, "init").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	if got := getGit[gitReview](t, srv, "stamp", none, http.StatusOK); got.Kind != "repository" || got.Stamp == "" {
		t.Errorf("after git init: %+v", got)
	}
}
