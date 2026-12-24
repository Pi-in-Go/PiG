// SPDX-License-Identifier: MIT
//go:build !windows

package fleet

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

func TestModelProbeCancelKillsParentAndChildProcessGroup(t *testing.T) {
	dir := t.TempDir()
	parentPIDFile := filepath.Join(dir, "parent.pid")
	childPIDFile := filepath.Join(dir, "child.pid")
	fakePig := filepath.Join(dir, "pig-fake")

	script := "#!/bin/sh\n" +
		"trap '' TERM\n" +
		"echo $$ > " + strconv.Quote(parentPIDFile) + "\n" +
		"(trap '' TERM; sleep 300) &\n" +
		"echo $! > " + strconv.Quote(childPIDFile) + "\n" +
		"wait\n"
	if err := os.WriteFile(fakePig, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan error, 1)
	go func() {
		_, err := defaultRunModelProbe(ctx, fakePig, nil)
		done <- err
	}()

	readPID := func(path string) int {
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if raw, err := os.ReadFile(path); err == nil {
				if p, convErr := strconv.Atoi(strings.TrimSpace(string(raw))); convErr == nil && p > 0 {
					return p
				}
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for pid file %s", path)
		return 0
	}

	parentPID := readPID(parentPIDFile)
	childPID := readPID(childPIDFile)

	startCancel := time.Now()
	cancel()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected error on cancelled model probe")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("defaultRunModelProbe did not return promptly after cancel")
	}
	if elapsed := time.Since(startCancel); elapsed > 2*time.Second {
		t.Fatalf("cancel took %v, expected prompt process group termination", elapsed)
	}

	waitGone := func(pid int, label string) {
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if err := syscall.Kill(pid, 0); err == syscall.ESRCH {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		_ = syscall.Kill(pid, syscall.SIGKILL)
		t.Fatalf("%s pid %d still alive after cancel", label, pid)
	}
	waitGone(parentPID, "parent")
	waitGone(childPID, "child")
}
