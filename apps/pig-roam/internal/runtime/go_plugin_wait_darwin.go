// SPDX-License-Identifier: MIT
//go:build darwin

package runtime

import "golang.org/x/sys/unix"

// waitGoPluginProcessExit blocks until pid exits while leaving it unreaped so
// its PID and process group ID cannot be reused before the caller terminates
// any remaining descendants in the group.
//
// macOS has no waitid wrapper in x/sys/unix; EVFILT_PROC/NOTE_EXIT reports
// process exit before the parent reaps the child, and returns ESRCH if the
// child has already exited and is awaiting reaping.
func waitGoPluginProcessExit(pid int) error {
	kq, err := unix.Kqueue()
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(kq) }()

	change := []unix.Kevent_t{{
		Ident:  uint64(pid),
		Filter: unix.EVFILT_PROC,
		Flags:  unix.EV_ADD | unix.EV_ONESHOT,
		Fflags: unix.NOTE_EXIT,
	}}
	var events [1]unix.Kevent_t
	for {
		n, err := unix.Kevent(kq, change, events[:], nil)
		switch {
		case err == unix.EINTR:
			continue
		case err == unix.ESRCH:
			return nil
		case err != nil:
			return err
		case n == 0:
			continue
		case events[0].Flags&unix.EV_ERROR != 0:
			if events[0].Data == int64(unix.ESRCH) {
				return nil
			}
			return unix.Errno(events[0].Data)
		default:
			return nil
		}
	}
}
