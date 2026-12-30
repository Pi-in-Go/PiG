//go:build windows

package runtime

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

// isPluginsBindingLink reports whether path is a symlink or NTFS directory
// junction / reparse point.
func isPluginsBindingLink(path string, info os.FileInfo) bool {
	if info != nil && info.Mode()&os.ModeSymlink != 0 {
		return true
	}
	if _, err := os.Readlink(path); err == nil {
		return true
	}
	ptr, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return false
	}
	attrs, err := syscall.GetFileAttributes(ptr)
	if err != nil {
		return false
	}
	return attrs&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0
}

// ensureUserPluginsBinding ensures chordPluginsPath is a real NTFS directory
// mirroring userPluginsDir. Legacy symlinks or NTFS junctions left by older
// installers (e.g. 0.2.3/0.2.4) are removed via os.Remove (never os.RemoveAll)
// so Chord's EvalSymlinks never hits a bare ERROR_PATH_NOT_FOUND from a
// junction or reparse point.
func ensureUserPluginsBinding(chordPluginsPath, userPluginsDir string) error {
	return syncPluginsDirMirror(chordPluginsPath, userPluginsDir, nil)
}

func bindRunningPlugins(chordPluginsPath, _ string, userPluginsDir string, leftOut map[string]string) error {
	var skip func(name, path string) bool
	if len(leftOut) > 0 {
		skip = func(name, path string) bool {
			_, out := leftOut[readPluginPackageName(path, name)]
			return out
		}
	}
	return syncPluginsDirMirror(chordPluginsPath, userPluginsDir, skip)
}

func syncPluginsDirMirror(dstDir, srcDir string, skip func(name, path string) bool) error {
	if info, err := os.Lstat(dstDir); err == nil && isPluginsBindingLink(dstDir, info) {
		if err := os.Remove(dstDir); err != nil {
			return fmt.Errorf("remove legacy plugins link %s: %w", dstDir, err)
		}
	}
	if err := os.MkdirAll(dstDir, 0o700); err != nil {
		return fmt.Errorf("create plugins mirror dir %s: %w", dstDir, err)
	}
	if err := os.MkdirAll(srcDir, 0o700); err != nil {
		return fmt.Errorf("create user plugins dir %s: %w", srcDir, err)
	}

	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return fmt.Errorf("read user plugins dir %s: %w", srcDir, err)
	}

	keep := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		srcPath := filepath.Join(srcDir, name)
		if skip != nil && skip(name, srcPath) {
			continue
		}
		info, err := os.Lstat(srcPath)
		if err != nil {
			return fmt.Errorf("stat user plugin entry %s: %w", srcPath, err)
		}
		if isPluginsBindingLink(srcPath, info) {
			continue
		}
		keep[name] = struct{}{}
		dstPath := filepath.Join(dstDir, name)
		if info.IsDir() {
			if err := syncDirIncremental(dstPath, srcPath); err != nil {
				return err
			}
		} else if info.Mode().IsRegular() {
			if err := copyFileIfChanged(dstPath, srcPath, info); err != nil {
				return err
			}
		}
	}

	return pruneRemovedEntries(dstDir, keep)
}

func syncDirIncremental(dstDir, srcDir string) error {
	if info, err := os.Lstat(dstDir); err == nil {
		if isPluginsBindingLink(dstDir, info) {
			if err := os.Remove(dstDir); err != nil {
				return err
			}
		} else if !info.IsDir() {
			if err := os.Remove(dstDir); err != nil {
				return err
			}
		}
	}
	if err := os.MkdirAll(dstDir, 0o700); err != nil {
		return err
	}

	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return err
	}
	keep := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		srcPath := filepath.Join(srcDir, name)
		info, err := os.Lstat(srcPath)
		if err != nil {
			return err
		}
		if isPluginsBindingLink(srcPath, info) {
			continue
		}
		keep[name] = struct{}{}
		dstPath := filepath.Join(dstDir, name)
		if info.IsDir() {
			if err := syncDirIncremental(dstPath, srcPath); err != nil {
				return err
			}
		} else if info.Mode().IsRegular() {
			if err := copyFileIfChanged(dstPath, srcPath, info); err != nil {
				return err
			}
		}
	}

	return pruneRemovedEntries(dstDir, keep)
}

func pruneRemovedEntries(dstDir string, keep map[string]struct{}) error {
	dstEntries, err := os.ReadDir(dstDir)
	if err != nil {
		return err
	}
	for _, entry := range dstEntries {
		name := entry.Name()
		if _, ok := keep[name]; ok {
			continue
		}
		dstPath := filepath.Join(dstDir, name)
		info, lerr := os.Lstat(dstPath)
		if lerr != nil {
			continue
		}
		if isPluginsBindingLink(dstPath, info) {
			if err := os.Remove(dstPath); err != nil {
				return err
			}
		} else if err := os.RemoveAll(dstPath); err != nil {
			return err
		}
	}
	return nil
}

func copyFileIfChanged(dstPath, srcPath string, srcInfo os.FileInfo) error {
	if dstInfo, err := os.Lstat(dstPath); err == nil {
		if isPluginsBindingLink(dstPath, dstInfo) {
			if err := os.Remove(dstPath); err != nil {
				return err
			}
		} else if dstInfo.IsDir() {
			if err := os.RemoveAll(dstPath); err != nil {
				return err
			}
		} else if dstInfo.Mode().IsRegular() &&
			dstInfo.Size() == srcInfo.Size() &&
			dstInfo.ModTime().Equal(srcInfo.ModTime()) {
			return nil
		}
	}

	src, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer src.Close()

	dst, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, srcInfo.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close()
		return err
	}
	if err := dst.Close(); err != nil {
		return err
	}
	_ = os.Chtimes(dstPath, srcInfo.ModTime(), srcInfo.ModTime())
	return nil
}
