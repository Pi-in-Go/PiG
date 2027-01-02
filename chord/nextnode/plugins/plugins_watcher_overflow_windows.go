// SPDX-License-Identifier: MIT

//go:build windows

package plugins

import (
	"errors"

	"golang.org/x/sys/windows"
)

// watchBackendOverflow reports whether err is fsnotify v1.5.4's Windows report of an overflowed change buffer. ERROR_NOTIFY_ENUM_DIR is how GetQueuedCompletionStatus completes the overlapped ReadDirectoryChangesW when the buffer filled; fsnotify passes the syscall error on without re-arming that watch (the short-read report re-arms it), so recoverLostEvents puts the watches back.
func watchBackendOverflow(err error) bool {
	return errors.Is(err, windows.ERROR_NOTIFY_ENUM_DIR)
}
