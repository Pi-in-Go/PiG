//go:build windows

package server

import (
	"os/exec"
	"strconv"
)

func configureShellProcessGroup(cmd *exec.Cmd) {}

func killShellProcessGroup(cmd *exec.Cmd) {
	if cmd != nil && cmd.Process != nil && cmd.Process.Pid > 0 {
		_ = exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run()
	}
}
