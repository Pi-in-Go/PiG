//go:build !windows

package ssh

// MastersSupported reports whether this OS's OpenSSH supports ControlMaster sockets.
// Upstream: apps/p4/plugins/ssh/master.ts:71-73 (`mastersSupported`).
func MastersSupported() bool {
	return true
}
