// SPDX-License-Identifier: MIT
//go:build windows

package fleet

import (
	"os/exec"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

const defaultFleetKillGrace = 200 * time.Millisecond

func configureFleetProcessGroup(cmd *exec.Cmd, grace time.Duration) func() {
	if grace <= 0 {
		grace = defaultFleetKillGrace
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: windows.CREATE_NEW_PROCESS_GROUP,
	}
	cmd.WaitDelay = grace + 250*time.Millisecond

	var cancelled atomic.Bool
	cmd.Cancel = func() error {
		cancelled.Store(true)
		if cmd.Process != nil && cmd.Process.Pid > 0 {
			_ = exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run()
			return cmd.Process.Kill()
		}
		return nil
	}

	return func() {
		if !cancelled.Load() {
			return
		}
		if cmd.Process != nil && cmd.Process.Pid > 0 {
			_ = exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run()
		}
	}
}
