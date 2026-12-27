package files

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

// Ports packages/chord/src/node/files/file-watcher.ts (decision "One file watcher: changed is what differs from what runs"; design §21).

const debounceDuration = 50 * time.Millisecond

var errWatcherClosed = errors.New("files: the watcher closed")

// FileWatcherOptions configures what a FileWatcher reports.
type FileWatcherOptions struct {
	// Changed is called when a committed scan changed wanted paths or entries.
	Changed func(changes FileChanges)
	// Failed is called once if filesystem watching fails; every watch stops, sweeps still scan.
	Failed func(err error)
	// Unread is called once per scan when paths could not be read for want of descriptors.
	Unread func(paths []string, err error)
}

type scanSettlement struct {
	once sync.Once
	done chan struct{}
	read map[string]struct{}
	err  error
}

func newSettlement() *scanSettlement {
	return &scanSettlement{done: make(chan struct{})}
}

func (s *scanSettlement) resolve(read map[string]struct{}) {
	s.once.Do(func() {
		s.read = read
		close(s.done)
	})
}

func (s *scanSettlement) reject(err error) {
	s.once.Do(func() {
		s.err = err
		close(s.done)
	})
}

type dirWatch struct {
	identity string
}

// FileWatcher watches trees and directories, maintains a snapshot of what is there, and tracks wanted paths' contents.
type FileWatcher struct {
	options  FileWatcherOptions
	reads    *ContentReads
	snapshot *fileSnapshot

	mu          sync.Mutex
	pending     map[string]ScanTarget
	verifying   bool
	rereads     map[string]struct{}
	next        *scanSettlement
	running     bool
	timer       *time.Timer
	fsWatcher   *fsnotify.Watcher
	watches     map[string]dirWatch
	watchedWays map[string]struct{}
	toRead      map[string]struct{}
	suspects    map[string]struct{}
	watchFailed bool
	closed      bool

	ctx    context.Context
	cancel context.CancelCauseFunc
	wg     sync.WaitGroup
}

// NewFileWatcher creates a FileWatcher with the given callbacks.
func NewFileWatcher(options FileWatcherOptions) *FileWatcher {
	reads := NewContentReads()
	//portlint:allow ctxbackground FileWatcher owns its lifetime context, cancelled by Close()
	ctx, cancel := context.WithCancelCause(context.Background())
	return &FileWatcher{
		options:     options,
		reads:       reads,
		snapshot:    newFileSnapshot(reads),
		pending:     make(map[string]ScanTarget),
		rereads:     make(map[string]struct{}),
		next:        newSettlement(),
		watches:     make(map[string]dirWatch),
		watchedWays: make(map[string]struct{}),
		toRead:      make(map[string]struct{}),
		suspects:    make(map[string]struct{}),
		ctx:         ctx,
		cancel:      cancel,
	}
}

// Reads returns the watcher's shared ContentReads limiter.
func (w *FileWatcher) Reads() *ContentReads {
	return w.reads
}

// WatchTree watches the tree at path (incrementing its hold count); its first scan comes soon.
func (w *FileWatcher) WatchTree(path string) {
	w.hold(ScanTarget{Kind: "tree", Path: filepath.Clean(path)})
}

// UnwatchTree releases one hold of the tree at path.
func (w *FileWatcher) UnwatchTree(path string) {
	w.unhold(ScanTarget{Kind: "tree", Path: filepath.Clean(path)})
}

// WatchDirectory watches the directory at path alone (its own entries).
func (w *FileWatcher) WatchDirectory(path string) {
	w.hold(ScanTarget{Kind: "directory", Path: filepath.Clean(path)})
}

// UnwatchDirectory releases one hold of the directory at path.
func (w *FileWatcher) UnwatchDirectory(path string) {
	w.unhold(ScanTarget{Kind: "directory", Path: filepath.Clean(path)})
}

// Want wants the contents of path (incrementing its hold count); schedules a scan if an unread file is there.
func (w *FileWatcher) Want(path string) {
	path = filepath.Clean(path)
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return
	}
	if !w.snapshot.want(path) {
		return
	}
	w.toRead[filepath.Dir(path)] = struct{}{}
	w.scheduleLocked()
}

// Release releases one want of path; with its last, a file's hash is dropped.
func (w *FileWatcher) Release(path string) {
	path = filepath.Clean(path)
	w.mu.Lock()
	w.snapshot.release(path)
	w.mu.Unlock()
}

// State returns what wanted path holds as last seen, or nil while nothing says.
func (w *FileWatcher) State(path string) *FileState {
	path = filepath.Clean(path)
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.snapshot.state(path)
}

// Tracked returns how many targets and wanted paths the watcher holds.
func (w *FileWatcher) Tracked() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.snapshot.tracked()
}

// Layout returns the immutable layout as of the last commit.
func (w *FileWatcher) Layout() Layout {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.snapshot.currentLayout()
}

// ScannedOver waits until a target covering path has had its first scan (returning at once when none covers it).
func (w *FileWatcher) ScannedOver(path string, ctx context.Context) error {
	path = filepath.Clean(path)
	for {
		w.mu.Lock()
		covering := w.snapshot.covering(path)
		var unscanned []ScanTarget
		for _, t := range covering {
			if !w.snapshot.scanned(t) {
				unscanned = append(unscanned, t)
			}
		}
		w.mu.Unlock()
		if len(covering) == 0 || len(unscanned) < len(covering) {
			return nil
		}
		if _, err := w.scan(unscanned, scanSweep, ctx, nil); err != nil {
			return err
		}
	}
}

// Listed waits until directory path is listed in the layout.
func (w *FileWatcher) Listed(path string, ctx context.Context) error {
	path = filepath.Clean(path)
	if err := w.ScannedOver(path, ctx); err != nil {
		return err
	}
	w.mu.Lock()
	if w.snapshot.currentLayout().Names[path] != nil {
		w.mu.Unlock()
		return nil
	}
	covering := w.snapshot.covering(path)
	w.mu.Unlock()
	if len(covering) > 0 {
		_, err := w.scan(covering, scanSweep, ctx, nil)
		return err
	}
	return nil
}

// Rescan scans parts (each a subtree, directory, or entry) covered by held targets.
func (w *FileWatcher) Rescan(parts []ScanTarget, ctx context.Context) error {
	w.mu.Lock()
	covered := w.coveredLocked(parts)
	w.mu.Unlock()
	_, err := w.scan(covered, scanSweep, ctx, nil)
	return err
}

// Reread scans the wanted paths regardless of their stamps and returns the set of asked paths read or found gone.
func (w *FileWatcher) Reread(paths []string, ctx context.Context) (map[string]struct{}, error) {
	asked := make([]string, len(paths))
	parts := make([]ScanTarget, len(paths))
	for i, p := range paths {
		cp := filepath.Clean(p)
		asked[i] = cp
		parts[i] = ScanTarget{Kind: "directory", Path: cp}
	}
	w.mu.Lock()
	covered := w.coveredLocked(parts)
	w.mu.Unlock()
	return w.scan(covered, scanSweep, ctx, asked)
}

// Skip skips the contents of dirs from now on: each stays its parent's entry, but no tree lists or watches it.
func (w *FileWatcher) Skip(dirs map[string]struct{}) {
	cleaned := make(map[string]struct{}, len(dirs))
	for d := range dirs {
		cleaned[filepath.Clean(d)] = struct{}{}
	}
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	returned := w.snapshot.skip(cleaned)
	if returned {
		for _, t := range w.snapshot.targetList() {
			if t.Kind == "tree" {
				w.requestLocked(t)
			}
		}
	}
	failedErr := w.reconcileLocked()
	w.mu.Unlock()
	if failedErr != nil && w.options.Failed != nil {
		w.options.Failed(failedErr)
	}
}

// Sweep runs a scan of every target starting after the call, reading wanted files whose stamps ask for it.
func (w *FileWatcher) Sweep(ctx context.Context) error {
	w.mu.Lock()
	targets := w.snapshot.targetList()
	w.mu.Unlock()
	_, err := w.scan(targets, scanSweep, ctx, nil)
	return err
}

// Verify runs a scan of every target starting after the call, reading every wanted path regardless of stamp.
func (w *FileWatcher) Verify(ctx context.Context) error {
	w.mu.Lock()
	targets := w.snapshot.targetList()
	w.mu.Unlock()
	_, err := w.scan(targets, scanVerify, ctx, nil)
	return err
}

// Close stops watching and scanning, rejects waiting scans, and forgets everything seen.
func (w *FileWatcher) Close() {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	w.closed = true
	w.cancel(errWatcherClosed)
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
	fsw := w.closeWatchesLocked()
	clear(w.pending)
	clear(w.rereads)
	clear(w.toRead)
	w.snapshot.clear()
	done := w.next
	w.next = newSettlement()
	w.mu.Unlock()

	if fsw != nil {
		_ = fsw.Close()
	}
	done.reject(errWatcherClosed)
	w.wg.Wait()
}

func (w *FileWatcher) hold(target ScanTarget) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return
	}
	if w.snapshot.hold(target) {
		w.requestLocked(target)
	}
}

func (w *FileWatcher) unhold(target ScanTarget) {
	w.mu.Lock()
	if !w.snapshot.unhold(target) {
		w.mu.Unlock()
		return
	}
	failedErr := w.reconcileLocked()
	w.mu.Unlock()
	if failedErr != nil && w.options.Failed != nil {
		w.options.Failed(failedErr)
	}
}

func (w *FileWatcher) coveredLocked(parts []ScanTarget) []ScanTarget {
	var out []ScanTarget
	for _, p := range parts {
		cp := ScanTarget{Kind: p.Kind, Path: filepath.Clean(p.Path)}
		if len(w.snapshot.covering(cp.Path)) > 0 {
			out = append(out, cp)
		}
	}
	return out
}

func (w *FileWatcher) scan(targets []ScanTarget, mode scanMode, ctx context.Context, rereads []string) (map[string]struct{}, error) {
	if ctxEnded(ctx) {
		return nil, ctxReason(ctx)
	}
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return nil, errWatcherClosed
	}
	if len(targets) == 0 {
		w.mu.Unlock()
		return map[string]struct{}{}, nil
	}
	for _, t := range targets {
		w.pending[targetKey(t)] = t
	}
	for _, p := range rereads {
		w.rereads[p] = struct{}{}
	}
	if mode == scanVerify {
		w.verifying = true
	}
	next := w.next
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
	w.startRunLocked()
	w.mu.Unlock()

	if ctx == nil {
		<-next.done
		return next.read, next.err
	}
	select {
	case <-next.done:
		return next.read, next.err
	case <-ctx.Done():
		return nil, ctxReason(ctx)
	case <-w.ctx.Done():
		return nil, errWatcherClosed
	}
}

func (w *FileWatcher) requestLocked(target ScanTarget) {
	w.pending[targetKey(target)] = target
	w.scheduleLocked()
}

func (w *FileWatcher) scheduleLocked() {
	if w.timer != nil || w.running || w.closed {
		return
	}
	w.timer = time.AfterFunc(debounceDuration, func() {
		w.mu.Lock()
		w.timer = nil
		if !w.closed {
			w.startRunLocked()
		}
		w.mu.Unlock()
	})
}

func (w *FileWatcher) startRunLocked() {
	if w.running || w.closed {
		return
	}
	w.running = true
	w.wg.Add(1)
	//portlint:allow golifetime owned by w.wg and stopped by w.ctx/Close()
	go w.runLoop()
}

func (w *FileWatcher) runLoop() {
	defer w.wg.Done()
	for {
		if !w.round() {
			w.mu.Lock()
			w.running = false
			restart := !w.closed && (len(w.pending) > 0 || len(w.toRead) > 0)
			if restart {
				w.running = true
			}
			w.mu.Unlock()
			if !restart {
				return
			}
		}
	}
}

func (w *FileWatcher) round() bool {
	w.mu.Lock()
	for dir := range w.toRead {
		t := ScanTarget{Kind: "directory", Path: dir}
		w.pending[targetKey(t)] = t
	}
	clear(w.toRead)

	if len(w.pending) == 0 || w.closed {
		w.mu.Unlock()
		return false
	}

	var targets []ScanTarget
	for _, t := range w.pending {
		if w.snapshot.holds(t) || len(w.snapshot.covering(t.Path)) > 0 {
			targets = append(targets, t)
		}
	}
	clear(w.pending)

	mode := scanSweep
	if w.verifying {
		mode = scanVerify
	}
	w.verifying = false
	rereads := w.rereads
	w.rereads = make(map[string]struct{})
	done := w.next
	w.next = newSettlement()

	if len(targets) == 0 {
		w.mu.Unlock()
		done.resolve(map[string]struct{}{})
		return true
	}

	failedErr := w.watchAheadLocked(targets)
	plan := w.snapshot.planScan(targets)
	w.mu.Unlock()

	if failedErr != nil && w.options.Failed != nil {
		w.options.Failed(failedErr)
	}

	listing := func(dir, identity string) {
		w.mu.Lock()
		fErr := w.watchListedLocked(dir, identity)
		w.mu.Unlock()
		if fErr != nil && w.options.Failed != nil {
			w.options.Failed(fErr)
		}
	}

	scan, err := w.snapshot.runPlan(plan, mode, listing, w.ctx, rereads)
	if err != nil {
		done.reject(err)
		return false
	}

	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		done.reject(errWatcherClosed)
		return false
	}
	res := w.snapshot.commit(scan)
	for _, p := range res.due {
		w.toRead[filepath.Dir(p)] = struct{}{}
	}
	reconcileFailed := w.reconcileLocked()
	w.mu.Unlock()

	if reconcileFailed != nil && w.options.Failed != nil {
		w.options.Failed(reconcileFailed)
	}
	if len(scan.unread) > 0 && w.options.Unread != nil {
		w.options.Unread(scan.unread, scan.err)
	}
	if (len(res.changes.Content) > 0 || len(res.changes.Entries) > 0) && w.options.Changed != nil {
		w.options.Changed(res.changes)
	}
	done.resolve(scan.read)
	return true
}

func (w *FileWatcher) ensureFSWatcherLocked() (*fsnotify.Watcher, error) {
	if w.fsWatcher != nil {
		return w.fsWatcher, nil
	}
	fsw, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	w.fsWatcher = fsw
	w.wg.Add(1)
	//portlint:allow golifetime owned by w.wg and stopped by closing fsw in Close()
	go w.watchEvents(fsw)
	return fsw, nil
}

func (w *FileWatcher) watchEvents(fsw *fsnotify.Watcher) {
	defer w.wg.Done()
	for {
		select {
		case ev, ok := <-fsw.Events:
			if !ok {
				return
			}
			dir := filepath.Dir(ev.Name)
			name := filepath.Base(ev.Name)
			w.handleEvent(dir, name)
		case err, ok := <-fsw.Errors:
			if !ok {
				return
			}
			w.mu.Lock()
			if isExhaustedErr(err) {
				fErr := w.stopWatchingLocked(err)
				w.mu.Unlock()
				if fErr != nil && w.options.Failed != nil {
					w.options.Failed(fErr)
				}
				return
			}
			w.mu.Unlock()
		case <-w.ctx.Done():
			return
		}
	}
}

func (w *FileWatcher) handleEvent(dir, name string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return
	}
	var parts []string
	if name != "" {
		parts = strings.FieldsFunc(name, func(r rune) bool { return r == '/' || r == '\\' })
		for _, p := range parts {
			if _, ign := Ignored[p]; ign {
				return
			}
		}
		named := filepath.Join(dir, parts[0])
		if _, ok := w.watchedWays[named]; ok {
			w.suspects[named] = struct{}{}
		}
	}
	skipped := len(parts) > 0 && w.snapshot.skips(filepath.Join(append([]string{dir}, parts...)...))
	for _, target := range w.snapshot.targetList() {
		if concerns(target, dir, parts) && (!skipped || target.Kind != "tree") {
			w.requestLocked(target)
		}
	}
}

func (w *FileWatcher) watchAheadLocked(targets []ScanTarget) error {
	if w.watchFailed || w.closed {
		return nil
	}
	var made []string
	addWatch := func(dir string) error {
		if _, ok := w.watches[dir]; ok {
			return nil
		}
		id, ok := identityNow(dir)
		if !ok {
			return nil
		}
		status, err := w.addWatchLocked(dir, id)
		if status == "made" {
			made = append(made, dir)
		}
		return err
	}
	for _, t := range targets {
		if !w.snapshot.holds(t) || w.snapshot.scanned(t) {
			continue
		}
		for at := filepath.Dir(t.Path); at != t.Path; at = filepath.Dir(at) {
			if err := addWatch(at); err != nil {
				return err
			}
			if at == filepath.Dir(at) {
				break
			}
		}
	}
	for way := range waysOf(made) {
		w.watchedWays[way] = struct{}{}
	}
	return nil
}

func (w *FileWatcher) watchListedLocked(dir, identity string) error {
	if w.watchFailed || w.closed {
		return nil
	}
	if existing, ok := w.watches[dir]; ok {
		if existing.identity == identity {
			return nil
		}
		if w.fsWatcher != nil {
			_ = w.fsWatcher.Remove(dir)
		}
		delete(w.watches, dir)
	}
	status, err := w.addWatchLocked(dir, identity)
	if status == "made" {
		for way := range waysOf([]string{dir}) {
			w.watchedWays[way] = struct{}{}
		}
	}
	return err
}

func (w *FileWatcher) reconcileLocked() error {
	if w.watchFailed || w.closed {
		return nil
	}
	wanted := w.wantedWatchesLocked()
	suspects := w.suspects
	w.suspects = make(map[string]struct{})

	for dir, watched := range w.watches {
		want, ok := wanted[dir]
		fits := ok && want.identity == watched.identity
		if fits && !suspected(dir, suspects) {
			continue
		}
		if w.fsWatcher != nil {
			_ = w.fsWatcher.Remove(dir)
		}
		delete(w.watches, dir)
	}

	var made []string
	for dir, want := range wanted {
		if _, ok := w.watches[dir]; ok {
			continue
		}
		status, err := w.addWatchLocked(dir, want.identity)
		if err != nil {
			return err
		}
		if status == "made" {
			made = append(made, dir)
		}
	}

	dirs := make([]string, 0, len(w.watches))
	for dir := range w.watches {
		dirs = append(dirs, dir)
	}
	w.watchedWays = waysOf(dirs)
	w.rescanServedLocked(made)
	return nil
}

func (w *FileWatcher) wantedWatchesLocked() map[string]dirWatch {
	wanted := make(map[string]dirWatch)
	for _, target := range w.snapshot.targetList() {
		for at := filepath.Dir(target.Path); ; at = filepath.Dir(at) {
			if _, ok := wanted[at]; !ok {
				if id, ok := w.snapshot.identity(at); ok {
					wanted[at] = dirWatch{identity: id}
				} else if id, ok := identityNow(at); ok {
					wanted[at] = dirWatch{identity: id}
				}
			}
			if at == filepath.Dir(at) {
				break
			}
		}
		if target.Kind == "directory" {
			if id, ok := w.snapshot.identity(target.Path); ok {
				wanted[target.Path] = dirWatch{identity: id}
			}
		} else {
			for dir, id := range w.snapshot.directories(target.Path) {
				wanted[dir] = dirWatch{identity: id}
			}
		}
	}
	return wanted
}

func (w *FileWatcher) addWatchLocked(dir, identity string) (string, error) {
	fsw, err := w.ensureFSWatcherLocked()
	if err != nil {
		if isExhaustedErr(err) {
			return "failed", w.stopWatchingLocked(err)
		}
		return "skipped", nil
	}
	if err := fsw.Add(dir); err != nil {
		if isExhaustedErr(err) {
			return "failed", w.stopWatchingLocked(err)
		}
		return "skipped", nil
	}
	w.watches[dir] = dirWatch{identity: identity}
	return "made", nil
}

func (w *FileWatcher) rescanServedLocked(dirs []string) {
	if len(dirs) == 0 || w.closed {
		return
	}
	for _, target := range w.snapshot.targetList() {
		for _, dir := range dirs {
			if serves(target, dir) {
				w.requestLocked(target)
				break
			}
		}
	}
}

func (w *FileWatcher) stopWatchingLocked(err error) error {
	if w.watchFailed {
		return nil
	}
	w.watchFailed = true
	fsw := w.closeWatchesLocked()
	if fsw != nil {
		_ = fsw.Close()
	}
	return err
}

func (w *FileWatcher) closeWatchesLocked() *fsnotify.Watcher {
	fsw := w.fsWatcher
	w.fsWatcher = nil
	clear(w.watches)
	w.watchedWays = make(map[string]struct{})
	clear(w.suspects)
	return fsw
}

func concerns(target ScanTarget, dir string, parts []string) bool {
	if dir == target.Path || (target.Kind == "tree" && under(target.Path, dir)) {
		return true
	}
	if !under(dir, target.Path) {
		return false
	}
	if len(parts) == 0 {
		return true
	}
	rest := strings.TrimPrefix(target.Path[len(dir):], pathSep)
	next := rest
	if before, _, ok := strings.Cut(rest, pathSep); ok {
		next = before
	}
	return parts[0] == next
}

func serves(target ScanTarget, dir string) bool {
	return dir == target.Path || under(dir, target.Path) || (target.Kind == "tree" && under(target.Path, dir))
}

func suspected(dir string, suspects map[string]struct{}) bool {
	if len(suspects) == 0 {
		return false
	}
	for at := dir; ; at = filepath.Dir(at) {
		if _, ok := suspects[at]; ok {
			return true
		}
		if at == filepath.Dir(at) {
			return false
		}
	}
}

func waysOf(dirs []string) map[string]struct{} {
	ways := make(map[string]struct{})
	for _, dir := range dirs {
		for at := dir; ; at = filepath.Dir(at) {
			if _, ok := ways[at]; ok {
				break
			}
			ways[at] = struct{}{}
			if at == filepath.Dir(at) {
				break
			}
		}
	}
	return ways
}

func identityNow(path string) (string, bool) {
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() {
		return "", false
	}
	return identityOf(info), true
}
