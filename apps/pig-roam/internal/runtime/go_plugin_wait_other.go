// SPDX-License-Identifier: MIT
//go:build !windows && !linux && !darwin

package runtime

import "syscall"

// waitGoPluginProcessExit reports ENOSYS on targets without a non-reaping wait
// implementation so callers never signal a process group after reaping.
func waitGoPluginProcessExit(int) error {
	return syscall.ENOSYS
}
