//go:build windows

package backup

import (
	"context"
	"errors"
	"time"

	"golang.org/x/sys/windows"
)

// sharingWait bounds how long a read waits for a file another writer holds.
const sharingWait = 2 * time.Second

// retrySharing runs op again while Windows reports a sharing violation.
// A backup directory is shared: another Pi renames slot files into place while
// this one reads them, and Windows refuses an open that lands inside a rename.
// The file is free again within milliseconds, so the read waits for it.
func retrySharing(ctx context.Context, op func() error) error {
	deadline := time.Now().Add(sharingWait)
	delay := 2 * time.Millisecond
	for {
		err := op()
		if !errors.Is(err, windows.ERROR_SHARING_VIOLATION) || !time.Now().Before(deadline) {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(delay):
		}
		if delay < 100*time.Millisecond {
			delay *= 2
		}
	}
}
