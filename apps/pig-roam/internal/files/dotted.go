package files

import "strings"

// Dotted reports whether path (slash-separated relative path or single entry name)
// is a dotted name or lies inside a dot folder, or whether a query asks for dotted entries.
// Upstream: apps/p4/plugins/files/dotted.ts:9.
func Dotted(path string) bool {
	return strings.HasPrefix(path, ".") || strings.Contains(path, "/.")
}
