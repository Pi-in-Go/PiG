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
