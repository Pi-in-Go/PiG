// SPDX-License-Identifier: MIT
//go:build !windows

package runner

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
)

func waitProcessGone(t *testing.T, pid int, label string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(pid, 0); err == syscall.ESRCH {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	_ = syscall.Kill(pid, syscall.SIGKILL)
	t.Fatalf("%s pid %d still alive after %v", label, pid, timeout)
}

func readPIDFile(t *testing.T, path string, timeout time.Duration) int {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if raw, err := os.ReadFile(path); err == nil {
			if pid, convErr := strconv.Atoi(strings.TrimSpace(string(raw))); convErr == nil && pid > 0 {
				return pid
			}
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for pid file %s", path)
	return 0
}

func TestWorkerProcessStopKillsParentAndStuckChildSubprocess(t *testing.T) {
	for _, tc := range []struct {
		name   string
		script string
	}{
		{
			name: "graceful_child",
			script: `sleep 300 &
echo $! > "$1"
echo '{"kind":"ready"}'
while IFS= read -r line; do :; done
wait`,
		},
		{
			name: "stuck_sigterm_ignoring_child",
			script: `trap '' TERM
(trap '' TERM; sleep 300) &
echo $! > "$1"
echo '{"kind":"ready"}'
while IFS= read -r line; do :; done
wait`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			childPIDFile := filepath.Join(dir, "child.pid")
			workerScript := filepath.Join(dir, "worker.sh")
			if err := os.WriteFile(workerScript, []byte("#!/bin/sh\n"+tc.script+"\n"), 0o755); err != nil {
				t.Fatal(err)
			}

			rt := RunnerRuntime{
				DataDir: dir,
				Worker: base.WorkerLaunchConfig{
					Entry:    workerScript,
					ExecArgv: []string{childPIDFile},
				},
			}
			wp := NewWorkerProcess(context.Background(), rt, ToWorker{
				Kind:    ToWorkerStart,
				Session: "sess-proc-tree",
				Dir:     dir,
			}, 5*time.Second, 50*time.Millisecond)

			parentPID := wp.PID()
			if parentPID <= 0 {
				t.Fatalf("expected positive worker PID, got %d", parentPID)
			}
			childPID := readPIDFile(t, childPIDFile, 3*time.Second)

			startStop := time.Now()
			ex := wp.Stop()
			elapsed := time.Since(startStop)

			if ex.Kind != ExitClean {
				t.Fatalf("Stop() exit = %+v, want ExitClean", ex)
			}
			if elapsed > 2*time.Second {
				t.Fatalf("Stop() took %v, expected prompt termination", elapsed)
			}
			waitProcessGone(t, parentPID, "parent worker", 2*time.Second)
			waitProcessGone(t, childPID, "child subprocess", 2*time.Second)
		})
	}
}
