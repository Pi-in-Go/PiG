//go:build !windows

package harness

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func waitPIDGone(t *testing.T, pid int, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		err := syscall.Kill(pid, 0)
		if err == syscall.ESRCH {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("grandchild pid %d still alive after %v", pid, timeout)
}

func TestRunnerCancelKillsGrandchildProcessTree(t *testing.T) {
	dir := t.TempDir()

	// Variant 1: parent spawns background grandchild `sleep 300`, prints its PID, and waits.
	scriptWait := filepath.Join(dir, "fake-wait")
	if err := os.WriteFile(scriptWait, []byte("#!/bin/sh\nsleep 300 &\necho $!\nwait\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Variant 2: parent spawns background grandchild `sleep 300`, prints its PID, and exits immediately
	// while the grandchild holds stdout open (reparented to init/subreaper, still in the process group).
	scriptOrphan := filepath.Join(dir, "fake-orphan")
	if err := os.WriteFile(scriptOrphan, []byte("#!/bin/sh\nsleep 300 &\necho $!\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Variant 3: parent ignores SIGTERM so it tests SIGTERM -> grace -> SIGKILL escalation.
	scriptTrap := filepath.Join(dir, "fake-trap")
	if err := os.WriteFile(scriptTrap, []byte("#!/bin/sh\ntrap '' TERM\nsleep 300 &\necho $!\nwait\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Variant 4: as PiG with a stuck extension tool, the parent needs 3 s to kill a child in a process group of its own.
	scriptSlow := filepath.Join(dir, "fake-slow")
	if err := os.WriteFile(scriptSlow, []byte("#!/bin/sh\nset -m\nsleep 300 &\nchild=$!\nset +m\ntrap 'sleep 3; kill -9 $child; exit 0' TERM\necho $child\nwait\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name   string
		binary string
	}{
		{"cleans_up_slowly", scriptSlow},
		{"parent_waits", scriptWait},
		{"parent_exits_first", scriptOrphan},
		{"ignores_sigterm", scriptTrap},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runner := NewRunner()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			pidCh := make(chan int, 1)
			done := make(chan error, 1)
			go func() {
				done <- runner.Run(ctx, RunRequest{
					HarnessID:  "fake-" + tc.name,
					BinaryPath: tc.binary,
					Prompt:     "test",
				}, func(ev StreamEvent) {
					if ev.Type == "text_delta" {
						if p, err := strconv.Atoi(strings.TrimSpace(ev.Text)); err == nil && p > 0 {
							select {
							case pidCh <- p:
							default:
							}
						}
					}
				})
			}()

			var grandchildPID int
			select {
			case grandchildPID = <-pidCh:
			case err := <-done:
				t.Fatalf("Run exited before emitting grandchild PID: %v", err)
			case <-time.After(5 * time.Second):
				t.Fatalf("timed out waiting for grandchild PID")
			}

			startCancel := time.Now()
			cancel()

			select {
			case <-done:
			case <-time.After(defaultStopGrace + 2*time.Second):
				t.Fatalf("Run did not return within grace period after cancel")
			}
			if elapsed := time.Since(startCancel); elapsed > defaultStopGrace+2*time.Second {
				t.Fatalf("Run took too long after cancel: %v", elapsed)
			}

			waitPIDGone(t, grandchildPID, 2*time.Second)
		})
	}
}
