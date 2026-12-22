//go:build windows

package base

import (
	"os"
	"os/exec"
	"syscall"
)

func configureSupervisedChild(cmd *exec.Cmd, _ *os.File) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow: true,
	}
}

func notifySupervisorListeningPlatform() bool {
	path := os.Getenv(SupervisorListenFileEnv)
	if path == "" {
		path = os.Getenv(LegacySupervisorListenFileEnv)
	}
	if path == "" {
		return false
	}
	return os.WriteFile(path, []byte("listening\n"), 0o600) == nil
}

// ConfigureDetachedSupervisor configures cmd to run detached on Windows.
func ConfigureDetachedSupervisor(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP,
	}
}

// SignalKillProcess terminates pid on Windows.
func SignalKillProcess(pid int, _ bool) error {
	if pid <= 1 {
		return nil
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return nil
	}
	_ = proc.Kill()
	return nil
}

func signalTerminate(pid int) error {
	return SignalKillProcess(pid, false)
}
