//go:build !windows

package runtime

import (
	"errors"
	"os"
	"syscall"
)

// IsProcessAlive checks whether pid currently exists on this machine.
func IsProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	err = proc.Signal(syscall.Signal(0))
	return err == nil || errors.Is(err, syscall.EPERM)
}
