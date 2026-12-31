package runtime

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/testenv"
)

func TestMain(m *testing.M) {
	if os.Getenv(WorkerEnvVar) == "1" {
		os.Exit(RunWorkerProcess(os.Args[1:]))
	}
	testenv.RunWithSocketDir(m)
}

func TestWorkerKindsRolloutOrderAndStatus(t *testing.T) {
	homeDir := t.TempDir()
	workDir := t.TempDir()

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	rt, err := Start(ctx, Options{
		Name:    "worker-rollout",
		HomeDir: homeDir,
		CWD:     workDir,
		URL:     "http://127.0.0.1:18899",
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

	st := rt.Status()
	if !st.ChordActive {
		t.Fatalf("expected ChordActive=true, err=%q", st.ChordError)
	}
	if st.Workers == nil {
		t.Fatalf("expected RuntimeStatus.Workers to be populated")
	}
	if !st.Workers.Enabled {
		t.Fatalf("expected Workers.Enabled=true, got %+v", st.Workers)
	}
	if !slices.Equal(st.Workers.Kinds, []string{"session"}) {
		t.Fatalf("expected Workers.Kinds=[session], got %v", st.Workers.Kinds)
	}
	if st.Workers.IdleMs != DefaultWorkerIdleTimeout.Milliseconds() {
		t.Fatalf("expected Workers.IdleMs=%d, got %d", DefaultWorkerIdleTimeout.Milliseconds(), st.Workers.IdleMs)
	}

	ws := rt.WorkerStatus()
	if !ws.Enabled || !slices.Equal(ws.Kinds, []string{"session"}) || ws.ActiveWorkers != 0 {
		t.Fatalf("unexpected WorkerStatus(): %+v", ws)
	}

	// Verify Chord's App registered the session worker component.
	chordApp := rt.ChordApp()
	if chordApp == nil {
		t.Fatalf("expected non-nil ChordApp")
	}
	if _, ok := chordApp.Workers["session"]; !ok {
		t.Fatalf("expected chordApp.Workers[\"session\"] to exist, got keys=%v", chordApp.Workers)
	}

	// Touch the seeded plugin so Apply executes the full 3-stage rollout: server -> session -> web.
	serverTS := filepath.Join(st.BuiltinPluginsDir, DefaultPluginDir, "server.ts")
	raw, err := os.ReadFile(serverTS)
	if err != nil {
		t.Fatalf("read server.ts: %v", err)
	}
	updated := strings.Replace(string(raw), "0.1.0", "0.2.0", 1)
	if err := os.WriteFile(serverTS, []byte(updated), 0o644); err != nil {
		t.Fatalf("write server.ts: %v", err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if len(rt.Status().DirtyPlugins) > 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	res, err := rt.Apply(ctx)
	if err != nil {
		t.Fatalf("runtime.Apply: %v (res=%+v)", err, res)
	}
	if !res.OK || res.RolledBack {
		t.Fatalf("expected clean Apply, got %+v", res)
	}
	wantSteps := []string{"server", "session", "web"}
	if !slices.Equal(res.Steps, wantSteps) {
		t.Fatalf("expected rollout steps %v, got %v", wantSteps, res.Steps)
	}
}

func TestWorkerStatusWhenChordDisabled(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	rt, err := Start(ctx, Options{
		Name:         "worker-disabled",
		DataDir:      filepath.Join(t.TempDir(), "instance"),
		DisableChord: true,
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

	ws := rt.WorkerStatus()
	if ws.Enabled {
		t.Fatalf("expected Enabled=false when Chord is disabled, got %+v", ws)
	}
	if len(ws.Kinds) != 0 || ws.ActiveWorkers != 0 {
		t.Fatalf("expected empty kinds and 0 active workers, got %+v", ws)
	}
	if ws.IdleMs != DefaultWorkerIdleTimeout.Milliseconds() {
		t.Fatalf("expected IdleMs=%d, got %d", DefaultWorkerIdleTimeout.Milliseconds(), ws.IdleMs)
	}
}
