package files

import (
	"context"
	"sync"
)

// Folder listing state store ported from apps/p4/plugins/files/folders.ts.

// ListingKind identifies a folder listing's current state.
type ListingKind string

const (
	ListingLoading ListingKind = "loading"
	ListingListed  ListingKind = "listed"
	ListingFailed  ListingKind = "failed"
)

// Listing represents one folder's listing state (folders.ts:11).
type Listing struct {
	Kind    ListingKind  `json:"kind"`
	Entries []FileEntry  `json:"entries,omitempty"`
	Next    *FilesCursor `json:"next,omitempty"`
	More    bool         `json:"more,omitempty"`
	Error   error        `json:"-"`
}

// EntriesFetcher fetches one page of a folder's entries.
type EntriesFetcher func(ctx context.Context, path string, after *FilesCursor) (FilesPage, error)

// FoldersStore caches per-folder paginated listings and cancels superseded reads (folders.ts:34).
type FoldersStore struct {
	fetch    EntriesFetcher
	mu       sync.Mutex
	listings map[string]Listing
	cancels  map[string]context.CancelFunc
	seq      map[string]uint64
	wg       sync.WaitGroup
}

// NewFoldersStore creates a FoldersStore backed by fetch.
func NewFoldersStore(fetch EntriesFetcher) *FoldersStore {
	return &FoldersStore{
		fetch:    fetch,
		listings: make(map[string]Listing),
		cancels:  make(map[string]context.CancelFunc),
		seq:      make(map[string]uint64),
	}
}

// Get returns the current Listing for path, if any.
func (s *FoldersStore) Get(path string) (Listing, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l, ok := s.listings[path]
	return l, ok
}

// Open reads folder path from its first page unless it is already listed or loading (folders.ts:82).
func (s *FoldersStore) Open(ctx context.Context, path string) {
	s.mu.Lock()
	shown, exists := s.listings[path]
	if exists && shown.Kind != ListingFailed {
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()
	s.Reload(ctx, path)
}

// Reload reads folder path again from its first page (folders.ts:75).
func (s *FoldersStore) Reload(ctx context.Context, path string) {
	s.mu.Lock()
	s.listings[path] = Listing{Kind: ListingLoading}
	s.startReadLocked(ctx, path, nil, nil)
	s.mu.Unlock()
}

// More reads folder path's next page if it is listed with a Next cursor and not already loading more (folders.ts:89).
func (s *FoldersStore) More(ctx context.Context, path string) {
	s.mu.Lock()
	shown, exists := s.listings[path]
	if !exists || shown.Kind != ListingListed || shown.Next == nil || shown.More {
		s.mu.Unlock()
		return
	}
	shown.More = true
	s.listings[path] = shown
	before := append([]FileEntry(nil), shown.Entries...)
	after := *shown.Next
	s.startReadLocked(ctx, path, &after, before)
	s.mu.Unlock()
}

func (s *FoldersStore) startReadLocked(ctx context.Context, path string, after *FilesCursor, before []FileEntry) {
	if cancel, ok := s.cancels[path]; ok {
		cancel()
	}
	readCtx, cancel := context.WithCancel(ctx)
	s.cancels[path] = cancel
	s.seq[path]++
	token := s.seq[path]

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer cancel()
		page, err := s.fetch(readCtx, path, after)
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.seq[path] != token || readCtx.Err() != nil {
			return
		}
		if err != nil {
			s.listings[path] = Listing{Kind: ListingFailed, Error: err}
			return
		}
		entries := make([]FileEntry, 0, len(before)+len(page.Entries))
		entries = append(entries, before...)
		entries = append(entries, page.Entries...)
		s.listings[path] = Listing{
			Kind:    ListingListed,
			Entries: entries,
			Next:    page.Next,
			More:    false,
		}
	}()
}

// Wait blocks until all in-flight folder reads settle.
func (s *FoldersStore) Wait() {
	s.wg.Wait()
}

// Close cancels all in-flight reads and waits for them to finish.
func (s *FoldersStore) Close() {
	s.mu.Lock()
	for _, cancel := range s.cancels {
		cancel()
	}
	s.cancels = make(map[string]context.CancelFunc)
	s.mu.Unlock()
	s.wg.Wait()
}
