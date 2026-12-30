//go:build !unix

package files

// FlushDir is a no-op on platforms whose filesystems do not support fsync on directories.
func FlushDir(_ string) error {
	return nil
}
