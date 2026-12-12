// SPDX-License-Identifier: MIT

// pi: packages/env/src/file-search.ts

package env

// Tests for fuzzy file search client API (packages/env/src/file-search.ts, packages/env/test/file-search.test.ts).

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sync"
	"testing"

	durableenv "github.com/Pi-in-Go/PiG/durable/env"
	"github.com/Pi-in-Go/PiG/durable/env/node"
	"github.com/Pi-in-Go/PiG/env/daemon"
)

// runMockSearchDaemon implements hello.features=["search"] and searchOpen/searchQuery/close for testing the Go client.
func runMockSearchDaemon(input io.Reader, output io.Writer, token string) int {
	if _, err := fmt.Fprintf(output, "PI-ENV %s\n", token); err != nil {
		return 1
	}
	var (
		mu         sync.Mutex
		nextHandle = 1
		handles    = map[int]daemon.Object{}
	)
	for {
		frame, err := daemon.ReadFrame(input)
		if err != nil || frame == nil {
			return 0
		}
		if frame.Kind != daemon.FrameRequest {
			continue
		}
		obj, _ := frame.JSON.(daemon.Object)
		op, _ := obj["op"].(string)
		var reply *daemon.Frame
		switch op {
		case "hello":
			reply = &daemon.Frame{
				Kind: daemon.FrameResult,
				ID:   frame.ID,
				JSON: daemon.Object{
					"protocol": 1, "version": "1.9.1", "os": runtime.GOOS, "arch": "x86_64",
					"home": os.TempDir(), "separator": string(filepath.Separator), "tmpdir": os.TempDir(), "cwd": os.TempDir(),
					"driveCwds": daemon.Object{}, "pid": os.Getpid(),
					"features": []string{"search"},
				},
			}

		case "searchOpen":
			path, _ := obj["path"].(string)
			info, statErr := os.Stat(path)
			switch {
			case statErr != nil:
				reply = &daemon.Frame{Kind: daemon.FrameError, ID: frame.ID, JSON: daemon.Object{"code": "ENOENT", "message": "not found", "path": path}}
			case !info.IsDir():
				reply = &daemon.Frame{Kind: daemon.FrameError, ID: frame.ID, JSON: daemon.Object{"code": "ENOTDIR", "message": "not a directory", "path": path}}
			default:
				mu.Lock()
				h := nextHandle
				nextHandle++
				handles[h] = obj
				mu.Unlock()
				reply = &daemon.Frame{Kind: daemon.FrameResult, ID: frame.ID, JSON: daemon.Object{"handle": h}}
			}

		case "searchQuery":
			handleFloat, _ := obj["handle"].(float64)
			h := int(handleFloat)
			query, _ := obj["query"].(string)
			limitFloat, hasLimit := obj["limit"].(float64)
			mu.Lock()
			openReq, ok := handles[h]
			mu.Unlock()
			if !ok {
				reply = &daemon.Frame{Kind: daemon.FrameError, ID: frame.ID, JSON: daemon.Object{"code": "EBADF", "message": "bad handle"}}
			} else {
				matches := []daemon.Object{
					{"path": "Development", "dir": true, "marks": []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10}},
					{"path": ".cache/x/development.log", "dir": false, "marks": []int{9, 10, 11}},
				}
				if query == "Development/" {
					matches = []daemon.Object{
						{"path": "Development/pi", "dir": true},
						{"path": "Development/notes.txt", "dir": false, "marks": []int{0, 1, 2}},
					}
				}
				if query == "echo-open" {
					// Return a synthetic match reflecting whether optional fields were forwarded.
					_, hasGitignore := openReq["gitignore"]
					_, hasExclude := openReq["exclude"]
					_, hasDefer := openReq["defer"]
					_, hasMax := openReq["maxEntries"]
					matches = []daemon.Object{{
						"path": fmt.Sprintf("g=%v,e=%v,d=%v,m=%v", hasGitignore, hasExclude, hasDefer, hasMax),
						"dir":  false,
					}}
				}
				if hasLimit && int(limitFloat) < len(matches) {
					matches = matches[:int(limitFloat)]
				}
				reply = &daemon.Frame{
					Kind: daemon.FrameResult,
					ID:   frame.ID,
					JSON: daemon.Object{
						"matches":   matches,
						"scanned":   42,
						"complete":  true,
						"truncated": query == "truncated",
					},
				}
			}

		case "close":
			handleFloat, _ := obj["handle"].(float64)
			h := int(handleFloat)
			mu.Lock()
			delete(handles, h)
			mu.Unlock()
			reply = &daemon.Frame{Kind: daemon.FrameResult, ID: frame.ID, JSON: daemon.Object{}}

		default:
			reply = &daemon.Frame{Kind: daemon.FrameError, ID: frame.ID, JSON: daemon.Object{"code": "EINVAL", "message": "unknown op " + op}}
		}
		if err := daemon.WriteFrame(output, reply); err != nil {
			return 1
		}
	}
}

func mockSearchConnection(t *testing.T) *Connection {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	conn := NewConnection(ConnectionOptions{Command: []string{self, "mock-search-daemon"}})
	t.Cleanup(conn.Close)
	return conn
}

func TestOpenFileSearchRemoteAndLocal(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	remote := NewRemoteExecutionEnv(RemoteExecutionEnvOptions{
		Connection: mockSearchConnection(t),
		ID:         "pi-env:test",
		Cwd:        root,
	})
	local := NewLocalExecutionEnv(LocalExecutionEnvOptions{
		Cwd:        root,
		Connection: mockSearchConnection(t),
	})

	for name, fs := range map[string]durableenv.FileSystem{"remote": remote, "local": local} {
		t.Run(name, func(t *testing.T) {
			search, err := fs.OpenFileSearch(background, ".", nil)
			if err != nil {
				t.Fatal(err)
			}
			res, err := search.Query(background, "Development", &durableenv.FileSearchQueryOptions{Limit: new(5)})
			if err != nil {
				t.Fatal(err)
			}
			wantMatches := []durableenv.FileSearchMatch{
				{Path: "Development", Dir: true, Marks: []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10}},
				{Path: ".cache/x/development.log", Dir: false, Marks: []int{9, 10, 11}},
			}
			if !reflect.DeepEqual(res.Matches, wantMatches) || res.Scanned != 42 || !res.Complete || res.Truncated {
				t.Fatalf("Query(Development) = %+v", res)
			}

			// Limit truncates matches; omitted marks stays nil.
			resDir, err := search.Query(background, "Development/", &durableenv.FileSearchQueryOptions{Limit: new(1)})
			if err != nil {
				t.Fatal(err)
			}
			if len(resDir.Matches) != 1 || resDir.Matches[0].Path != "Development/pi" || !resDir.Matches[0].Dir || resDir.Matches[0].Marks != nil {
				t.Fatalf("Query(Development/, limit=1) = %+v", resDir)
			}

			// Truncated flag and omitted optional fields in searchOpen.
			resEcho, err := search.Query(background, "echo-open", nil)
			if err != nil {
				t.Fatal(err)
			}
			if len(resEcho.Matches) != 1 || resEcho.Matches[0].Path != "g=false,e=false,d=false,m=false" {
				t.Fatalf("omitted searchOpen fields = %+v", resEcho.Matches)
			}

			if err := search.Close(background); err != nil {
				t.Fatal(err)
			}
			// A closed search's handle is gone.
			if _, err := search.Query(background, "x", nil); err == nil {
				t.Fatal("Query after Close succeeded, want error")
			}

			// All options forwarded when set.
			gitignore := false
			maxEntries := float64(1000)
			searchOpts, err := fs.OpenFileSearch(background, ".", &durableenv.FileSearchOptions{
				Gitignore:  &gitignore,
				Exclude:    []string{"dist"},
				Defer:      []string{"node_modules", "*.app"},
				MaxEntries: &maxEntries,
			})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = searchOpts.Close(background) }()
			resEcho2, err := searchOpts.Query(background, "echo-open", nil)
			if err != nil {
				t.Fatal(err)
			}
			if len(resEcho2.Matches) != 1 || resEcho2.Matches[0].Path != "g=true,e=true,d=true,m=true" {
				t.Fatalf("forwarded searchOpen fields = %+v", resEcho2.Matches)
			}
		})
	}
}

func TestOpenFileSearchValidationAndErrors(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	env := NewRemoteExecutionEnv(RemoteExecutionEnvOptions{
		Connection: mockSearchConnection(t),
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
