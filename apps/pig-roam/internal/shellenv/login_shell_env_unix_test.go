// SPDX-License-Identifier: MIT
//go:build !windows

package shellenv

import (
	"context"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func init() {
	if os.Getenv("GO_SHELLENV_HELPER_MODE") != "daemon" {
		return
	}
	// A startup file's daemon: its own session, holding the shell's output open.
	daemon := exec.Command("/bin/sleep", "20")
	daemon.Stdout, daemon.Stderr = os.Stdout, os.Stderr
	daemon.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := daemon.Start(); err != nil {
		os.Exit(1)
	}
	if err := os.WriteFile(os.Getenv("GO_SHELLENV_DAEMON_PID"), []byte(strconv.Itoa(daemon.Process.Pid)), 0o600); err != nil {
		os.Exit(1)
	}
	time.Sleep(30 * time.Second)
	os.Exit(0)
}

// The kill at the time limit does not reach a daemon in its own session. Upstream fails at the limit all the same;
// waiting for the daemon to close the pipe held the watch's worker, and with it EnvWatch.Close.
func TestRunShellOSEndsAtItsLimitDespiteADaemon(t *testing.T) {
	pidFile := t.TempDir() + "/pid"
	t.Cleanup(func() {
		if raw, err := os.ReadFile(pidFile); err == nil {
			if pid, err := strconv.Atoi(strings.TrimSpace(string(raw))); err == nil {
				_ = syscall.Kill(pid, syscall.SIGKILL)
			}
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		for range 500 {
			if raw, err := os.ReadFile(pidFile); err == nil && len(raw) > 0 {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		cancel()
	}()
	start := time.Now()
	_, err := RunShellOS(ctx, os.Args[0], nil, map[string]string{
		"PATH":                    os.Getenv("PATH"),
		"GO_SHELLENV_HELPER_MODE": "daemon",
		"GO_SHELLENV_DAEMON_PID":  pidFile,
	}, t.TempDir())
	if err == nil {
		t.Fatal("a cancelled shell answered")
	}
	if took := time.Since(start); took > 8*time.Second {
		t.Fatalf("returned after %s: it waited for the daemon", took)
	}
}
