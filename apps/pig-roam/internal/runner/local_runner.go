package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins"
	chordworkers "github.com/Pi-in-Go/PiG/chord/nextnode/workers"
)

// sessionIDPattern validates a single safe path segment under <dataDir>/workers/<session>
// (apps/p4/plugins/runner/local-runner.ts:46).
var sessionIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$`)

// IsValidSessionID reports whether s matches the runner's SESSION_ID path-boundary regex.
func IsValidSessionID(s base.SessionId) bool {
	return sessionIDPattern.MatchString(string(s))
}

type workerQueue struct {
	session base.SessionId
	opMu    sync.Mutex // serializes operations for this session

	mu      sync.Mutex
	pending int
	worker  *WorkerProcess
	forking chan *WorkerProcess
	failed  string

	// Under mu: one timer, first for recovery, then for idle history expiry.
	timer        *time.Timer
	lastFailure  time.Time
	lastRecovery time.Time
	delay        time.Duration
}

// LocalRunner implements base.WorkerRunner on the local machine
// (apps/p4/plugins/runner/local-runner.ts:55).
type LocalRunner struct {
	runtime func() RunnerRuntime
	startMs time.Duration
	graceMs time.Duration

	mu      sync.Mutex
	queues  map[base.SessionId]*workerQueue
	closing bool
}

var _ base.WorkerRunner = (*LocalRunner)(nil)

// NewLocalRunner creates a LocalRunner over runtime (read at each use).
func NewLocalRunner(runtime func() RunnerRuntime) *LocalRunner {
	return &LocalRunner{
		runtime: runtime,
		startMs: START_MS,
		graceMs: GRACE_MS,
		queues:  make(map[base.SessionId]*workerQueue),
	}
}

// SetTimeouts overrides START_MS and GRACE_MS (for tests).
func (r *LocalRunner) SetTimeouts(startMs, graceMs time.Duration) {
	r.startMs = startMs
	r.graceMs = graceMs
}

// Start spawns (or queues behind exiting) a session worker, clearing stale locks,
// checking crash failure latch, and returning StartedWorker with refused callback
// (apps/p4/plugins/runner/local-runner.ts:65).
func (r *LocalRunner) Start(address contracts.Address, ctx context.Context) (base.StartedWorker, error) {
	r.mu.Lock()
	if r.closing {
		r.mu.Unlock()
		return base.StartedWorker{}, closedErr()
	}
	sessVal, _ := address.Params.Value("session").(string)
	session := base.SessionId(sessVal)
	q := r.queueOfLocked(session)
	q.mu.Lock()
	q.pending++
	q.mu.Unlock()
	r.mu.Unlock()

	defer func() {
		q.mu.Lock()
		q.pending--
		q.mu.Unlock()
		r.forget(q)
	}()

	q.opMu.Lock()
	defer q.opMu.Unlock()
	q.mu.Lock()
	prev := q.worker
	q.mu.Unlock()
	if prev != nil {
		// The exit observer and this waiter wake together. Record the crash
		// before testing the latch, whichever goroutine wins.
		r.exited(q, prev, prev.Gone())
	}

	q.mu.Lock()
	failed := q.failed
	q.mu.Unlock()
	if failed != "" {
		return base.StartedWorker{}, data.NewChordError(data.ChordErrorInit{
			Code:    data.CodeUnavailable,
			Message: fmt.Sprintf("runner: session %s: worker %s", session, failed),
		}, nil)
	}

	forkCh := make(chan *WorkerProcess, 1)
	q.mu.Lock()
	q.forking = forkCh
	q.mu.Unlock()

	wp, err := r.fork(q, ctx)
	forkCh <- wp
	close(forkCh)

	q.mu.Lock()
	q.forking = nil
	q.mu.Unlock()

	if err != nil {
		return base.StartedWorker{}, err
	}
	return base.StartedWorker{
		Link:    wp.Link(),
		Refused: func() { go wp.Stop() },
	}, nil
}

// Stop suspends the session route, recovers any unsettled start, and stops the worker
// (apps/p4/plugins/runner/local-runner.ts:89).
func (r *LocalRunner) Stop(session base.SessionId) error {
	rt := r.runtime()
	if rt.Sessions != nil {
		rt.Sessions.Suspend(base.SessionAddress(session))
	}

	r.mu.Lock()
	q, ok := r.queues[session]
	if !ok {
		r.mu.Unlock()
		return nil
	}
	q.mu.Lock()
	q.pending++
	live := q.worker
	q.mu.Unlock()
	r.mu.Unlock()

	defer func() {
		q.mu.Lock()
		q.pending--
		q.mu.Unlock()
		r.forget(q)
	}()

	if rt.Sessions != nil {
		rt.Sessions.Recover(base.SessionAddress(session))
	}
	if live != nil {
		go live.Stop()
	}

	q.opMu.Lock()
	defer q.opMu.Unlock()

	q.mu.Lock()
	w := q.worker
	q.mu.Unlock()
	if w != nil {
		w.Stop()
	}
	return nil
}

// Retry clears any latched crash failure and retries the session route
// (apps/p4/plugins/runner/local-runner.ts:103).
func (r *LocalRunner) Retry(session base.SessionId) {
	r.clearFailure(session)
	rt := r.runtime()
	if rt.Sessions != nil {
		rt.Sessions.Retry(base.SessionAddress(session))
	}
}

// Remove validates SESSION_ID path boundary under <dataDir>/workers/<session>,
// stops the worker, and recursively deletes its directory
// (apps/p4/plugins/runner/local-runner.ts:108).
func (r *LocalRunner) Remove(session base.SessionId, ctx context.Context) error {
	dir := r.dirOf(session)
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	absWorkers, err := filepath.Abs(r.workersDir())
	if err != nil {
		return err
	}
	if !IsValidSessionID(session) || filepath.Dir(absDir) != absWorkers {
		quoted, _ := json.Marshal(string(session))
		return data.Invalid(data.ReasonArgs, fmt.Sprintf("runner: %s is no session id", string(quoted)))
	}
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}

	var begunMu sync.Mutex
	begun := false
	done := make(chan error, 1)

	go func() {
		_ = r.Stop(session)

		r.mu.Lock()
		q := r.queueOfLocked(session)
		q.mu.Lock()
		q.pending++
		q.mu.Unlock()
		r.mu.Unlock()

		defer func() {
			q.mu.Lock()
			q.pending--
			q.mu.Unlock()
			r.forget(q)
		}()

		q.opMu.Lock()
		defer q.opMu.Unlock()

		q.mu.Lock()
		w := q.worker
		q.mu.Unlock()
		if w != nil {
			w.Stop()
		}
		if ctx.Err() != nil {
			done <- context.Cause(ctx)
			return
		}
		begunMu.Lock()
		begun = true
		begunMu.Unlock()
		done <- os.RemoveAll(dir)
	}()

	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		begunMu.Lock()
		started := begun
		begunMu.Unlock()
		if started {
			return <-done
		}
		return context.Cause(ctx)
	}
}

// Stored lists stored session directories under <dataDir>/workers/ matching SESSION_ID
// (apps/p4/plugins/runner/local-runner.ts:139).
func (r *LocalRunner) Stored(ctx context.Context) ([]base.SessionId, error) {
	if ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}
	entries, err := os.ReadDir(r.workersDir())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []base.SessionId{}, nil
		}
		return nil, err
	}
	out := make([]base.SessionId, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() && IsValidSessionID(base.SessionId(entry.Name())) {
			out = append(out, base.SessionId(entry.Name()))
		}
	}
	return out, nil
}

// State reports per-session starting(waiting:"lock")/running/stopping/failed states
// (apps/p4/plugins/runner/local-runner.ts:155).
func (r *LocalRunner) State() map[base.SessionId]base.WorkerState {
	r.mu.Lock()
	queues := make([]*workerQueue, 0, len(r.queues))
	for _, q := range r.queues {
		queues = append(queues, q)
	}
	r.mu.Unlock()

	out := make(map[base.SessionId]base.WorkerState)
	for _, q := range queues {
		q.mu.Lock()
		failed := q.failed
		w := q.worker
		sess := q.session
		q.mu.Unlock()

		if failed != "" {
			out[sess] = base.WorkerState{Status: "failed", Reason: failed}
		} else if w != nil && w.PID() > 0 {
			st := base.WorkerState{Status: w.Status(), PID: w.PID()}
			if st.Status == "starting" && !w.Locked() {
				st.Waiting = "lock"
			}
			out[sess] = st
		}
	}
	return out
}

// PIDs returns live worker PIDs across all sessions (apps/p4/plugins/runner/local-runner.ts:165).
func (r *LocalRunner) PIDs() []int {
	r.mu.Lock()
	queues := make([]*workerQueue, 0, len(r.queues))
	for _, q := range r.queues {
		queues = append(queues, q)
	}
	r.mu.Unlock()

	var pids []int
	for _, q := range queues {
		q.mu.Lock()
		w := q.worker
		q.mu.Unlock()
		if w != nil && w.Alive() && w.PID() > 0 {
			pids = append(pids, w.PID())
		}
	}
	return pids
}

// Reload clears crashed failures, recovers their routes, and ships updated scripts to
// all running and in-flight forking workers (apps/p4/plugins/runner/local-runner.ts:171).
func (r *LocalRunner) Reload(ctx context.Context) (base.WorkerReloadResult, error) {
	rt := r.runtime()
	r.mu.Lock()
	queues := make([]*workerQueue, 0, len(r.queues))
	for _, q := range r.queues {
		queues = append(queues, q)
	}
	r.mu.Unlock()

	for _, q := range queues {
		q.mu.Lock()
		hasFailed := q.failed != ""
		if hasFailed {
			q.resetFailure()
		}
		q.mu.Unlock()
		if hasFailed {
			r.forget(q)
			if rt.Sessions != nil {
				rt.Sessions.Recover(base.SessionAddress(q.session))
			}
		}
	}

	var scripts []plugins.PluginScript
	if rt.WorkerScripts != nil {
		var err error
		scripts, err = rt.WorkerScripts(ctx)
		if err != nil {
			return base.WorkerReloadResult{}, err
		}
	}

	var (
		wg    sync.WaitGroup
		resMu sync.Mutex
		hosts []base.AppliedHost
	)
	for _, q := range queues {
		wg.Add(1)
		go func(q *workerQueue) {
			defer wg.Done()
			q.mu.Lock()
			w := q.worker
			forkCh := q.forking
			q.mu.Unlock()
			if w == nil && forkCh != nil {
				w = <-forkCh
			}
			if w == nil || w.Status() == "stopping" {
				return
			}
			if ah, ok := w.Reload(scripts); ok && ah != nil {
				resMu.Lock()
				hosts = append(hosts, *ah)
				resMu.Unlock()
			}
		}(q)
	}
	wg.Wait()
	return base.WorkerReloadResult{Hosts: hosts}, nil
}

// Close refuses new starts, recovers sessions for any successor runner, and stops all workers concurrently
// (apps/p4/plugins/runner/local-runner.ts:188).
func (r *LocalRunner) Close() error {
	r.mu.Lock()
	r.closing = true
	queues := make([]*workerQueue, 0, len(r.queues))
	for _, q := range r.queues {
		q.mu.Lock()
		q.cancelTimer()
		q.mu.Unlock()
		queues = append(queues, q)
	}
	r.mu.Unlock()

	rt := r.runtime()
	var wg sync.WaitGroup
	for _, q := range queues {
		wg.Add(1)
		go func(q *workerQueue) {
			defer wg.Done()
			if rt.Sessions != nil {
				rt.Sessions.Recover(base.SessionAddress(q.session))
			}
			q.mu.Lock()
			w := q.worker
			q.mu.Unlock()
			if w != nil {
				w.Stop()
			}
			// A fork can have passed its closing check but not published
			// its worker yet. Wait behind it, after unblocking any waiter.
			q.opMu.Lock()
			q.mu.Lock()
			next := q.worker
			q.mu.Unlock()
			q.opMu.Unlock()
			if next != nil && next != w {
				next.Stop()
			}
		}(q)
	}
	wg.Wait()
	return nil
}

func (r *LocalRunner) fork(q *workerQueue, ctx context.Context) (*WorkerProcess, error) {
	rt := r.runtime()
	dir := r.dirOf(q.session)
	lock := "p4-session:" + dir

	if rt.ClearStaleLock != nil {
		if err := rt.ClearStaleLock(ctx, lock); err != nil {
			return nil, err
		}
	} else {
		_, _ = chordworkers.ClearStaleLock(lock, ctx)
	}

	var scripts []plugins.PluginScript
	if rt.WorkerScripts != nil {
		var err error
		scripts, err = rt.WorkerScripts(ctx)
		if err != nil {
			return nil, err
		}
	}

	r.mu.Lock()
	closing := r.closing
	r.mu.Unlock()
	if closing {
		return nil, closedErr()
	}

	start := ToWorker{
		Kind:    ToWorkerStart,
		Session: q.session,
		Dir:     dir,
		Lock:    lock,
		IdleMs:  rt.WorkerIdleMs,
		Scripts: scripts,
	}
	wp := NewWorkerProcess(ctx, rt, start, r.startMs, r.graceMs)

	q.mu.Lock()
	q.worker = wp
	q.mu.Unlock()

	go func() { r.exited(q, wp, wp.Gone()) }()
	return wp, nil
}

const (
	maxBackoff    = 10 * time.Minute
	failureWindow = time.Hour
	linkWindow    = time.Minute
)

func (r *LocalRunner) exited(q *workerQueue, wp *WorkerProcess, exit Exit) {
	r.mu.Lock()
	q.mu.Lock()
	if q.worker == wp {
		q.worker = nil
		if exit.Kind != ExitClean && !r.closing {
			q.cancelTimer()
			now := time.Now()
			if exit.Kind == ExitLost && now.Sub(q.lastRecovery) >= linkWindow {
				// A held route already resolves after a dropped link. Only
				// repeats inside a minute need the crash backoff.
				q.lastRecovery = now
				r.arm(q, linkWindow)
			} else {
				q.failed = exit.Reason
				if exit.Kind == ExitLost {
					q.failed += " again within 60 s of the last"
				}
				if q.delay == 0 || now.Sub(q.lastFailure) >= failureWindow {
					q.delay = time.Second
				} else {
					q.delay = min(2*q.delay, maxBackoff)
				}
				q.lastFailure = now
				r.arm(q, q.delay)
			}
		}
	}
	q.mu.Unlock()
	r.mu.Unlock()
	r.forget(q)
}

// Called under both locks. Timer identity rejects callbacks already queued
// when Stop loses the race with expiry, even after another crash.
func (r *LocalRunner) arm(q *workerQueue, delay time.Duration) {
	var timer *time.Timer
	timer = time.AfterFunc(delay, func() {
		r.mu.Lock()
		q.mu.Lock()
		if r.closing || r.queues[q.session] != q || q.timer != timer {
			q.mu.Unlock()
			r.mu.Unlock()
			return
		}
		q.timer = nil
		recoverRoute := q.failed != ""
		if recoverRoute {
			q.failed = ""
			q.lastRecovery = time.Now()
			r.arm(q, linkWindow)
		} else {
			// Forget idle queues after a minute. A live worker still
			// carries its failure count until the hour rolls over.
			q.lastRecovery = time.Time{}
		}
		q.mu.Unlock()
		r.mu.Unlock()
		// Resolving can re-enter Start. Recover, unlike Retry, never
		// unsuspends a route that a holder explicitly stopped.
		if recoverRoute {
			if sessions := r.runtime().Sessions; sessions != nil {
				sessions.Recover(base.SessionAddress(q.session))
			}
		} else {
			r.forget(q)
		}
	})
	q.timer = timer
}

func (q *workerQueue) cancelTimer() {
	if q.timer != nil {
		q.timer.Stop()
		q.timer = nil
	}
}

func (q *workerQueue) resetFailure() {
	q.cancelTimer()
	q.failed = ""
	q.delay = 0
	q.lastFailure = time.Time{}
	q.lastRecovery = time.Time{}
}

func (r *LocalRunner) clearFailure(session base.SessionId) {
	r.mu.Lock()
	q, ok := r.queues[session]
	r.mu.Unlock()
	if !ok {
		return
	}
	q.mu.Lock()
	q.resetFailure()
	q.mu.Unlock()
	r.forget(q)
}

func (r *LocalRunner) workersDir() string {
	return filepath.Join(r.runtime().DataDir, "workers")
}

func (r *LocalRunner) dirOf(session base.SessionId) string {
	return filepath.Join(r.workersDir(), string(session))
}

func (r *LocalRunner) queueOfLocked(session base.SessionId) *workerQueue {
	if q, ok := r.queues[session]; ok {
		return q
	}
	q := &workerQueue{session: session}
	r.queues[session] = q
	return q
}

func (r *LocalRunner) forget(q *workerQueue) {
	r.mu.Lock()
	defer r.mu.Unlock()
	q.mu.Lock()
	empty := q.pending == 0 && q.worker == nil && q.failed == "" && q.timer == nil
	q.mu.Unlock()
	if empty && r.queues[q.session] == q {
		delete(r.queues, q.session)
	}
}

func closedErr() error {
	return data.NewChordError(data.ChordErrorInit{Code: data.CodeUnavailable, Message: "runner: closed"}, nil)
}

// ServerFacet returns the p4.runner server Chord facet contributing LocalRunner to base.WorkerRunnersRegistry
// (apps/p4/plugins/runner/server.ts:10).
func ServerFacet(local *LocalRunner) host.Facet {
	return host.DefineFacet(func(_ host.FacetHost, self host.FacetSelf) error {
		return self.Contribute(base.EraseRegistry(base.WorkerRunnersRegistry), base.WorkerRunner(local))
	})
}

// HostActivity mirrors Chord's host.activity counts (apps/p4/plugins/runner/worker.ts:20).
type HostActivity struct {
	References int
	Calls      int
	Jobs       int
	Lingering  int
}

// Total returns references + calls + jobs + lingering.
func (a HostActivity) Total() int {
	return a.References + a.Calls + a.Jobs + a.Lingering
}

// IdleWatcher implements p4.runner.idle on a session worker (apps/p4/plugins/runner/worker.ts:11).
// It watches host activity and WorkerBusy, calling WorkerRuntime.Close() after idleMs when both are 0
// and WorkerRuntime.Ending() is false.
type IdleWatcher struct {
	idleMs   time.Duration
	activity harness.NativeWatchable[HostActivity]
	busy     harness.NativeWatchable[int]
	ending   func() bool
	closeFn  func()

	mu      sync.Mutex
	timer   *time.Timer
	stopped bool
	handles []harness.WatchHandle
}

// NewIdleWatcher creates an IdleWatcher.
func NewIdleWatcher(
	idleMs time.Duration,
	activity harness.NativeWatchable[HostActivity],
	busy harness.NativeWatchable[int],
	ending func() bool,
	closeFn func(),
) *IdleWatcher {
	return &IdleWatcher{
		idleMs:   idleMs,
		activity: activity,
		busy:     busy,
		ending:   ending,
		closeFn:  closeFn,
	}
}

// Start begins watching activity and busy until ctx is cancelled or Stop() is called.
func (iw *IdleWatcher) Start(ctx context.Context) error {
	h1, err := iw.activity.Watch(ctx, func(HostActivity) { iw.check() })
	if err != nil {
		return err
	}
	h2, err := iw.busy.Watch(ctx, func(int) { iw.check() })
	if err != nil {
		h1.Stop()
		return err
	}
	iw.mu.Lock()
	iw.handles = []harness.WatchHandle{h1, h2}
	iw.mu.Unlock()
	iw.check()
	return nil
}

// Stop cancels any armed idle timer and detaches watches.
func (iw *IdleWatcher) Stop() {
	iw.mu.Lock()
	iw.stopped = true
	if iw.timer != nil {
		iw.timer.Stop()
		iw.timer = nil
	}
	handles := iw.handles
	iw.handles = nil
	iw.mu.Unlock()
	for _, h := range handles {
		h.Stop()
	}
}

func (iw *IdleWatcher) isIdle() bool {
	if iw.ending != nil && iw.ending() {
		return false
	}
	return iw.activity.Value().Total() == 0 && iw.busy.Value() == 0
}

func (iw *IdleWatcher) check() {
	iw.mu.Lock()
	defer iw.mu.Unlock()
	if iw.stopped {
		return
	}
	if iw.timer != nil {
		iw.timer.Stop()
		iw.timer = nil
	}
	if !iw.isIdle() {
		return
	}
	iw.timer = time.AfterFunc(iw.idleMs, func() {
		iw.mu.Lock()
		stopped := iw.stopped
		iw.mu.Unlock()
		if stopped {
			return
		}
		if iw.isIdle() {
			if iw.closeFn != nil {
				iw.closeFn()
			}
		} else {
			iw.check()
		}
	})
}
