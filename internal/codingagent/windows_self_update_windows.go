//go:build windows

package codingagent

import (
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// loadedSharedObjects lists the images loaded into this process, the running
// executable first, as upstream reads them from process.report.
func loadedSharedObjects() []string {
	process := windows.CurrentProcess()
	modules := make([]windows.Handle, 64)
	for {
		var needed uint32
		size := uint32(len(modules)) * uint32(unsafe.Sizeof(modules[0]))
		if err := windows.EnumProcessModules(process, &modules[0], size, &needed); err != nil {
			return nil
		}
		count := int(needed / uint32(unsafe.Sizeof(modules[0])))
		if count <= len(modules) {
			modules = modules[:count]
			break
		}
		modules = make([]windows.Handle, count)
	}
	name := make([]uint16, windows.MAX_LONG_PATH)
	paths := make([]string, 0, len(modules))
	for _, module := range modules {
		n, err := windows.GetModuleFileName(module, &name[0], uint32(len(name)))
		if err != nil || n == 0 {
			continue
		}
		paths = append(paths, longWindowsPath(windows.UTF16ToString(name[:n])))
	}
	return paths
}

// longWindowsPath expands 8.3 short names. A process started through a short path (C:\Users\RUNNER~1\...) reports
// its modules under that path while os.Executable names the long one, and the two must compare equal to find the
// running image in its package directory.
func longWindowsPath(path string) string {
	short, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return path
	}
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n, err := windows.GetLongPathName(short, &buf[0], uint32(len(buf)))
	if err != nil || n == 0 || int(n) > len(buf) {
		return path
	}
	return windows.UTF16ToString(buf[:n])
}

// cleanupStandaloneUpdateBackupsForExe removes exe.old-* files via FindFirstFile/FindNextFile so normal startups without stale backups avoid os.ReadDir's 64 KiB directory buffer.
func cleanupStandaloneUpdateBackupsForExe(exe string) {
	pattern := exe + ".old-*"
	if len(pattern) >= windows.MAX_PATH && !strings.HasPrefix(pattern, `\\?\`) {
		if unc, ok := strings.CutPrefix(pattern, `\\`); ok {
			pattern = `\\?\UNC\` + unc
		} else {
			pattern = `\\?\` + pattern
		}
	}
	ptr, err := windows.UTF16PtrFromString(pattern)
	if err != nil {
		return
	}
	var data windows.Win32finddata
	handle, err := windows.FindFirstFile(ptr, &data)
	if err != nil {
		return
	}
	defer func() { _ = windows.FindClose(handle) }()
	dir := filepath.Dir(exe)
	prefix := strings.ToLower(filepath.Base(exe) + ".old-")
	for {
		if data.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
			name := windows.UTF16ToString(data.FileName[:])
			if strings.HasPrefix(strings.ToLower(name), prefix) {
				// A still-running old image stays for the next start.
				_ = os.Remove(filepath.Join(dir, name))
			}
		}
		if err := windows.FindNextFile(handle, &data); err != nil {
			return
		}
	}
}
