// SPDX-License-Identifier: MIT

// pi: packages/env/src/file-search.ts

package env

// Tests for fuzzy file search client API (packages/env/src/file-search.ts, packages/env/test/file-search.test.ts).

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	durableenv "github.com/Pi-in-Go/PiG/durable/env"
	"github.com/Pi-in-Go/PiG/durable/env/node"
)

func searchConnection(t *testing.T, binary string) *Connection {
	t.Helper()
	conn := NewConnection(ConnectionOptions{Command: []string{binary}})
	t.Cleanup(conn.Close)
	return conn
}

func searchTree(t *testing.T, names ...string) string {
	t.Helper()
	root := t.TempDir()
	for _, name := range names {
		path := filepath.Join(root, filepath.FromSlash(name))
		mustDo(os.MkdirAll(filepath.Dir(path), 0o700))
		mustDo(os.WriteFile(path, nil, 0o600))
	}
	return root
}

// packages/env/test/file-search.test.ts:36. Completion is relative to the query: naming a deferred folder can restart its walk.
func settledSearch(t *testing.T, search durableenv.FileSearch, text string, limit int) durableenv.FileSearchResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	last := 0
	for {
		result, err := search.Query(ctx, text, &durableenv.FileSearchQueryOptions{Limit: &limit})
		if err != nil {
			t.Fatalf("query %q: %v", text, err)
		}
		if result.Scanned < last {
			t.Fatalf("query %q lost entries: %d -> %d", text, last, result.Scanned)
		}
		if result.Complete {
			return result
		}
		last = result.Scanned
	}
}

// Pi: packages/env/test/file-search.test.ts:46-58; packages/durable/src/env/index.ts:254-274,335 (FileSearch.query, close, FileSystem.openFileSearch). Both client paths rank actual files.
func TestOpenFileSearchRemoteAndLocal(t *testing.T) {
	root := searchTree(t, "Development/pi/README.md", "Development/notes.txt", ".cache/x/development.log")
	for _, mode := range []string{"remote", "local"} {
		t.Run(mode, func(t *testing.T) {
			conn := searchConnection(t, daemonBinary(t))
			var fs durableenv.FileSystem
			if mode == "remote" {
				fs = NewRemoteExecutionEnv(RemoteExecutionEnvOptions{Connection: conn, ID: "pi-env:test", Cwd: root})
			} else {
				fs = NewLocalExecutionEnv(LocalExecutionEnvOptions{NodeExecutionEnvOptions: node.NodeExecutionEnvOptions{Cwd: root}, Connection: conn})
			}
			search, err := fs.OpenFileSearch(t.Context(), ".", nil)
			if err != nil {
				t.Fatal(err)
			}
			want := []durableenv.FileSearchMatch{
				{Path: "Development", Dir: true, Marks: []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10}},
				{Path: ".cache/x/development.log", Marks: []int{9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19}},
			}
			result := settledSearch(t, search, "Development", 5)
			if result.Truncated || result.Scanned != 7 || !reflect.DeepEqual(result.Matches, want) {
				t.Fatalf("Development: %+v, want the seven fixture entries and matches %+v", result, want)
			}
			scope := []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11}
			want = []durableenv.FileSearchMatch{{Path: "Development/pi", Dir: true, Marks: scope}, {Path: "Development/notes.txt", Marks: scope}}
			for _, limit := range []int{5, 1} {
				if got := settledSearch(t, search, "Development/", limit); !reflect.DeepEqual(got.Matches, want[:min(limit, len(want))]) {
					t.Fatalf("Development/ limit %d: %+v", limit, got)
				}
			}
			if got := settledSearch(t, search, "", 1); len(got.Matches) != 1 || got.Matches[0].Marks != nil {
				t.Fatalf("unmarked listing: %+v", got)
			}
			cancelled, cancel := context.WithCancel(t.Context())
			cancel()
			if err := search.Close(cancelled); err != nil {
				t.Fatal(err)
			}
			if _, err := search.Query(t.Context(), "x", nil); err == nil {
				t.Fatal("query after close succeeded")
			}
		})
	}
}

// Pi: packages/env/src/file-search.ts:50-90. A search is bound to its session; an old query or close must not be sent to a replacement daemon that reused the handle number.
func TestOpenFileSearchReplacementKeepsItsOwnHandle(t *testing.T) {
	conn := searchConnection(t, daemonBinary(t))
	open := func(name string) durableenv.FileSearch {
		t.Helper()
		fs := NewRemoteExecutionEnv(RemoteExecutionEnvOptions{Connection: conn, ID: "pi-env:test", Cwd: searchTree(t, name)})
		s, err := fs.OpenFileSearch(t.Context(), ".", nil)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	first := open("first")
	if got := settledSearch(t, first, "", 1); len(got.Matches) != 1 || got.Matches[0].Path != "first" {
		t.Fatalf("initial result: %+v", got)
	}
	conn.mu.Lock()
	current := conn.session
	conn.mu.Unlock()
	conn.teardown(current, lost("pi-env connection lost"))
	second := open("second")
	t.Cleanup(func() {
		if err := second.Close(background); err != nil {
			t.Error(err)
		}
	})
	if _, err := first.Query(t.Context(), "", nil); err == nil || err.Error() != "pi-env connection lost" {
		t.Fatalf("stale query: %v", err)
	}
	if err := first.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := settledSearch(t, second, "", 1); len(got.Matches) != 1 || got.Matches[0].Path != "second" {
		t.Fatalf("replacement result: %+v", got)
	}
}

// Pi: packages/durable/src/env/index.ts:254-274,335. The walk skips excluded names and follows deferred directories only on request.
func TestOpenFileSearchOptionsAndSnapshotLifetime(t *testing.T) {
	isolateGitConfiguration(t)
	root := searchTree(t, ".git/HEAD", ".gitignore", "dist/output", "cache.app/file", "node_modules/dep", "ignored.log", "src/index.ts")
	mustDo(os.WriteFile(filepath.Join(root, ".gitignore"), []byte("*.log\n"), 0o600))
	var fs durableenv.ExecutionEnv = NewLocalExecutionEnv(LocalExecutionEnvOptions{NodeExecutionEnvOptions: node.NodeExecutionEnvOptions{Cwd: root}, Connection: searchConnection(t, daemonBinary(t))})
	open := func(options *durableenv.FileSearchOptions) durableenv.FileSearch {
		t.Helper()
		s, err := fs.OpenFileSearch(t.Context(), ".", options)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close(background) })
		return s
	}
	defaults := open(nil)
	if got := settledSearch(t, defaults, "ignored", 5); len(got.Matches) != 0 {
		t.Fatalf("ignored file visible by default: %+v", got)
	}
	search := open(&durableenv.FileSearchOptions{Gitignore: new(false), Exclude: []string{"dist"}, Defer: []string{"node_modules", "*.app"}, MaxEntries: new(1000.0)})
	check := func(query string, paths ...string) {
		t.Helper()
		result := settledSearch(t, search, query, 10)
		var got []string
		for _, match := range result.Matches {
			got = append(got, match.Path)
		}
		if result.Truncated || !slices.Equal(got, paths) {
			t.Fatalf("%q: %+v, want %v", query, result, paths)
		}
	}
	check("ignored", "ignored.log")
	check("output")
	check("dep")
	check("file")
	check("node_modules/", "node_modules/dep")
	check("dep", "node_modules/dep")
	check("cache.app/", "cache.app/file")
	mustDo(os.WriteFile(filepath.Join(root, "late-file"), nil, 0o600))
	check("late-file")
	if got := settledSearch(t, open(nil), "late-file", 1); len(got.Matches) != 1 || got.Matches[0].Path != "late-file" {
		t.Fatalf("reopened search: %+v", got)
	}
	if got := settledSearch(t, open(&durableenv.FileSearchOptions{MaxEntries: new(1.0)}), "", 5); got.Scanned != 1 || !got.Truncated || len(got.Matches) != 1 {
		t.Fatalf("bounded search: %+v", got)
	}
}

// Compare results from two real subprocesses, including ordering, directory flags, UTF-16 positions and traversal state. Unique leaf names eliminate ties that depend solely on worker completion order.
func TestOpenFileSearchMatchesPinnedDaemon(t *testing.T) {
	pi := oracleDaemon(t)
	isolateGitConfiguration(t)
	ours, theirs := searchConnection(t, daemonBinary(t)), searchConnection(t, pi)
	random := rand.New(rand.NewPCG(41, 763))
	segments := []string{"Chat", "View", "Model", "Index", "Color", "User", "Run", "Controller", "file", "result", "API", "Note", "test", "Cache"}
	names := []string{"a😀b/y.md", "src/ChatViewModel.kt", "docs/a/notes.md", "devel/Tiny File.txt", "Development/pi/main.go", "dev/README.md", "résumé.go", "folder.v2/notes.ts"}
	for i := range 213 {
		piece := func() string { return segments[random.IntN(len(segments))] }
		names = append(names, fmt.Sprintf("pkg%d/%s%s%s-%d.go", i%6, piece(), piece(), piece(), i))
	}
	root := searchTree(t, names...)
	open := func(conn *Connection) durableenv.FileSearch {
		t.Helper()
		fs := NewRemoteExecutionEnv(RemoteExecutionEnvOptions{Connection: conn, ID: "pi-env:test", Cwd: root})
		s, err := fs.OpenFileSearch(t.Context(), ".", nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close(background) })
		return s
	}
	pig, reference := open(ours), open(theirs)
	for _, query := range []string{"", "vm", "by", "docs/nts", "DEV/", "./src/", "devpi", "index", "api", "uc", "res", "'view", "go$", "^pkg2", "pkg3/ct", "pkg5/", "chat !test", "file go", "reSUme", "résumé", "TINY\\ File", " ", "zzzz", "!api", "^docs/a/notes.md$"} {
		for _, limit := range []int{0, 1, 20, 201} {
			want := settledSearch(t, reference, query, limit)
			got := settledSearch(t, pig, query, limit)
			if !reflect.DeepEqual(got, want) {
				for i := range min(len(got.Matches), len(want.Matches)) {
					if !reflect.DeepEqual(got.Matches[i], want.Matches[i]) {
						t.Fatalf("%q limit %d match %d: PiG %+v; Pi %+v", query, limit, i, got.Matches[i], want.Matches[i])
					}
				}
				t.Fatalf("%q limit %d: PiG %d matches, scanned %d, truncated %t; Pi %d matches, scanned %d, truncated %t", query, limit, len(got.Matches), got.Scanned, got.Truncated, len(want.Matches), want.Scanned, want.Truncated)
			}
		}
	}
}

func TestOpenFileSearchValidationAndErrors(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	env := NewRemoteExecutionEnv(RemoteExecutionEnvOptions{
		Connection: searchConnection(t, daemonBinary(t)),
		ID:         "pi-env:test",
		Cwd:        root,
	})

	if _, err := env.OpenFileSearch(background, "missing", nil); errorCodeOf(err) != "not_found" {
		t.Fatalf("missing dir err = %v (code %s), want not_found", err, errorCodeOf(err))
	}

	for _, bad := range []float64{0, -1, 1.5, maxSafeInteger + 1} {
		v := bad
		if _, err := env.OpenFileSearch(background, ".", &durableenv.FileSearchOptions{MaxEntries: &v}); errorCodeOf(err) != "invalid" {
			t.Fatalf("maxEntries=%v err = %v (code %s), want invalid", bad, err, errorCodeOf(err))
		}
	}

	// Aborted context on OpenFileSearch and Query.
	cancelled, cancel := context.WithCancel(background)
	cancel()
	if _, err := env.OpenFileSearch(cancelled, ".", nil); errorCodeOf(err) != "aborted" {
		t.Fatalf("aborted OpenFileSearch err = %v (code %s), want aborted", err, errorCodeOf(err))
	}
	search, err := env.OpenFileSearch(background, ".", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = search.Close(background) }()
	if _, err := search.Query(cancelled, "x", nil); errorCodeOf(err) != "aborted" {
		t.Fatalf("aborted Query err = %v (code %s), want aborted", err, errorCodeOf(err))
	}
}

func TestOpenFileSearchNotSupported(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	conn := NewConnection(ConnectionOptions{Command: []string{self, "old-daemon"}})
	t.Cleanup(conn.Close)
	old := NewRemoteExecutionEnv(RemoteExecutionEnvOptions{
		Connection: conn,
		ID:         "pi-env:old",
		Cwd:        root,
	})
	if _, err := old.OpenFileSearch(background, ".", nil); errorCodeOf(err) != "not_supported" {
		t.Fatalf("old daemon OpenFileSearch err = %v (code %s), want not_supported", err, errorCodeOf(err))
	}

	nodeEnv := node.NewNodeExecutionEnv(node.NodeExecutionEnvOptions{Cwd: root})
	if _, err := nodeEnv.OpenFileSearch(background, ".", nil); errorCodeOf(err) != "not_supported" {
		t.Fatalf("NodeExecutionEnv OpenFileSearch err = %v (code %s), want not_supported", err, errorCodeOf(err))
	}
}
