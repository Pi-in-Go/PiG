//go:build unix

package files

import (
	"errors"
	"os"
	"syscall"
)

// FlushDir flushes directory dir's entries to disk (ports packages/chord/src/node/files/flush-dir.ts).
// Filesystems that do not support syncing a directory (EINVAL, EROFS, EBADF, EOPNOTSUPP) are ignored.
func FlushDir(dir string) error {
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	syncErr := f.Sync()
	closeErr := f.Close()
	if syncErr != nil && !isIgnorableDirSyncErr(syncErr) {
		return syncErr
	}
	return closeErr
}

func isIgnorableDirSyncErr(err error) bool {
	return errors.Is(err, syscall.EINVAL) ||
		errors.Is(err, syscall.EROFS) ||
		errors.Is(err, syscall.EBADF) ||
		errors.Is(err, syscall.EOPNOTSUPP)
}
