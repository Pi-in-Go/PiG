//go:build windows

package piglet

import (
	"errors"
	"os"
)

var errSecretFileNotRegular = errors.New("secret file is not a regular file")

func openSecretFile(path string) (*os.File, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errSecretFileNotRegular
	}
	return os.Open(path)
}
