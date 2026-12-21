//go:build windows

package server

import (
	"syscall"
	"unsafe"
)

var (
	kernel32DLL        = syscall.NewLazyDLL("kernel32.dll")
	procGetDiskFreeExW = kernel32DLL.NewProc("GetDiskFreeSpaceExW")
)

func diskSpaceStats(path string) (freeBytes, totalBytes uint64, ok bool) {
	if path == "" {
		return 0, 0, false
	}
	ptr, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, 0, false
	}
	var avail, total, free uint64
	r1, _, _ := procGetDiskFreeExW.Call(
		uintptr(unsafe.Pointer(ptr)),
		uintptr(unsafe.Pointer(&avail)),
		uintptr(unsafe.Pointer(&total)),
		uintptr(unsafe.Pointer(&free)),
	)
	if r1 == 0 {
		return 0, 0, false
	}
	return avail, total, true
}
