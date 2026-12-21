package shellenv

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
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
	registry     RegistryWatch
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

func (w *EnvWatch) closeInternal(wait bool) {
	w.mu.Lock()
	wasEnded := w.ended
	w.ended = true
	if w.settle != nil {
		w.settle.Stop()
		w.settle = nil
	}
	folders := w.folders
	w.folders = make(map[string]*watchedFolder)
	reg := w.registry
	w.registry = nil
	w.mu.Unlock()

	if !wasEnded {
		w.cancel()
		for _, wf := range folders {
			wf.watch.Close()
		}
		if reg != nil {
			reg.Stop()
		}
		w.signal()
	}
	if wait {
		<-w.doneCh
	}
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
		w.mu.Lock()
		needReg := !w.ended && w.registry == nil
		w.mu.Unlock()
		if needReg {
			reg := w.watchRegistry()
			w.mu.Lock()
			if w.ended {
				w.mu.Unlock()
				reg.Stop()
				return
			}
			if w.registry == nil {
				w.registry = reg
			} else {
				w.mu.Unlock()
				reg.Stop()
				goto notify
			}
			w.mu.Unlock()
		}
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

notify:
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
	existing := make(map[string]*watchedFolder, len(w.folders))
	for k, v := range w.folders {
		existing[k] = v
	}
	w.mu.Unlock()

	watching := make(map[string]*watchedFolder)
	var failed *StopReason

	for at := 0; at < len(queue) && failed == nil; at++ {
		folder := queue[at]
		var namesForFolder map[string]struct{}
		if !wantedNil[folder] {
			namesForFolder = wanted[folder]
		}
		if kept, ok := existing[folder]; ok {
			watching[folder] = &watchedFolder{names: namesForFolder, watch: kept.watch}
			continue
		}
		f := folder
		started := w.deps.WatchFolder(f, func(event FolderEvent) {
			w.onEvent(f, event)
		})
		switch started.Kind {
		case WatchStartWatching:
			watching[folder] = &watchedFolder{names: namesForFolder, watch: started.Watch}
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

	// Update active folder watches and close any no longer wanted.
	var toClose []FolderWatch
	w.mu.Lock()
	if w.ended {
		w.mu.Unlock()
		for f, wf := range watching {
			if _, wasExisting := existing[f]; !wasExisting {
				wf.watch.Close()
			}
		}
		return map[string]string{}, nil
	}
	for f, old := range w.folders {
		if nw, ok := watching[f]; !ok || nw.watch != old.watch {
			toClose = append(toClose, old.watch)
		}
	}
	// If any folder was newly started while WatchPaths ran, keep watching consistent.
	w.folders = watching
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

func (w *EnvWatch) onEvent(folder string, event FolderEvent) {
	w.mu.Lock()
	if w.ended {
		w.mu.Unlock()
		return
	}
	if event.Kind == FolderEventFailed {
		w.mu.Unlock()
		w.fail(StopReason{Kind: StopReasonFolder, Folder: folder, Code: event.Code})
		return
	}
	if event.Kind == FolderEventGone {
		var goneWatch FolderWatch
		if wf, ok := w.folders[folder]; ok {
			goneWatch = wf.watch
			delete(w.folders, folder)
		}
		w.retrace = true
		if w.settle != nil {
			w.settle.Stop()
		}
		w.settle = w.deps.Timers.SetTimeout(SettleDuration, func() {
			w.schedule("compare")
		})
		w.mu.Unlock()
		if goneWatch != nil {
			goneWatch.Close()
		}
		return
	}

	// FolderEventChange: filter by watched entry names if restricted.
	if wf, ok := w.folders[folder]; ok && wf.names != nil && event.Name != nil {
		if _, wanted := wf.names[*event.Name]; !wanted {
			w.mu.Unlock()
			return
		}
	}
	if w.settle != nil {
		w.settle.Stop()
	}
	w.settle = w.deps.Timers.SetTimeout(SettleDuration, func() {
		w.schedule("compare")
	})
	w.mu.Unlock()
}

func (w *EnvWatch) watchRegistry() RegistryWatch {
	var helper RegistryWatch
	var holderMu sync.Mutex
	helper = w.deps.WatchRegistry(RegistryHandlers{
		Line: func() {
			w.mu.Lock()
			holderMu.Lock()
			same := !w.ended && w.registry == helper
			holderMu.Unlock()
			w.mu.Unlock()
			if same {
				w.schedule("read")
			}
		},
		End: func(code string) {
			w.mu.Lock()
			holderMu.Lock()
			same := !w.ended && w.registry == helper
			holderMu.Unlock()
			if !same {
				w.mu.Unlock()
				return
			}
			w.registry = nil
			w.mu.Unlock()
			w.fail(StopReason{Kind: StopReasonRegistry, Code: code})
		},
	})
	holderMu.Lock()
	_ = helper
	holderMu.Unlock()
	return helper
}

func (w *EnvWatch) fail(reason StopReason) {
	w.mu.Lock()
	if w.ended {
		w.mu.Unlock()
		return
	}
	folders := w.folders
	w.folders = make(map[string]*watchedFolder)
	reg := w.registry
	w.registry = nil
	retried := w.retried
	if !retried {
		w.retried = true
		w.traced = nil
		w.stamps = make(map[string]string)
		w.wantRead = true
	}
	w.mu.Unlock()

	for _, wf := range folders {
		wf.watch.Close()
	}
	if reg != nil {
		reg.Stop()
	}

	if retried {
		w.stop(reason)
		return
	}
	w.signal()
}

func (w *EnvWatch) stop(reason StopReason) {
	w.closeInternal(false)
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
