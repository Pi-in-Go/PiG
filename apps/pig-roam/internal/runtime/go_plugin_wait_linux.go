// SPDX-License-Identifier: MIT
//go:build linux

package runtime

import "golang.org/x/sys/unix"

// waitGoPluginProcessExit blocks until pid exits while leaving it unreaped so
// its PID and process group ID cannot be reused before the caller terminates
// any remaining descendants in the group.
func waitGoPluginProcessExit(pid int) error {
	var info unix.Siginfo
	for {
		err := unix.Waitid(unix.P_PID, pid, &info, unix.WEXITED|unix.WNOWAIT, nil)
		if err == unix.EINTR {
			continue
		}
		return err
	}
}
