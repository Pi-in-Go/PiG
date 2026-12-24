// SPDX-License-Identifier: MIT
//go:build !windows

package server

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestKillShellProcessGroupTerminatesParentAndStuckChild(t *testing.T) {
	dir := t.TempDir()
	parentPIDFile := filepath.Join(dir, "parent.pid")
	childPIDFile := filepath.Join(dir, "child.pid")

	cmdStr := "trap '' TERM; echo $$ > " + strconv.Quote(parentPIDFile) +
		"; (trap '' TERM; sleep 300) & echo $! > " + strconv.Quote(childPIDFile) + "; wait"

	cmd := exec.Command("/bin/sh", "-c", cmdStr)
	configureShellProcessGroup(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatalf("start shell: %v", err)
	}

	waitDone := make(chan error, 1)
	go func() {
		waitDone <- cmd.Wait()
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

	startKill := time.Now()
	killShellProcessGroup(cmd)

	select {
	case <-waitDone:
	case <-time.After(2 * time.Second):
		t.Fatal("cmd.Wait did not finish promptly after killShellProcessGroup")
	}
	if elapsed := time.Since(startKill); elapsed > 2*time.Second {
		t.Fatalf("killShellProcessGroup took %v, expected prompt termination", elapsed)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	for _, item := range []struct {
		pid   int
		label string
	}{
		{parentPID, "parent"},
		{childPID, "child"},
	} {
		for {
			if err := syscall.Kill(item.pid, 0); err == syscall.ESRCH {
				break
			}
			if ctx.Err() != nil {
				_ = syscall.Kill(item.pid, syscall.SIGKILL)
				t.Fatalf("%s pid %d still alive after killShellProcessGroup", item.label, item.pid)
			}
			time.Sleep(15 * time.Millisecond)
		}
	}
}
