//go:build darwin

package daemon

// Ports packages/env/daemon/src/search.rs

import "syscall"

const searchUFHidden = 0x8000

// searchFlaggedHidden is flagged_hidden: macOS hides some directories by a flag instead of a name (`~/Library`).
func searchFlaggedHidden(path string) bool {
	var stat syscall.Stat_t
	if err := syscall.Lstat(path, &stat); err != nil {
		return false
	}
	return stat.Flags&searchUFHidden != 0
}
