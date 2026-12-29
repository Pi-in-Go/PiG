//go:build windows

package plugins

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

const taskkillTimeout = 10 * time.Second

func configureCommandProcess(child *exec.Cmd) {
	child.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}

func killCommandTree(child *exec.Cmd) {
	if child.Process == nil || child.Process.Pid <= 0 {
		return
	}
	// The trusted System32 executable: cleanup does not depend on PATH.
	systemRoot := os.Getenv("SystemRoot")
	if systemRoot == "" {
		systemRoot = `C:\Windows`
	}
	taskkill := filepath.Join(systemRoot, "System32", "taskkill.exe")
	ctx, cancel := context.WithTimeout(context.Background(), taskkillTimeout)
	defer cancel()
	killer := exec.CommandContext(ctx, taskkill, "/F", "/T", "/PID", strconv.Itoa(child.Process.Pid))
	killer.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := killer.Run(); err != nil {
		_ = child.Process.Kill()
	}
}
