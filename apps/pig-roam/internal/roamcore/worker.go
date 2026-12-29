// This file ports upstream apps/p4/src/worker.ts: the session worker's
// ending lifecycle (WorkerEnding: latch, per-registration take-back, settled
// step execution with panic recovery, single close), WorkerRuntime, WorkerBusy
// composition, and IPC control protocol handling (start, reload, shutdown,
// ending refusal, forced exit deadline).
package roamcore

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
)

// ForcedExitMS is how long a worker's shutdown closes get before forced exit
// (upstream FORCED_EXIT_MS = 3000).
const ForcedExitMS = 3000

// ForcedExitTimeout is ForcedExitMS as a time.Duration.
const ForcedExitTimeout = ForcedExitMS * time.Millisecond

// WorkerModules lists the API specifiers evaluated into worker plugin facets
// (upstream WORKER_MODULES: never the server module).
var WorkerModules = []string{
	"@earendil-works/p4/v1",
	"@earendil-works/p4/v1/worker",
}

// WorkerEndStep is an async cleanup step registered via AtEnd.
type WorkerEndStep func(ctx context.Context) error

type endRegistration struct {
	id   uint64
	step WorkerEndStep
}

// WorkerEnding implements WorkerRuntime.end, atEnd, and ending
// (upstream workerEnding, apps/p4/src/worker.ts:197-225).
type WorkerEnding struct {
	session   base.SessionId
	closeFn   func()
	reportErr func(label string, err any)

	mu     sync.Mutex
	nextID uint64
	steps  []endRegistration
	ending bool
	done   chan struct{}
}

// NewWorkerEnding creates a WorkerEnding for session that invokes closeFn once
// after all registered steps have settled.
func NewWorkerEnding(session base.SessionId, closeFn func(), reportErr func(label string, err any)) *WorkerEnding {
	return &WorkerEnding{
		session:   session,
		closeFn:   closeFn,
		reportErr: reportErr,
		done:      make(chan struct{}),
	}
}

// Ending reports whether End() has been called.
func (w *WorkerEnding) Ending() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.ending
}

// Done returns a channel closed once all end steps and closeFn have finished.
func (w *WorkerEnding) Done() <-chan struct{} {
	return w.done
}

// AtEnd registers step to run when End() is called and returns a take-back
// function that removes ONLY this registration (registering the same function
// twice produces two independent registrations). Does nothing once ending.
func (w *WorkerEnding) AtEnd(step WorkerEndStep) func() {
	if step == nil {
		return func() {}
	}
	w.mu.Lock()
	if w.ending {
		w.mu.Unlock()
		return func() {}
	}
	w.nextID++
	id := w.nextID
	w.steps = append(w.steps, endRegistration{id: id, step: step})
	w.mu.Unlock()

	return func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		for i, reg := range w.steps {
			if reg.id == id {
				w.steps = append(w.steps[:i], w.steps[i+1:]...)
				return
			}
		}
	}
}

// End latches ending=true on the first call, runs every registered step once
// concurrently under a background context (recovering panics as errors),
// reports any failures, and calls closeFn once all steps settle. Subsequent
// calls are no-ops.
func (w *WorkerEnding) End() {
	w.mu.Lock()
	if w.ending {
		w.mu.Unlock()
		return
	}
	w.ending = true
	snapshot := w.steps
	w.steps = nil
	w.mu.Unlock()

	go func() {
		defer close(w.done)
		var wg sync.WaitGroup
		var errsMu sync.Mutex
		var errs []any
		for _, reg := range snapshot {
			wg.Add(1)
			go func(step WorkerEndStep) {
				defer wg.Done()
				defer func() {
					if r := recover(); r != nil {
						errsMu.Lock()
						errs = append(errs, r)
						errsMu.Unlock()
					}
				}()
				if err := step(context.Background()); err != nil {
					errsMu.Lock()
					errs = append(errs, err)
					errsMu.Unlock()
				}
			}(reg.step)
		}
		wg.Wait()
		if w.reportErr != nil {
			label := fmt.Sprintf("pig-roam worker %s: its end failed", w.session)
			for _, e := range errs {
				w.reportErr(label, e)
			}
		}
		if w.closeFn != nil {
			w.closeFn()
		}
	}()
}

// WorkerRuntimeValues holds the process values of a session worker.
type WorkerRuntimeValues struct {
	Session        base.SessionId
	Dir            string
	IdleMS         int64
	CodemodeWorker string
	Close          func()
	ReportError    func(label string, err any)
}

// WorkerRuntime exposes a session worker's values together with its WorkerEnding
// (upstream workerRuntime, apps/p4/src/worker.ts:180-190).
type WorkerRuntime struct {
	Session        base.SessionId
	Dir            string
	IdleMS         int64
	CodemodeWorker string
	Close          func()
	*WorkerEnding
}

// NewWorkerRuntime constructs a WorkerRuntime whose Ending stops via values.Close.
func NewWorkerRuntime(values WorkerRuntimeValues) *WorkerRuntime {
	return &WorkerRuntime{
		Session:        values.Session,
		Dir:            values.Dir,
		IdleMS:         values.IdleMS,
		CodemodeWorker: values.CodemodeWorker,
		Close:          values.Close,
		WorkerEnding:   NewWorkerEnding(values.Session, values.Close, values.ReportError),
	}
}

// ComposeWorkerBusy sums all contributed worker busy counts
// (upstream workerCoreFacet, apps/p4/src/worker.ts:243).
func ComposeWorkerBusy(table registries.RegistryTable[int]) int {
	sum := 0
	for _, item := range table {
		sum += item.Value
	}
	return sum
}

// ToWorkerMessage represents an IPC control message sent from server to worker.
type ToWorkerMessage struct {
	Kind    string // "start" | "reload" | "shutdown"
	Session base.SessionId
	Dir     string
	Lock    string
	IdleMS  int64
	Scripts []PluginScriptInfo
}

// FromWorkerMessage represents an IPC control message sent from worker to server.
type FromWorkerMessage struct {
	Kind   string // "locked" | "ready" | "reloaded" | "reload_failed" | "ending" | "closed"
	Report *ReloadReport
	Runs   map[string]LoadedScript
	Error  string
}

// WorkerLifecycleHooks supplies the process-level operations for WorkerController.
type WorkerLifecycleHooks struct {
	Send       func(msg FromWorkerMessage) error
	Lock       func(ctx context.Context, lockPath string) error
	Load       func(ctx context.Context, msg ToWorkerMessage) (*WorkerRuntime, LoadReport, map[string]LoadedScript, error)
	Reload     func(ctx context.Context, scripts []PluginScriptInfo) (ReloadReport, map[string]LoadedScript, error)
	CurrentRun func() map[string]LoadedScript
	CloseHost  func(ctx context.Context) error
	CloseStore func(ctx context.Context) error
	Exit       func(code int)
	ReportErr  func(label string, err any)
	ExitDelay  time.Duration // defaults to ForcedExitTimeout
}

// WorkerController coordinates the session worker IPC lifecycle
// (upstream runWorker, apps/p4/src/worker.ts:37-136).
type WorkerController struct {
	hooks WorkerLifecycleHooks

	mu       sync.Mutex
	started  *WorkerRuntime
	stopping bool
}

// NewWorkerController creates a WorkerController with the given hooks.
func NewWorkerController(hooks WorkerLifecycleHooks) *WorkerController {
	if hooks.ExitDelay <= 0 {
		hooks.ExitDelay = ForcedExitTimeout
	}
	return &WorkerController{hooks: hooks}
}

// HandleMessage processes one ToWorkerMessage ("start", "reload", or "shutdown").
func (c *WorkerController) HandleMessage(ctx context.Context, msg ToWorkerMessage) error {
	switch msg.Kind {
	case "start":
		return c.handleStart(ctx, msg)
	case "reload":
		c.handleReload(ctx, msg.Scripts)
		return nil
	case "shutdown":
		c.Shutdown(ctx)
		return nil
	default:
		return nil
	}
}

func (c *WorkerController) handleStart(ctx context.Context, msg ToWorkerMessage) error {
	if c.hooks.Lock != nil {
		if err := c.hooks.Lock(ctx, msg.Lock); err != nil {
			return err
		}
	}
	c.send(FromWorkerMessage{Kind: "locked"})
	if c.hooks.Load == nil {
		return errors.New("pig-roam worker: missing load hook")
	}
	rt, loadReport, runs, err := c.hooks.Load(ctx, msg)
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.started = rt
	c.mu.Unlock()

	added := make([]string, 0, len(runs))
	for name := range runs {
		added = append(added, name)
	}
	c.send(FromWorkerMessage{
		Kind: "ready",
		Report: &ReloadReport{
			Added:   added,
			Changed: []string{},
			Removed: []string{},
			Failed:  loadReport.Failed,
		},
		Runs: runs,
	})
	return nil
}

func (c *WorkerController) handleReload(ctx context.Context, scripts []PluginScriptInfo) {
	c.mu.Lock()
	rt := c.started
	stopping := c.stopping
	c.mu.Unlock()

	if rt == nil {
		return
	}
	// An ending worker takes no reload: it answers "ending" at once.
	if stopping || rt.Ending() {
		c.send(FromWorkerMessage{Kind: "ending"})
		return
	}
	if c.hooks.Reload == nil {
		return
	}
	report, runs, err := c.hooks.Reload(ctx, scripts)
	if err != nil {
		var curRuns map[string]LoadedScript
		if c.hooks.CurrentRun != nil {
			curRuns = c.hooks.CurrentRun()
		}
		c.send(FromWorkerMessage{
			Kind:  "reload_failed",
			Error: err.Error(),
			Runs:  curRuns,
		})
		return
	}
	c.send(FromWorkerMessage{
		Kind:   "reloaded",
		Report: &report,
		Runs:   runs,
	})
}

// Leave stops the worker cleanly (sending "closed" first while the link still
// stands, then closing host then store).
func (c *WorkerController) Leave(ctx context.Context) {
	if !c.stopsNow() {
		return
	}
	c.send(FromWorkerMessage{Kind: "closed"})
	c.closeAndExit(ctx)
}

// Shutdown stops the worker on external shutdown, disconnect, or signal.
func (c *WorkerController) Shutdown(ctx context.Context) {
	if !c.stopsNow() {
		return
	}
	c.closeAndExit(ctx)
}

func (c *WorkerController) stopsNow() bool {
	c.mu.Lock()
	if c.stopping {
		c.mu.Unlock()
		return false
	}
	c.stopping = true
	c.mu.Unlock()
	return true
}

func (c *WorkerController) closeAndExit(ctx context.Context) {
	done := make(chan int, 1)
	go func() {
		var failed []error
		if c.hooks.CloseHost != nil {
			if err := c.hooks.CloseHost(ctx); err != nil {
				failed = append(failed, err)
			}
		}
		if c.hooks.CloseStore != nil {
			if err := c.hooks.CloseStore(ctx); err != nil {
				failed = append(failed, err)
			}
		}
		if len(failed) > 0 {
			if c.hooks.ReportErr != nil {
				c.hooks.ReportErr("pig-roam worker: its close failed", errors.Join(failed...))
			}
			done <- 1
			return
		}
		done <- 0
	}()

	timer := time.NewTimer(c.hooks.ExitDelay)
	defer timer.Stop()

	var code int
	select {
	case code = <-done:
	case <-timer.C:
		if c.hooks.ReportErr != nil {
			c.hooks.ReportErr("pig-roam worker", fmt.Errorf("its close did not finish within %d s", int(c.hooks.ExitDelay/time.Second)))
		}
		code = 1
	}
	if c.hooks.Exit != nil {
		c.hooks.Exit(code)
	}
}

func (c *WorkerController) send(msg FromWorkerMessage) {
	if c.hooks.Send != nil {
		_ = c.hooks.Send(msg)
	}
}
