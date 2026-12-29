//go:build windows

package runtime

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

const createNoWindowFlag = 0x08000000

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

func readPluginsBindingTarget(path string) (string, error) {
	return os.Readlink(path)
}

func normalizeWindowsBindingPath(p string) string {
	p = strings.TrimPrefix(p, `\??\`)
	p = strings.TrimPrefix(p, `\\?\`)
	return filepath.Clean(p)
}

func samePluginsBindingTarget(actual, want string) bool {
	return strings.EqualFold(normalizeWindowsBindingPath(actual), normalizeWindowsBindingPath(want))
}

// createPluginsDirBinding creates a directory symlink when permitted, falling
// back to an unprivileged NTFS directory junction via mklink /J so user plugins
// remain discoverable without Developer Mode or administrator privileges.
func createPluginsDirBinding(linkPath, targetDir string) error {
	cleanLink := filepath.Clean(linkPath)
	cleanTarget := filepath.Clean(targetDir)
	if err := os.Symlink(cleanTarget, cleanLink); err == nil {
		return nil
	}
	return createWindowsDirectoryJunction(cleanLink, cleanTarget)
}

func createWindowsDirectoryJunction(linkPath, targetDir string) error {
	cmd := exec.Command("cmd.exe", "/c", "mklink", "/J", linkPath, targetDir)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindowFlag,
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("mklink /J %q %q: %w (%s)", linkPath, targetDir, err, strings.TrimSpace(string(out)))
	}
	return nil
}
