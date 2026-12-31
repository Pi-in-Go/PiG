// SPDX-License-Identifier: MIT
//go:build !windows

package runtime

import (
	"errors"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"
)

const goPluginDefaultBinaryName = "pig-roam-plugin"

type goPluginProcessTree struct {
	mu     sync.Mutex
	pid    int
	reaped bool
}

func configureGoPluginBuildCmd(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
	if cmd.WaitDelay == 0 {
		cmd.WaitDelay = 250 * time.Millisecond
	}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return killGoPluginProcessGroup(cmd.Process)
	}
}

func startGoPluginProcess(cmd *exec.Cmd, waitDelay time.Duration) (*goPluginProcessTree, error) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
	if waitDelay > 0 {
		cmd.WaitDelay = waitDelay
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &goPluginProcessTree{pid: cmd.Process.Pid}, nil
}

func (t *goPluginProcessTree) Kill() error {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.reaped || t.pid <= 0 {
		return nil
	}
	return killGoPluginProcessGroupPID(t.pid)
}

func (t *goPluginProcessTree) WaitAndCleanup(cmd *exec.Cmd) error {
	if t == nil {
		return cmd.Wait()
	}
	t.mu.Lock()
	pid := t.pid
	t.mu.Unlock()

	if pid > 0 {
		if err := waitGoPluginProcessExit(pid); err == nil {
			t.mu.Lock()
			if !t.reaped && t.pid == pid {
				_ = killGoPluginProcessGroupPID(pid)
				t.reaped = true
				t.pid = 0
			}
			t.mu.Unlock()
		}
	}

	waitErr := cmd.Wait()
	t.Release()
	return waitErr
}

func (t *goPluginProcessTree) Release() {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.reaped = true
	t.pid = 0
	t.mu.Unlock()
}

func killGoPluginProcessGroupPID(pid int) error {
	err := syscall.Kill(-pid, syscall.SIGKILL)
	if err == nil || errors.Is(err, os.ErrProcessDone) || errors.Is(err, syscall.ESRCH) {
		return nil
	}
	return err
}

func killGoPluginProcessGroup(process *os.Process) error {
	err := syscall.Kill(-process.Pid, syscall.SIGKILL)
	if err == nil || errors.Is(err, os.ErrProcessDone) || errors.Is(err, syscall.ESRCH) {
		return nil
	}
	return process.Kill()
}
