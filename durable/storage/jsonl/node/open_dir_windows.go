//go:build windows

package node

import (
	"io/fs"
	"os"

	"github.com/Pi-in-Go/PiG/durable/env"
	"golang.org/x/sys/windows"
)

func openDirectoryForFlush(path string) (*os.File, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, env.NewFileError(env.FileErrorNotDirectory, "Not a directory", path, nil)
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: path, Err: err}
	}
	handle, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: path, Err: err}
	}
	file := os.NewFile(uintptr(handle), path)
	hInfo, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	if !hInfo.IsDir() {
		_ = file.Close()
		return nil, env.NewFileError(env.FileErrorNotDirectory, "Not a directory", path, nil)
	}
	return file, nil
}
