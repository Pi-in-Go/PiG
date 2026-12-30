//go:build darwin

package files

import (
	"fmt"
	"os"
	"syscall"
)

func identityOf(info os.FileInfo) string {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		birthNs := st.Birthtimespec.Sec*1_000_000_000 + st.Birthtimespec.Nsec
		return fmt.Sprintf("%d:%d", st.Ino, birthNs)
	}
	return fmt.Sprintf("0:%d", info.ModTime().UnixNano())
}

func stampOf(info os.FileInfo) (stamp string, mtimeNs int64) {
	mtimeNs = info.ModTime().UnixNano()
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		mtimeNs = st.Mtimespec.Sec*1_000_000_000 + st.Mtimespec.Nsec
		return fmt.Sprintf("%d:%d:%d:%d", st.Dev, st.Ino, st.Size, mtimeNs), mtimeNs
	}
	return fmt.Sprintf("0:0:%d:%d", info.Size(), mtimeNs), mtimeNs
}
