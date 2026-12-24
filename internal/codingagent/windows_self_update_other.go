//go:build !windows

package codingagent

import (
	"os"
	"path/filepath"
	"strings"
)

// loadedSharedObjects is used only by the Windows npm self-update, which
// PrepareWindowsNpmSelfUpdate skips on every other platform.
func loadedSharedObjects() []string { return nil }

// longWindowsPath expands 8.3 short names, which exist only on Windows.
func longWindowsPath(path string) string { return path }

// cleanupStandaloneUpdateBackupsForExe scans exe's directory for exe.old-* files on non-Windows test hosts.
func cleanupStandaloneUpdateBackupsForExe(exe string) {
	dir := filepath.Dir(exe)
	prefix := strings.ToLower(filepath.Base(exe) + ".old-")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasPrefix(strings.ToLower(entry.Name()), prefix) {
			continue
		}
		_ = os.Remove(filepath.Join(dir, entry.Name()))
	}
}
