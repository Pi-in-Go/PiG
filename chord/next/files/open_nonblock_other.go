//go:build !unix

package files

import "os"

func openReadNonblock(path string) (*os.File, error) {
	return os.Open(path)
}
