//go:build !windows

package runtime

import (
	"fmt"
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

func projectPlugin(src, dst string) error {
	if target, err := os.Readlink(dst); err == nil && target == src {
		return nil
	}
	if err := os.Remove(dst); err != nil && !os.IsNotExist(err) {
		return err
	}
	return os.Symlink(src, dst)
}

func ensureUserPluginsBinding(chordPluginsPath, userPluginsDir string) error {
	info, err := os.Lstat(chordPluginsPath)
	if err == nil {
		if isPluginsBindingLink(chordPluginsPath, info) {
			target, rerr := readPluginsBindingTarget(chordPluginsPath)
			if rerr == nil && samePluginsBindingTarget(target, userPluginsDir) {
				return nil
			}
			_ = os.Remove(chordPluginsPath)
		} else {
			// Existing directory (e.g. from older run): keep it if non-empty, or replace if empty.
			entries, rerr := os.ReadDir(chordPluginsPath)
			if rerr == nil && len(entries) == 0 {
				_ = os.Remove(chordPluginsPath)
			} else {
				return nil
			}
		}
	}
	if err := createPluginsDirBinding(chordPluginsPath, userPluginsDir); err != nil {
		// Fall back to regular directory if symlink is not permitted.
		return os.MkdirAll(chordPluginsPath, 0o700)
	}
	return nil
}

func bindRunningPlugins(chordPluginsPath, chordDir, userPluginsDir string, leftOut map[string]string) error {
	if len(leftOut) == 0 {
		return ensureUserPluginsBinding(chordPluginsPath, userPluginsDir)
	}
	if info, err := os.Lstat(chordPluginsPath); err != nil || !isPluginsBindingLink(chordPluginsPath, info) {
		return fmt.Errorf("%s is no link", chordPluginsPath) // a system without links
	}
	others := filepath.Join(chordDir, "plugins-running")
	if err := os.RemoveAll(others); err != nil {
		return err
	}
	if err := os.Mkdir(others, 0o700); err != nil {
		return err
	}
	entries, err := os.ReadDir(userPluginsDir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		dir := filepath.Join(userPluginsDir, entry.Name())
		if _, out := leftOut[readPluginPackageName(dir, entry.Name())]; out {
			continue
		}
		if err := createPluginsDirBinding(filepath.Join(others, entry.Name()), dir); err != nil {
			return err
		}
	}
	return ensureUserPluginsBinding(chordPluginsPath, others)
}
