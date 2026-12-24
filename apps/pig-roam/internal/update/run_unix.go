// SPDX-License-Identifier: MIT

//go:build unix

package update

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"

	pigroam "github.com/Pi-in-Go/PiG/apps/pig-roam"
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

// installer is the command that runs the installer. When it is cancelled, it asks the programs it started to end too, so that
// it can clean up at once.
func installer(ctx context.Context) (cmd *exec.Cmd, done func(), err error) {
	cmd = exec.CommandContext(ctx, "sh")
	cmd.Stdin = strings.NewReader(pigroam.Installer)
	cmd.Env = os.Environ()
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
	return cmd, func() {}, nil
}

// Tidy has nothing to do here: a replaced program is gone at once.
func Tidy() {}
