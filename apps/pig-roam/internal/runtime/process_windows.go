//go:build windows

package runtime

import (
	"os"
	"syscall"
)

const (
	processQueryLimitedInfo = 0x1000
	stillActiveExitCode     = 259
)

// IsProcessAlive checks whether pid currently exists on Windows using
// OpenProcess + GetExitCodeProcess (since proc.Signal(0) is unsupported).
func IsProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	if pid == os.Getpid() {
		return true
	}
	h, err := syscall.OpenProcess(processQueryLimitedInfo, false, uint32(pid))
	if err != nil {
		return err == syscall.ERROR_ACCESS_DENIED
	}
	defer func() { _ = syscall.CloseHandle(h) }()
	var code uint32
	if err := syscall.GetExitCodeProcess(h, &code); err != nil {
		return false
	}
	return code == stillActiveExitCode
}
