//go:build !windows

package tui

import (
	"errors"
	"os"
	"syscall"
)

// flushDir flushes the directory entries of path to the device, making a link into it durable.
func flushDir(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		if errors.Is(err, syscall.EACCES) {
			return nil
		}
		return err
	}
	err = dir.Sync()
	_ = dir.Close()
	if err != nil && !errors.Is(err, syscall.EINVAL) && !errors.Is(err, syscall.ENOTSUP) && !errors.Is(err, syscall.EOPNOTSUPP) && !errors.Is(err, syscall.ENOSYS) {
		return err
	}
	return nil
}
