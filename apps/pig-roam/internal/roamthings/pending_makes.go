package roamthings

import (
	"context"
	"fmt"
	"sync"
)

// Pending makes: the two durable jobs `pi.things.making` (abandoned on crash -> retire cleanup)
// and `pi.things.made` (rerun on crash, waits for registered/fit hooks, tracks pending attempts,
// aborted on removal/cut).
// Upstream: apps/p4/src/things/pending-makes.ts.

// Persisted job names and telemetry counters for pending makes.
var (
	MakingJobName         = PluginID("making")
	MadeJobName           = PluginID("made")
	MakingAbandonedMetric = PluginID("making-abandoned")
	MadeTriesMetric       = PluginID("made-tries")
	MadeWaitsMetric       = PluginID("made-waits")
)

// PendingMake identifies an in-flight make (thing or workspace).
type PendingMake struct {
	Thing     string `json:"thing"`
	Workspace string `json:"workspace"`
	Kind      string `json:"kind"`
}

// MadeAs distinguishes a thing make (carrying input) from a workspace make (no input).
type MadeAs struct {
	Of    string `json:"of"` // "thing" | "workspace"
	Input any    `json:"input,omitempty"`
}

// MadeArgs are passed to a kind's `made` hook.
type MadeArgs struct {
	Thing     string
	Workspace string // new workspace for workspace make; containing workspace for thing make
	Parent    string // populated for workspace make
	Input     any    // populated for thing make
	By        Source
}

// MadeHook is a kind's post-commit `made` hook.
type MadeHook func(ctx context.Context, args MadeArgs) error

// MadeNowKind describes whether a committed make's `made` hook can run right now.
type MadeNowKind string

const (
	MadeNowReady  MadeNowKind = "ready"
	MadeNowAbsent MadeNowKind = "absent"
	MadeNowUnfit  MadeNowKind = "unfit"
)

// MadeNow is the readiness answer for a pending `made` run.
type MadeNow struct {
	Kind   MadeNowKind
	Made   MadeHook // nil when Kind == MadeNowReady and kind declares no made hook
	Reason string   // populated when Kind == MadeNowUnfit
}

// MadePendingStatus is exposed by ThingsStore.madePending.
type MadePendingStatus struct {
	Thing    string `json:"thing"`
	Attempts int    `json:"attempts"`
	Error    string `json:"error,omitempty"`
}

// RetireArgs names a thing or workspace whose `deleted` hook should run on cleanup.
type RetireArgs struct {
	Thing string `json:"thing"`
	Kind  string `json:"kind"`
}

// PendingMakesStore provides the store callbacks needed by PendingMakesRun.
type PendingMakesStore interface {
	Exists(ctx context.Context, thing string) (bool, error)
	Live(workspace string) bool
	MadeNow(make PendingMake, made MadeAs) MadeNow
	WaitChanged(ctx context.Context, make PendingMake) error
	Retire(ctx context.Context, row RetireArgs) error
	Incarnation() string
	Count(metric string)
	ReportError(msg string, err error)
}

type underWayEntry struct {
	thingKind string
	settled   chan struct{}
	once      sync.Once
}

func (e *underWayEntry) resolve() {
	e.once.Do(func() { close(e.settled) })
}

type madeRunEntry struct {
	make     PendingMake
	made     MadeAs
	by       Source
	attempts int
	lastErr  string
	blocked  bool
	cancel   context.CancelFunc
	inHook   bool
	done     chan struct{}
}

// PendingMakesRun coordinates making-phase secret eligibility, undo/abandon retirement,
// and committed `made` hook execution/abortion.
type PendingMakesRun struct {
	store    PendingMakesStore
	mu       sync.Mutex
	underWay map[string]*underWayEntry
	madeRuns map[string]*madeRunEntry
}

// NewPendingMakesRun creates a PendingMakesRun backed by store.
func NewPendingMakesRun(store PendingMakesStore) *PendingMakesRun {
	return &PendingMakesRun{
		store:    store,
		underWay: make(map[string]*underWayEntry),
		madeRuns: make(map[string]*madeRunEntry),
	}
}

// Begin starts a `making` phase for make (`makes` is "thing" or "workspace").
// While an ordinary thing make is under way, MakingThingKind returns its kind so
// ThingRecords may reserve secrets for it.
func (p *PendingMakesRun) Begin(makes string, make PendingMake) {
	p.mu.Lock()
	defer p.mu.Unlock()
	entry := p.pendingLocked(make.Thing)
	if makes == "thing" {
		entry.thingKind = make.Kind
	}
}

// MakingThingKind returns the kind of an ordinary thing whose making phase can still acquire secrets.
func (p *PendingMakesRun) MakingThingKind(thing string) (string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	entry, ok := p.underWay[thing]
	if !ok || entry.thingKind == "" {
		return "", false
	}
	return entry.thingKind, true
}

// Settled marks a making job as settled (committed or undone), clearing secret eligibility.
func (p *PendingMakesRun) Settled(thing string) {
	p.mu.Lock()
	entry, ok := p.underWay[thing]
	if ok {
		entry.thingKind = ""
		delete(p.underWay, thing)
	}
	p.mu.Unlock()
	if ok {
		entry.resolve()
	}
}

// Undo refuses late secret reservations, durably retires the uncommitted make, then settles it.
func (p *PendingMakesRun) Undo(ctx context.Context, row RetireArgs) error {
	p.mu.Lock()
	if entry, ok := p.underWay[row.Thing]; ok {
		entry.thingKind = ""
	}
	p.mu.Unlock()
	if err := p.store.Retire(ctx, row); err != nil {
		return err
	}
	p.Settled(row.Thing)
	return nil
}

// Abandon simulates a crash/stop abandoning an unsettled `making` job: counts MAKING_ABANDONED
// and retires it unless the make already committed (store.Exists == true).
func (p *PendingMakesRun) Abandon(ctx context.Context, make PendingMake) error {
	p.Settled(make.Thing)
	p.store.Count(MakingAbandonedMetric)
	exists, err := p.store.Exists(ctx, make.Thing)
	if err != nil {
		return err
	}
	if exists {
		return nil
	}
	return p.store.Retire(ctx, RetireArgs{Thing: make.Thing, Kind: make.Kind})
}

// Commit registers a committed make's `made` run.
func (p *PendingMakesRun) Commit(make PendingMake, made MadeAs, by Source) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.madeRuns[make.Thing] = &madeRunEntry{
		make: make,
		made: made,
		by:   by,
		done: makeChan(),
	}
}

func makeChan() chan struct{} { return make(chan struct{}) }

// RunMadeOnce executes one attempt of thing's committed `made` run:
// checks liveness/existence, waits for hook registration/fitness if needed, runs the hook,
// counts MADE_TRIES, and removes the run on success or disappearance.
func (p *PendingMakesRun) RunMadeOnce(ctx context.Context, thing string) error {
	p.mu.Lock()
	run, ok := p.madeRuns[thing]
	if !ok {
		p.mu.Unlock()
		return nil
	}
	runCtx, cancel := context.WithCancel(ctx)
	run.cancel = cancel
	p.mu.Unlock()

	defer func() {
		cancel()
		p.store.Count(MadeTriesMetric)
	}()

	for {
		if run.made.Of == "workspace" {
			if !p.store.Live(madeWorkspaceOf(run.make, run.made)) {
				p.finishMadeRun(thing, run)
				return nil
			}
		} else {
			exists, err := p.store.Exists(runCtx, run.make.Thing)
			if err != nil {
				p.recordAttemptError(run, err)
				return err
			}
			if !exists {
				p.finishMadeRun(thing, run)
				return nil
			}
		}

		now := p.store.MadeNow(run.make, run.made)
		switch now.Kind {
		case MadeNowReady:
			if now.Made != nil {
				p.mu.Lock()
				run.inHook = true
				p.mu.Unlock()
				err := now.Made(runCtx, madeArgsOf(run.make, run.made, run.by))
				p.mu.Lock()
				run.inHook = false
				p.mu.Unlock()
				if err != nil {
					p.recordAttemptError(run, err)
					return err
				}
			}
			p.finishMadeRun(thing, run)
			return nil
		case MadeNowUnfit:
			p.store.ReportError(
				fmt.Sprintf("things: %s's made waits for code that reads its input: %s", run.make.Thing, now.Reason),
				nil,
			)
		}

		p.store.Count(MadeWaitsMetric)
		if err := p.store.WaitChanged(runCtx, run.make); err != nil {
			p.recordAttemptError(run, err)
			return err
		}
	}
}

func (p *PendingMakesRun) recordAttemptError(run *madeRunEntry, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	run.attempts++
	if err != nil {
		run.lastErr = err.Error()
	}
}

func (p *PendingMakesRun) finishMadeRun(thing string, run *madeRunEntry) {
	p.mu.Lock()
	if p.madeRuns[thing] == run {
		delete(p.madeRuns, thing)
	}
	p.mu.Unlock()
	select {
	case <-run.done:
	default:
		close(run.done)
	}
}

// MadePending returns status for every non-blocked committed make whose `made` hasn't finished yet.
func (p *PendingMakesRun) MadePending() []MadePendingStatus {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []MadePendingStatus
	for _, run := range p.madeRuns {
		if run.blocked {
			continue
		}
		out = append(out, MadePendingStatus{
			Thing:    run.make.Thing,
			Attempts: run.attempts,
			Error:    run.lastErr,
		})
	}
	return out
}

// MakingIn reports whether any non-blocked pending `made` acts in workspaces or on things.
func (p *PendingMakesRun) MakingIn(workspaces, thingsSet map[string]struct{}) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, run := range p.madeRuns {
		if run.blocked {
			continue
		}
		if _, ok := thingsSet[run.make.Thing]; ok {
			return true
		}
		if _, ok := workspaces[madeWorkspaceOf(run.make, run.made)]; ok {
			return true
		}
	}
	return false
}

// Cut aborts pending workspace `made` runs for workspaces where cut(ws) is true.
func (p *PendingMakesRun) Cut(cut func(workspace string) bool) {
	p.mu.Lock()
	var cancels []context.CancelFunc
	for id, run := range p.madeRuns {
		if run.blocked || run.made.Of != "workspace" || !cut(run.make.Thing) {
			continue
		}
		if run.cancel != nil {
			cancels = append(cancels, run.cancel)
		}
		delete(p.madeRuns, id)
	}
	p.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
}

// Removed aborts pending `made` runs for any thing ID in removedThings.
func (p *PendingMakesRun) Removed(removedThings map[string]struct{}) {
	p.mu.Lock()
	var cancels []context.CancelFunc
	for id, run := range p.madeRuns {
		if _, ok := removedThings[id]; !ok {
			continue
		}
		if run.cancel != nil {
			cancels = append(cancels, run.cancel)
		}
		delete(p.madeRuns, id)
	}
	p.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
}

func (p *PendingMakesRun) pendingLocked(thing string) *underWayEntry {
	entry, ok := p.underWay[thing]
	if !ok {
		entry = &underWayEntry{settled: make(chan struct{})}
		p.underWay[thing] = entry
	}
	return entry
}

func madeWorkspaceOf(make PendingMake, made MadeAs) string {
	if made.Of == "workspace" {
		return make.Thing
	}
	return make.Workspace
}

func madeArgsOf(make PendingMake, made MadeAs, by Source) MadeArgs {
	if made.Of == "workspace" {
		return MadeArgs{
			Thing:     make.Thing,
			Workspace: make.Thing,
			Parent:    make.Workspace,
			By:        by,
		}
	}
	return MadeArgs{
		Thing:     make.Thing,
		Workspace: make.Workspace,
		Input:     made.Input,
		By:        by,
	}
}
