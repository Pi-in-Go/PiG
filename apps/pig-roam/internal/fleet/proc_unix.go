// SPDX-License-Identifier: MIT
//go:build !windows

package fleet

import (
	"os/exec"
	"sync"
	"syscall"
	"time"
)

const defaultFleetKillGrace = 200 * time.Millisecond

func configureFleetProcessGroup(cmd *exec.Cmd, grace time.Duration) func() {
	if grace <= 0 {
		grace = defaultFleetKillGrace
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = grace + 250*time.Millisecond

	var (
		mu    sync.Mutex
		done  bool
		timer *time.Timer
	)
	cmd.Cancel = func() error {
		if cmd.Process == nil || cmd.Process.Pid <= 0 {
			return nil
		}
		pid := cmd.Process.Pid
		mu.Lock()
		if !done && timer == nil {
			timer = time.AfterFunc(grace, func() {
				mu.Lock()
				stopped := done
				mu.Unlock()
				if !stopped {
					_ = syscall.Kill(-pid, syscall.SIGKILL)
				}
			})
		}
		mu.Unlock()
		err := syscall.Kill(-pid, syscall.SIGTERM)
		if err == syscall.ESRCH {
			return nil
		}
		return err
	}

	return func() {
		mu.Lock()
		done = true
		if timer != nil {
			timer.Stop()
			timer = nil
		}
		mu.Unlock()

		if cmd.Process == nil || cmd.Process.Pid <= 0 {
			return
		}
		pid := cmd.Process.Pid
		if err := syscall.Kill(-pid, syscall.SIGTERM); err == syscall.ESRCH {
			return
		}
		deadline := time.Now().Add(grace)
		for time.Now().Before(deadline) {
			if syscall.Kill(-pid, 0) == syscall.ESRCH {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	}
}
