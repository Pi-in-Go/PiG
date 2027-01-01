//go:build windows

package runtime

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// Never write through a reparse point in the destination mirror. Lstat already supplies the attributes for ordinary paths.
func isPluginsBindingLink(_ string, info os.FileInfo) bool {
	attrs := info.Sys().(*syscall.Win32FileAttributeData)
	return info.Mode()&os.ModeSymlink != 0 || attrs.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0
}

// Source files may have a reparse point that stores data under their own name. Only a name surrogate redirects traversal (winnt.h: IsReparseTagNameSurrogate).
func pluginSourceMode(path string, info os.FileInfo) (os.FileMode, error) {
	mode := info.Mode()
	if mode&os.ModeSymlink != 0 || !isPluginsBindingLink(path, info) {
		return mode, nil
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return 0, err
	}
	if !strings.HasPrefix(abs, `\\?\`) {
		if unc, ok := strings.CutPrefix(abs, `\\`); ok {
			abs = `\\?\UNC\` + unc
		} else {
			abs = `\\?\` + abs
		}
	}
	name, err := syscall.UTF16PtrFromString(abs)
	if err != nil {
		return 0, err
	}
	var data syscall.Win32finddata
	handle, err := syscall.FindFirstFile(name, &data)
	if err != nil {
		return 0, err
	}
	if err := syscall.FindClose(handle); err != nil {
		return 0, err
	}
	const nameSurrogate = 0x20000000
	if data.Reserved0&nameSurrogate != 0 {
		return os.ModeSymlink, nil
	}
	// Go marks most backed files irregular even though they support ordinary reads.
	return mode &^ os.ModeIrregular, nil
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

func projectPlugin(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return syncDirIncremental(dst, src)
	}
	return copyFileIfChanged(dst, src, info)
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

	return syncPluginEntries(dstDir, srcDir, skip)
}

func syncPluginEntries(dstDir, srcDir string, skip func(name, path string) bool) error {
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return fmt.Errorf("read user plugins dir %s: %w", srcDir, err)
	}
	keep := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		srcPath := filepath.Join(srcDir, name)
		info, err := os.Lstat(srcPath)
		if err != nil {
			return fmt.Errorf("stat user plugin entry %s: %w", srcPath, err)
		}
		mode, err := pluginSourceMode(srcPath, info)
		if err != nil {
			return fmt.Errorf("inspect user plugin entry %s: %w", srcPath, err)
		}
		if mode&os.ModeSymlink != 0 || (skip != nil && skip(name, srcPath)) {
			continue
		}
		keep[name] = struct{}{}
		dstPath := filepath.Join(dstDir, name)
		if mode.IsDir() {
			if err := syncDirIncremental(dstPath, srcPath); err != nil {
				return err
			}
		} else if mode.IsRegular() {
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

	return syncPluginEntries(dstDir, srcDir, nil)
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

	// A backed file can open successfully but fail when its data is fetched. Never publish a partial replacement.
	dst, err := os.CreateTemp(filepath.Dir(dstPath), ".mirror-*")
	if err != nil {
		return err
	}
	tmp := dst.Name()
	defer os.Remove(tmp)
	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close()
		return err
	}
	if err := dst.Close(); err != nil {
		return err
	}
	if err := os.Chtimes(tmp, srcInfo.ModTime(), srcInfo.ModTime()); err != nil {
		return err
	}
	return os.Rename(tmp, dstPath)
}
