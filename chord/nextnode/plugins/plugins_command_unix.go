//go:build unix

package plugins

import (
	"os/exec"
	"syscall"
)

func configureCommandProcess(child *exec.Cmd) {
	// A group of its own (POSIX), so an abort reaches what the command started (npm's git, node-gyp, tar).
	child.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func killCommandTree(child *exec.Cmd) {
	if child.Process == nil || child.Process.Pid <= 0 {
		return
	}
	// A negative pid names the process group.
	_ = syscall.Kill(-child.Process.Pid, syscall.SIGKILL)
}
