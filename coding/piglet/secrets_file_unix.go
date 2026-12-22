//go:build !windows

package piglet

import (
	"errors"
	"os"
	"syscall"
)

var errSecretFileNotRegular = errors.New("secret file is not a regular file")

func openSecretFile(path string) (*os.File, error) {
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		if errors.Is(err, syscall.ELOOP) {
			return nil, errSecretFileNotRegular
		}
		return nil, err
	}
	return file, nil
}
