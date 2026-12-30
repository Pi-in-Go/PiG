package files

import (
	"context"
	"maps"
	"path/filepath"
)

// Ports packages/chord/src/node/files/file-snapshot.ts.

// Layout is the layout of the watched places as of one commit: every directory seen, by its path,
// with its entries' names (nil while it is not listed), and every link's target.
// Never mutated once handed out; a commit that changes it constructs a new Layout.
type Layout struct {
	Names map[string]map[string]struct{}
	Links map[string]*LinkTarget
}

// LinkTarget is a link's target as a Layout holds it: one pointer per target seen, kept while the link points there.
type LinkTarget struct {
	Target string
}

// FileChanges is what a commit changed: the wanted paths whose state changed, and the entries that appeared or went.
type FileChanges struct {
	Content []string
	Entries []string
}

type commitResult struct {
	changes FileChanges
	due     []string
}

type heldTarget struct {
	target   ScanTarget
	holds    int
	scanned  bool
	answered bool
}

var emptyLayout = Layout{
	Names: map[string]map[string]struct{}{},
	Links: map[string]*LinkTarget{},
}

type fileSnapshot struct {
	reads   *ContentReads
	entries map[string]*snapshotEntry
	layout  Layout
	wanted  map[string]int
	targets map[string]*heldTarget
	skipped map[string]struct{}
}

func newFileSnapshot(reads *ContentReads) *fileSnapshot {
	return &fileSnapshot{
		reads:   reads,
		entries: make(map[string]*snapshotEntry),
		layout:  emptyLayout,
		wanted:  make(map[string]int),
		targets: make(map[string]*heldTarget),
		skipped: make(map[string]struct{}),
	}
}

func (s *fileSnapshot) tracked() int {
	return len(s.targets) + len(s.wanted)
}

func (s *fileSnapshot) targetList() []ScanTarget {
	out := make([]ScanTarget, 0, len(s.targets))
	for _, h := range s.targets {
		out = append(out, h.target)
	}
	return out
}

func (s *fileSnapshot) holds(target ScanTarget) bool {
	_, ok := s.targets[targetKey(target)]
	return ok
}

func (s *fileSnapshot) hold(target ScanTarget) bool {
	key := targetKey(target)
	if h, ok := s.targets[key]; ok {
		h.holds++
		return false
	}
	s.targets[key] = &heldTarget{target: target, holds: 1}
	return true
}

func (s *fileSnapshot) unhold(target ScanTarget) bool {
	key := targetKey(target)
	h, ok := s.targets[key]
	if !ok {
		return false
	}
	h.holds--
	if h.holds > 0 {
		return false
	}
	delete(s.targets, key)

	var gone []string
	type unlistedEntry struct {
		path     string
		identity string
	}
	var unlisted []unlistedEntry
	for _, path := range s.coveredBy(target) {
		e := s.entries[path]
		if !s.covered(path) {
			gone = append(gone, path)
		} else if e != nil && e.kind == entryDirectory && e.names != nil && !s.lists(path) {
			unlisted = append(unlisted, unlistedEntry{path: path, identity: e.identity})
		}
	}
	if len(gone) == 0 && len(unlisted) == 0 {
		return true
	}
	names := maps.Clone(s.layout.Names)
	links := maps.Clone(s.layout.Links)
	for _, path := range gone {
		delete(s.entries, path)
		delete(names, path)
		delete(links, path)
	}
	for _, u := range unlisted {
		s.entries[u.path] = &snapshotEntry{kind: entryDirectory, identity: u.identity}
		names[u.path] = nil
	}
	s.layout = Layout{Names: names, Links: links}
	return true
}

func (s *fileSnapshot) scanned(target ScanTarget) bool {
	h, ok := s.targets[targetKey(target)]
	return ok && h.scanned
}

func (s *fileSnapshot) want(path string) bool {
	s.wanted[path]++
	e := s.entries[path]
	return e != nil && e.kind == entryFile && e.content == nil
}

func (s *fileSnapshot) release(path string) {
	holds, ok := s.wanted[path]
	if !ok {
		return
	}
	if holds > 1 {
		s.wanted[path] = holds - 1
		return
	}
	delete(s.wanted, path)
	e := s.entries[path]
	if e != nil && e.kind == entryFile && e.content != nil {
		s.entries[path] = &snapshotEntry{kind: entryFile, stamp: e.stamp}
	}
}

func (s *fileSnapshot) covering(path string) []ScanTarget {
	var out []ScanTarget
	for _, h := range s.targets {
		if s.covers(h.target, path) {
			out = append(out, h.target)
		}
	}
	return out
}

func (s *fileSnapshot) skip(dirs map[string]struct{}) bool {
	before := s.skipped
	nextSkipped := make(map[string]struct{}, len(dirs))
	for d := range dirs {
		nextSkipped[d] = struct{}{}
	}
	s.skipped = nextSkipped

	names := maps.Clone(s.layout.Names)
	links := maps.Clone(s.layout.Links)
	changed := false
	for dir := range nextSkipped {
		if _, was := before[dir]; was {
			continue
		}
		for _, path := range s.beneath(dir) {
			if path == dir || s.covered(path) {
				continue
			}
			delete(s.entries, path)
			delete(names, path)
			delete(links, path)
			changed = true
		}
		e := s.entries[dir]
		if e == nil || e.kind != entryDirectory || e.names == nil || s.lists(dir) {
			continue
		}
		cp := *e
		cp.names = nil
		s.entries[dir] = &cp
		names[dir] = nil
		changed = true
	}
	if changed {
		s.layout = Layout{Names: names, Links: links}
	}
	for dir := range before {
		if _, still := nextSkipped[dir]; !still {
			return true
		}
	}
	return false
}

func (s *fileSnapshot) skips(path string) bool {
	if len(s.skipped) == 0 {
		return false
	}
	for at := filepath.Dir(path); ; at = filepath.Dir(at) {
		if _, ok := s.skipped[at]; ok {
			return true
		}
		if at == filepath.Dir(at) {
			return false
		}
	}
}

func (s *fileSnapshot) state(path string) *FileState {
	if e, ok := s.entries[path]; ok {
		return stateOf(e)
	}
	if s.absent(path) {
		return goneState
	}
	return nil
}

func (s *fileSnapshot) currentLayout() Layout {
	return s.layout
}

func (s *fileSnapshot) directories(dir string) map[string]string {
	found := make(map[string]string)
	var walk func(at string)
	walk = func(at string) {
		e := s.entries[at]
		if e == nil || e.kind != entryDirectory {
			return
		}
		if _, skip := s.skipped[at]; skip {
			return
		}
		found[at] = e.identity
		for name := range e.names {
			walk(joinPath(at, name))
		}
	}
	walk(dir)
	return found
}

func (s *fileSnapshot) identity(path string) (string, bool) {
	e := s.entries[path]
	if e != nil && e.kind == entryDirectory {
		return e.identity, true
	}
	return "", false
}

// prepareScan snapshots read-only inputs under the watcher's lock so scanTargets can run lock-free.
type scanPlan struct {
	visited []ScanTarget
	served  []ScanTarget
	entries map[string]*snapshotEntry
	wanted  map[string]int
	skipped map[string]struct{}
}

func (s *fileSnapshot) planScan(targets []ScanTarget) scanPlan {
	unique := make(map[string]ScanTarget, len(targets))
	for _, t := range targets {
		unique[targetKey(t)] = t
	}
	placed := make(map[string]ScanTarget, len(unique))
	for _, t := range unique {
		asIs := s.holds(t) && (t.Kind == "tree" || !s.treeHolding(t.Path, func(*heldTarget) bool { return true }))
		at := t
		if !asIs {
			at = s.placed(t)
		}
		placed[targetKey(at)] = at
	}
	trees := make(map[string]ScanTarget)
	for _, t := range placed {
		if t.Kind == "tree" {
			trees[t.Path] = t
		}
	}
	visited := make([]ScanTarget, 0, len(placed))
	for _, t := range placed {
		if _, covered := s.treeAmong(trees, t); !covered {
			visited = append(visited, t)
		}
	}
	served := make([]ScanTarget, 0, len(unique))
	for _, t := range unique {
		if s.holds(t) {
			served = append(served, t)
		}
	}
	return scanPlan{
		visited: visited,
		served:  served,
		entries: maps.Clone(s.entries),
		wanted:  maps.Clone(s.wanted),
		skipped: maps.Clone(s.skipped),
	}
}

func (s *fileSnapshot) runPlan(plan scanPlan, mode scanMode, listing func(dir, identity string), ctx context.Context, reread map[string]struct{}) (*scanResult, error) {
	return scanTargets(
		plan.visited,
		plan.served,
		plan.entries,
		plan.wanted,
		s.reads,
		mode,
		reread,
		scanAround{skipped: plan.skipped, listing: listing},
		ctx,
	)
}

func (s *fileSnapshot) commit(scan *scanResult) commitResult {
	wanted := make([]string, 0, len(s.wanted))
	before := make([]*FileState, 0, len(s.wanted))
	for path := range s.wanted {
		wanted = append(wanted, path)
		before = append(before, s.state(path))
	}

	var entries []string
	var names map[string]map[string]struct{}
	var links map[string]*LinkTarget

	for path, update := range scan.updates {
		if !s.covered(path) {
			continue
		}
		next := s.settled(path, update)
		old := s.entries[path]
		if next == nil {
			delete(s.entries, path)
		} else {
			s.entries[path] = next
		}
		if changedEntry(old, next) && s.scannedOver(path) {
			entries = append(entries, path)
		}
		var listed map[string]struct{}
		if next != nil && next.kind == entryDirectory {
			listed = next.names
		}
		oldKind := entryKind("")
		if old != nil {
			oldKind = old.kind
		}
		nextKind := entryKind("")
		if next != nil {
			nextKind = next.kind
		}
		if oldKind != nextKind || (oldKind == entryDirectory && !sameMapPtr(old.names, listed)) {
			if names == nil {
				names = maps.Clone(s.layout.Names)
			}
			if next != nil && next.kind == entryDirectory {
				names[path] = listed
			} else {
				delete(names, path)
			}
		}
		var oldTarget string
		var oldHasLink bool
		if old != nil && old.kind == entryLink && old.hasLink {
			oldTarget, oldHasLink = old.target, true
		}
		var nextTarget string
		var nextHasLink bool
		if next != nil && next.kind == entryLink && next.hasLink {
			nextTarget, nextHasLink = next.target, true
		}
		if oldHasLink != nextHasLink || oldTarget != nextTarget {
			if links == nil {
				links = maps.Clone(s.layout.Links)
			}
			if !nextHasLink {
				delete(links, path)
			} else {
				links[path] = &LinkTarget{Target: nextTarget}
			}
		}
	}

	if names != nil || links != nil {
		n := s.layout.Names
		if names != nil {
			n = names
		}
		l := s.layout.Links
		if links != nil {
			l = links
		}
		s.layout = Layout{Names: n, Links: l}
	}

	for _, t := range scan.targets {
		h, ok := s.targets[targetKey(t)]
		if !ok {
			continue
		}
		h.scanned = true
		_, h.answered = scan.answered[t.Path]
	}

	var content []string
	for i, path := range wanted {
		if !sameState(s.state(path), before[i]) {
			content = append(content, path)
		}
	}

	unreadSet := make(map[string]struct{}, len(scan.unread))
	for _, p := range scan.unread {
		unreadSet[p] = struct{}{}
	}
	var due []string
	for path, update := range scan.updates {
		if update == nil || update.kind != entryFile || update.content != nil {
			continue
		}
		if _, wasUnread := unreadSet[path]; wasUnread {
			continue
		}
		if _, isWanted := s.wanted[path]; !isWanted {
			continue
		}
		e := s.entries[path]
		if e != nil && e.kind == entryFile && e.content == nil {
			due = append(due, path)
		}
	}
	return commitResult{
		changes: FileChanges{Content: content, Entries: entries},
		due:     due,
	}
}

func (s *fileSnapshot) clear() {
	clear(s.entries)
	s.layout = emptyLayout
	clear(s.wanted)
	clear(s.targets)
}

func (s *fileSnapshot) settled(path string, update *snapshotEntry) *snapshotEntry {
	if update != nil && update.kind == entryDirectory && update.names != nil && !s.lists(path) {
		return &snapshotEntry{kind: entryDirectory, identity: update.identity}
	}
	if update == nil || update.kind != entryFile || update.content == nil {
		return update
	}
	if _, isWanted := s.wanted[path]; isWanted {
		return update
	}
	return &snapshotEntry{kind: entryFile, stamp: update.stamp}
}

func (s *fileSnapshot) absent(path string) bool {
	if !s.scannedOver(path) {
		return false
	}
	for at := path; ; {
		if s.answeredGone(at) {
			return true
		}
		parent := filepath.Dir(at)
		if at == parent {
			return true
		}
		at = parent
		if e, ok := s.entries[at]; ok {
			if e.kind == entryDirectory {
				return e.names != nil
			}
			return e.kind != entryUnknown
		}
	}
}

func (s *fileSnapshot) answeredGone(path string) bool {
	for _, kind := range []string{"tree", "directory"} {
		h, ok := s.targets[targetKey(ScanTarget{Kind: kind, Path: path})]
		if ok && h.scanned && h.answered {
			return true
		}
	}
	return false
}

func (s *fileSnapshot) lists(path string) bool {
	if _, ok := s.targets[targetKey(ScanTarget{Kind: "directory", Path: path})]; ok {
		return true
	}
	if _, skip := s.skipped[path]; skip {
		return false
	}
	return s.treeHolding(path, func(*heldTarget) bool { return true })
}

func (s *fileSnapshot) coveredBy(target ScanTarget) []string {
	var paths []string
	var walk func(path string, below bool)
	walk = func(path string, below bool) {
		e := s.entries[path]
		if e == nil {
			return
		}
		paths = append(paths, path)
		if e.kind != entryDirectory || !below {
			return
		}
		for name := range e.names {
			walk(joinPath(path, name), target.Kind == "tree")
		}
	}
	walk(target.Path, true)
	return paths
}

func (s *fileSnapshot) covered(path string) bool {
	return s.holding(path, func(*heldTarget) bool { return true })
}

func (s *fileSnapshot) scannedOver(path string) bool {
	return s.holding(path, func(h *heldTarget) bool { return h.scanned })
}

func (s *fileSnapshot) holding(path string, accept func(*heldTarget) bool) bool {
	for _, dir := range []string{path, filepath.Dir(path)} {
		if h, ok := s.targets[targetKey(ScanTarget{Kind: "directory", Path: dir})]; ok && accept(h) {
			return true
		}
	}
	return s.treeHolding(path, accept)
}

func (s *fileSnapshot) treeHolding(path string, accept func(*heldTarget) bool) bool {
	for at := path; ; at = filepath.Dir(at) {
		if h, ok := s.targets[targetKey(ScanTarget{Kind: "tree", Path: at})]; ok && accept(h) && s.covers(h.target, path) {
			return true
		}
		if at == filepath.Dir(at) {
			return false
		}
	}
}

func (s *fileSnapshot) covers(target ScanTarget, path string) bool {
	return covers(target, path) && (target.Kind != "tree" || !s.skips(path))
}

func (s *fileSnapshot) treeAmong(trees map[string]ScanTarget, target ScanTarget) (ScanTarget, bool) {
	if _, skip := s.skipped[target.Path]; skip {
		return ScanTarget{}, false
	}
	for at := target.Path; ; at = filepath.Dir(at) {
		if tree, ok := trees[at]; ok && tree != target && s.covers(tree, target.Path) {
			return tree, true
		}
		if at == filepath.Dir(at) {
			return ScanTarget{}, false
		}
	}
}

func (s *fileSnapshot) placed(part ScanTarget) ScanTarget {
	for at := part.Path; ; {
		up := filepath.Dir(at)
		if up == at {
			return part
		}
		e := s.entries[up]
		if e != nil && e.kind == entryDirectory && e.names != nil {
			if at == part.Path {
				return part
			}
			return ScanTarget{Kind: "tree", Path: at}
		}
		at = up
	}
}

func (s *fileSnapshot) beneath(path string) []string {
	var paths []string
	var walk func(at string)
	walk = func(at string) {
		e := s.entries[at]
		if e == nil {
			return
		}
		paths = append(paths, at)
		if e.kind == entryDirectory {
			for name := range e.names {
				walk(joinPath(at, name))
			}
		}
	}
	walk(path)
	return paths
}

// FilesIn returns every non-directory entry under directory dir in layout (absolute paths).
func FilesIn(layout Layout, dir string) map[string]struct{} {
	files := make(map[string]struct{})
	var walk func(at string)
	walk = func(at string) {
		for name := range layout.Names[at] {
			p := joinPath(at, name)
			if _, isDir := layout.Names[p]; isDir {
				walk(p)
			} else {
				files[p] = struct{}{}
			}
		}
	}
	walk(dir)
	return files
}

func stateOf(e *snapshotEntry) *FileState {
	switch e.kind {
	case entryFile:
		return e.content
	case entryLink:
		if !e.hasLink {
			return nil
		}
		return &FileState{Kind: "link", Target: e.target}
	case entryUnknown:
		return nil
	default:
		return otherState
	}
}

func changedEntry(old, next *snapshotEntry) bool {
	if old == nil || next == nil {
		return old != next
	}
	if old.kind != next.kind {
		return true
	}
	if old.kind != entryDirectory {
		return false
	}
	return old.identity != next.identity || (old.names == nil && next.names != nil)
}
