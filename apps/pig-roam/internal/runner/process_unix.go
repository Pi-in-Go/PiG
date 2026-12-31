//go:build unix

package runner

import (
	"os"
	"os/exec"
	"syscall"
	"time"
)

const processTreeKillGrace = 200 * time.Millisecond

type osProcessTree struct {
	pid int
}

func detachCmd(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}

func captureProcessTree(cmd *exec.Cmd) (*osProcessTree, error) {
	if cmd == nil || cmd.Process == nil {
		return nil, nil
	}
	return &osProcessTree{pid: cmd.Process.Pid}, nil
}

func (t *osProcessTree) kill() {
	if t == nil || t.pid <= 0 {
		return
	}
	err := syscall.Kill(-t.pid, syscall.SIGTERM)
	if err == syscall.ESRCH {
		if err2 := syscall.Kill(t.pid, syscall.SIGTERM); err2 == syscall.ESRCH {
			return
		}
	}
	deadline := time.Now().Add(processTreeKillGrace)
	for time.Now().Before(deadline) {
		if syscall.Kill(-t.pid, 0) == syscall.ESRCH && syscall.Kill(t.pid, 0) == syscall.ESRCH {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := syscall.Kill(-t.pid, syscall.SIGKILL); err != nil {
		_ = syscall.Kill(t.pid, syscall.SIGKILL)
	}
}

func (t *osProcessTree) close() {}

func (t *osProcessTree) exitStatus(state *os.ProcessState, _ error) (int, string) {
	if state == nil {
		return -1, ""
	}
	if ws, ok := state.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return -1, ws.Signal().String()
	}
	return state.ExitCode(), ""
}
