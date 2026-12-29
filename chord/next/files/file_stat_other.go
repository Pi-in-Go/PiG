//go:build !unix

package files

import (
	"fmt"
	"os"
)

func identityOf(info os.FileInfo) string {
	return fmt.Sprintf("0:%d", info.ModTime().UnixNano())
}

func stampOf(info os.FileInfo) (stamp string, mtimeNs int64) {
	mtimeNs = info.ModTime().UnixNano()
	return fmt.Sprintf("0:0:%d:%d", info.Size(), mtimeNs), mtimeNs
}
