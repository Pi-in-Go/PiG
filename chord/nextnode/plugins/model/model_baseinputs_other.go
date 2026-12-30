//go:build !windows

package model

import "os"

func openForHash(path string) (*os.File, error) {
	return os.Open(path)
}
