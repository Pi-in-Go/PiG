// Package runner ports upstream apps/p4/plugins/runner/:
//   - LocalRunner (per-session WorkerQueue, stale lock clearing, crash failure latching,
//     START_MS=60s timeout, refused link handling, stop/retry/remove/stored/state/pids/reload/close)
//   - WorkerProcess (detached process group, control protocol ToWorker/FromWorker,
//     TellingLink server-vs-worker disconnect attribution, GRACE_MS=5s process-group SIGKILL,
//     store.Settled() barrier, incarnation-tagged ServerRuntime.WorkerReported)
//   - ServerFacet contributing LocalRunner to base.WorkerRunnersRegistry
//   - WorkerIdleController / WorkerFacet (p4.runner.idle watching host activity + WorkerBusy == 0)
package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/link"
	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins"
)

// PluginNamespace is the maker of the runner plugin's names (apps/p4/plugins/runner/plugin.ts).
var PluginNamespace = mustPluginNamespace("p4.runner")

func mustPluginNamespace(name string) base.PluginNamespace {
	ns, err := base.NewPluginNamespace(name)
	if err != nil {
		panic(err)
	}
	return ns
}

// START_MS is how long a worker may take to report ready before it is killed
// (apps/p4/plugins/runner/local-runner.ts:49).
const START_MS = 60 * time.Second

// GRACE_MS is how long a worker gets to exit once asked to stop or its link is gone before its process group is killed
// (apps/p4/plugins/runner/worker-process.ts:79).
const GRACE_MS = 5 * time.Second

// ExitKind discriminates how a WorkerProcess exited.
type ExitKind string

const (
	ExitClean ExitKind = "clean"
	ExitLost  ExitKind = "lost"
	ExitCrash ExitKind = "crash"
)

// Exit is how a worker's exit ended (apps/p4/plugins/runner/worker-process.ts:58).
type Exit struct {
	Kind   ExitKind
	Reason string
}

// ToWorkerKind tags messages sent from server to worker (apps/p4/plugins/runner/worker-process.ts:122).
type ToWorkerKind string

const (
	ToWorkerStart    ToWorkerKind = "start"
	ToWorkerReload   ToWorkerKind = "reload"
	ToWorkerShutdown ToWorkerKind = "shutdown"
)

// ToWorker is a control message sent from the server runner to a worker process.
type ToWorker struct {
	Kind    ToWorkerKind           `json:"kind"`
	Session base.SessionId         `json:"session,omitempty"`
	Dir     string                 `json:"dir,omitempty"`
	Lock    string                 `json:"lock,omitempty"`
	IdleMs  int64                  `json:"idleMs,omitempty"`
	Scripts []plugins.PluginScript `json:"scripts,omitempty"`
}

// FromWorkerKind tags messages sent from worker to server (apps/p4/plugins/runner/worker-process.ts:317).
type FromWorkerKind string

const (
	FromWorkerLocked       FromWorkerKind = "locked"
	FromWorkerReady        FromWorkerKind = "ready"
	FromWorkerClosed       FromWorkerKind = "closed"
	FromWorkerReloaded     FromWorkerKind = "reloaded"
	FromWorkerReloadFailed FromWorkerKind = "reload_failed"
)

// RunsDigest records the plugin digests a worker reports running.
type RunsDigest struct {
	Digests map[string]string `json:"digests,omitempty"`
}

// FromWorker is a control message sent from a worker process to the server runner.
type FromWorker struct {
	Kind   FromWorkerKind   `json:"kind"`
	Runs   *RunsDigest      `json:"runs,omitempty"`
	Report *host.LoadReport `json:"report,omitempty"`
	Error  string           `json:"error,omitempty"`
}

// RouteControl is the subset of host.RouteHandle that LocalRunner calls on the sessions route
// (apps/p4/plugins/runner/worker-process.ts:54).
type RouteControl interface {
	Suspend(address contracts.Address)
	Retry(address contracts.Address)
	Recover(address contracts.Address)
}

// RunnerRuntime is what LocalRunner and WorkerProcess read of the server runtime
// (apps/p4/plugins/runner/worker-process.ts:49).
type RunnerRuntime struct {
	DataDir        string
	Worker         base.WorkerLaunchConfig
	WorkerIdleMs   int64
	WorkerScripts  func(ctx context.Context) ([]plugins.PluginScript, error)
	WorkerReported func(session base.SessionId, report base.WorkerPluginsReport)
	StoreSettled   func(ctx context.Context) error
	Sessions       RouteControl
	// ClearStaleLock overrides chord workers.ClearStaleLock for tests when non-nil.
	ClearStaleLock func(ctx context.Context, lock string) error
	// SpawnProcess overrides OS process spawning for deterministic unit tests when non-nil.
	SpawnProcess func(ctx context.Context, start ToWorker, opts SpawnHooks) (ManagedProcess, error)
}

// SpawnHooks are callbacks invoked by a ManagedProcess implementation.
type SpawnHooks struct {
	OnControl    func(msg FromWorker)
	OnLinkLost   func()
	OnLinkClosed func()
	OnExit       func(code int, signal string, spawnErr error)
}

// ManagedProcess abstracts a spawned worker child process (real OS process or test stand-in).
type ManagedProcess interface {
	PID() int
	Link() link.Link
	Send(msg ToWorker) error
	EndLink()
	KillGroup()
}

// WorkerProcess manages a single session worker process, its TellingLink, control protocol,
// incarnation reporting, reload queue, and GRACE_MS kill escalation
// (apps/p4/plugins/runner/worker-process.ts:82).
type WorkerProcess struct {
	session     base.SessionId
	incarnation base.WorkerIncarnation
	reported    func(session base.SessionId, report base.WorkerPluginsReport)
	settled     func(ctx context.Context) error
	graceMs     time.Duration

	mu          sync.Mutex
	status      string // "starting" | "running" | "stopping"
	locked      bool
	exited      bool
	exit        Exit
	cause       string
	lostBy      string
	lostDecided bool
	proc        ManagedProcess
	startTimer  *time.Timer
	graceTimer  *time.Timer
	startDigest map[string]string
	saidRuns    *RunsDigest
	hasSaid     bool

	startedCh chan struct{}
	startOnce sync.Once
	goneCh    chan struct{}
	goneOnce  sync.Once

	reloadMu     sync.Mutex
	reloadQueued int
	reloadReply  chan reloadOutcome
}

type reloadOutcome struct {
	kind   string // "reloaded" | "reload_failed" | "unsent" | "exited"
	report *host.LoadReport
	err    error
}

var incarnationCounter atomic.Int64

// NextIncarnation returns a monotonically increasing WorkerIncarnation.
func NextIncarnation() base.WorkerIncarnation {
	return base.WorkerIncarnation(incarnationCounter.Add(1))
}

// NewWorkerProcess spawns a worker process for start and arms the startMs timeout
// (apps/p4/plugins/runner/worker-process.ts:120).
func NewWorkerProcess(
	ctx context.Context,
	rt RunnerRuntime,
	start ToWorker,
	startMs time.Duration,
	graceMs time.Duration,
) *WorkerProcess {
	if startMs <= 0 {
		startMs = START_MS
	}
	if graceMs <= 0 {
		graceMs = GRACE_MS
	}
	wp := &WorkerProcess{
		session:     start.Session,
		incarnation: NextIncarnation(),
		reported:    rt.WorkerReported,
		settled:     rt.StoreSettled,
		graceMs:     graceMs,
		status:      "starting",
		startDigest: startDigestsOf(start.Scripts),
		startedCh:   make(chan struct{}),
		goneCh:      make(chan struct{}),
	}

	hooks := SpawnHooks{
		OnControl:    wp.handleControl,
		OnLinkLost:   func() { wp.handleLinkGone("server", ctx.Err() != nil) },
		OnLinkClosed: func() { wp.handleLinkGone("worker", false) },
		OnExit:       wp.handleExit,
	}

	var proc ManagedProcess
	var err error
	if rt.SpawnProcess != nil {
		proc, err = rt.SpawnProcess(ctx, start, hooks)
	} else {
		proc, err = spawnOSProcess(rt, start, hooks)
	}
	if err != nil {
		wp.finish(Exit{Kind: ExitCrash, Reason: fmt.Sprintf("fork failed: %v", err)})
		return wp
	}

	wp.mu.Lock()
	wp.proc = proc
	wp.startTimer = time.AfterFunc(startMs, func() {
		wp.mu.Lock()
		if wp.exited {
			wp.mu.Unlock()
			return
		}
		within := fmt.Sprintf("did not start within %v s", startMs.Seconds())
		if wp.cause == "" {
			if wp.locked {
				wp.cause = within
			} else {
				wp.cause = within + ": the session's previous worker still holds the session's lock (it has not exited)"
			}
		}
		p := wp.proc
		wp.mu.Unlock()
		if p != nil {
			p.KillGroup()
		}
	})
	wp.mu.Unlock()

	_ = proc.Send(start)
	return wp
}

// PID returns the worker process PID, or 0 if not forked.
func (wp *WorkerProcess) PID() int {
	wp.mu.Lock()
	p := wp.proc
	wp.mu.Unlock()
	if p == nil {
		return 0
	}
	return p.PID()
}

// Link returns the worker's Chord link.
func (wp *WorkerProcess) Link() link.Link {
	wp.mu.Lock()
	p := wp.proc
	wp.mu.Unlock()
	if p == nil {
		return nil
	}
	return p.Link()
}

// Status returns "starting", "running", or "stopping".
func (wp *WorkerProcess) Status() string {
	wp.mu.Lock()
	s := wp.status
	wp.mu.Unlock()
	return s
}

// Locked reports whether the worker sent FromWorkerLocked.
func (wp *WorkerProcess) Locked() bool {
	wp.mu.Lock()
	l := wp.locked
	wp.mu.Unlock()
	return l
}

// Alive reports whether the process has a PID and has not exited yet.
func (wp *WorkerProcess) Alive() bool {
	wp.mu.Lock()
	alive := wp.proc != nil && wp.proc.PID() > 0 && !wp.exited
	wp.mu.Unlock()
	return alive
}

// Gone blocks until the worker's exit has counted (after store.Settled()).
func (wp *WorkerProcess) Gone() Exit {
	<-wp.goneCh
	wp.mu.Lock()
	ex := wp.exit
	wp.mu.Unlock()
	return ex
}

// GoneChan returns a channel closed once the worker's exit counts.
func (wp *WorkerProcess) GoneChan() <-chan struct{} {
	return wp.goneCh
}

// Stop sends shutdown and escalates to KillGroup after GRACE_MS (apps/p4/plugins/runner/worker-process.ts:202).
func (wp *WorkerProcess) Stop() Exit {
	wp.mu.Lock()
	if wp.exited || wp.status == "stopping" {
		wp.mu.Unlock()
		return wp.Gone()
	}
	wp.status = "stopping"
	p := wp.proc
	if wp.graceTimer == nil {
		wp.graceTimer = time.AfterFunc(wp.graceMs, func() {
			wp.mu.Lock()
			if wp.exited {
				wp.mu.Unlock()
				return
			}
			proc := wp.proc
			wp.mu.Unlock()
			if proc != nil {
				proc.KillGroup()
			}
		})
	}
	wp.mu.Unlock()

	if p != nil {
		_ = p.Send(ToWorker{Kind: ToWorkerShutdown})
	}
	return wp.Gone()
}

// Reload ships scripts to the worker serially after start (apps/p4/plugins/runner/worker-process.ts:217).
// Returns (nil, false) when the worker already runs scripts.
func (wp *WorkerProcess) Reload(scripts []plugins.PluginScript) (*base.AppliedHost, bool) {
	wp.mu.Lock()
	if wp.reloadQueued == 0 && !wp.exited && wp.runsNowLocked(scripts) {
		wp.reportSkippedLocked()
		wp.mu.Unlock()
		return nil, false
	}
	wp.reloadQueued++
	wp.mu.Unlock()

	wp.reloadMu.Lock()
	defer wp.reloadMu.Unlock()

	// Wait for ready or exit before shipping reload.
	<-wp.startedCh

	wp.mu.Lock()
	if !wp.exited && wp.hasSaid && wp.runsNowLocked(scripts) {
		wp.reloadQueued--
		wp.reportSkippedLocked()
		wp.mu.Unlock()
		return nil, false
	}
	if wp.exited {
		ex := wp.exit
		wp.reloadQueued--
		wp.mu.Unlock()
		ah := wp.entryFor(reloadOutcome{kind: "exited"}, ex)
		return &ah, true
	}

	replyCh := make(chan reloadOutcome, 1)
	wp.reloadReply = replyCh
	p := wp.proc
	wp.mu.Unlock()

	if p == nil {
		wp.mu.Lock()
		wp.reloadReply = nil
		wp.reloadQueued--
		ex := wp.exit
		wp.mu.Unlock()
		ah := wp.entryFor(reloadOutcome{kind: "exited"}, ex)
		return &ah, true
	}

	if err := p.Send(ToWorker{Kind: ToWorkerReload, Scripts: scripts}); err != nil {
		wp.mu.Lock()
		if wp.reloadReply == replyCh {
			wp.reloadReply = nil
		}
		wp.reloadQueued--
		ex := wp.exit
		wp.mu.Unlock()
		ah := wp.entryFor(reloadOutcome{kind: "unsent", err: err}, ex)
		return &ah, true
	}

	out := <-replyCh
	wp.mu.Lock()
	if wp.reloadReply == replyCh {
		wp.reloadReply = nil
	}
	wp.reloadQueued--
	ex := wp.exit
	wp.mu.Unlock()

	ah := wp.entryFor(out, ex)
	return &ah, true
}

func (wp *WorkerProcess) handleControl(msg FromWorker) {
	wp.mu.Lock()
	switch msg.Kind {
	case FromWorkerLocked:
		wp.locked = true
		wp.mu.Unlock()
		return

	case FromWorkerReady:
		if wp.startTimer != nil {
			wp.startTimer.Stop()
			wp.startTimer = nil
		}
		if wp.status == "starting" {
			wp.status = "running"
		}
		wp.hasSaid = true
		wp.saidRuns = msg.Runs
		reported := wp.reported
		inc := wp.incarnation
		sess := wp.session
		wp.mu.Unlock()

		wp.startOnce.Do(func() { close(wp.startedCh) })
		if reported != nil {
			var failed []host.PluginFailure
			if msg.Report != nil {
				failed = msg.Report.Failed
			}
			reported(sess, base.WorkerPluginsReport{
				Kind:        "ready",
				Incarnation: inc,
				Failed:      failed,
			})
		}
		return

	case FromWorkerClosed:
		wp.mu.Unlock()
		go wp.Stop()
		return

	case FromWorkerReloaded:
		wp.hasSaid = true
		wp.saidRuns = msg.Runs
		reported := wp.reported
		inc := wp.incarnation
		sess := wp.session
		ch := wp.reloadReply
		wp.mu.Unlock()

		if reported != nil {
			var failed []host.PluginFailure
			if msg.Report != nil {
				failed = msg.Report.Failed
			}
			reported(sess, base.WorkerPluginsReport{
				Kind:        "reloaded",
				Incarnation: inc,
				Failed:      failed,
			})
		}
		if ch != nil {
			select {
			case ch <- reloadOutcome{kind: "reloaded", report: msg.Report}:
			default:
			}
		}
		return

	case FromWorkerReloadFailed:
		wp.hasSaid = true
		wp.saidRuns = msg.Runs
		ch := wp.reloadReply
		wp.mu.Unlock()

		if ch != nil {
			select {
			case ch <- reloadOutcome{kind: "reload_failed", err: errors.New(msg.Error)}:
			default:
			}
		}
		return
	default:
		wp.mu.Unlock()
	}
}

func (wp *WorkerProcess) handleLinkGone(by string, closing bool) {
	wp.mu.Lock()
	if wp.exited {
		wp.mu.Unlock()
		return
	}
	if closing {
		wp.status = "stopping"
	} else if wp.status == "running" && !wp.lostDecided {
		wp.lostBy = by
		wp.lostDecided = by == "server"
	} else if by == "server" && wp.status == "starting" && wp.cause == "" {
		wp.cause = "its link was lost (closed by the server)"
	}
	if wp.graceTimer == nil {
		wp.graceTimer = time.AfterFunc(wp.graceMs, func() {
			wp.mu.Lock()
			if wp.exited {
				wp.mu.Unlock()
				return
			}
			if wp.status == "running" && wp.lostBy != "" {
				wp.lostDecided = true
			} else if wp.status != "stopping" && wp.cause == "" {
				wp.cause = fmt.Sprintf("its link closed and it did not exit within %v s", wp.graceMs.Seconds())
			}
			p := wp.proc
			wp.mu.Unlock()
			if p != nil {
				p.KillGroup()
			}
		})
	}
	wp.mu.Unlock()
}

func (wp *WorkerProcess) handleExit(code int, signal string, spawnErr error) {
	wp.mu.Lock()
	if wp.exited {
		wp.mu.Unlock()
		return
	}
	var ex Exit
	switch {
	case spawnErr != nil:
		ex = Exit{Kind: ExitCrash, Reason: fmt.Sprintf("fork failed: %v", spawnErr)}
	case wp.status == "stopping" && (code == 0 || signal != ""):
		ex = Exit{Kind: ExitClean}
	case wp.status == "running" && wp.cause == "" && (code == 0 || wp.lostDecided):
		by := wp.lostBy
		if by == "" {
			by = "worker"
		}
		ex = Exit{Kind: ExitLost, Reason: "lost its link (closed by the " + by + ")"}
	default:
		reason := wp.cause
		if reason == "" {
			if signal != "" {
				reason = fmt.Sprintf("exited (%s)", signal)
			} else {
				reason = fmt.Sprintf("exited (code %d)", code)
			}
		}
		ex = Exit{Kind: ExitCrash, Reason: reason}
	}
	wp.mu.Unlock()
	wp.finish(ex)
}

func (wp *WorkerProcess) finish(ex Exit) {
	wp.mu.Lock()
	if wp.exited {
		wp.mu.Unlock()
		return
	}
	wp.exited = true
	wp.exit = ex
	if wp.startTimer != nil {
		wp.startTimer.Stop()
		wp.startTimer = nil
	}
	if wp.graceTimer != nil {
		wp.graceTimer.Stop()
		wp.graceTimer = nil
	}
	p := wp.proc
	ch := wp.reloadReply
	reported := wp.reported
	inc := wp.incarnation
	sess := wp.session
	settled := wp.settled
	wp.mu.Unlock()

	if p != nil {
		p.KillGroup()
		p.EndLink()
	}
	wp.startOnce.Do(func() { close(wp.startedCh) })
	if ch != nil {
		select {
		case ch <- reloadOutcome{kind: "exited"}:
		default:
		}
	}
	if reported != nil {
		reported(sess, base.WorkerPluginsReport{
			Kind:        "exited",
			Incarnation: inc,
		})
	}
	if settled != nil {
		_ = settled(context.Background())
	}
	wp.goneOnce.Do(func() { close(wp.goneCh) })
}

func (wp *WorkerProcess) runsNowLocked(scripts []plugins.PluginScript) bool {
	want := startDigestsOf(scripts)
	var have map[string]string
	if wp.hasSaid {
		if wp.saidRuns == nil {
			return false
		}
		have = wp.saidRuns.Digests
	} else {
		have = wp.startDigest
	}
	if len(have) != len(want) {
		return false
	}
	for k, v := range want {
		if have[k] != v {
			return false
		}
	}
	return true
}

func (wp *WorkerProcess) reportSkippedLocked() {
	if wp.hasSaid && wp.reported != nil {
		wp.reported(wp.session, base.WorkerPluginsReport{
			Kind:        "runs",
			Incarnation: wp.incarnation,
		})
	}
}

func (wp *WorkerProcess) entryFor(out reloadOutcome, ex Exit) base.AppliedHost {
	hostName := string(wp.session)
	switch out.kind {
	case "reloaded":
		var failed []base.FailedPlugin
		if out.report != nil {
			failed = base.FailedPluginsFrom(out.report.Failed)
		}
		if failed == nil {
			failed = []base.FailedPlugin{}
		}
		return base.AppliedHost{Kind: "reloaded", Host: hostName, Failed: failed}
	case "reload_failed":
		return base.AppliedHost{Kind: "failed", Host: hostName, Lines: base.LinesOf(out.err)}
	case "unsent":
		return base.AppliedHost{Kind: "failed", Host: hostName, Lines: base.LinesOf(out.err)}
	default: // exited
		if ex.Kind == ExitCrash {
			return base.AppliedHost{Kind: "failed", Host: hostName, Lines: []string{"runner: " + ex.Reason}}
		}
		return base.AppliedHost{Kind: "stopped", Host: hostName}
	}
}

func startDigestsOf(scripts []plugins.PluginScript) map[string]string {
	out := make(map[string]string, len(scripts))
	for _, s := range scripts {
		out[s.Plugin.Name] = s.Built.Digest
	}
	return out
}

// osManagedProcess runs a detached OS child process communicating control JSON lines over pipes.
type osManagedProcess struct {
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	mu        sync.Mutex
	linkEnded bool
	onLost    func()
	onClosed  func()
	tree      *osProcessTree
}

func spawnOSProcess(rt RunnerRuntime, _ ToWorker, hooks SpawnHooks) (ManagedProcess, error) {
	if rt.Worker.Entry == "" {
		return nil, errors.New("worker entry not configured")
	}
	cmd := exec.Command(rt.Worker.Entry, rt.Worker.ExecArgv...)
	cacheDir := filepath.Join(rt.DataDir, "cache", "node")
	cmd.Env = append(os.Environ(), "NODE_COMPILE_CACHE="+cacheDir)
	detachCmd(cmd)

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, err
	}
	cmd.Stderr = os.Stderr

	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return nil, err
	}
	tree, _ := captureProcessTree(cmd)

	p := &osManagedProcess{
		cmd:      cmd,
		stdin:    stdin,
		onLost:   hooks.OnLinkLost,
		onClosed: hooks.OnLinkClosed,
		tree:     tree,
	}

	// Read JSON control messages from stdout until EOF.
	go func() {
		dec := json.NewDecoder(stdout)
		for {
			var msg FromWorker
			if err := dec.Decode(&msg); err != nil {
				break
			}
			if hooks.OnControl != nil {
				hooks.OnControl(msg)
			}
		}
		p.mu.Lock()
		ended := p.linkEnded
		p.mu.Unlock()
		if !ended && hooks.OnLinkClosed != nil {
			hooks.OnLinkClosed()
		}
	}()

	// Wait for process exit.
	go func() {
		err := cmd.Wait()
		code, sig := p.tree.exitStatus(cmd.ProcessState, err)
		if p.tree != nil {
			p.tree.close()
		}
		if hooks.OnExit != nil {
			hooks.OnExit(code, sig, nil)
		}
	}()

	return p, nil
}

func (p *osManagedProcess) PID() int {
	if p.cmd == nil || p.cmd.Process == nil {
		return 0
	}
	return p.cmd.Process.Pid
}

func (p *osManagedProcess) Link() link.Link { return nil }

func (p *osManagedProcess) Send(msg ToWorker) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stdin == nil {
		return errors.New("stdin closed")
	}
	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	_, err = p.stdin.Write(append(data, '\n'))
	return err
}

func (p *osManagedProcess) EndLink() {
	p.mu.Lock()
	p.linkEnded = true
	if p.stdin != nil {
		_ = p.stdin.Close()
		p.stdin = nil
	}
	p.mu.Unlock()
}

func (p *osManagedProcess) KillGroup() {
	if p.tree != nil {
		p.tree.kill()
		return
	}
	if p.cmd != nil && p.cmd.Process != nil {
		_ = p.cmd.Process.Kill()
	}
}
