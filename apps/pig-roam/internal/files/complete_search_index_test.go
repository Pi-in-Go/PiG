package files

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	goruntime "runtime"
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/durable/env"
	envnode "github.com/Pi-in-Go/PiG/durable/env/node"
)

func TestCompleteInRealEnv(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"Development", "Documents", "kind-data", ".github", "src"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"Dev.txt", "notes.md", "index.ts", ".env", "README.md", "a.env"} {
		if err := os.WriteFile(filepath.Join(dir, f), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	e := envnode.NewNodeExecutionEnv(envnode.NodeExecutionEnvOptions{Cwd: dir})
	host := MachineHost{Env: e, Home: dir, Platform: "posix"}
	ctx := context.Background()

	// Prefix match: folders first among equal scores (complete.test.ts:44).
	dev, err := CompleteIn(ctx, host, dir, "Dev")
	if err != nil {
		t.Fatal(err)
	}
	if len(dev.Entries) != 2 || dev.Entries[0].Name != "Development" || dev.Entries[0].Kind != "directory" || dev.Entries[1].Name != "Dev.txt" {
		t.Fatalf("dev complete = %+v", dev.Entries)
	}

	// Higher score file beats lower score directory (complete.test.ts:62).
	ind, err := CompleteIn(ctx, host, dir, "ind")
	if err != nil {
		t.Fatal(err)
	}
	if len(ind.Entries) < 2 || ind.Entries[0].Name != "index.ts" || ind.Entries[1].Name != "kind-data" {
		t.Fatalf("ind complete = %+v", ind.Entries)
	}

	// Dotted names last unless query is dotted (complete.test.ts:115).
	all, err := CompleteIn(ctx, host, dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(all.Entries) < 4 {
		t.Fatalf("expected all entries, got %+v", all.Entries)
	}
	lastTwo := []string{all.Entries[len(all.Entries)-2].Name, all.Entries[len(all.Entries)-1].Name}
	if lastTwo[0] != ".github" || lastTwo[1] != ".env" {
		t.Fatalf("expected dotted last (.github, .env), got %v", lastTwo)
	}
	dotQuery, err := CompleteIn(ctx, host, dir, ".e")
	if err != nil {
		t.Fatal(err)
	}
	if len(dotQuery.Entries) < 1 || dotQuery.Entries[0].Name != ".env" {
		t.Fatalf("dotted query .e = %+v", dotQuery.Entries)
	}

	// Symlinks: folder link offered as directory, file link as file, dangling omitted (complete.test.ts:137).
	if goruntime.GOOS != "windows" {
		if err := os.Symlink(filepath.Join(dir, "src"), filepath.Join(dir, "linked-folder")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(dir, "README.md"), filepath.Join(dir, "linked-file")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(dir, "missing"), filepath.Join(dir, "dangling")); err != nil {
			t.Fatal(err)
		}
		res, err := CompleteIn(ctx, host, dir, "")
		if err != nil {
			t.Fatal(err)
		}
		var sawDir, sawFile, sawDangling bool
		for _, item := range res.Entries {
			switch item.Name {
			case "linked-folder":
				sawDir = item.Kind == "directory"
			case "linked-file":
				sawFile = item.Kind == "file"
			case "dangling":
				sawDangling = true
			}
		}
		if !sawDir || !sawFile || sawDangling {
			t.Fatalf("symlink resolution mismatch: dir=%v file=%v dangling=%v", sawDir, sawFile, sawDangling)
		}
	}
}

func TestSearchFilesRealAndBounds(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{
		"src/deploy.ts",
		"docs/deploy.md",
		"deploy",
		"src/other.ts",
		"node_modules/deploy.js",
		".env",
		".config/env.ts",
		"src/.env.local",
		"src/environment.ts",
		"docs/setup-env.md",
		"docs/e-n-v.md",
	} {
		full := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, "deploys"), 0o755); err != nil {
		t.Fatal(err)
	}

	e := envnode.NewNodeExecutionEnv(envnode.NodeExecutionEnvOptions{Cwd: dir})
	host := MachineHost{Env: e, Home: dir, Platform: "posix"}
	ctx := context.Background()

	found, err := SearchFiles(ctx, host, dir, "deploy")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range found.Files {
		got = append(got, f.Kind+":"+f.Path)
	}
	want := []string{"file:deploy", "directory:deploys", "file:docs/deploy.md", "file:src/deploy.ts"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("search deploy = %v, want %v", got, want)
	}

	// Dotted paths last unless query is dotted (search.test.ts:65).
	envFound, err := SearchFiles(ctx, host, dir, "env")
	if err != nil {
		t.Fatal(err)
	}
	if len(envFound.Files) < 6 {
		t.Fatalf("expected 6 env matches, got %+v", envFound.Files)
	}
	if envFound.Files[0].Path != "docs/setup-env.md" || !Dotted(envFound.Files[len(envFound.Files)-1].Path) {
		t.Fatalf("unexpected dotted ordering: %+v", envFound.Files)
	}
	dotEnvFound, err := SearchFiles(ctx, host, dir, ".env")
	if err != nil {
		t.Fatal(err)
	}
	if len(dotEnvFound.Files) == 0 || dotEnvFound.Files[0].Path != ".env" {
		t.Fatalf("expected .env first for dotted query, got %+v", dotEnvFound.Files)
	}
}

type stubSkippedWalkEnv struct {
	env.ExecutionEnv
	readCount int
}

func (s *stubSkippedWalkEnv) ListFiles(_ context.Context, _ string, _ *env.ListFilesOptions) (env.FileListing, error) {
	return env.FileListing{}, env.NewFileError(env.FileErrorNotSupported, "no listFiles", "", nil)
}

func (s *stubSkippedWalkEnv) OpenDirReader(_ context.Context, _ string) (env.DirReader, error) {
	return &stubSkippedDirReader{parent: s}, nil
}

type stubSkippedDirReader struct {
	parent *stubSkippedWalkEnv
}

func (r *stubSkippedDirReader) Next(_ context.Context, maxEntries int) (env.DirPage, error) {
	entries := make([]env.FileInfo, maxEntries)
	for i := range entries {
		entries[i] = env.FileInfo{Name: "node_modules", Path: "/node_modules", Kind: env.FileKindDirectory}
	}
	r.parent.readCount += len(entries)
	return env.DirPage{Entries: entries, Done: false}, nil
}

func (r *stubSkippedDirReader) Close(context.Context) error { return nil }

func TestSearchWalkCountsSkippedTowardsBound(t *testing.T) {
	baseEnv := envnode.NewNodeExecutionEnv(envnode.NodeExecutionEnvOptions{Cwd: "/"})
	stub := &stubSkippedWalkEnv{ExecutionEnv: baseEnv}
	found, err := SearchFiles(context.Background(), MachineHost{Env: stub}, "/", "x")
	if err != nil {
		t.Fatal(err)
	}
	if !found.Partial || stub.readCount > SearchBoundsEntries {
		t.Fatalf("expected partial=true and readCount<=%d, got partial=%v readCount=%d", SearchBoundsEntries, found.Partial, stub.readCount)
	}
}

type stubDaemonSearch struct {
	mu      sync.Mutex
	matches []DaemonFileMatch
	closed  int
}

func (s *stubDaemonSearch) Query(_ context.Context, _ string, _ int) (DaemonSearchResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := make([]DaemonFileMatch, len(s.matches))
	copy(cp, s.matches)
	return DaemonSearchResult{Matches: cp, Complete: true}, nil
}

func (s *stubDaemonSearch) Close(context.Context) error {
	s.mu.Lock()
	s.closed++
	s.mu.Unlock()
	return nil
}

type stubSearchOpener struct {
	mu      sync.Mutex
	opened  []string
	handles []*stubDaemonSearch
	matches map[string][]DaemonFileMatch
}

func (o *stubSearchOpener) OpenFileSearch(_ context.Context, folder string, _ []string) (DaemonFileSearch, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.opened = append(o.opened, folder)
	h := &stubDaemonSearch{matches: o.matches[folder]}
	o.handles = append(o.handles, h)
	return h, nil
}

func TestFileIndexLifecycle(t *testing.T) {
	idx := NewFileIndex()
	defer idx.Close()

	opener := &stubSearchOpener{
		matches: map[string][]DaemonFileMatch{
			"/repo": {
				{Path: ".env"},
				{Path: "src/env.ts"},
				{Path: ".config/env.json"},
				{Path: "docs/environment.md"},
			},
			"/repo/b": {
				{Path: "two.ts"},
			},
		},
	}

	ctx := context.Background()
	res, ok, err := idx.Search(ctx, opener, "/repo", "env")
	if err != nil || !ok {
		t.Fatalf("index search = (%+v, %v, %v)", res, ok, err)
	}
	if len(res.Files) != 4 || !Dotted(res.Files[2].Path) || !Dotted(res.Files[3].Path) {
		t.Fatalf("expected dotted last in index search: %+v", res.Files)
	}
	// Dotted query preserves daemon order.
	dotRes, ok, err := idx.Search(ctx, opener, "/repo", ".env")
	if err != nil || !ok || dotRes.Files[0].Path != ".env" {
		t.Fatalf("dotted query = (%+v, %v, %v)", dotRes, ok, err)
	}
	if len(opener.opened) != 1 {
		t.Fatalf("expected 1 walk reused across same folder searches, got %v", opener.opened)
	}

	// Switching folder opens a new walk and closes old one.
	otherRes, ok, err := idx.Search(ctx, opener, "/repo/b", "two")
	if err != nil || !ok || len(otherRes.Files) != 1 || otherRes.Files[0].Path != "two.ts" {
		t.Fatalf("other folder search = (%+v, %v, %v)", otherRes, ok, err)
	}
	if len(opener.opened) != 2 || opener.handles[0].closed != 1 {
		t.Fatalf("expected old walk closed on folder change: opened=%v closed0=%d", opener.opened, opener.handles[0].closed)
	}

	// Close ends active walk.
	idx.Close()
	if opener.handles[1].closed != 1 {
		t.Fatalf("expected active walk closed on idx.Close(), got %d", opener.handles[1].closed)
	}
	_ = time.Millisecond
}

type stubSourceFiles struct {
	asked    []string
	homeErr  error
	homeVal  string
	searchFn func(folder, query string) (FilesFound, error)
	compFn   func(folder, prefix string) (FilesCompleted, error)
}

func (s *stubSourceFiles) Search(_ context.Context, folder, query string) (FilesFound, error) {
	s.asked = append(s.asked, "search")
	if s.searchFn != nil {
		return s.searchFn(folder, query)
	}
	return FilesFound{Files: []FilesFoundEntry{{Path: "src/app.ts", Kind: "file", Score: 80}}}, nil
}

func (s *stubSourceFiles) Complete(_ context.Context, folder, prefix string) (FilesCompleted, error) {
	s.asked = append(s.asked, "complete")
	if s.compFn != nil {
		return s.compFn(folder, prefix)
	}
	return FilesCompleted{}, nil
}

func TestFileSource(t *testing.T) {
	ctx := context.Background()
	work := "/work"
	stand := &stubSourceFiles{homeVal: "/home/anna", homeErr: errors.New("the machine is away")}
	home := NewHomeLookup(func(context.Context) (string, error) {
		stand.asked = append(stand.asked, "home")
		if stand.homeErr != nil {
			return "", stand.homeErr
		}
		return stand.homeVal, nil
	})

	search := FileSearch(stand, "machine-1", FileScope{Kind: "base", Working: &work}, home, "Mention this folder")
	items, err := search(ctx, "app")
	if err != nil || len(items) != 1 || items[0].Label != "src/app.ts" {
		t.Fatalf("plain search = (%+v, %v)", items, err)
	}
	if fmt.Sprint(stand.asked) != "[search]" {
		t.Fatalf("expected no home lookup for plain search, got %v", stand.asked)
	}

	// Failed home lookup is not cached and retries next time (file-source.test.ts:59).
	if _, err := search(ctx, "~/"); err == nil {
		t.Fatalf("expected home error")
	}
	stand.homeErr = nil
	items, err = search(ctx, "~/")
	if err != nil || len(items) == 0 || items[len(items)-1].Label != "~/" {
		t.Fatalf("retried ~/ search = (%+v, %v)", items, err)
	}

	// Folder with space has no ContinueWith; plain folder does (file-source.test.ts:113).
	stand.compFn = func(_, _ string) (FilesCompleted, error) {
		return FilesCompleted{
			Entries: []FilesCompletedEntry{
				{Name: "My Notes", Kind: "directory"},
				{Name: "src", Kind: "directory"},
			},
		}, nil
	}
	stepItems, err := search(ctx, "./")
	if err != nil || len(stepItems) != 3 {
		t.Fatalf("./ step = (%+v, %v)", stepItems, err)
	}
	if stepItems[0].ContinueWith != "" || stepItems[1].ContinueWith != "./src/" {
		t.Fatalf("unexpected ContinueWith: %+v", stepItems)
	}

	// notFound refusal returns empty; unreachable error propagates (file-source.test.ts:139).
	stand.compFn = func(_, _ string) (FilesCompleted, error) {
		return FilesCompleted{}, data.Invalid(data.ReasonArgs, "not found", delta.JsonObjectOf("message", delta.JsonObjectOf("namespace", PluginName, "key", string(MsgNotFound))))
	}
	if empty, err := search(ctx, "./missing/"); err != nil || len(empty) != 0 {
		t.Fatalf("notFound step = (%+v, %v)", empty, err)
	}
	stand.compFn = func(_, _ string) (FilesCompleted, error) {
		return FilesCompleted{}, UnreachableError("machine-1", errors.New("offline"))
	}
	if _, err := search(ctx, "./away/"); err == nil {
		t.Fatalf("expected unreachable error to fail search")
	}

	// Other scope ignores path queries and labels from home/full (file-source.test.ts:176).
	otherFolder := "/home/anna/shop"
	otherSearch := FileSearch(stand, "machine-1", FileScope{Kind: "other", Folder: &otherFolder, Hint: "webshop"}, home, "Mention this folder")
	if res, err := otherSearch(ctx, "~/"); err != nil || len(res) != 0 {
		t.Fatalf("other scope path query = (%+v, %v)", res, err)
	}
	otherRes, err := otherSearch(ctx, "app")
	if err != nil || len(otherRes) != 1 || otherRes[0].Label != "~/shop/src/app.ts" || otherRes[0].Hint != "webshop" {
		t.Fatalf("other scope plain = (%+v, %v)", otherRes, err)
	}
}
