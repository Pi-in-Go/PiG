//go:build !windows

package server

import (
	"os/exec"
	"syscall"
	"time"
)

const shellKillGrace = 150 * time.Millisecond

func newChatShellCommand(cmdStr string) *exec.Cmd {
	return exec.Command("/bin/sh", "-c", cmdStr)
}

func configureShellProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func killShellProcessGroup(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil || cmd.Process.Pid <= 0 {
		return
	}
	pid := cmd.Process.Pid
	if err := syscall.Kill(-pid, syscall.SIGTERM); err == syscall.ESRCH {
		return
	}
	deadline := time.Now().Add(shellKillGrace)
	for time.Now().Before(deadline) {
		if syscall.Kill(-pid, 0) == syscall.ESRCH {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	_ = syscall.Kill(-pid, syscall.SIGKILL)
}
