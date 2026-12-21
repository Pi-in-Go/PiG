//go:build !windows

package base

import (
	"errors"
	"os"
	"os/exec"
	"strconv"
	"syscall"
)

func configureSupervisedChild(cmd *exec.Cmd, listenW *os.File) {
	cmd.ExtraFiles = []*os.File{listenW}
}

func notifySupervisorListeningPlatform() bool {
	raw := os.Getenv(SupervisorListenEnv)
	if raw == "" {
		raw = os.Getenv(LegacySupervisorListenEnv)
	}
	if raw == "" {
		return false
	}
	fd, err := strconv.Atoi(raw)
	if err != nil || fd < 3 {
		return false
	}
	f := os.NewFile(uintptr(fd), "supervisor-listen")
	if f == nil {
		return false
	}
	defer f.Close()
	_, err = f.WriteString("listening\n")
	return err == nil
}

// ConfigureDetachedSupervisor configures cmd to run as a detached process-group leader
// (apps/p4/src/bin.ts:196).
func ConfigureDetachedSupervisor(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setsid: true,
	}
}

// SignalKillProcess sends SIGKILL to pid (or process group -pid when group is true).
// ESRCH is ignored (process already gone) (apps/p4/src/bin.ts:438).
func SignalKillProcess(pid int, group bool) error {
	if pid <= 1 {
		return nil
	}
	target := pid
	if group {
		target = -pid
	}
	err := syscall.Kill(target, syscall.SIGKILL)
	if errors.Is(err, syscall.ESRCH) {
		return nil
	}
	return err
}

func signalTerminate(pid int) error {
	if pid <= 1 {
		return nil
	}
	err := syscall.Kill(pid, syscall.SIGTERM)
	if errors.Is(err, syscall.ESRCH) {
		return nil
	}
	return err
}
