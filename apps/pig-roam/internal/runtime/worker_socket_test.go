package runtime

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runner"
	"github.com/Pi-in-Go/PiG/chord/delta"
	chordhost "github.com/Pi-in-Go/PiG/chord/next/host"
	chordapp "github.com/Pi-in-Go/PiG/chord/nextnode/app"
	chordworkers "github.com/Pi-in-Go/PiG/chord/nextnode/workers"
)

const localRunnerWorkerHelperEnv = "PIG_ROAM_LOCAL_RUNNER_WORKER_HELPER"

// TestHelperLocalRunnerWorker is a real OS child process driven by runner.LocalRunner's
// control pipe protocol when invoked with PIG_ROAM_LOCAL_RUNNER_WORKER_HELPER=1.
func TestHelperLocalRunnerWorker(t *testing.T) {
	if os.Getenv(localRunnerWorkerHelperEnv) != "1" {
		return
	}

	dec := json.NewDecoder(os.Stdin)
	enc := json.NewEncoder(os.Stdout)
	for {
		var msg runner.ToWorker
		if err := dec.Decode(&msg); err != nil {
			os.Exit(1)
		}
		switch msg.Kind {
		case runner.ToWorkerStart:
			if enc.Encode(runner.FromWorker{Kind: runner.FromWorkerLocked}) != nil || enc.Encode(runner.FromWorker{Kind: runner.FromWorkerReady}) != nil {
				os.Exit(1)
			}
		case runner.ToWorkerShutdown:
			os.Exit(0)
		}
	}
}

func askRuntimeSocketStatus(t *testing.T, dataDir string) base.ServerAnswer {
	t.Helper()
	reply, err := base.AskServer(dataDir, base.ServerRequest{Kind: "status"}, base.AskTimeout)
	if err != nil {
		t.Fatalf("AskServer(status): %v", err)
	}
	if reply.Kind != base.ReplyAnswered {
		t.Fatalf("AskServer(status) reply kind = %q, want %q", reply.Kind, base.ReplyAnswered)
	}
	if reply.Answer.PID != os.Getpid() {
		t.Fatalf("AskServer(status) pid = %d, want %d", reply.Answer.PID, os.Getpid())
	}
	return reply.Answer
}

func TestRuntimeSocketStatusReportsLocalRunnerWorkerPIDs(t *testing.T) {
	t.Setenv(localRunnerWorkerHelperEnv, "1")

	dataDir := shortSocketTempDir(t, "roam-runner-")
	workDir := t.TempDir()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	rt, err := Start(ctx, Options{
		Name:         "worker-sock-runner",
		DataDir:      dataDir,
		CWD:          workDir,
		DisableChord: true,
		Version:      "0.1.0-test",
	})
	if err != nil {
		t.Fatalf("runtime.Start: %v", err)
	}
	defer func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer closeCancel()
		if err := rt.Close(closeCtx); err != nil {
			t.Errorf("runtime.Close: %v", err)
		}
	}()

	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	lr := runner.NewLocalRunner(func() runner.RunnerRuntime {
		return runner.RunnerRuntime{
			DataDir:      dataDir,
			WorkerIdleMs: DefaultWorkerIdleTimeout.Milliseconds(),
			Worker: base.WorkerLaunchConfig{
				Entry:    exe,
				ExecArgv: []string{"-test.run=^TestHelperLocalRunnerWorker$"},
			},
		}
	})

	rt.mu.Lock()
	rt.localRunner = lr
	rt.mu.Unlock()

	before := askRuntimeSocketStatus(t, dataDir)
	if before.Kind != "starting" {
		t.Fatalf("status kind before SetURL = %q, want starting", before.Kind)
	}
	if len(before.Workers) != 0 {
		t.Fatalf("status workers before worker start = %v, want empty", before.Workers)
	}

	const sessionID = base.SessionId("sess-sock-1")
	if _, err := lr.Start(base.SessionAddress(sessionID), ctx); err != nil {
		t.Fatalf("localRunner.Start: %v", err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for {
		st := lr.State()[sessionID]
		if st.Status == "running" {
			break
		}
		if st.Status == "failed" {
			t.Fatalf("localRunner worker failed to start: %+v", st)
		}
		if !time.Now().Before(deadline) {
			t.Fatalf("timed out waiting for localRunner worker running; last state = %+v", st)
		}
		time.Sleep(20 * time.Millisecond)
	}

	livePIDs := lr.PIDs()
	if len(livePIDs) != 1 || livePIDs[0] <= 1 || livePIDs[0] == os.Getpid() {
		t.Fatalf("expected one live child PID from localRunner.PIDs(), got %v (self=%d)", livePIDs, os.Getpid())
	}
	workerPID := livePIDs[0]

	startingStatus := askRuntimeSocketStatus(t, dataDir)
	if startingStatus.Kind != "starting" {
		t.Fatalf("status kind while starting = %q, want starting", startingStatus.Kind)
	}
	if !slices.Equal(startingStatus.Workers, []int{workerPID}) {
		t.Fatalf("starting status workers while localRunner worker running = %v, want [%d]", startingStatus.Workers, workerPID)
	}

	if err := rt.SetListening(&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 18891}, "http://127.0.0.1:18891"); err != nil {
		t.Fatalf("runtime.SetListening: %v", err)
	}

	runningStatus := askRuntimeSocketStatus(t, dataDir)
	if runningStatus.Kind != "running" || runningStatus.Port != 18891 {
		t.Fatalf("status after SetListening = %+v, want kind=running port=18891", runningStatus)
	}
	if !slices.Equal(runningStatus.Workers, []int{workerPID}) {
		t.Fatalf("running status workers while localRunner worker running = %v, want [%d]", runningStatus.Workers, workerPID)
	}

	if err := lr.Stop(sessionID); err != nil {
		t.Fatalf("localRunner.Stop: %v", err)
	}
	if remaining := lr.PIDs(); len(remaining) != 0 {
		t.Fatalf("localRunner.PIDs() after Stop = %v, want empty", remaining)
	}

	afterStop := askRuntimeSocketStatus(t, dataDir)
	if afterStop.Kind != "running" {
		t.Fatalf("status kind after stop = %q, want running", afterStop.Kind)
	}
	if len(afterStop.Workers) != 0 {
		t.Fatalf("status workers after localRunner Stop = %v, want empty (stopped pid %d)", afterStop.Workers, workerPID)
	}
}

func TestRuntimeSocketStatusReportsChordWorkerPIDs(t *testing.T) {
	dataDir := shortSocketTempDir(t, "roam-chord-")
	workDir := t.TempDir()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	rt, err := Start(ctx, Options{
		Name:    "worker-sock-chord",
		DataDir: dataDir,
		CWD:     workDir,
		URL:     "http://127.0.0.1:18892",
		Version: "0.1.0-test",
	})
	if err != nil {
		t.Fatalf("runtime.Start: %v", err)
	}
	defer func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer closeCancel()
		if err := rt.Close(closeCtx); err != nil {
			t.Errorf("runtime.Close: %v", err)
		}
	}()

	if err := rt.SetListening(&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 18892}, "http://127.0.0.1:18892"); err != nil {
		t.Fatalf("runtime.SetListening: %v", err)
	}

	st := rt.Status()
	if !st.ChordActive {
		t.Fatalf("expected ChordActive=true, err=%q", st.ChordError)
	}
	chordApp := rt.ChordApp()
	if chordApp == nil {
		t.Fatalf("expected non-nil ChordApp")
	}
	sessionWorkers := chordApp.Workers[SessionHostKind.Kind]
	if sessionWorkers == nil {
		t.Fatalf("expected chordApp.Workers[%q] to exist", SessionHostKind.Kind)
	}

	before := askRuntimeSocketStatus(t, dataDir)
	if before.Kind != "running" || before.Port != 18892 {
		t.Fatalf("status before worker start = %+v, want kind=running port=18892", before)
	}
	if len(before.Workers) != 0 {
		t.Fatalf("status workers before Chord worker start = %v, want empty", before.Workers)
	}

	addr := base.SessionAddress("sock-chord-sess")
	ref, err := chordApp.Host.Get(
		ctx,
		chordapp.HostData,
		delta.JsonObjectOf("address", chordapp.AddressParam(addr)),
		chordhost.GetOptions{},
	)
	if err != nil {
		t.Fatalf("chordApp.Host.Get(HostData, %s): %v", addr.Key, err)
	}
	var releaseOnce sync.Once
	releaseRef := func() { releaseOnce.Do(func() { ref.Release() }) }
	defer releaseRef()

	var workerPID int
	deadline := time.Now().Add(15 * time.Second)
	for {
		stateObj, _ := sessionWorkers.State().Value().(*delta.JsonObject)
		if stateObj != nil {
			if entry, _ := stateObj.Value(addr.Key).(*delta.JsonObject); entry != nil {
				status, _ := entry.Value("status").(string)
				pidFloat, _ := entry.Value("pid").(float64)
				if status == string(chordworkers.WorkerRunning) && int(pidFloat) > 1 {
					workerPID = int(pidFloat)
					break
				}
			}
		}
		if !time.Now().Before(deadline) {
			t.Fatalf("timed out waiting for Chord worker %s running with live PID; state=%v", addr.Key, sessionWorkers.State().Value())
		}
		time.Sleep(25 * time.Millisecond)
	}

	if workerPID == os.Getpid() {
		t.Fatalf("expected Chord worker child PID different from server PID %d", os.Getpid())
	}
	if ws := rt.WorkerStatus(); ws.ActiveWorkers != 1 {
		t.Fatalf("WorkerStatus().ActiveWorkers = %d, want 1", ws.ActiveWorkers)
	}

	during := askRuntimeSocketStatus(t, dataDir)
	if during.Kind != "running" {
		t.Fatalf("status kind while Chord worker running = %q, want running", during.Kind)
	}
	if !slices.Equal(during.Workers, []int{workerPID}) {
		t.Fatalf("status workers while Chord session worker running = %v, want [%d]", during.Workers, workerPID)
	}

	releaseRef()
	if err := sessionWorkers.Stop(addr, ctx); err != nil {
		t.Fatalf("sessionWorkers.Stop(%s): %v", addr.Key, err)
	}

	if ws := rt.WorkerStatus(); ws.ActiveWorkers != 0 {
		t.Fatalf("WorkerStatus().ActiveWorkers after Stop = %d, want 0", ws.ActiveWorkers)
	}

	afterStop := askRuntimeSocketStatus(t, dataDir)
	if afterStop.Kind != "running" {
		t.Fatalf("status kind after Chord worker stop = %q, want running", afterStop.Kind)
	}
	if len(afterStop.Workers) != 0 {
		t.Fatalf("status workers after Chord session worker Stop = %v, want empty (stopped pid %d)", afterStop.Workers, workerPID)
	}
}
