//go:build darwin || freebsd

package surfaces

import (
	"os"
	"syscall"
	"time"
)

func ctimeOf(info os.FileInfo) time.Time {
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		return time.Unix(int64(stat.Ctimespec.Sec), int64(stat.Ctimespec.Nsec))
	}
	return info.ModTime()
}
