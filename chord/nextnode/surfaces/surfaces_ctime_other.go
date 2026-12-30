//go:build !linux && !android && !darwin && !freebsd

package surfaces

import (
	"os"
	"time"
)

func ctimeOf(info os.FileInfo) time.Time { return info.ModTime() }
