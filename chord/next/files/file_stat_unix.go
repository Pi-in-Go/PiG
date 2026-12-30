//go:build unix && !darwin

package files

import (
	"fmt"
	"os"
	"syscall"
)

func identityOf(info os.FileInfo) string {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		ctimeNs := st.Ctim.Sec*1_000_000_000 + st.Ctim.Nsec
		return fmt.Sprintf("%d:%d", st.Ino, ctimeNs)
	}
	return fmt.Sprintf("0:%d", info.ModTime().UnixNano())
}

func stampOf(info os.FileInfo) (stamp string, mtimeNs int64) {
	mtimeNs = info.ModTime().UnixNano()
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		mtimeNs = st.Mtim.Sec*1_000_000_000 + st.Mtim.Nsec
		return fmt.Sprintf("%d:%d:%d:%d", st.Dev, st.Ino, st.Size, mtimeNs), mtimeNs
	}
	return fmt.Sprintf("0:0:%d:%d", info.Size(), mtimeNs), mtimeNs
}
