package daemon

// Ports packages/env/daemon/src/search.rs

import (
	"container/heap"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
)

const (
	defaultSearchMaxEntries = 500_000
	// searchHiddenCost is how many levels deeper a hidden directory's entries count.
	searchHiddenCost = 3
	// searchWalkers is the maximum number of goroutines reading directories concurrently.
	searchWalkers = 4
)

type searchOptions struct {
	// gitignore skips what git ignores inside git work trees.
	gitignore bool
	// exclude names are skipped with everything below them, in addition to `.git`.
	exclude []string
	// deferNames are directory names listed but read only once a query names them; `*.ext` matches a suffix.
	deferNames []string
	maxEntries int
}

// fileSearch is search.rs's Search: an open background walk whose entries queries rank while it runs.
type fileSearch struct {
	root    string
	options searchOptions
	exclude map[string]struct{}

	// mu protects corpus. Lock order: always acquire mu before qmu, never qmu before mu.
	mu     sync.RWMutex
	corpus searchCorpus

	qmu     sync.Mutex
	wake    *sync.Cond
	queue   searchQueue
	stopped atomic.Bool
	wg      sync.WaitGroup
}

type searchQueue struct {
	pending searchPendingHeap
	// deferred holds directories not read yet, with the ignore rules for their entries.
	deferred map[uint32]*searchIgnores
	// busy is the number of walkers currently reading a directory.
	busy int
	// walkers is the number of live walker goroutines: zero once the walk finishes, until focus wakes a deferred dir.
	walkers int
	// focus is the directory queries name now, or searchRoot for the default walk order.
	focus uint32
	next  uint64
}

func (q *searchQueue) push(corpus *searchCorpus, dir uint32, cost uint32, ignores *searchIgnores) {
	focused := q.focus != searchRoot && corpus.below(dir, q.focus)
	heap.Push(&q.pending, searchPending{
		focused: focused,
		cost:    cost,
		seq:     q.next,
		dir:     dir,
		ignores: ignores,
	})
	q.next++
}

// searchPending is a directory waiting to be read, with the ignore rules that apply to its entries.
type searchPending struct {
	focused bool
	cost    uint32
	seq     uint64
	// dir is its entry index, or searchRoot for the searched directory.
	dir     uint32
	ignores *searchIgnores
}

type searchPendingHeap []searchPending

func (h searchPendingHeap) Len() int { return len(h) }

func (h searchPendingHeap) Less(i, j int) bool {
	a, b := &h[i], &h[j]
	if a.focused != b.focused {
		return a.focused
	}
	if a.cost != b.cost {
		return a.cost < b.cost
	}
	return a.seq < b.seq
}

func (h searchPendingHeap) Swap(i, j int) { h[i], h[j] = h[j], h[i] }

func (h *searchPendingHeap) Push(x any) { *h = append(*h, x.(searchPending)) }

func (h *searchPendingHeap) Pop() any {
	old := *h
	n := len(old)
	item := old[n-1]
	old[n-1] = searchPending{}
	*h = old[:n-1]
	return item
}

// searchIgnores is search.rs's Ignores: gitignore rules in git's precedence: a directory's own `.gitignore`, then its
// parents' up to the work tree's root, then `.git/info/exclude`, then the global excludes file. Immutable after creation.
type searchIgnores struct {
	root   string
	rules  *gitignore
	parent *searchIgnores
}

func (ig *searchIgnores) ignored(full string, isDir bool) bool {
	for at := ig; at != nil; at = at.parent {
		if at.rules.empty() {
			continue
		}
		relative, ok := relativeToRoot(at.root, full)
		if !ok {
			continue
		}
		switch at.rules.matched(relative, isDir) {
		case matchIgnore:
			return true
		case matchWhitelist:
			return false
		}
	}
	return false
}

// relativeToRoot returns full relative to base with `/` separators, or false if full is not under base.
func relativeToRoot(base, full string) (string, bool) {
	if base == "." {
		return filepath.ToSlash(full), true
	}
	if strings.HasPrefix(full, base) {
		rest := full[len(base):]
		if len(base) > 0 && os.IsPathSeparator(base[len(base)-1]) {
			return filepath.ToSlash(rest), true
		}
		if len(rest) > 0 && os.IsPathSeparator(rest[0]) {
			return filepath.ToSlash(rest[1:]), true
		}
	}
	rel, err := filepath.Rel(base, full)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

// openSearch is search::open: validates path and options, starts the background walk, and returns at once.
func openSearch(request Object) (*fileSearch, *Failure) {
	root, failure := field(request, "path")
	if failure != nil {
		return nil, failure
	}
	info, err := os.Stat(root)
	if err != nil {
		return nil, ioFailure(err, "scandir", root)
	}
	if !info.IsDir() {
		return nil, newFailure("ENOTDIR", fmt.Sprintf("ENOTDIR: not a directory, scandir '%s'", root)).withPath(root)
	}
	options, failure := parseSearchOptions(request)
	if failure != nil {
		return nil, failure
	}
	walkers := min(max(runtime.NumCPU(), 1), searchWalkers)
	return startSearch(root, options, walkers), nil
}

// startSearch starts walking root with the given options and worker count.
func startSearch(root string, options searchOptions, walkers int) *fileSearch {
	if walkers < 1 {
		walkers = 1
	}
	cleanRoot := filepath.Clean(root)
	exclude := make(map[string]struct{}, len(options.exclude))
	for _, name := range options.exclude {
		exclude[name] = struct{}{}
	}
	s := &fileSearch{
		root:    cleanRoot,
		options: options,
		exclude: exclude,
		queue:   searchQueue{focus: searchRoot},
	}
	s.wake = sync.NewCond(&s.qmu)
	var ignores *searchIgnores
	if options.gitignore {
		ignores = inheritedIgnores(cleanRoot)
	}
	s.queue.push(&s.corpus, searchRoot, 0, ignores)
	s.qmu.Lock()
	s.spawnWalkersLocked(walkers)
	s.qmu.Unlock()
	return s
}

func (s *fileSearch) spawnWalkersLocked(count int) {
	for range count {
		s.queue.walkers++
		s.wg.Go(s.walk)
	}
}

// close stops the walk, wakes all waiting walkers, and waits for every walker goroutine to exit. Idempotent.
func (s *fileSearch) close() {
	s.qmu.Lock()
	s.stopped.Store(true)
	s.wake.Broadcast()
	s.qmu.Unlock()
	s.wg.Wait()
}

// complete reports whether no directory is pending or currently being read. Caller must hold s.mu.RLock (not s.qmu).
func (s *fileSearch) complete() bool {
	s.qmu.Lock()
	done := len(s.queue.pending) == 0 && s.queue.busy == 0
	s.qmu.Unlock()
	return done
}

// focus prioritizes scope's subtree and wakes a deferred scope (spawning a walker if none are alive).
// Caller must hold s.mu.RLock (not s.qmu).
func (s *fileSearch) focus(scope uint32) {
	s.qmu.Lock()
	defer s.qmu.Unlock()
	if s.stopped.Load() {
		return
	}
	if s.queue.focus != scope {
		s.queue.focus = scope
		for i := range s.queue.pending {
			s.queue.pending[i].focused = scope != searchRoot && s.corpus.below(s.queue.pending[i].dir, scope)
		}
		heap.Init(&s.queue.pending)
	}
	if ignores, ok := s.queue.deferred[scope]; ok {
		delete(s.queue.deferred, scope)
		cost := uint32(s.corpus.entries[scope].cost)
		s.queue.push(&s.corpus, scope, cost, ignores)
		if s.queue.walkers == 0 {
			s.spawnWalkersLocked(1)
		}
		s.wake.Broadcast()
	}
}

func parseSearchOptions(request Object) (searchOptions, *Failure) {
	names := func(key string) ([]string, *Failure) {
		switch raw := request[key].(type) {
		case nil:
			return nil, nil
		case []any:
			out := make([]string, 0, len(raw))
			for _, item := range raw {
				text, ok := item.(string)
				if !ok {
					return nil, newFailure("EINVAL", "invalid field "+key)
				}
				out = append(out, text)
			}
			return out, nil
		default:
			return nil, newFailure("EINVAL", "invalid field "+key)
		}
	}
	exclude, failure := names("exclude")
	if failure != nil {
		return searchOptions{}, failure
	}
	deferNames, failure := names("defer")
	if failure != nil {
		return searchOptions{}, failure
	}
	maxEntries := uint64(defaultSearchMaxEntries)
	if raw := request["maxEntries"]; raw != nil {
		value, ok := unsignedNumber(raw)
		if !ok {
			return searchOptions{}, newFailure("EINVAL", "invalid field maxEntries")
		}
		maxEntries = value
	}
	maxEntries = min(maxEntries, uint64(searchRoot-1), uint64(math.MaxInt))

	gitignoreEnabled := true
	if value, ok := request["gitignore"].(bool); ok {
		gitignoreEnabled = value
	}
	return searchOptions{
		gitignore:  gitignoreEnabled,
		exclude:    exclude,
		deferNames: deferNames,
		maxEntries: int(maxEntries),
	}, nil
}

// inheritedIgnores returns the ignore rules applying to root's entries from above it: those of the enclosing work tree
// down to root's parent. Returns nil outside work trees and at a work tree's root (whose read starts its rules).
func inheritedIgnores(root string) *searchIgnores {
	var ancestors []string
	for cur := root; ; {
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		ancestors = append(ancestors, parent)
		cur = parent
	}
	topIndex := -1
	for i, dir := range ancestors {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			topIndex = i
			break
		}
	}
	if topIndex < 0 {
		return nil
	}
	ignores := workTreeIgnores(ancestors[topIndex])
	for i := topIndex; i >= 0; i-- {
		ignores = withSearchGitignore(ignores, ancestors[i])
	}
	return ignores
}

// workTreeIgnores builds the base rules of a work tree rooted at top: global excludes and `.git/info/exclude`.
func workTreeIgnores(top string) *searchIgnores {
	global := &searchIgnores{
		root:  top,
		rules: globalGitignore(),
	}
	return &searchIgnores{
		root:   top,
		rules:  gitignoreFile(filepath.Join(top, ".git", "info", "exclude")),
		parent: global,
	}
}

// withSearchGitignore prepends dir's `.gitignore` to parent when it is a regular non-empty rule file.
func withSearchGitignore(parent *searchIgnores, dir string) *searchIgnores {
	file := filepath.Join(dir, ".gitignore")
	info, err := os.Stat(file)
	if err != nil || !info.Mode().IsRegular() {
		return parent
	}
	rules := &gitignore{}
	loadGitignore(rules, file)
	if rules.empty() {
		return parent
	}
	return &searchIgnores{
		root:   dir,
		rules:  rules,
		parent: parent,
	}
}

type searchKind uint8

const (
	searchKindFile searchKind = iota
	searchKindDir
	searchKindDeferred
)

type searchFound struct {
	name  string
	kind  searchKind
	extra uint32
}

func (s *fileSearch) walk() {
	for {
		pending, ok := s.next()
		if !ok {
			return
		}
		found, ignores := s.readDir(pending)
		if s.stopped.Load() {
			s.qmu.Lock()
			s.queue.busy--
			s.queue.walkers--
			s.wake.Broadcast()
			s.qmu.Unlock()
			return
		}
		// Never lock s.mu while holding s.qmu: query holds s.mu.RLock while locking s.qmu.
		first, recorded := s.record(pending, found)
		s.mu.RLock()
		s.qmu.Lock()
		s.queue.busy--
		if recorded == len(found) {
			for offset, entry := range found {
				index := first + uint32(offset)
				switch entry.kind {
				case searchKindDir:
					cost := pending.cost + 1 + entry.extra
					s.queue.push(&s.corpus, index, cost, ignores)
				case searchKindDeferred:
					if s.queue.deferred == nil {
						s.queue.deferred = make(map[uint32]*searchIgnores)
					}
					s.queue.deferred[index] = ignores
				}
			}
		} else {
			s.queue.pending = nil
			s.queue.deferred = nil
		}
		s.qmu.Unlock()
		s.mu.RUnlock()
		s.wake.Broadcast()
	}
}

func (s *fileSearch) next() (searchPending, bool) {
	s.qmu.Lock()
	defer s.qmu.Unlock()
	for {
		if s.stopped.Load() {
			s.queue.walkers--
			return searchPending{}, false
		}
		if len(s.queue.pending) > 0 {
			pending := heap.Pop(&s.queue.pending).(searchPending)
			s.queue.busy++
			return pending, true
		}
		if s.queue.busy == 0 {
			s.queue.walkers--
			// Nothing can queue more now; waiting walkers see the same and exit too.
			s.wake.Broadcast()
			return searchPending{}, false
		}
		s.wake.Wait()
	}
}

func (s *fileSearch) readDir(pending searchPending) ([]searchFound, *searchIgnores) {
	dir := s.root
	if pending.dir != searchRoot {
		s.mu.RLock()
		rel := s.corpus.path(pending.dir)
		s.mu.RUnlock()
		dir = filepath.Join(s.root, filepath.FromSlash(rel))
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil
	}
	ignores := pending.ignores
	if s.options.gitignore {
		for _, entry := range entries {
			if entry.Name() == ".git" {
				ignores = workTreeIgnores(dir)
				break
			}
		}
		if ignores != nil {
			ignores = withSearchGitignore(ignores, dir)
		}
	}
	found := make([]searchFound, 0, len(entries))
	needsSort := false
	for _, entry := range entries {
		if s.stopped.Load() {
			return nil, nil
		}
		rawName := entry.Name()
		if rawName == ".git" {
			continue
		}
		if _, excluded := s.exclude[rawName]; excluded {
			continue
		}
		isDir := entry.IsDir()
		var full string
		if ignores != nil || (isDir && runtime.GOOS == "darwin") {
			full = filepath.Join(dir, rawName)
		}
		if ignores != nil && ignores.ignored(full, isDir) {
			continue
		}
		name := lossyUTF8(rawName)
		needsSort = needsSort || name != rawName
		kind := searchKindFile
		if isDir {
			if searchDeferred(s.options.deferNames, name) || searchFlaggedHidden(full) {
				kind = searchKindDeferred
			} else {
				kind = searchKindDir
			}
		}
		var extra uint32
		if strings.HasPrefix(name, ".") {
			extra = searchHiddenCost
		}
		found = append(found, searchFound{name: name, kind: kind, extra: extra})
	}
	// os.ReadDir already sorts by name; replacement characters can change that order.
	if needsSort {
		slices.SortFunc(found, func(a, b searchFound) int { return strings.Compare(a.name, b.name) })
	}
	return found, ignores
}

func searchDeferred(deferNames []string, name string) bool {
	for _, pattern := range deferNames {
		if suffix, ok := strings.CutPrefix(pattern, "*"); ok {
			if strings.HasSuffix(name, suffix) {
				return true
			}
		} else if pattern == name {
			return true
		}
	}
	return false
}

func (s *fileSearch) record(pending searchPending, found []searchFound) (uint32, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	first := uint32(len(s.corpus.entries))
	room := 0
	if s.options.maxEntries > len(s.corpus.entries) {
		room = s.options.maxEntries - len(s.corpus.entries)
	}
	var parentCost uint32
	if pending.dir != searchRoot {
		parentCost = uint32(s.corpus.entries[pending.dir].cost)
	}
	recorded := min(len(found), room)
	for _, entry := range found[:recorded] {
		length := uint16(min(len(entry.name), math.MaxUint16))
		nameOffset := uint32(s.corpus.names.Len())
		s.corpus.names.WriteString(entry.name[:length])
		cost := uint8(min(parentCost+1+entry.extra, math.MaxUint8))
		s.corpus.entries = append(s.corpus.entries, searchEntry{
			parent: pending.dir,
			name:   nameOffset,
			length: length,
			cost:   cost,
			dir:    entry.kind != searchKindFile,
		})
	}
	if recorded < len(found) {
		s.corpus.truncated = true
	}
	return first, recorded
}
