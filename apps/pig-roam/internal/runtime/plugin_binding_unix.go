//go:build !windows

package runtime

import (
	"os"
	"path/filepath"
)

func isPluginsBindingLink(_ string, info os.FileInfo) bool {
	return info != nil && info.Mode()&os.ModeSymlink != 0
}

func readPluginsBindingTarget(path string) (string, error) {
	return os.Readlink(path)
}

func samePluginsBindingTarget(actual, want string) bool {
	return filepath.Clean(actual) == filepath.Clean(want)
}

func createPluginsDirBinding(linkPath, targetDir string) error {
	return os.Symlink(targetDir, linkPath)
}
