//go:build !windows

package backup

import "context"

// retrySharing runs op once: only Windows refuses to open a file that is being renamed.
func retrySharing(_ context.Context, op func() error) error {
	return op()
}
