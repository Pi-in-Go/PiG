// SPDX-License-Identifier: MIT

package daemon

import (
	"fmt"
	"os"
	"sync"
	"testing"
)

// packages/env/daemon/src/main.rs:167,325-345. Searches share the file and directory budget, never their operations or IDs.
func TestSearchSharesHandleBudget(t *testing.T) {
	root := t.TempDir()
	file, err := os.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := file.Close(); err != nil {
			t.Error(err)
		}
	})
	s := &server{files: make(map[uint64]*fileHandle), dirs: make(map[uint64]*dirHandle), nextHandle: 1}
	for range maxHandles - 1 {
		if _, failure := s.insertFile(file, root); failure != nil {
			t.Fatal(failure)
		}
	}
	if _, failure := s.searchQuery(Object{"handle": float64(1), "query": ""}); failure == nil || failure.Code != "EBADF" || failure.Message != "not a search handle" {
		t.Fatalf("searching a file: %+v", failure)
	}
	opened, failure := s.searchOpen(Object{"path": root})
	if failure != nil {
		t.Fatal(failure)
	}
	id := opened["handle"].(uint64)
	defer s.closeHandle(id)
	if _, failure := s.file(Object{"handle": float64(id)}); failure == nil || failure.Message != "not a file handle" {
		t.Fatalf("search used for read: %+v", failure)
	}
	if _, failure := s.insertDir(&dirHandle{file: file, path: root}); failure == nil || failure.Code != "EMFILE" {
		t.Fatalf("extra directory: %+v", failure)
	}
	if _, failure := s.searchOpen(Object{"path": root}); failure == nil || failure.Code != "EMFILE" {
		t.Fatalf("extra search: %+v", failure)
	}
	s.closeHandle(id)
	if _, failure := s.searchQuery(Object{"handle": float64(id), "query": ""}); failure == nil || failure.Code != "EBADF" {
		t.Fatalf("query after close: %+v", failure)
	}
	if next, failure := s.insertFile(file, root); failure != nil || next == id {
		t.Fatalf("released slot: id %d, failure %v", next, failure)
	}
}

// packages/env/daemon/src/search.rs:565-583 applies the default only to an absent or null limit and then clamps to [1, 200].
func TestSearchDefaultAndInvalidLimits(t *testing.T) {
	tree := newSearchTree(t)
	for i := range 201 {
		tree.write(fmt.Sprintf("entry-%03d", i), "")
	}
	search := tree.open(defaultSearchOptions())
	for _, tc := range []struct {
		limit any
		want  int
	}{{nil, 20}, {float64(0), 1}, {float64(200), 200}, {float64(201), 200}} {
		request := Object{"query": ""}
		if tc.limit != nil {
			request["limit"] = tc.limit
		}
		result, failure := search.query(request)
		if failure != nil {
			t.Fatal(failure)
		}
		matches := result["matches"].([]Object)
		if len(matches) != tc.want || matches[tc.want-1]["path"] != fmt.Sprintf("entry-%03d", tc.want-1) || result["truncated"] != false {
			t.Fatalf("query limit %v: %d matches, truncated=%v", tc.limit, len(matches), result["truncated"])
		}
	}
	for _, bad := range []any{float64(-1), 1.5, "2"} {
		if _, failure := search.query(Object{"query": "e", "limit": bad}); failure == nil || failure.Code != "EINVAL" || failure.Message != "invalid field limit" {
			t.Fatalf("limit %v: %v", bad, failure)
		}
	}
}

// A query can awaken a deferred walk just as another request closes its handle.
func TestSearchCloseRacingDeferredFocus(t *testing.T) {
	tree := newSearchTree(t, "cache/child/entry.go")
	for range 16 {
		s := startSearch(tree.root, searchOptions{deferNames: []string{"cache"}, maxEntries: 100}, 4)
		settleSearch(t, s)
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() {
				if _, failure := s.query(Object{"query": "cache/"}); failure != nil {
					t.Error(failure)
				}
			})
		}
		s.close()
		wg.Wait()
		s.qmu.Lock()
		busy, walkers := s.queue.busy, s.queue.walkers
		s.qmu.Unlock()
		if busy != 0 || walkers != 0 {
			t.Fatalf("after close: %d active reads, %d walkers", busy, walkers)
		}
	}
}
