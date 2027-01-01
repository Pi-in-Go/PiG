package runner

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/link"
	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins"
	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins/model"
)

type fakeRouteControl struct {
	mu        sync.Mutex
	suspended []string
	retried   []string
	recovered []string
}

func (f *fakeRouteControl) Suspend(addr contracts.Address) {
	f.mu.Lock()
	f.suspended = append(f.suspended, addr.Key)
	f.mu.Unlock()
}
func (f *fakeRouteControl) Retry(addr contracts.Address) {
	f.mu.Lock()
	f.retried = append(f.retried, addr.Key)
	f.mu.Unlock()
}
func (f *fakeRouteControl) Recover(addr contracts.Address) {
	f.mu.Lock()
	f.recovered = append(f.recovered, addr.Key)
	f.mu.Unlock()
}

type fakeManagedProc struct {
	pid    int
	hooks  SpawnHooks
	mu     sync.Mutex
	sent   []ToWorker
	killed atomic.Bool
	ended  atomic.Bool
	onSend func(msg ToWorker)
	onKill func()
}

func (f *fakeManagedProc) PID() int        { return f.pid }
func (f *fakeManagedProc) Link() link.Link { return nil }
func (f *fakeManagedProc) EndLink()        { f.ended.Store(true) }
func (f *fakeManagedProc) KillGroup() {
	f.killed.Store(true)
	f.mu.Lock()
	cb := f.onKill
	f.mu.Unlock()
	if cb != nil {
		cb()
	}
}
func (f *fakeManagedProc) Send(msg ToWorker) error {
	f.mu.Lock()
	f.sent = append(f.sent, msg)
	cb := f.onSend
	f.mu.Unlock()
	if cb != nil {
		cb(msg)
	}
	return nil
}

// A held route resolves synchronously on recovery, except while suspended.
type heldSession struct {
	fakeRouteControl
	start func(contracts.Address)
}

func (h *heldSession) Recover(addr contracts.Address) {
	h.fakeRouteControl.Recover(addr)
	if !slices.Contains(h.suspended, addr.Key) {
		h.start(addr)
	}
}

func TestLocalRunnerCrashRecovery(t *testing.T) {
	for _, action := range []string{"backoff", "retry", "reload", "stop", "close", "lost", "replacement"} {
		t.Run(action, func(t *testing.T) {
			dir := t.TempDir()
			synctest.Test(t, func(t *testing.T) {
				route := &heldSession{}
				addr := base.SessionAddress("held")
				var proc *fakeManagedProc
				var count atomic.Int64
				starts := func() int { return int(count.Load()) }
				rt := RunnerRuntime{
					DataDir: dir, Sessions: route,
					ClearStaleLock: func(context.Context, string) error { return nil },
					SpawnProcess: func(_ context.Context, _ ToWorker, hooks SpawnHooks) (ManagedProcess, error) {
						proc = &fakeManagedProc{pid: int(count.Add(1)), hooks: hooks}
						proc.onSend = func(msg ToWorker) {
							if msg.Kind == ToWorkerShutdown {
								hooks.OnExit(0, "", nil)
							}
						}
						return proc, nil
					},
				}
				r := NewLocalRunner(func() RunnerRuntime { return rt })
				route.start = func(a contracts.Address) {
					if _, err := r.Start(a, t.Context()); err != nil {
						t.Errorf("resolve: %v", err)
						return
					}
					proc.hooks.OnControl(FromWorker{Kind: FromWorkerReady})
				}
				route.start(addr)
				crash := func() {
					proc.hooks.OnExit(1, "", nil)
					// Compete with the exit observer: a second Start must see the latch.
					if _, err := r.Start(addr, t.Context()); err == nil {
						t.Fatal("start bypassed crash")
					}
					synctest.Wait()
				}
				advance := func(d time.Duration) {
					time.Sleep(d)
					synctest.Wait()
				}
				checkDelay := func(d time.Duration) {
					t.Helper()
					before := starts()
					advance(d - time.Nanosecond)
					if state := r.State()["held"]; state.Status != "failed" || state.Reason == "" || starts() != before {
						t.Fatalf("before %v: %+v, starts=%d", d, state, starts())
					}
					advance(time.Nanosecond)
					if state := r.State()["held"]; starts() != before+1 || state.PID != starts() || state.Status != "running" {
						t.Fatalf("after %v: %+v, starts=%d", d, state, starts())
					}
				}
				if action == "lost" {
					proc.hooks.OnLinkLost()
					proc.hooks.OnExit(1, "", nil)
					synctest.Wait()
					route.start(addr)
					advance(time.Minute)
					proc.hooks.OnExit(0, "", nil)
					synctest.Wait()
					route.start(addr)
					proc.hooks.OnExit(0, "", nil)
					synctest.Wait()
				} else {
					crash()
				}
				switch action {
				case "lost":
					checkDelay(time.Second)
					proc.hooks.OnExit(0, "", nil)
					synctest.Wait()
					checkDelay(2 * time.Second)
				case "replacement":
					advance(500 * time.Millisecond)
					r.Retry("held")
					route.start(addr)
					advance(time.Second)
					if starts() != 2 || len(route.recovered) != 0 || r.State()["held"].PID != 2 {
						t.Fatalf("stale recovery affected replacement: %v, %v", route.recovered, r.State())
					}
				case "backoff":
					for i := 0; i < 12; i++ {
						checkDelay(min(time.Second<<i, 10*time.Minute))
						if i == 11 {
							advance(time.Hour)
						}
						crash()
					}
					checkDelay(time.Second)
				case "retry", "reload":
					advance(500 * time.Millisecond)
					if action == "retry" {
						r.Retry("held")
						route.start(addr)
					} else if _, err := r.Reload(t.Context()); err != nil {
						t.Fatal(err)
					}
					synctest.Wait()
					if starts() != 2 {
						t.Fatalf("manual recovery starts=%d", starts())
					}
					crash()
					checkDelay(time.Second) // The old timer must not clear this crash.
				case "stop", "close":
					if action == "stop" {
						if err := r.Stop("held"); err != nil {
							t.Fatal(err)
						}
					} else {
						// Close recovers for the next runner, never the retiring one.
						route.start = func(a contracts.Address) {
							if _, err := r.Start(a, t.Context()); err == nil || !strings.Contains(err.Error(), "closed") {
								t.Errorf("resolve during close: %v", err)
							}
						}
						if err := r.Close(); err != nil {
							t.Fatal(err)
						}
					}
					advance(2 * time.Hour)
					if starts() != 1 || len(route.retried) != 0 || (action == "close" && len(route.recovered) != 1) {
						t.Fatalf("starts=%d retries=%v recoveries=%v", starts(), route.retried, route.recovered)
					}
					return
				}
				route.Suspend(addr)
				if err := r.Close(); err != nil {
					t.Fatal(err)
				}
			})
		})
	}
}

// Ports apps/p4/plugins/runner/test/runner.test.ts (start, lock-wait state, ready, reload, crash latch, retry, stop, remove, stored, close)
func TestLocalRunnerLifecycleAndProcessProtocol(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	routes := &fakeRouteControl{}

	var (
		reportsMu sync.Mutex
		reports   []base.WorkerPluginsReport
		procsMu   sync.Mutex
		procs     []*fakeManagedProc
		pidSeq    atomic.Int32
		settled   atomic.Bool
	)
	pidSeq.Store(1000)

	scripts := []plugins.PluginScript{
		{Plugin: model.Plugin{Name: "p1"}, Built: model.BuiltFacet{Digest: "d1"}},
	}

	rt := RunnerRuntime{
		DataDir:      dataDir,
		WorkerIdleMs: 300_000,
		Sessions:     routes,
		WorkerScripts: func(context.Context) ([]plugins.PluginScript, error) {
			return scripts, nil
		},
		WorkerReported: func(_ base.SessionId, rep base.WorkerPluginsReport) {
			reportsMu.Lock()
			reports = append(reports, rep)
			reportsMu.Unlock()
		},
		StoreSettled: func(context.Context) error {
			settled.Store(true)
			return nil
		},
		ClearStaleLock: func(context.Context, string) error { return nil },
		SpawnProcess: func(_ context.Context, start ToWorker, hooks SpawnHooks) (ManagedProcess, error) {
			p := &fakeManagedProc{pid: int(pidSeq.Add(1)), hooks: hooks}
			procsMu.Lock()
			procs = append(procs, p)
			procsMu.Unlock()
			return p, nil
		},
	}

	runner := NewLocalRunner(func() RunnerRuntime { return rt })
	runner.SetTimeouts(2*time.Second, 200*time.Millisecond)

	// Start session s1.
	started, err := runner.Start(base.SessionAddress("s1"), ctx)
	if err != nil || started.Refused == nil {
		t.Fatalf("Start(s1) = (%+v, %v)", started, err)
	}

	procsMu.Lock()
	p1 := procs[0]
	procsMu.Unlock()

	// Before locked, State reports starting with waiting:"lock".
	st := runner.State()["s1"]
	if st.Status != "starting" || st.Waiting != "lock" || st.PID != p1.pid {
		t.Fatalf("State before locked = %+v", st)
	}

	// Worker reports locked -> waiting clears.
	p1.hooks.OnControl(FromWorker{Kind: FromWorkerLocked})
	st = runner.State()["s1"]
	if st.Status != "starting" || st.Waiting != "" {
		t.Fatalf("State after locked = %+v", st)
	}

	// Worker reports ready -> running + incarnation-tagged ready report.
	p1.hooks.OnControl(FromWorker{
		Kind:   FromWorkerReady,
		Runs:   &RunsDigest{Digests: map[string]string{"p1": "d1"}},
		Report: &host.LoadReport{},
	})
	st = runner.State()["s1"]
	if st.Status != "running" || !slices.Contains(runner.PIDs(), p1.pid) {
		t.Fatalf("State after ready = %+v, pids=%v", st, runner.PIDs())
	}

	// Reload with identical scripts is skipped (reports kind:"runs").
	res, err := runner.Reload(ctx)
	if err != nil || len(res.Hosts) != 0 {
		t.Fatalf("Reload unchanged = (%+v, %v)", res, err)
	}

	// Reload with changed script ships ToWorkerReload and settles on FromWorkerReloaded.
	scripts = []plugins.PluginScript{
		{Plugin: model.Plugin{Name: "p1"}, Built: model.BuiltFacet{Digest: "d2"}},
	}
	p1.onSend = func(msg ToWorker) {
		if msg.Kind == ToWorkerReload {
			go p1.hooks.OnControl(FromWorker{
				Kind:   FromWorkerReloaded,
				Runs:   &RunsDigest{Digests: map[string]string{"p1": "d2"}},
				Report: &host.LoadReport{},
			})
		}
	}
	res, err = runner.Reload(ctx)
	if err != nil || len(res.Hosts) != 1 || res.Hosts[0].Kind != "reloaded" {
		t.Fatalf("Reload changed = (%+v, %v)", res, err)
	}

	// Crash latches failure until recovery, Retry or Reload.
	p1.hooks.OnExit(1, "", nil)
	// Wait briefly for crash handler goroutine to record failure.
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if runner.State()["s1"].Status == "failed" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if runner.State()["s1"].Status != "failed" || !settled.Load() {
		t.Fatalf("expected failed state and store settled, got %+v settled=%v", runner.State()["s1"], settled.Load())
	}

	// Start while crash-latched returns unavailable.
	if _, err := runner.Start(base.SessionAddress("s1"), ctx); err == nil {
		t.Fatal("expected Start to fail while crash-latched")
	} else if ce, ok := data.IsChordError(err); !ok || ce.Code != data.CodeUnavailable {
		t.Fatalf("expected unavailable ChordError, got %v", err)
	}

	// Retry clears failure latch and calls route.Retry.
	runner.Retry("s1")
	if _, exists := runner.State()["s1"]; exists {
		t.Fatalf("expected failed state cleared after Retry, got %+v", runner.State()["s1"])
	}

	// Stored & Remove path boundary validation.
	s1Dir := filepath.Join(dataDir, "workers", "s1")
	if err := os.MkdirAll(s1Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	stored, err := runner.Stored(ctx)
	if err != nil || !slices.Equal(stored, []base.SessionId{"s1"}) {
		t.Fatalf("Stored = (%v, %v)", stored, err)
	}
	if err := runner.Remove("../escape", ctx); err == nil {
		t.Fatal("expected path traversal session id to be rejected")
	}
	if err := runner.Remove("s1", ctx); err != nil {
		t.Fatalf("Remove(s1) = %v", err)
	}
	if _, err := os.Stat(s1Dir); !os.IsNotExist(err) {
		t.Fatalf("expected s1Dir deleted, stat err = %v", err)
	}

	// Close refuses subsequent starts.
	if err := runner.Close(); err != nil {
		t.Fatalf("Close = %v", err)
	}
	if _, err := runner.Start(base.SessionAddress("s2"), ctx); err == nil || !strings.Contains(err.Error(), "closed") {
		t.Fatalf("expected runner: closed error, got %v", err)
	}
}

// Ports apps/p4/plugins/runner/test/worker.test.ts (idle shutdown watching activity + WorkerBusy + ending)
func TestIdleWatcherRespectsActivityBusyAndEnding(t *testing.T) {
	activity := harness.NewWritable(HostActivity{References: 1})
	busy := harness.NewWritable(0)
	var ending atomic.Bool
	closed := make(chan struct{}, 1)

	iw := NewIdleWatcher(40*time.Millisecond, activity, busy, func() bool { return ending.Load() }, func() {
		select {
		case closed <- struct{}{}:
		default:
		}
	})
	if err := iw.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer iw.Stop()

	// Active reference prevents idle close.
	time.Sleep(70 * time.Millisecond)
	select {
	case <-closed:
		t.Fatal("should not close while references > 0")
	default:
	}

	// Drop reference but set WorkerBusy=1 -> still does not close.
	busy.Set(1)
	activity.Set(HostActivity{})
	time.Sleep(70 * time.Millisecond)
	select {
	case <-closed:
		t.Fatal("should not close while WorkerBusy > 0")
	default:
	}

	// Ending worker is never stopped by IdleWatcher.
	ending.Store(true)
	busy.Set(0)
	time.Sleep(70 * time.Millisecond)
	select {
	case <-closed:
		t.Fatal("should not close while WorkerRuntime.Ending() is true")
	default:
	}

	// Not ending, activity==0, busy==0 -> closes after idleMs.
	ending.Store(false)
	activity.Set(HostActivity{})
	select {
	case <-closed:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("expected IdleWatcher to close worker once idle")
	}
}

func TestWorkerProcessStopExitClassification(t *testing.T) {
	for _, tc := range []struct {
		name       string
		onShutdown func(p *fakeManagedProc)
		onKill     func(p *fakeManagedProc)
		wantKind   ExitKind
		wantReason string
	}{
		{
			name: "acknowledged_stop",
			onShutdown: func(p *fakeManagedProc) {
				go p.hooks.OnExit(0, "", nil)
			},
			wantKind: ExitClean,
		},
		{
			name: "forced_stop_sigkill",
			onKill: func(p *fakeManagedProc) {
				go p.hooks.OnExit(-1, "SIGKILL", nil)
			},
			wantKind: ExitClean,
		},
		{
			name: "graceful_shutdown_failure_exit_code_1",
			onShutdown: func(p *fakeManagedProc) {
				go p.hooks.OnExit(1, "", nil)
			},
			wantKind:   ExitCrash,
			wantReason: "exited (code 1)",
		},
		{
			name: "grace_kill_race_with_own_exit_code_1",
			onKill: func(p *fakeManagedProc) {
				// KillGroup raced with the worker's own exit code 1; status normalization preserves (1, "").
				go p.hooks.OnExit(1, "", nil)
			},
			wantKind:   ExitCrash,
			wantReason: "exited (code 1)",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var proc *fakeManagedProc
				rt := RunnerRuntime{
					SpawnProcess: func(_ context.Context, _ ToWorker, hooks SpawnHooks) (ManagedProcess, error) {
						proc = &fakeManagedProc{pid: 42, hooks: hooks}
						if tc.onShutdown != nil {
							proc.onSend = func(msg ToWorker) {
								if msg.Kind == ToWorkerShutdown {
									tc.onShutdown(proc)
								}
							}
						}
						if tc.onKill != nil {
							proc.onKill = func() {
								tc.onKill(proc)
							}
						}
						return proc, nil
					},
				}

				wp := NewWorkerProcess(t.Context(), rt, ToWorker{
					Kind:    ToWorkerStart,
					Session: "sess-stop-exit",
				}, START_MS, GRACE_MS)
				proc.hooks.OnControl(FromWorker{Kind: FromWorkerReady})

				ex := wp.Stop()
				if ex.Kind != tc.wantKind {
					t.Fatalf("Stop() exit = %+v, want kind %q", ex, tc.wantKind)
				}
				if tc.wantReason != "" && ex.Reason != tc.wantReason {
					t.Fatalf("Stop() exit reason = %q, want %q (exit=%+v)", ex.Reason, tc.wantReason, ex)
				}
			})
		})
	}
}
