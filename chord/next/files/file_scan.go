package files

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Ports packages/chord/src/node/files/file-scan.ts.

// FileState is what a wanted path holds as last seen: a file's bytes' hash, a link's target, nothing, or something else.
type FileState struct {
	Kind   string // "file", "link", "gone", "other"
	Hash   string // populated when Kind == "file"
	Target string // populated when Kind == "link"
}

// sameState reports whether two FileState pointers hold the same state, field by field.
func sameState(a, b *FileState) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.Kind != b.Kind {
		return false
	}
	switch a.Kind {
	case "file":
		return a.Hash == b.Hash
	case "link":
		return a.Target == b.Target
	default:
		return true
	}
}

type scanMode string

const (
	scanSweep  scanMode = "sweep"
	scanVerify scanMode = "verify"
)

type entryKind string

const (
	entryDirectory entryKind = "directory"
	entryFile      entryKind = "file"
	entryLink      entryKind = "link"
	entryOther     entryKind = "other"
	entryUnknown   entryKind = "unknown"
)

type snapshotEntry struct {
	kind     entryKind
	identity string
	names    map[string]struct{} // nil when unlisted
	stamp    string
	content  *FileState // nil when unwanted or unread
	target   string
	hasLink  bool
	racy     bool
}

type scanResult struct {
	targets  []ScanTarget
	updates  map[string]*snapshotEntry // nil value means gone
	answered map[string]struct{}
	read     map[string]struct{}
	unread   []string
	err      error
}

type scanAround struct {
	skipped map[string]struct{}
	listing func(dir, identity string)
}

const racyNs int64 = 5_000_000_000

type scanDepth string

const (
	depthTree    scanDepth = "tree"
	depthEntries scanDepth = "entries"
	depthNone    scanDepth = "none"
)

type visitOutcome string

const (
	outcomeThere   visitOutcome = "there"
	outcomeGone    visitOutcome = "gone"
	outcomeUnknown visitOutcome = "unknown"
)

var (
	otherState = &FileState{Kind: "other"}
	goneState  = &FileState{Kind: "gone"}
)

type visitFuture struct {
	done    chan struct{}
	outcome visitOutcome
}

type scanRun struct {
	mu      sync.Mutex
	updates map[string]*snapshotEntry
	read    map[string]struct{}
	unread  []string
	err     error
	removed map[string]struct{}
	listed  map[string]map[string]struct{}
	visits  map[string]*visitFuture

	depths  map[string]scanDepth
	entries map[string]*snapshotEntry
	wanted  map[string]int
	reads   *ContentReads
	mode    scanMode
	reread  map[string]struct{}
	around  scanAround
	ctx     context.Context
}

func scanTargets(
	targets []ScanTarget,
	served []ScanTarget,
	entries map[string]*snapshotEntry,
	wanted map[string]int,
	reads *ContentReads,
	mode scanMode,
	reread map[string]struct{},
	around scanAround,
	ctx context.Context,
) (*scanResult, error) {
	depths := make(map[string]scanDepth, len(targets))
	for _, t := range targets {
		if t.Kind == "tree" {
			depths[t.Path] = depthTree
		} else if _, exists := depths[t.Path]; !exists {
			depths[t.Path] = depthEntries
		}
	}
	run := &scanRun{
		updates: make(map[string]*snapshotEntry),
		read:    make(map[string]struct{}),
		removed: make(map[string]struct{}),
		listed:  make(map[string]map[string]struct{}),
		visits:  make(map[string]*visitFuture),
		depths:  depths,
		entries: entries,
		wanted:  wanted,
		reads:   reads,
		mode:    mode,
		reread:  reread,
		around:  around,
		ctx:     ctx,
	}

	var wg sync.WaitGroup
	for _, t := range targets {
		wg.Add(1)
		//portlint:allow gorecover internal filesystem scan without user callbacks; panics should not be silently swallowed
		go func(p string) {
			defer wg.Done()
			run.visit(p, depthNone)
		}(t.Path)
	}
	wg.Wait()

	if ctxEnded(ctx) {
		return nil, ctxReason(ctx)
	}

	run.joinParents(targets)
	run.dropRemoved()
	run.noteAbsences()

	answered := make(map[string]struct{}, len(served))
	for _, t := range served {
		if run.outcome(t.Path) != outcomeUnknown {
			answered[t.Path] = struct{}{}
		}
	}
	return &scanResult{
		targets:  served,
		updates:  run.updates,
		answered: answered,
		read:     run.read,
		unread:   run.unread,
		err:      run.err,
	}, nil
}

func (r *scanRun) visit(path string, inherited scanDepth) visitOutcome {
	r.mu.Lock()
	if f, ok := r.visits[path]; ok {
		r.mu.Unlock()
		<-f.done
		return f.outcome
	}
	f := &visitFuture{done: make(chan struct{})}
	r.visits[path] = f
	r.mu.Unlock()

	out := r.entry(path, r.depthOf(path, inherited))
	f.outcome = out
	close(f.done)
	return out
}

func (r *scanRun) outcome(path string) visitOutcome {
	r.mu.Lock()
	f, ok := r.visits[path]
	r.mu.Unlock()
	if !ok {
		return outcomeUnknown
	}
	<-f.done
	return f.outcome
}

func (r *scanRun) depthOf(path string, inherited scanDepth) scanDepth {
	if _, skip := r.around.skipped[path]; skip {
		if d, ok := r.depths[path]; ok {
			return d
		}
		return depthNone
	}
	if inherited == depthTree {
		return depthTree
	}
	if d, ok := r.depths[path]; ok {
		return d
	}
	return inherited
}

func (r *scanRun) entry(path string, depth scanDepth) visitOutcome {
	before := r.entries[path]
	stat, ok := r.reads.Stat(path, r.ctx)
	if !ok {
		return outcomeUnknown
	}
	if stat.Kind == "unknown" {
		return r.noAnswer(path, before, stat.Error)
	}
	if stat.Kind == "gone" {
		return r.gone(path)
	}
	info := stat.Stats
	mode := info.Mode()
	if mode.IsDir() {
		id := identityOf(info)
		if depth == depthNone {
			var names map[string]struct{}
			if before != nil && before.kind == entryDirectory {
				names = before.names
			}
			r.update(path, before, &snapshotEntry{kind: entryDirectory, identity: id, names: names})
			return outcomeThere
		}
		return r.directory(path, id, depth, before)
	}
	if before != nil && before.kind == entryDirectory {
		r.goneBeneath(before, path)
	}
	stamp, mtimeNs := stampOf(info)
	if mode&os.ModeSymlink != 0 {
		return r.link(path, stamp, mtimeNs, before)
	}
	if !mode.IsRegular() {
		r.update(path, before, &snapshotEntry{kind: entryOther, stamp: stamp})
		return outcomeThere
	}
	return r.file(path, stamp, mtimeNs, before)
}

func (r *scanRun) directory(path, identity string, depth scanDepth, before *snapshotEntry) visitOutcome {
	var previous map[string]struct{}
	if before != nil && before.kind == entryDirectory {
		previous = before.names
	}
	if r.around.listing != nil {
		r.around.listing(path, identity)
	}
	listing, ok := r.reads.List(path, r.ctx)
	if !ok {
		return outcomeUnknown
	}
	if listing.Kind == "unknown" {
		r.update(path, before, &snapshotEntry{kind: entryDirectory, identity: identity, names: previous})
		r.unanswered(path, listing.Error)
		return outcomeThere
	}
	if listing.Kind == "gone" {
		return r.gone(path)
	}
	listed := make([]string, 0, len(listing.Names))
	present := make(map[string]struct{}, len(listing.Names))
	for _, name := range listing.Names {
		if _, ign := Ignored[name]; ign {
			continue
		}
		listed = append(listed, name)
		present[name] = struct{}{}
	}
	r.mu.Lock()
	r.listed[path] = present
	r.mu.Unlock()

	for name := range previous {
		if _, ok := present[name]; !ok {
			r.gone(joinPath(path, name))
		}
	}

	below := depthNone
	if depth == depthTree {
		below = depthTree
	}
	outcomes := make([]visitOutcome, len(listed))
	var wg sync.WaitGroup
	for i, name := range listed {
		wg.Add(1)
		//portlint:allow gorecover internal filesystem scan without user callbacks; panics should not be silently swallowed
		go func(idx int, child string) {
			defer wg.Done()
			outcomes[idx] = r.visit(child, below)
		}(i, joinPath(path, name))
	}
	wg.Wait()

	names := make(map[string]struct{}, len(listed))
	for i, name := range listed {
		if outcomes[i] != outcomeGone {
			names[name] = struct{}{}
		}
	}
	kept := names
	if previous != nil && sameSet(previous, names) {
		kept = previous
	}
	r.update(path, before, &snapshotEntry{kind: entryDirectory, identity: identity, names: kept})
	return outcomeThere
}

func (r *scanRun) file(path, stamp string, mtimeNs int64, before *snapshotEntry) visitOutcome {
	var old *snapshotEntry
	if before != nil && before.kind == entryFile {
		old = before
	}
	if _, isWanted := r.wanted[path]; !isWanted {
		if old == nil || old.stamp != stamp || old.content != nil {
			r.update(path, before, &snapshotEntry{kind: entryFile, stamp: stamp})
		}
		return outcomeThere
	}
	_, forceReread := r.reread[path]
	trusted := r.mode == scanSweep && !forceReread
	if trusted && old != nil && old.stamp == stamp && old.content != nil && !old.racy {
		return outcomeThere
	}
	readAt := time.Now().UnixNano()
	read, ok := r.reads.Read(path, r.ctx)
	if !ok {
		return outcomeUnknown
	}
	if read.Kind == "unknown" {
		if old == nil {
			r.update(path, before, &snapshotEntry{kind: entryFile, stamp: stamp})
		}
		r.unanswered(path, read.Error)
		return outcomeThere
	}
	if read.Kind == "gone" {
		return r.gone(path)
	}
	content := otherState
	if read.Kind == "bytes" {
		content = &FileState{Kind: "file", Hash: read.Hash}
	}
	r.update(path, before, &snapshotEntry{
		kind:    entryFile,
		stamp:   stamp,
		content: content,
		racy:    mtimeNs > readAt-racyNs,
	})
	r.noteRead(path)
	return outcomeThere
}

func (r *scanRun) link(path, stamp string, mtimeNs int64, before *snapshotEntry) visitOutcome {
	var old *snapshotEntry
	if before != nil && before.kind == entryLink {
		old = before
	}
	_, isWanted := r.wanted[path]
	_, forceReread := r.reread[path]
	trusted := (r.mode == scanSweep && !forceReread) || !isWanted
	if trusted && old != nil && old.stamp == stamp && old.hasLink && !old.racy {
		return outcomeThere
	}
	readAt := time.Now().UnixNano()
	read, ok := r.reads.Readlink(path, r.ctx)
	if !ok {
		return outcomeUnknown
	}
	if read.Kind == "unknown" {
		if old == nil {
			r.update(path, before, &snapshotEntry{kind: entryLink, stamp: stamp})
		}
		r.unanswered(path, read.Error)
		return outcomeThere
	}
	if read.Kind == "gone" {
		return r.gone(path)
	}
	r.update(path, before, &snapshotEntry{
		kind:    entryLink,
		stamp:   stamp,
		target:  read.Target,
		hasLink: true,
		racy:    mtimeNs > readAt-racyNs,
	})
	r.noteRead(path)
	return outcomeThere
}

func (r *scanRun) update(path string, before, next *snapshotEntry) {
	if before != nil && sameEntry(before, next) {
		return
	}
	r.mu.Lock()
	r.updates[path] = next
	r.mu.Unlock()
}

func (r *scanRun) gone(path string) visitOutcome {
	r.mu.Lock()
	r.removed[path] = struct{}{}
	if _, ok := r.reread[path]; ok {
		r.read[path] = struct{}{}
	}
	r.dropLocked(path)
	r.mu.Unlock()
	return outcomeGone
}

func (r *scanRun) joinParents(targets []ScanTarget) {
	for _, t := range targets {
		parent := filepath.Dir(t.Path)
		if parent == t.Path {
			continue
		}
		if _, wasListed := r.listed[parent]; wasListed {
			continue
		}
		entry, inUpdates := r.updates[parent]
		if !inUpdates {
			entry = r.entries[parent]
		}
		if entry == nil || entry.kind != entryDirectory || entry.names == nil {
			continue
		}
		name := filepath.Base(t.Path)
		if _, ign := Ignored[name]; ign {
			continue
		}
		out := r.outcome(t.Path)
		_, has := entry.names[name]
		if (out == outcomeThere) == has || out == outcomeUnknown {
			continue
		}
		names := make(map[string]struct{}, len(entry.names)+1)
		for k := range entry.names {
			names[k] = struct{}{}
		}
		if out == outcomeThere {
			names[name] = struct{}{}
		} else {
			delete(names, name)
		}
		cp := *entry
		cp.names = names
		r.updates[parent] = &cp
	}
}

func (r *scanRun) dropRemoved() {
	for path := range r.removed {
		r.dropLocked(path)
	}
}

func (r *scanRun) noteAbsences() {
	for path := range r.reread {
		if _, ok := r.read[path]; ok {
			continue
		}
		for at := path; at != filepath.Dir(at); at = filepath.Dir(at) {
			if _, ok := r.removed[at]; ok {
				r.read[path] = struct{}{}
				break
			}
			names, ok := r.listed[filepath.Dir(at)]
			if !ok {
				continue
			}
			if _, present := names[filepath.Base(at)]; !present {
				r.read[path] = struct{}{}
			}
			break
		}
	}
}

func (r *scanRun) dropLocked(path string) {
	before := r.entries[path]
	staged := r.updates[path]
	if before == nil {
		delete(r.updates, path)
	} else {
		r.updates[path] = nil
	}
	for _, e := range []*snapshotEntry{before, staged} {
		if e != nil && e.kind == entryDirectory {
			for name := range e.names {
				r.dropLocked(joinPath(path, name))
			}
		}
	}
}

func (r *scanRun) noteRead(path string) {
	if _, ok := r.reread[path]; ok {
		r.mu.Lock()
		r.read[path] = struct{}{}
		r.mu.Unlock()
	}
}

func (r *scanRun) goneBeneath(before *snapshotEntry, path string) {
	for name := range before.names {
		r.gone(joinPath(path, name))
	}
}

func (r *scanRun) noAnswer(path string, before *snapshotEntry, err error) visitOutcome {
	r.unanswered(path, err)
	if before != nil && before.kind != entryUnknown {
		return outcomeThere
	}
	r.update(path, before, &snapshotEntry{kind: entryUnknown})
	return outcomeUnknown
}

func (r *scanRun) unanswered(path string, err error) {
	r.mu.Lock()
	r.unread = append(r.unread, path)
	r.err = err
	r.mu.Unlock()
}

func sameEntry(a, b *snapshotEntry) bool {
	if a.kind != b.kind {
		return false
	}
	switch a.kind {
	case entryDirectory:
		// Same map pointer identity (or both nil).
		return a.identity == b.identity && sameMapPtr(a.names, b.names)
	case entryFile:
		return a.stamp == b.stamp && a.racy == b.racy && sameState(a.content, b.content)
	case entryLink:
		return a.stamp == b.stamp && a.hasLink == b.hasLink && a.target == b.target && a.racy == b.racy
	case entryOther:
		return a.stamp == b.stamp
	case entryUnknown:
		return true
	default:
		return false
	}
}

func sameMapPtr(a, b map[string]struct{}) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	// In Go, maps are not comparable with ==; compare by checking sameSet only when both are non-nil,
	// because scanRun.directory already preserves `previous` when sameSet(previous, names) holds.
	return sameSet(a, b)
}
