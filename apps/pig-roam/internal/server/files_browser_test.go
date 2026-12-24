// SPDX-License-Identifier: MIT
package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/files"
)

func TestWorkspaceFilesBrowserAndPage(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{".git", "src/nested"} {
		if err := os.MkdirAll(filepath.Join(dir, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for i := range files.FilesPageSize {
		write(fmt.Sprintf("src/%03d.txt", i), "ok")
	}
	write("src/nested/a b.html", `<head><title>skip</title></head><h1 id="ignore">Read &amp; learn</h1><p>See <a href="/skip">more</a>.</p><script>skip()</script><img src="/skip"><div hidden>skip</div><svg><text>skip</text></svg>`)
	write("src/nested/bad.htm", "binary\x00")
	write("src/nested/big.html", strings.Repeat("x", int(files.FilesTextMax)+1))
	write("src/nested/deep.html", strings.Repeat("<div>", 70))
	write(".git/hidden.html", "hidden")
	linkErr := os.Symlink(".git", filepath.Join(dir, "private"))
	srv, err := New(Config{Host: "127.0.0.1", AllowRemote: true, CWD: dir})
	if err != nil {
		t.Fatal(err)
	}
	h := srv.Handler()
	get := func(target string, status int, value any) {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/files/"+target, nil))
		if rec.Code != status {
			t.Fatalf("%s: got %d, want %d", target, rec.Code, status)
		}
		if value != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), value); err != nil {
				t.Fatal(err)
			}
		}
	}
	var top, first, last files.FilesPage
	get("entries", 200, &top)
	if len(top.Entries) != 1 || top.Entries[0].Path != "src" || top.Entries[0].Kind != files.KindDirectory {
		t.Fatalf("unexpected root entries: %+v", top)
	}
	get("entries?dir=src", 200, &first)
	if len(first.Entries) != files.FilesPageSize || first.Entries[0].Path != "src/nested" || first.Next == nil || first.Next.Folder {
		t.Fatalf("unexpected first folder page: length %d, cursor %+v", len(first.Entries), first.Next)
	}
	get("entries?dir=src&after="+url.QueryEscape(first.Next.Name)+"&folder=false", 200, &last)
	if last.Next != nil || len(last.Entries) != 1 || last.Entries[0].Path != fmt.Sprintf("src/%03d.txt", files.FilesPageSize-1) {
		t.Fatalf("unexpected continuation: %+v", last)
	}
	var info files.FileEntry
	get("info?path=src/000.txt", 200, &info)
	if info.Size != 2 || info.Kind != files.KindFile || info.Path != "src/000.txt" {
		t.Fatalf("unexpected stat: %+v", info)
	}
	get("info?path=src/nested", 200, &info)
	if info.Kind != files.KindDirectory {
		t.Fatalf("not a directory: %+v", info)
	}
	var page pagePart
	get("page?path=src/nested/a+b.html", 200, &page)
	if len(page.Children) != 2 || page.Children[0].Tag != "h1" || page.Children[0].Children[0].Text != "Read & learn" || page.Children[1].Children[1].Text != "more" {
		t.Fatalf("unexpected reading view: %+v", page)
	}
	get("entries?dir=src&after=../name&folder=true", 400, nil)
	get("entries?dir=..", 403, nil)
	get("info?path=.git/hidden.html", 403, nil)
	get("info?path=absent.pdf", 404, nil)
	get("page?path=src/000.txt", 415, nil)
	get("page?path=src/nested/bad.htm", 415, nil)
	get("page?path=src/nested/big.html", 413, nil)
	get("page?path=src/nested/deep.html", 413, nil)
	if linkErr == nil {
		get("entries?dir=private", 403, nil)
		get("page?path=private/hidden.html", 403, nil)
	}
}

// The Files path offers the folders above a chat's folder that the server opens, and no other: the outermost one is
// `top`, and the folder above it answers no listing.
func TestFilesTopIsTheOutermostFolderThatOpens(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(home, "code", "project")
	chat := filepath.Join(project, "apps", "web")
	if err := os.MkdirAll(chat, 0o755); err != nil {
		t.Fatal(err)
	}
	srv, err := New(Config{Host: "127.0.0.1", AllowRemote: true, CWD: project, HomeDir: home})
	if err != nil {
		t.Fatal(err)
	}
	h := srv.Handler()
	get := func(route, cwd string, value any) int {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/files/"+route+"?cwd="+url.QueryEscape(cwd), nil))
		if value != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), value); err != nil {
				t.Fatalf("%s %s: %d %s", route, cwd, rec.Code, rec.Body)
			}
		}
		return rec.Code
	}
	var got struct{ Folder, Top, Home string }
	if code := get("top", chat, &got); code != 200 {
		t.Fatalf("top: %d", code)
	}
	if got.Folder != filepath.ToSlash(chat) || got.Top != filepath.ToSlash(project) || got.Home != filepath.ToSlash(home) {
		t.Fatalf("got %+v", got)
	}
	if code := get("entries", got.Top, nil); code != 200 {
		t.Fatalf("the top folder: %d", code)
	}
	above := filepath.Dir(project)
	for _, route := range []string{"entries", "top"} {
		if code := get(route, above, nil); code != http.StatusForbidden {
			t.Fatalf("%s of a folder above the top: %d", route, code)
		}
	}
}

// Text is shown whole up to FilesTextMax; only a longer file is cut, and says so.
func TestWorkspaceFileIsWholeUpToTheTextLimit(t *testing.T) {
	dir := t.TempDir()
	srv, err := New(Config{Host: "127.0.0.1", AllowRemote: true, CWD: dir})
	if err != nil {
		t.Fatal(err)
	}
	for _, size := range []int{int(files.FilesTextMax), int(files.FilesTextMax) + 1} {
		if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte(strings.Repeat("x", size)), 0o600); err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/workspace/file?path=a.txt", nil))
		var got struct {
			Content   string `json:"content"`
			Truncated bool   `json:"truncated"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if len(got.Content) != int(files.FilesTextMax) || got.Truncated != (size > int(files.FilesTextMax)) {
			t.Errorf("%d bytes: %d shown, cut %v", size, len(got.Content), got.Truncated)
		}
	}
}
