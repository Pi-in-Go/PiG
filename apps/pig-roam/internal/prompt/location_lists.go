package prompt

import (
	"context"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness/environments"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/durable/env"
)

// Ported from apps/p4/plugins/prompt/location-lists.ts.

// LingerDuration is how long a location's object stays followed after its last holder (location-lists.ts:38).
const LingerDuration = 60 * time.Second

// LookedKind discriminates a location look's outcome (location-lists.ts:41-44).
type LookedKind string

const (
	LookedReading LookedKind = "reading"
	LookedFailed  LookedKind = "failed"
	LookedFound   LookedKind = "found"
)

// Looked is the state of a location list: reading, failed, or found with Value (location-lists.ts:41-44).
type Looked[F any] struct {
	Kind  LookedKind
	Value *F
}

// ReadingLooked returns the initial "reading" Looked value.
func ReadingLooked[F any]() Looked[F] {
	return Looked[F]{Kind: LookedReading}
}

// FailedLooked returns the "failed" Looked value.
func FailedLooked[F any]() Looked[F] {
	return Looked[F]{Kind: LookedFailed}
}

// FoundLooked wraps v as a "found" Looked value.
func FoundLooked[F any](v F) Looked[F] {
	return Looked[F]{Kind: LookedFound, Value: &v}
}

// MachineHost is a connected machine's execution environment and home folder (location-lists.ts:50).
type MachineHost struct {
	Env          env.ExecutionEnv
	Home         string
	AllowedRoots []string
}

// MachineKeep reaches connected machines by ID and kind (location-lists.ts:67).
type MachineKeep interface {
	Reach(ctx context.Context, machine base.ThingId, kind base.KindName) (*MachineHost, error)
}

// WatchStop stops one started watcher.
type WatchStop func(ctx context.Context) error

// Look defines how a location list watches, reads, and compares results (location-lists.ts:47-59).
type Look[F any] struct {
	Watch func(ctx context.Context, host *MachineHost, folder string, poke func()) ([]WatchStop, error)
	Look  func(ctx context.Context, host *MachineHost, folder string) (F, error)
	Same  func(a, b F) bool
}

// Followed describes the location being followed and where updates are published (location-lists.ts:62-69).
type Followed[F any] struct {
	Machine  base.ThingId
	Kind     base.KindName
	Folder   string // Full path or HomeFolder ("")
	Keep     harness.NativeWatchable[MachineKeep]
	SetShown func(Looked[F])
}

type watchedHost struct {
	host  *MachineHost
	stops []WatchStop
}

func stopWatched(w *watchedHost) {
	if w == nil {
		return
	}
	bg := context.Background()
	for _, stop := range w.stops {
		if stop != nil {
			_ = stop(bg)
		}
	}
}

// FollowLocation runs the watch-before-look loop for a location until ctx is cancelled,
// re-running on every watcher report and every MachineKeep change (location-lists.ts:78-117).
func FollowLocation[F any](ctx context.Context, at Followed[F], look Look[F]) error {
	var wakeMu sync.Mutex
	wake := make(chan struct{}, 1)
	poke := func() {
		wakeMu.Lock()
		ch := wake
		wakeMu.Unlock()
		select {
		case ch <- struct{}{}:
		default:
		}
	}

	var keeperHandle harness.WatchHandle
	if at.Keep != nil {
		var err error
		keeperHandle, err = at.Keep.Watch(ctx, func(_ MachineKeep) { poke() })
		if err != nil {
			return err
		}
	}
	var watched *watchedHost
	defer func() {
		if keeperHandle != nil {
			keeperHandle.Stop()
		}
		stopWatched(watched)
	}()

	last := ReadingLooked[F]()
	for {
		// Fresh wake channel before the look so any event during the look triggers another pass.
		nextWake := make(chan struct{}, 1)
		wakeMu.Lock()
		wake = nextWake
		wakeMu.Unlock()

		var next Looked[F]
		var host *MachineHost
		var err error
		if at.Keep != nil && at.Keep.Value() != nil {
			host, err = at.Keep.Value().Reach(ctx, at.Machine, at.Kind)
		}
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			next = FailedLooked[F]()
		} else if host == nil {
			next = FailedLooked[F]()
		} else {
			folder := at.Folder
			if folder == HomeFolder {
				folder = host.Home
			}
			if watched == nil || watched.host != host {
				stopWatched(watched)
				watched = nil
				stops, watchErr := look.Watch(ctx, host, folder, poke)
				if watchErr != nil {
					if ctx.Err() != nil {
						return ctx.Err()
					}
					next = FailedLooked[F]()
					goto publish
				}
				watched = &watchedHost{host: host, stops: stops}
			}
			foundVal, lookErr := look.Look(ctx, host, folder)
			if lookErr != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				next = FailedLooked[F]()
			} else {
				next = FoundLooked(foundVal)
			}
		}

	publish:
		if !sameLooked(next, last, look.Same) {
			if at.SetShown != nil {
				at.SetShown(next)
			}
		}
		last = next

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-nextWake:
		}
	}
}

func sameLooked[F any](a, b Looked[F], same func(a, b F) bool) bool {
	if a.Kind != LookedFound || b.Kind != LookedFound {
		return a.Kind == b.Kind
	}
	if a.Value == nil || b.Value == nil {
		return a.Value == b.Value
	}
	return same(*a.Value, *b.Value)
}

// WatchOn starts watching targets on fs, calling poke on every change event.
// Returns an empty slice when targets is empty or when fs cannot watch (location-lists.ts:135-144).
func WatchOn(ctx context.Context, fs env.ExecutionEnv, targets []env.WatchTarget, poke func()) []WatchStop {
	if fs == nil || len(targets) == 0 {
		return nil
	}
	watcher, err := fs.Watch(ctx, targets, func(_ env.FileChange) { poke() })
	if err != nil || watcher == nil {
		return nil
	}
	return []WatchStop{watcher.Stop}
}

// MachineAdmission is the admission payload of a location list: the machine's kind (location-lists.ts:147).
type MachineAdmission struct {
	Kind base.KindName `json:"kind"`
}

// AdmitByMachineRule checks that caller (person with Use, or agent with Work) may use machine
// at workspace according to the environments machine rule, returning the machine's kind
// (location-lists.ts:154-170).
func AdmitByMachineRule(
	world *things.World,
	workspace base.WorkspaceId,
	machine base.ThingId,
	caller things.Caller,
) (MachineAdmission, error) {
	if world == nil {
		return MachineAdmission{}, environments.CheckMachine(machine, caller, nil)
	}
	answers := world.Answers(string(workspace), caller)
	ans := answers[string(machine)]
	var mAns *environments.MachineAnswer
	if ans != nil && ans.Implements == environments.MachineV1.Name {
		mAns = &environments.MachineAnswer{Ticks: ans.Ticks}
	}
	if err := environments.CheckMachine(machine, caller, mAns); err != nil {
		return MachineAdmission{}, err
	}
	if ans == nil {
		return MachineAdmission{}, data.Forbidden("prompt: machine not found")
	}
	return MachineAdmission{Kind: base.KindName(ans.Kind)}, nil
}

// AdmitPartiesByMachineRule admits a person or a session's agents via AdmitByMachineRule,
// denying server callers with serverDenial (location-lists.ts:176-184).
func AdmitPartiesByMachineRule(
	world *things.World,
	workspace base.WorkspaceId,
	machine base.ThingId,
	caller things.Caller,
	serverDenial error,
) (MachineAdmission, error) {
	if caller.Kind == "server" {
		if serverDenial != nil {
			return MachineAdmission{}, serverDenial
		}
		return MachineAdmission{}, data.Forbidden("prompt: list is for people and agents")
	}
	return AdmitByMachineRule(world, workspace, machine, caller)
}

// LiveLocation holds one live FollowLocation runner's current Looked[F] state and notifies waiters.
type LiveLocation[F any] struct {
	mu      sync.RWMutex
	shown   Looked[F]
	changed chan struct{}
	cancel  context.CancelFunc
	done    chan struct{}
}

// StartLiveLocation starts following a location in a background goroutine until Close or ctx cancellation.
func StartLiveLocation[F any](
	ctx context.Context,
	machine base.ThingId,
	kind base.KindName,
	folder string,
	keep harness.NativeWatchable[MachineKeep],
	look Look[F],
) *LiveLocation[F] {
	runCtx, cancel := context.WithCancel(ctx)
	l := &LiveLocation[F]{
		shown:   ReadingLooked[F](),
		changed: make(chan struct{}),
		cancel:  cancel,
		done:    make(chan struct{}),
	}
	go func() {
		defer close(l.done)
		_ = FollowLocation(runCtx, Followed[F]{
			Machine: machine,
			Kind:    kind,
			Folder:  folder,
			Keep:    keep,
			SetShown: func(next Looked[F]) {
				l.mu.Lock()
				l.shown = next
				close(l.changed)
				l.changed = make(chan struct{})
				l.mu.Unlock()
			},
		}, look)
	}()
	return l
}

// Value returns the latest Looked[F] value.
func (l *LiveLocation[F]) Value() Looked[F] {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.shown
}

// WaitUntil blocks until pred(value) returns true or ctx is cancelled.
func (l *LiveLocation[F]) WaitUntil(ctx context.Context, pred func(Looked[F]) bool) (Looked[F], error) {
	for {
		l.mu.RLock()
		cur := l.shown
		ch := l.changed
		l.mu.RUnlock()
		if pred(cur) {
			return cur, nil
		}
		select {
		case <-ctx.Done():
			return cur, ctx.Err()
		case <-ch:
		}
	}
}

// WaitFirstLook blocks until the first look settles (Kind != LookedReading) or ctx is cancelled.
func (l *LiveLocation[F]) WaitFirstLook(ctx context.Context) (Looked[F], error) {
	return l.WaitUntil(ctx, func(v Looked[F]) bool { return v.Kind != LookedReading })
}

// Close stops following the location and waits for its goroutine and watchers to shut down.
func (l *LiveLocation[F]) Close() {
	l.cancel()
	<-l.done
}

// SimpleWatchable is a thread-safe harness.NativeWatchable[T] implementation for server and worker state.
type SimpleWatchable[T any] struct {
	mu       sync.RWMutex
	val      T
	nextID   int
	watchers map[int]func(T)
}

// NewSimpleWatchable constructs a SimpleWatchable initialized to initial.
func NewSimpleWatchable[T any](initial T) *SimpleWatchable[T] {
	return &SimpleWatchable[T]{
		val:      initial,
		watchers: make(map[int]func(T)),
	}
}

// Value returns the current value.
func (w *SimpleWatchable[T]) Value() T {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.val
}

// Set updates the value and notifies all active watchers.
func (w *SimpleWatchable[T]) Set(v T) {
	w.mu.Lock()
	w.val = v
	cbs := make([]func(T), 0, len(w.watchers))
	for _, cb := range w.watchers {
		cbs = append(cbs, cb)
	}
	w.mu.Unlock()
	for _, cb := range cbs {
		cb(v)
	}
}

// Watch subscribes onChange to future Set updates until the returned handle's Stop is called or ctx ends.
func (w *SimpleWatchable[T]) Watch(ctx context.Context, onChange func(T)) (harness.WatchHandle, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	w.mu.Lock()
	id := w.nextID
	w.nextID++
	w.watchers[id] = onChange
	w.mu.Unlock()

	var once sync.Once
	stop := func() {
		once.Do(func() {
			w.mu.Lock()
			delete(w.watchers, id)
			w.mu.Unlock()
		})
	}
	if ctx.Done() != nil {
		go func() {
			<-ctx.Done()
			stop()
		}()
	}
	return watchHandleFunc(stop), nil
}

type watchHandleFunc func()

func (f watchHandleFunc) Stop() { f() }
