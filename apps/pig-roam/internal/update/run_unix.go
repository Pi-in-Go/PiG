// SPDX-License-Identifier: MIT

//go:build unix

package update

import (
	"errors"
	"os"
	"os/exec"
	"syscall"

	"golang.org/x/sys/unix"
)

// alone holds folder for one update at a time, whichever program runs it. The lock is the folder's own, so nothing is left
// in it, and it ends with the program.
func alone(folder string) (release func(), err error) {
	dir, err := os.Open(folder)
	if err != nil {
		return nil, err
	}
	if err := unix.Flock(int(dir.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		_ = dir.Close()
		if errors.Is(err, unix.EWOULDBLOCK) {
			return nil, errors.New("another update is running")
		}
		return nil, err
	}
	return func() { _ = dir.Close() }, nil
}

// asGroup has a cancelled cmd ask the programs it started to end too, so that it can clean up at once.
func asGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
}
