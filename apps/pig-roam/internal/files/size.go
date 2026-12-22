package files

import (
	"fmt"
	"math"
)

// Size formatting ported from apps/p4/plugins/files/size.ts.

var sizeUnits = [...]string{"B", "KB", "MB", "GB", "TB"}

// FormatSize formats bytes as a human-readable base-1000 size string with at most one decimal
// (e.g. "21 B", "412 KB", "1.2 MB").
func FormatSize(bytes int64) string {
	if bytes <= 0 {
		return "0 B"
	}
	unit := 0
	value := float64(bytes)
	for value >= 1000 && unit < len(sizeUnits)-1 {
		value /= 1000
		unit++
	}
	rounded := math.Round(value*10) / 10
	if rounded == float64(int64(rounded)) {
		return fmt.Sprintf("%d %s", int64(rounded), sizeUnits[unit])
	}
	return fmt.Sprintf("%.1f %s", rounded, sizeUnits[unit])
}
