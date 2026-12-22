//go:build windows

package preferences

import (
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

func createPrivatePreferenceTemp(dir string) (*os.File, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, fmt.Errorf("preferences: get current user: %w", err)
	}
	// Set the owner and a protected DACL at creation, so no inherited grant
	// can expose the temporary file. Only the user may read, write or delete it.
	sid := user.User.Sid.String()
	sd, err := windows.SecurityDescriptorFromString("O:" + sid + "D:P(A;;FRFWSD;;;" + sid + ")")
	if err != nil {
		return nil, fmt.Errorf("preferences: build private file ACL: %w", err)
	}
	sa := windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
	path := filepath.Join(dir, ".prefs-"+rand.Text()+".tmp")
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, &sa, windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, &os.PathError{Op: "create", Path: path, Err: err}
	}
	// Filesystems without persistent ACLs can silently ignore the descriptor.
	var flags uint32
	err = windows.GetVolumeInformationByHandle(h, nil, 0, nil, nil, &flags, nil, 0)
	if err != nil || flags&windows.FILE_PERSISTENT_ACLS == 0 {
		_ = windows.CloseHandle(h)
		_ = os.Remove(path)
		if err != nil {
			return nil, fmt.Errorf("preferences: check volume ACL support: %w", err)
		}
		return nil, fmt.Errorf("preferences: %q does not support persistent ACLs", dir)
	}
	return os.NewFile(uintptr(h), path), nil
}
