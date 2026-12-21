package files

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/durable/env"
)

// Daemon-backed bounded file index ported from apps/p4/plugins/files/file-index.ts.

const (
	indexRefreshFactor = 5
	indexRefreshMin    = 1000 * time.Millisecond
	indexWalkingWait   = 600 * time.Millisecond
	indexWalkingPoll   = 50 * time.Millisecond
	indexAsked         = 3 * SearchMax
)

// DaemonFileMatch is one match returned by a machine daemon's file search.
type DaemonFileMatch struct {
	Path string
	Dir  bool
}

// DaemonSearchResult is the answer to one query on an opened DaemonFileSearch.
type DaemonSearchResult struct {
	Matches   []DaemonFileMatch
	Complete  bool
	Truncated bool
}

// DaemonFileSearch represents a daemon's live in-memory file index handle for one folder.
type DaemonFileSearch interface {
	Query(ctx context.Context, query string, limit int) (DaemonSearchResult, error)
	Close(ctx context.Context) error
}

// FileSearchOpener is optionally provided by a MachineHost/ExecutionEnv to open a daemon file index.
type FileSearchOpener interface {
	OpenFileSearch(ctx context.Context, folder string, exclude []string) (DaemonFileSearch, error)
}

type indexWalk struct {
	opener    FileSearchOpener
	folder    string
	started   time.Time
	walkedSet bool
	walked    time.Duration

	mu          sync.Mutex
	ready       chan struct{}
	search      DaemonFileSearch
	unsupported bool
	openErr     error
	closed      bool
}

// FileIndex keeps one active daemon walk per (opener, folder), refreshing stale walks in the background
// and putting dotted paths last unless the query is dotted (file-index.ts:21).
type FileIndex struct {
	mu      sync.Mutex
	current *indexWalk
	next    *indexWalk
}

// NewFileIndex creates an empty FileIndex.
func NewFileIndex() *FileIndex {
	return &FileIndex{}
}

// Search queries the daemon's file index when opener supports it.
// Returns (found, true, nil) when answered by the index, or (_, false, nil) when unsupported
// so callers can fall back to SearchFiles (file-index.ts:29).
func (idx *FileIndex) Search(ctx context.Context, opener FileSearchOpener, folder, query string) (FilesFound, bool, error) {
	if opener == nil {
		return FilesFound{}, false, nil
	}

	idx.mu.Lock()
	walk := idx.current
	if walk == nil || walk.opener != opener || walk.folder != folder {
		idx.closeLocked()
		walk = startIndexWalk(opener, folder)
		idx.current = walk
	}
	idx.mu.Unlock()

	if err := walk.waitReady(ctx); err != nil {
		return FilesFound{}, false, err
	}
	if walk.isUnsupported() {
		return FilesFound{}, false, nil
	}

	if fresh, ok, err := idx.fromNext(ctx, query); err != nil {
		return FilesFound{}, false, err
	} else if ok {
		return formatIndexAnswer(fresh, query), true, nil
	}

	idx.mu.Lock()
	if idx.current != nil && idx.current.opener == opener && idx.current.folder == folder {
		walk = idx.current
	}
	if idx.next == nil && walk.isStale() {
		idx.next = startIndexWalk(opener, folder)
	}
	idx.mu.Unlock()

	res, err := idx.walked(ctx, walk, query)
	if err != nil {
		return FilesFound{}, false, err
	}
	return formatIndexAnswer(res, query), true, nil
}

// Close ends every active walk (file-index.ts:47).
func (idx *FileIndex) Close() {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	idx.closeLocked()
}

func (idx *FileIndex) closeLocked() {
	if idx.current != nil {
		idx.current.end()
		idx.current = nil
	}
	if idx.next != nil {
		idx.next.end()
		idx.next = nil
	}
}

func (idx *FileIndex) fromNext(ctx context.Context, query string) (DaemonSearchResult, bool, error) {
	idx.mu.Lock()
	next := idx.next
	idx.mu.Unlock()
	if next == nil {
		return DaemonSearchResult{}, false, nil
	}
	found, err := idx.asked(ctx, next, query)
	if err != nil {
		return DaemonSearchResult{}, false, err
	}
	if !found.Complete {
		return DaemonSearchResult{}, false, nil
	}
	idx.mu.Lock()
	if idx.next == next {
		if idx.current != nil {
			idx.current.end()
		}
		idx.current = next
		idx.next = nil
	}
	idx.mu.Unlock()
	return found, true, nil
}

func (idx *FileIndex) walked(ctx context.Context, walk *indexWalk, query string) (DaemonSearchResult, error) {
	until := walk.started.Add(indexWalkingWait)
	for {
		found, err := idx.asked(ctx, walk, query)
		if err != nil {
			return DaemonSearchResult{}, err
		}
		if found.Complete || !time.Now().Before(until) {
			return found, nil
		}
		timer := time.NewTimer(indexWalkingPoll)
		select {
		case <-ctx.Done():
			timer.Stop()
			return DaemonSearchResult{}, ctx.Err()
		case <-timer.C:
		}
	}
}

func (idx *FileIndex) asked(ctx context.Context, walk *indexWalk, query string) (DaemonSearchResult, error) {
	if err := walk.waitReady(ctx); err != nil {
		return DaemonSearchResult{}, err
	}
	walk.mu.Lock()
	s := walk.search
	openErr := walk.openErr
	walk.mu.Unlock()
	if openErr != nil {
		idx.forget(walk)
		return DaemonSearchResult{}, RefusalOf(openErr)
	}
	if s == nil {
		idx.forget(walk)
		return DaemonSearchResult{}, RefusalOf(errors.New("file search unavailable"))
	}
	res, err := s.Query(ctx, query, indexAsked)
	if err != nil {
		if ctx.Err() != nil {
			return DaemonSearchResult{}, ctx.Err()
		}
		idx.forget(walk)
		return DaemonSearchResult{}, RefusalOf(err)
	}
	if res.Complete {
		walk.markComplete()
	}
	return res, nil
}

func (idx *FileIndex) forget(walk *indexWalk) {
	idx.mu.Lock()
	if idx.current == walk {
		idx.current = nil
	}
	if idx.next == walk {
		idx.next = nil
	}
	idx.mu.Unlock()
	walk.end()
}

func startIndexWalk(opener FileSearchOpener, folder string) *indexWalk {
	w := &indexWalk{
		opener:  opener,
		folder:  folder,
		started: time.Now(),
		ready:   make(chan struct{}),
	}
	go func() {
		search, err := opener.OpenFileSearch(context.Background(), folder, []string{"node_modules"})
		w.mu.Lock()
		closed := w.closed
		if err != nil {
			var fe *env.FileError
			if errors.As(err, &fe) && fe.Code == env.FileErrorNotSupported {
				w.unsupported = true
			} else {
				w.openErr = err
			}
		} else if closed {
			// Ended before opening settled: close right away.
			w.mu.Unlock()
			_ = search.Close(context.Background())
			close(w.ready)
			return
		} else {
			w.search = search
		}
		w.mu.Unlock()
		close(w.ready)
	}()
	return w
}

func (w *indexWalk) waitReady(ctx context.Context) error {
	select {
	case <-w.ready:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (w *indexWalk) isUnsupported() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.unsupported
}

func (w *indexWalk) markComplete() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.walkedSet {
		w.walked = time.Since(w.started)
		w.walkedSet = true
	}
}

func (w *indexWalk) isStale() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.walkedSet {
		return false
	}
	minAge := indexRefreshFactor * w.walked
	if indexRefreshMin > minAge {
		minAge = indexRefreshMin
	}
	return time.Since(w.started) >= minAge
}

func (w *indexWalk) end() {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	w.closed = true
	s := w.search
	w.mu.Unlock()
	if s != nil {
		_ = s.Close(context.Background())
	}
}

func formatIndexAnswer(found DaemonSearchResult, query string) FilesFound {
	asksDotted := Dotted(query)
	var first, last []DaemonFileMatch
	for _, m := range found.Matches {
		if asksDotted || !Dotted(m.Path) {
			first = append(first, m)
		} else {
			last = append(last, m)
		}
	}
	combined := append(first, last...)
	if len(combined) > SearchMax {
		combined = combined[:SearchMax]
	}
	entries := make([]FilesFoundEntry, len(combined))
	for i, m := range combined {
		kind := "file"
		if m.Dir {
			kind = "directory"
		}
		entries[i] = FilesFoundEntry{
			Path:  m.Path,
			Kind:  kind,
			Score: len(combined) - i,
		}
	}
	return FilesFound{
		Files:   entries,
		Partial: !found.Complete || found.Truncated,
	}
}
