package shellenv

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

// SettleDuration is how long EnvWatch waits after a file event for more events before comparing stamps.
// Upstream: apps/p4/plugins/shell-env/env-watch.ts:82.
const SettleDuration = 500 * time.Millisecond

// FolderWatch represents a running folder watcher.
// Upstream: apps/p4/plugins/shell-env/env-watch.ts:24.
type FolderWatch interface {
	Close()
}

// FolderEventKind discriminates a FolderEvent.
type FolderEventKind string

const (
	FolderEventChange FolderEventKind = "change"
	FolderEventGone   FolderEventKind = "gone"
	FolderEventFailed FolderEventKind = "failed"
)

// FolderEvent reports a change, folder removal, or failure from watching a folder.
// Upstream: apps/p4/plugins/shell-env/env-watch.ts:30-33.
type FolderEvent struct {
	Kind FolderEventKind
	Name *string
	Code string
}

// WatchStartKind discriminates a WatchStart result.
type WatchStartKind string

const (
	WatchStartWatching WatchStartKind = "watching"
	WatchStartMissing  WatchStartKind = "missing"
	WatchStartFailed   WatchStartKind = "failed"
)

// WatchStart is the outcome of starting a watch on one folder.
// Upstream: apps/p4/plugins/shell-env/env-watch.ts:36-39.
type WatchStart struct {
	Kind  WatchStartKind
	Watch FolderWatch
	Code  string
}

// WatchTimerHandle represents a cancellable one-shot settle timer.
type WatchTimerHandle interface {
	Stop()
}

// WatchTimers abstracts one-shot settle timers (no interval/clock polling).
// Upstream: apps/p4/plugins/shell-env/env-watch.ts:42-45.
type WatchTimers interface {
	SetTimeout(d time.Duration, fn func()) WatchTimerHandle
}

type realWatchTimer struct {
	timer *time.Timer
}

func (t *realWatchTimer) Stop() {
	if t != nil && t.timer != nil {
		t.timer.Stop()
	}
}

type realWatchTimers struct{}

func (realWatchTimers) SetTimeout(d time.Duration, fn func()) WatchTimerHandle {
	return &realWatchTimer{timer: time.AfterFunc(d, fn)}
}

// StopReasonKind discriminates why an EnvWatch stopped following.
type StopReasonKind string

const (
	StopReasonFolder   StopReasonKind = "folder"
	StopReasonRegistry StopReasonKind = "registry"
	StopReasonUnread   StopReasonKind = "unread"
	StopReasonSkipped  StopReasonKind = "skipped"
)

// StopReason describes why an EnvWatch permanently stopped following.
// Upstream: apps/p4/plugins/shell-env/env-watch.ts:66-70.
type StopReason struct {
	Kind   StopReasonKind
	Folder string
	Code   string
	Shell  string
}

// WatchHandlers receives followed variable updates and permanent stop notifications.
// Upstream: apps/p4/plugins/shell-env/env-watch.ts:76-79.
type WatchHandlers struct {
	Changed func(name string, value *string)
	Stopped func(reason StopReason)
}

// WatchDeps injects all OS/runtime dependencies for EnvWatch.
// Upstream: apps/p4/plugins/shell-env/env-watch.ts:52-60.
type WatchDeps struct {
	Read          func(ctx context.Context, names map[string]struct{}) (ShellRead, error)
	WatchFolder   func(folder string, onEvent func(FolderEvent)) WatchStart
	WatchRegistry func(handlers RegistryHandlers) RegistryWatch
	Stamp         func(path string) string
	Target        func(path string) string
	Timers        WatchTimers
	Log           func(line string)
}

type watchedFolder struct {
	names map[string]struct{} // nil means every entry in the folder counts
	watch FolderWatch
	// Set by an event that ended the watch, which may arrive before watchPaths installs it. Guarded by EnvWatch.mu.
	gone   bool
	failed *StopReason
	// closed marks a watch dropped by EnvWatch; its later events are ignored. Guarded by EnvWatch.mu.
	closed bool
}

// heldRegistry identifies one registry helper before WatchRegistry returns its handle, so an early line or end is not
// mistaken for another helper's. Guarded by EnvWatch.mu.
type heldRegistry struct {
	watch RegistryWatch
}

func (h *heldRegistry) stop() {
	if h != nil && h.watch != nil {
		h.watch.Stop()
	}
}

type tracedPaths struct {
	files   []string
	folders []string
}

// EnvWatch follows login-shell environment variables, waking only on file/registry events
// (never on a clock), retrying once on failure, and shutting down cleanly on Close().
// Upstream: apps/p4/plugins/shell-env/env-watch.ts:96-371.
type EnvWatch struct {
	deps     WatchDeps
	handlers WatchHandlers

	mu           sync.Mutex
	names        map[string]struct{}
	last         map[string]*string // nil value means unset; absent key means not yet reported
	traced       *tracedPaths
	stamps       map[string]string
	folders      map[string]*watchedFolder
	registry     *heldRegistry
	wantRead     bool
	wantCompare  bool
	retrace      bool
	ended        bool
	retried      bool
	settle       WatchTimerHandle
	failedLogged bool

	ctx    context.Context
	cancel context.CancelFunc
	wakeCh chan struct{}
	doneCh chan struct{}
}

// NewEnvWatch constructs and starts an EnvWatch worker bound to ctx (or Background if nil).
func NewEnvWatch(ctx context.Context, deps WatchDeps, handlers WatchHandlers) *EnvWatch {
	if ctx == nil {
		ctx = context.Background()
	}
	if deps.Timers == nil {
		deps.Timers = realWatchTimers{}
	}
	if deps.Log == nil {
		deps.Log = func(string) {}
	}
	wCtx, cancel := context.WithCancel(ctx)
	w := &EnvWatch{
		deps:     deps,
		handlers: handlers,
		names:    make(map[string]struct{}),
		last:     make(map[string]*string),
		stamps:   make(map[string]string),
		folders:  make(map[string]*watchedFolder),
		ctx:      wCtx,
		cancel:   cancel,
		wakeCh:   make(chan struct{}, 1),
		doneCh:   make(chan struct{}),
	}
	go w.loop()
	return w
}

// Follow sets the followed variable names; any newly added name triggers an immediate read.
// Upstream: apps/p4/plugins/shell-env/env-watch.ts:126-131.
func (w *EnvWatch) Follow(names map[string]struct{}) {
	w.mu.Lock()
	if w.ended {
		w.mu.Unlock()
		return
	}
	copied := make(map[string]struct{}, len(names))
	added := false
	for name := range names {
		copied[name] = struct{}{}
		if _, exists := w.names[name]; !exists {
			added = true
		}
	}
	w.names = copied
	for name := range w.last {
		if _, keep := copied[name]; !keep {
			delete(w.last, name)
		}
	}
	if added {
		w.wantRead = true
	}
	w.mu.Unlock()
	if added {
		w.signal()
	}
}

// Close stops folder watches, registry helper, settle timer, and background worker,
// waiting for the worker goroutine to exit cleanly.
// Upstream: apps/p4/plugins/shell-env/env-watch.ts:134-138.
func (w *EnvWatch) Close() {
	w.closeInternal(true)
}

// closeInternal reports whether this call ended the watch.
func (w *EnvWatch) closeInternal(wait bool) bool {
	w.mu.Lock()
	wasEnded := w.ended
	w.ended = true
	if w.settle != nil {
		w.settle.Stop()
		w.settle = nil
	}
	watches, reg := w.releaseLocked()
	w.mu.Unlock()

	if !wasEnded {
		w.cancel()
		for _, watch := range watches {
			watch.Close()
		}
		reg.stop()
		w.signal()
	}
	if wait {
		<-w.doneCh
	}
	return !wasEnded
}

// releaseLocked takes every folder watch and the registry helper out of w for the caller to close without w.mu held.
func (w *EnvWatch) releaseLocked() ([]FolderWatch, *heldRegistry) {
	watches := make([]FolderWatch, 0, len(w.folders))
	for _, wf := range w.folders {
		wf.closed = true
		watches = append(watches, wf.watch)
	}
	w.folders = make(map[string]*watchedFolder)
	reg := w.registry
	w.registry = nil
	return watches, reg
}

func (w *EnvWatch) signal() {
	select {
	case w.wakeCh <- struct{}{}:
	default:
	}
}

func (w *EnvWatch) schedule(work string) {
	w.mu.Lock()
	if w.ended {
		w.mu.Unlock()
		return
	}
	if work == "read" {
		w.wantRead = true
	} else {
		w.wantCompare = true
	}
	w.mu.Unlock()
	w.signal()
}

func (w *EnvWatch) loop() {
	defer close(w.doneCh)
	for {
		w.mu.Lock()
		ended := w.ended
		doRead := w.wantRead
		doCompare := !doRead && w.wantCompare
		if doRead {
			w.wantRead = false
			w.wantCompare = false
		} else if doCompare {
			w.wantCompare = false
		}
		w.mu.Unlock()

		if ended {
			return
		}
		if doRead {
			w.readOnce()
			continue
		}
		if doCompare {
			w.compareOnce()
			continue
		}

		select {
		case <-w.ctx.Done():
			w.closeInternal(false)
			return
		case <-w.wakeCh:
		}
	}
}

func (w *EnvWatch) readOnce() {
	w.mu.Lock()
	if w.ended || len(w.names) == 0 {
		w.mu.Unlock()
		return
	}
	names := make(map[string]struct{}, len(w.names))
	for k := range w.names {
		names[k] = struct{}{}
	}
	prevPaths := make([]string, 0, len(w.stamps))
	for p := range w.stamps {
		prevPaths = append(prevPaths, p)
	}
	w.mu.Unlock()

	before := make(map[string]string, len(prevPaths))
	for _, p := range prevPaths {
		before[p] = w.deps.Stamp(p)
	}

	read, err := w.deps.Read(w.ctx, names)
	if err != nil {
		w.mu.Lock()
		if w.ended {
			w.mu.Unlock()
			return
		}
		noWatches := len(w.folders) == 0 && w.registry == nil
		logged := w.failedLogged
		w.failedLogged = true
		w.mu.Unlock()

		if noWatches {
			w.fail(StopReason{Kind: StopReasonUnread})
		} else if !logged {
			w.deps.Log("shell-env: the login shell could not be read")
		}
		return
	}

	w.mu.Lock()
	if w.ended {
		w.mu.Unlock()
		return
	}
	w.failedLogged = false
	w.mu.Unlock()

	switch read.Kind {
	case ShellReadSkipped:
		w.stop(StopReason{Kind: StopReasonSkipped, Shell: read.Shell})
		return
	case ShellReadRegistry:
		w.watchRegistry()
	case ShellReadShell:
		w.mu.Lock()
		if w.ended {
			w.mu.Unlock()
			return
		}
		w.traced = &tracedPaths{
			files:   append([]string(nil), read.Files...),
			folders: append([]string(nil), read.Folders...),
		}
		w.mu.Unlock()

		stamps, failedReason := w.watchPaths(read.Files, read.Folders)
		w.mu.Lock()
		if w.ended {
			w.mu.Unlock()
			return
		}
		if failedReason != nil {
			w.mu.Unlock()
			w.fail(*failedReason)
			return
		}
		w.stamps = stamps
		reRead := false
		for p, oldStamp := range before {
			if newStamp, ok := stamps[p]; ok && newStamp != oldStamp {
				reRead = true
				break
			}
		}
		if reRead {
			w.wantRead = true
		}
		w.mu.Unlock()
	}

	// Emit in deterministic sorted order for reproducible behavior and tests.
	sortedNames := make([]string, 0, len(names))
	for name := range names {
		sortedNames = append(sortedNames, name)
	}
	sort.Strings(sortedNames)

	for _, name := range sortedNames {
		var valPtr *string
		if v, ok := read.Values[name]; ok {
			vv := v
			valPtr = &vv
		}
		w.mu.Lock()
		if w.ended {
			w.mu.Unlock()
			return
		}
		if _, stillFollowed := w.names[name]; !stillFollowed {
			w.mu.Unlock()
			continue
		}
		prev, had := w.last[name]
		if had && equalStringPtr(prev, valPtr) {
			w.mu.Unlock()
			continue
		}
		w.last[name] = valPtr
		w.mu.Unlock()

		if w.handlers.Changed != nil {
			w.handlers.Changed(name, valPtr)
		}
	}
}

func (w *EnvWatch) compareOnce() {
	w.mu.Lock()
	if w.ended || w.traced == nil {
		w.mu.Unlock()
		return
	}
	files := append([]string(nil), w.traced.files...)
	folders := append([]string(nil), w.traced.folders...)
	w.mu.Unlock()

	stamps, failedReason := w.watchPaths(files, folders)
	w.mu.Lock()
	if w.ended {
		w.mu.Unlock()
		return
	}
	if failedReason != nil {
		w.mu.Unlock()
		w.fail(*failedReason)
		return
	}
	retrace := w.retrace
	w.retrace = false
	changed := retrace
	if !changed {
		for p, s := range stamps {
			if prev, ok := w.stamps[p]; !ok || prev != s {
				changed = true
				break
			}
		}
	}
	if !changed {
		for p := range w.stamps {
			if _, ok := stamps[p]; !ok {
				changed = true
				break
			}
		}
	}
	if changed {
		w.wantRead = true
	}
	w.mu.Unlock()
}

func (w *EnvWatch) watchPaths(files, folders []string) (map[string]string, *StopReason) {
	wanted := make(map[string]map[string]struct{})
	wantedNil := make(map[string]bool)
	var queue []string
	queued := make(map[string]bool)

	add := func(folder string, name *string) {
		if !queued[folder] {
			queued[folder] = true
			queue = append(queue, folder)
		}
		if wantedNil[folder] {
			return
		}
		if name == nil {
			wantedNil[folder] = true
			delete(wanted, folder)
			return
		}
		set := wanted[folder]
		if set == nil {
			set = make(map[string]struct{})
			wanted[folder] = set
		}
		set[*name] = struct{}{}
	}

	paths := make(map[string]struct{})
	for _, file := range files {
		target := file
		if w.deps.Target != nil {
			target = w.deps.Target(file)
		}
		for _, p := range dedupeStrings([]string{file, target}) {
			paths[p] = struct{}{}
			n := pathBase(p)
			add(pathDir(p), &n)
		}
	}
	for _, folder := range folders {
		paths[folder] = struct{}{}
		add(folder, nil)
		n := pathBase(folder)
		add(pathDir(folder), &n)
	}

	w.mu.Lock()
	if w.ended {
		w.mu.Unlock()
		return map[string]string{}, nil
	}
	existing := maps.Clone(w.folders)
	w.mu.Unlock()

	type wantedWatch struct {
		entry *watchedFolder
		names map[string]struct{}
	}
	watching := make(map[string]wantedWatch)
	var failed *StopReason

	for at := 0; at < len(queue) && failed == nil; at++ {
		folder := queue[at]
		var namesForFolder map[string]struct{}
		if !wantedNil[folder] {
			namesForFolder = wanted[folder]
		}
		if kept, ok := existing[folder]; ok {
			watching[folder] = wantedWatch{kept, namesForFolder}
			continue
		}
		entry := &watchedFolder{names: namesForFolder}
		started := w.deps.WatchFolder(folder, func(event FolderEvent) {
			w.onEvent(folder, entry, event)
		})
		switch started.Kind {
		case WatchStartWatching:
			entry.watch = started.Watch
			watching[folder] = wantedWatch{entry, namesForFolder}
		case WatchStartFailed:
			failed = &StopReason{Kind: StopReasonFolder, Folder: folder, Code: started.Code}
		case WatchStartMissing:
			parent := pathDir(folder)
			if parent != folder {
				n := pathBase(folder)
				add(parent, &n)
			}
		}
	}

	// Install what is still live. An entry that went, failed or was dropped while this ran stays out: a gone folder is
	// watched again by the comparison its event scheduled.
	var toClose []FolderWatch
	w.mu.Lock()
	if w.ended {
		w.mu.Unlock()
		for folder, want := range watching {
			if existing[folder] != want.entry {
				want.entry.watch.Close()
			}
		}
		return map[string]string{}, nil
	}
	next := make(map[string]*watchedFolder, len(watching))
	for folder, want := range watching {
		entry := want.entry
		if entry.failed != nil && failed == nil {
			failed = entry.failed
		}
		if entry.gone || entry.failed != nil || entry.closed {
			entry.closed = true
			toClose = append(toClose, entry.watch)
			continue
		}
		entry.names = want.names
		next[folder] = entry
	}
	for folder, old := range w.folders {
		if next[folder] != old {
			old.closed = true
			toClose = append(toClose, old.watch)
		}
	}
	w.folders = next
	w.mu.Unlock()

	for _, cw := range toClose {
		cw.Close()
	}

	if failed != nil {
		return nil, failed
	}

	stamps := make(map[string]string, len(paths))
	for p := range paths {
		if w.deps.Stamp != nil {
			stamps[p] = w.deps.Stamp(p)
		}
	}
	return stamps, nil
}

func (w *EnvWatch) onEvent(folder string, entry *watchedFolder, event FolderEvent) {
	w.mu.Lock()
	if w.ended || entry.closed || entry.gone || entry.failed != nil {
		w.mu.Unlock()
		return
	}
	installed := w.folders[folder] == entry
	switch event.Kind {
	case FolderEventFailed:
		reason := StopReason{Kind: StopReasonFolder, Folder: folder, Code: event.Code}
		entry.failed = &reason
		w.mu.Unlock()
		if installed {
			w.fail(reason)
		}
	case FolderEventGone:
		entry.gone = true
		if installed {
			delete(w.folders, folder)
		}
		w.retrace = true
		w.settleLocked()
		w.mu.Unlock()
		if installed {
			entry.watch.Close()
		}
	default:
		if entry.names != nil && event.Name != nil {
			if _, wanted := entry.names[*event.Name]; !wanted {
				w.mu.Unlock()
				return
			}
		}
		w.settleLocked()
		w.mu.Unlock()
	}
}

// settleLocked compares once SettleDuration has passed since the last event.
func (w *EnvWatch) settleLocked() {
	if w.settle != nil {
		w.settle.Stop()
	}
	w.settle = w.deps.Timers.SetTimeout(SettleDuration, func() {
		w.schedule("compare")
	})
}

// watchRegistry starts the registry helper unless one runs. The held value is stored before the helper starts, so its
// first line or its end counts even when it comes before WatchRegistry returns.
func (w *EnvWatch) watchRegistry() {
	held := &heldRegistry{}
	w.mu.Lock()
	if w.ended || w.registry != nil {
		w.mu.Unlock()
		return
	}
	w.registry = held
	w.mu.Unlock()

	helper := w.deps.WatchRegistry(RegistryHandlers{
		Line: func() {
			w.mu.Lock()
			current := w.registry == held
			w.mu.Unlock()
			if current {
				w.schedule("read")
			}
		},
		End: func(code string) {
			w.mu.Lock()
			current := w.registry == held
			if current {
				w.registry = nil
			}
			w.mu.Unlock()
			if current {
				w.fail(StopReason{Kind: StopReasonRegistry, Code: code})
			}
		},
	})

	w.mu.Lock()
	current := w.registry == held
	if current {
		held.watch = helper
	}
	w.mu.Unlock()
	if !current && helper != nil {
		helper.Stop()
	}
}

func (w *EnvWatch) fail(reason StopReason) {
	w.mu.Lock()
	if w.ended {
		w.mu.Unlock()
		return
	}
	watches, reg := w.releaseLocked()
	retried := w.retried
	if !retried {
		w.retried = true
		w.traced = nil
		w.stamps = make(map[string]string)
		w.wantRead = true
	}
	w.mu.Unlock()

	for _, watch := range watches {
		watch.Close()
	}
	reg.stop()

	if retried {
		w.stop(reason)
		return
	}
	w.signal()
}

func (w *EnvWatch) stop(reason StopReason) {
	if !w.closeInternal(false) {
		return // Closed by its owner in the meantime: nothing is told after.
	}
	w.deps.Log(fmt.Sprintf(
		"shell-env: %s; changes of the followed variables are not picked up until the server starts again",
		whyStop(reason),
	))
	if w.handlers.Stopped != nil {
		w.handlers.Stopped(reason)
	}
}

func whyStop(reason StopReason) string {
	switch reason.Kind {
	case StopReasonFolder:
		return fmt.Sprintf("the watch of %s failed (%s)", reason.Folder, reason.Code)
	case StopReasonRegistry:
		return fmt.Sprintf("the registry's watch failed (%s)", reason.Code)
	case StopReasonUnread:
		return "the login shell could not be read"
	case StopReasonSkipped:
		return fmt.Sprintf("the login shell %s is not read", reason.Shell)
	default:
		return "the watch failed"
	}
}

func equalStringPtr(a, b *string) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func pathDir(p string) string {
	return path.Dir(p)
}

func pathBase(p string) string {
	return path.Base(p)
}

// SystemWatchDeps constructs OS-backed WatchDeps using setup (or SystemShellSetup).
// Upstream: apps/p4/plugins/shell-env/env-watch.ts:391-410.
func SystemWatchDeps(setup ShellSetup) WatchDeps {
	return WatchDeps{
		Read: func(ctx context.Context, names map[string]struct{}) (ShellRead, error) {
			return ReadLoginShell(ctx, names, setup)
		},
		WatchFolder: WatchFolderOS,
		WatchRegistry: func(handlers RegistryHandlers) RegistryWatch {
			return StartRegistryWatch(context.Background(), RunHelperOS, setup.Env, os.Getpid(), handlers)
		},
		Stamp: StampOf,
		Target: func(p string) string {
			resolved, err := filepath.EvalSymlinks(p)
			if err != nil {
				return p
			}
			return resolved
		},
		Timers: realWatchTimers{},
		Log: func(line string) {
			fmt.Printf("%s %s\n", time.Now().UTC().Format(time.RFC3339Nano), line)
		},
	}
}

type fsFolderWatch struct {
	mu      sync.Mutex
	ended   bool
	watcher *fsnotify.Watcher
	done    chan struct{}
}

func (f *fsFolderWatch) Close() {
	f.mu.Lock()
	if f.ended {
		f.mu.Unlock()
		return
	}
	f.ended = true
	w := f.watcher
	f.mu.Unlock()
	_ = w.Close()
	<-f.done
}

// WatchFolderOS watches folder via fsnotify, mapping missing folders to WatchStartMissing
// and folder deletion to FolderEventGone.
// Upstream: apps/p4/plugins/shell-env/env-watch.ts:417-456.
func WatchFolderOS(folder string, onEvent func(FolderEvent)) WatchStart {
	info, statErr := os.Stat(folder)
	if statErr != nil {
		if errors.Is(statErr, os.ErrNotExist) || errnoCodeFromError(statErr) == "ENOTDIR" {
			return WatchStart{Kind: WatchStartMissing}
		}
		return WatchStart{Kind: WatchStartFailed, Code: errnoCodeFromError(statErr)}
	}
	if !info.IsDir() {
		return WatchStart{Kind: WatchStartMissing}
	}

	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return WatchStart{Kind: WatchStartFailed, Code: errnoCodeFromError(err)}
	}
	if err := watcher.Add(folder); err != nil {
		_ = watcher.Close()
		if errors.Is(err, os.ErrNotExist) || errnoCodeFromError(err) == "ENOTDIR" {
			return WatchStart{Kind: WatchStartMissing}
		}
		return WatchStart{Kind: WatchStartFailed, Code: errnoCodeFromError(err)}
	}

	fw := &fsFolderWatch{
		watcher: watcher,
		done:    make(chan struct{}),
	}

	cleanFolder := filepath.Clean(folder)
	folderName := filepath.Base(cleanFolder)

	go func() {
		defer close(fw.done)
		end := func(ev FolderEvent) {
			fw.mu.Lock()
			if fw.ended {
				fw.mu.Unlock()
				return
			}
			fw.ended = true
			fw.mu.Unlock()
			_ = watcher.Close()
			if onEvent != nil {
				onEvent(ev)
			}
		}

		checked := func(ev FolderEvent) {
			if _, serr := os.Stat(cleanFolder); serr != nil {
				if errors.Is(serr, os.ErrNotExist) || errnoCodeFromError(serr) == "ENOTDIR" {
					end(FolderEvent{Kind: FolderEventGone})
					return
				}
				end(ev)
				return
			}
			if ev.Kind == FolderEventFailed {
				end(ev)
				return
			}
			fw.mu.Lock()
			isEnded := fw.ended
			fw.mu.Unlock()
			if !isEnded && onEvent != nil {
				onEvent(ev)
			}
		}

		for {
			select {
			case ev, ok := <-watcher.Events:
				if !ok {
					return
				}
				fw.mu.Lock()
				isEnded := fw.ended
				fw.mu.Unlock()
				if isEnded {
					return
				}
				evClean := filepath.Clean(ev.Name)
				if evClean == cleanFolder {
					nameCopy := folderName
					checked(FolderEvent{Kind: FolderEventChange, Name: &nameCopy})
					continue
				}
				entry := filepath.Base(evClean)
				if entry == "" || entry == "." || entry == folderName {
					var namePtr *string
					if entry != "" && entry != "." {
						e := entry
						namePtr = &e
					}
					checked(FolderEvent{Kind: FolderEventChange, Name: namePtr})
				} else {
					onEvent(FolderEvent{Kind: FolderEventChange, Name: &entry})
				}
			case werr, ok := <-watcher.Errors:
				if !ok {
					return
				}
				checked(FolderEvent{Kind: FolderEventFailed, Code: errnoCodeFromError(werr)})
			}
		}
	}()

	return WatchStart{Kind: WatchStartWatching, Watch: fw}
}

// StampOf computes a deterministic stamp for a file (size:mtimeNs:sha256) or directory
// (sorted `entry=stamp` lines), returning "" if the path is missing or unreadable.
// Upstream: apps/p4/plugins/shell-env/env-watch.ts:472-487.
func StampOf(p string) string {
	info, err := os.Stat(p)
	if err != nil {
		return ""
	}
	if !info.IsDir() {
		raw, err := os.ReadFile(p)
		if err != nil {
			return ""
		}
		sum := sha256.Sum256(raw)
		return fmt.Sprintf("%d:%d:%s", info.Size(), info.ModTime().UnixNano(), hex.EncodeToString(sum[:]))
	}
	entries, err := os.ReadDir(p)
	if err != nil {
		return ""
	}
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name()
	}
	sort.Strings(names)
	lines := make([]string, len(names))
	for i, name := range names {
		lines[i] = name + "=" + StampOf(filepath.Join(p, name))
	}
	return strings.Join(lines, "\n")
}
