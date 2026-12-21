package files

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/mentions"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
)

func TestSpotRouteAndFullPath(t *testing.T) {
	const m1 = base.ThingId("m1")
	spot := &FilesSpot{Machine: m1, Path: "/home/anna/webshop"}
	segs := FormatFilesRoute(spot)
	if !slices.Equal(segs, []string{"m1", "home", "anna", "webshop"}) {
		t.Fatalf("FormatFilesRoute = %v", segs)
	}
	parsed, ok := ParseFilesRoute(segs)
	if !ok || parsed == nil || parsed.Machine != m1 || parsed.Path != "/home/anna/webshop" {
		t.Fatalf("ParseFilesRoute = (%+v, %v)", parsed, ok)
	}
	if rootSpot, ok := ParseFilesRoute([]string{"m1"}); !ok || rootSpot == nil || rootSpot.Path != "/" {
		t.Fatalf("ParseFilesRoute([m1]) = (%+v, %v)", rootSpot, ok)
	}
	if emptySpot, ok := ParseFilesRoute(nil); !ok || emptySpot != nil {
		t.Fatalf("ParseFilesRoute(nil) = (%+v, %v)", emptySpot, ok)
	}
	for _, bad := range [][]string{{"m1", ".."}, {"m1", ""}, {""}} {
		if _, ok := ParseFilesRoute(bad); ok {
			t.Fatalf("expected ParseFilesRoute(%v) to fail", bad)
		}
	}

	// FullPath (spot.test.ts:31).
	strPtr := func(s string) *string { return &s }
	if got, ok := FullPath("/etc/hosts", nil); !ok || got != "/etc/hosts" {
		t.Fatalf("FullPath(/etc/hosts) = (%q, %v)", got, ok)
	}
	if got, ok := FullPath("src/app.ts", strPtr("/home/anna/webshop")); !ok || got != "/home/anna/webshop/src/app.ts" {
		t.Fatalf("FullPath relative = (%q, %v)", got, ok)
	}
	if got, ok := FullPath("../x/./y", strPtr("/home/anna")); !ok || got != "/home/x/y" {
		t.Fatalf("FullPath dotdot = (%q, %v)", got, ok)
	}
	if got, ok := FullPath("@src/app.ts", strPtr("/home/anna/webshop")); !ok || got != "/home/anna/webshop/src/app.ts" {
		t.Fatalf("FullPath @ = (%q, %v)", got, ok)
	}
	if got, ok := FullPath("my\u00A0notes.md", strPtr("/home/anna")); !ok || got != "/home/anna/my notes.md" {
		t.Fatalf("FullPath nbsp = (%q, %v)", got, ok)
	}
	if got, ok := FullPath("file:///etc/my%20hosts", nil); !ok || got != "/etc/my hosts" {
		t.Fatalf("FullPath file:// = (%q, %v)", got, ok)
	}
	if _, ok := FullPath("src/app.ts", nil); ok {
		t.Fatalf("expected FullPath relative without folder to fail")
	}
	if _, ok := FullPath("~/notes.md", strPtr("/home/anna")); ok {
		t.Fatalf("expected FullPath ~/ to fail")
	}
}

func TestFileOpenAndLabels(t *testing.T) {
	const m1 = base.ThingId("machine-1")

	openFile := FileOpenAt(FileSubject{Machine: m1, Path: "/home/anna/deploy.md"}, "deploy.md")
	if openFile.Kind != "side" || openFile.Pane != FilePaneID {
		t.Fatalf("openFile = %+v", openFile)
	}
	openDir := FileOpenAt(FileSubject{Machine: m1, Path: "/home/anna/notes"}, "~/notes/")
	if openDir.Kind != "side" || openDir.Pane != FilesPaneID {
		t.Fatalf("openDir = %+v", openDir)
	}

	// FileSubject validation (file-open.test.ts:57).
	for _, badPath := range []string{"/a/../b", "/a/./b", "/a//b", "/a/", "a/b", "/.."} {
		if err := ValidateFileSubject(delta.JsonObjectOf("machine", "machine-1", "path", badPath)); err == nil {
			t.Fatalf("expected path %q to be rejected", badPath)
		}
	}
	for _, badMachine := range []string{"..", ".", "m/1", "m?x", "m#x", "m%2F", "a b"} {
		if err := ValidateFileSubject(delta.JsonObjectOf("machine", badMachine, "path", "/a")); err == nil {
			t.Fatalf("expected machine %q to be rejected", badMachine)
		}
	}
	for _, goodPath := range []string{"/", "/a", "/a/b.txt", "/a/.env", "/a/..b"} {
		if err := ValidateFileSubject(delta.JsonObjectOf("machine", "machine-1", "path", goodPath)); err != nil {
			t.Fatalf("expected path %q to pass, got %v", goodPath, err)
		}
	}

	if got := FilePath("/a/b/", "c/d.txt"); got != "/a/b/c/d.txt" {
		t.Fatalf("FilePath = %q", got)
	}
	if got := FilePath("/", "c.txt"); got != "/c.txt" {
		t.Fatalf("FilePath root = %q", got)
	}

	for _, q := range []string{"/", "/us", "~/", "~/Dev", "../", "src/ap", "a/"} {
		if !IsPathQuery(q) {
			t.Fatalf("expected IsPathQuery(%q) = true", q)
		}
	}
	for _, q := range []string{"", "app", "~", "..", "dev.md"} {
		if IsPathQuery(q) {
			t.Fatalf("expected IsPathQuery(%q) = false", q)
		}
	}

	home := "/home/anna"
	start := "/home/anna/webshop"
	if got := PathStep("/", home, start); got != (PathStepResult{Folder: "/", Prefix: "", Typed: "/"}) {
		t.Fatalf("PathStep(/) = %+v", got)
	}
	if got := PathStep("/usr/lo", home, start); got != (PathStepResult{Folder: "/usr", Prefix: "lo", Typed: "/usr/"}) {
		t.Fatalf("PathStep(/usr/lo) = %+v", got)
	}
	if got := PathStep("~/Dev", home, start); got != (PathStepResult{Folder: home, Prefix: "Dev", Typed: "~/"}) {
		t.Fatalf("PathStep(~/Dev) = %+v", got)
	}
	if got := PathStep("../", home, start); got != (PathStepResult{Folder: home, Prefix: "", Typed: "../"}) {
		t.Fatalf("PathStep(../) = %+v", got)
	}
	if got := PathStep("src/ap", home, start); got != (PathStepResult{Folder: start + "/src", Prefix: "ap", Typed: "src/"}) {
		t.Fatalf("PathStep(src/ap) = %+v", got)
	}
	if got := PathStep("../../../../x", home, start); got != (PathStepResult{Folder: "/", Prefix: "x", Typed: "../../../../"}) {
		t.Fatalf("PathStep(../../../../x) = %+v", got)
	}

	// PathLabel & StepLabel (file-open.test.ts:91).
	if got := PathLabel("/home/anna/webshop/src/app.ts", &start, &home); got != "src/app.ts" {
		t.Fatalf("PathLabel relative = %q", got)
	}
	if got := PathLabel("/home/anna/webshop", &start, &home); got != "~/webshop" {
		t.Fatalf("PathLabel working itself = %q", got)
	}
	if got := PathLabel("/home/anna/notes.md", &start, &home); got != "~/notes.md" {
		t.Fatalf("PathLabel home = %q", got)
	}
	if got := PathLabel("/home/anna", &start, &home); got != "~" {
		t.Fatalf("PathLabel home itself = %q", got)
	}
	if got := PathLabel("/etc/hosts", &start, &home); got != "/etc/hosts" {
		t.Fatalf("PathLabel outside = %q", got)
	}
	root := "/"
	if got := PathLabel("/etc/hosts", nil, &root); got != "/etc/hosts" {
		t.Fatalf("PathLabel home=/ = %q", got)
	}
	if got := StepLabel("/home/anna", "/home/", start, home); got != "/home/anna" {
		t.Fatalf("StepLabel /home/ = %q", got)
	}
	if got := StepLabel("/home/anna/notes.md", "~/", start, home); got != "~/notes.md" {
		t.Fatalf("StepLabel ~/ = %q", got)
	}
	if got := StepLabel("/home/anna/webshop/src", "/home/anna/webshop/", start, home); got != "src" {
		t.Fatalf("StepLabel inside start = %q", got)
	}

	// FolderScope & FileKey (file-open.test.ts:121).
	where := mentions.MentionWhere{Workspace: "w1"}
	sc := FolderScope(FileSubject{Machine: m1, Path: "/work/notes"}, "~/notes/", where)
	if sc == nil || sc.Workspace != "w1" || sc.Location == nil || sc.Location.Folder != "/work/notes" {
		t.Fatalf("FolderScope = %+v", sc)
	}
	if sc2 := FolderScope(FileSubject{Machine: m1, Path: "/work/a.md"}, "a.md", where); sc2 != nil {
		t.Fatalf("expected nil FolderScope for file, got %+v", sc2)
	}
	if FileKey(FileSubject{Machine: "m1", Path: "/a"}) == FileKey(FileSubject{Machine: "m2", Path: "/a"}) {
		t.Fatalf("expected distinct FileKey across machines")
	}

	// Joined (places.test.ts).
	if Joined("/", "a") != "/a" || Joined("/b", "a") != "/b/a" {
		t.Fatalf("Joined failed")
	}
}

type stubInfoClient struct {
	existing map[string]bool
	homes    int
	failNext bool
	asked    []string
}

func (s *stubInfoClient) Home(_ context.Context) (string, error) {
	s.homes++
	return "/home/anna", nil
}

func (s *stubInfoClient) Info(_ context.Context, path string) (FileEntry, error) {
	s.asked = append(s.asked, path)
	if s.failNext {
		s.failNext = false
		return FileEntry{}, errors.New("the link went down")
	}
	if !s.existing[path] {
		return FileEntry{}, data.Invalid(data.ReasonArgs, "files: "+path+" not found", nil)
	}
	return FileEntry{Name: path, Path: path, Kind: KindFile, Size: 1}, nil
}

func TestFilePathRead(t *testing.T) {
	ctx := context.Background()
	work := "/work"
	held := &stubInfoClient{
		existing: map[string]bool{
			"/work/src/app.ts":    true,
			"/home/anna/notes.md": true,
			"/home/anna/a.md":     true,
			"/home/anna/b.md":     true,
			"/tmp/x.txt":          true,
		},
	}
	read := FilePathRead(held, "machine-1", &work)
	if s, err := read(ctx, "src/app.ts"); err != nil || s == nil || s.Path != "/work/src/app.ts" {
		t.Fatalf("relative read = (%+v, %v)", s, err)
	}
	if s, err := read(ctx, "~/notes.md"); err != nil || s == nil || s.Path != "/home/anna/notes.md" {
		t.Fatalf("home read = (%+v, %v)", s, err)
	}
	if s, err := read(ctx, "/tmp/./x.txt"); err != nil || s == nil || s.Path != "/tmp/x.txt" {
		t.Fatalf("abs read = (%+v, %v)", s, err)
	}
	if s, err := read(ctx, "console.log"); err != nil || s != nil {
		t.Fatalf("missing file should return (nil, nil), got (%+v, %v)", s, err)
	}
	if _, err := read(ctx, "~/a.md"); err != nil {
		t.Fatal(err)
	}
	if _, err := read(ctx, "~/b.md"); err != nil {
		t.Fatal(err)
	}
	if held.homes != 1 {
		t.Fatalf("expected home fetched once, got %d", held.homes)
	}

	// Invalid subject paths never hit Info.
	before := len(held.asked)
	if s, err := read(ctx, "~anna/x"); err != nil || s != nil {
		t.Fatalf("~anna/x = (%+v, %v)", s, err)
	}
	if s, err := read(ctx, "/"+strings.Repeat("a", 5000)); err != nil || s != nil {
		t.Fatalf("oversized path = (%+v, %v)", s, err)
	}
	if len(held.asked) != before {
		t.Fatalf("expected invalid paths not to query Info")
	}

	// Non-invalid failure propagates and retries cleanly.
	heldFail := &stubInfoClient{existing: map[string]bool{"/work/a.ts": true}, failNext: true}
	readFail := FilePathRead(heldFail, "machine-1", &work)
	if _, err := readFail(ctx, "a.ts"); err == nil {
		t.Fatalf("expected transient error to propagate")
	}
	if s, err := readFail(ctx, "a.ts"); err != nil || s == nil || s.Path != "/work/a.ts" {
		t.Fatalf("retry after failure = (%+v, %v)", s, err)
	}
}
