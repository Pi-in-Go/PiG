//go:build windows

package secrets

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

func readKeyFile(path string) (string, []byte, error) {
	dirPath := filepath.Dir(path)
	dirHandle, err := openWindowsNoFollow(dirPath, windows.FILE_FLAG_BACKUP_SEMANTICS)
	if err != nil {
		return "", nil, err
	}
	if dirHandle == windows.InvalidHandle {
		return "", nil, secretCauseError(ErrKeyMissing, "key dir %q does not exist", dirPath)
	}

	keyBuf := make([]byte, keyFileBytes+1)
	defer ZeroBytes(keyBuf)

	err = func() error {
		defer windows.CloseHandle(dirHandle)
		var dirInfo windows.ByHandleFileInformation
		if err := windows.GetFileInformationByHandle(dirHandle, &dirInfo); err != nil {
			return fmt.Errorf("GetFileInformationByHandle(dir): %w", err)
		}
		if (dirInfo.FileAttributes & windows.FILE_ATTRIBUTE_DIRECTORY) == 0 {
			return secretCauseError(ErrAccessDenied, "key dir attrs 0x%x missing FILE_ATTRIBUTE_DIRECTORY", dirInfo.FileAttributes)
		}
		if (dirInfo.FileAttributes & windows.FILE_ATTRIBUTE_REPARSE_POINT) != 0 {
			return secretCauseError(ErrAccessDenied, "key dir attrs 0x%x has FILE_ATTRIBUTE_REPARSE_POINT", dirInfo.FileAttributes)
		}
		if err := verifyOwnerAndProtectedDACL("key dir", dirHandle); err != nil {
			return err
		}
		return readWindowsKeyContents(path, dirInfo, keyBuf)
	}()
	if err != nil {
		return "", nil, err
	}

	keyBytes := keyBuf[len(keyFileHeader):keyFileBytes]
	sum := sha256.Sum256(keyBytes)
	out := make([]byte, SecretKeyBytes)
	copy(out, keyBytes)
	return hex.EncodeToString(sum[:]), out, nil
}

func readWindowsKeyContents(path string, openedDir windows.ByHandleFileInformation, keyBuf []byte) error {
	fileHandle, err := openWindowsNoFollow(path, 0)
	if err != nil {
		return err
	}
	if fileHandle == windows.InvalidHandle {
		return secretCauseError(ErrKeyMissing, "key file %q does not exist", path)
	}
	defer windows.CloseHandle(fileHandle)

	// Re-verify the containing directory path still names the exact private
	// directory we opened (same volume serial + file index, not a reparse point).
	curDirHandle, err := openWindowsNoFollow(filepath.Dir(path), windows.FILE_FLAG_BACKUP_SEMANTICS)
	if err != nil {
		return err
	}
	if curDirHandle == windows.InvalidHandle {
		return secretCauseError(ErrKeyMissing, "key dir disappeared during read")
	}
	var curDirInfo windows.ByHandleFileInformation
	err = windows.GetFileInformationByHandle(curDirHandle, &curDirInfo)
	_ = windows.CloseHandle(curDirHandle)
	if err != nil {
		return fmt.Errorf("GetFileInformationByHandle(curDir): %w", err)
	}
	if (curDirInfo.FileAttributes & windows.FILE_ATTRIBUTE_REPARSE_POINT) != 0 {
		return secretCauseError(ErrAccessDenied, "curDir attrs 0x%x has FILE_ATTRIBUTE_REPARSE_POINT", curDirInfo.FileAttributes)
	}
	if curDirInfo.VolumeSerialNumber != openedDir.VolumeSerialNumber ||
		curDirInfo.FileIndexHigh != openedDir.FileIndexHigh ||
		curDirInfo.FileIndexLow != openedDir.FileIndexLow {
		return secretCauseError(
			ErrAccessDenied,
			"key dir identity changed: vol %d->%d idx (%d,%d)->(%d,%d)",
			openedDir.VolumeSerialNumber, curDirInfo.VolumeSerialNumber,
			openedDir.FileIndexHigh, openedDir.FileIndexLow,
			curDirInfo.FileIndexHigh, curDirInfo.FileIndexLow,
		)
	}

	// Reject pipes/devices; only regular disk files are accepted.
	fileType, err := windows.GetFileType(fileHandle)
	if err != nil {
		return secretCauseError(ErrAccessDenied, "GetFileType(key file): %v", err)
	}
	if fileType != windows.FILE_TYPE_DISK {
		return secretCauseError(ErrAccessDenied, "key file type = %d, want FILE_TYPE_DISK (%d)", fileType, windows.FILE_TYPE_DISK)
	}

	var fileInfo windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(fileHandle, &fileInfo); err != nil {
		return fmt.Errorf("GetFileInformationByHandle(key file): %w", err)
	}
	fileSize := (uint64(fileInfo.FileSizeHigh) << 32) | uint64(fileInfo.FileSizeLow)
	if (fileInfo.FileAttributes & windows.FILE_ATTRIBUTE_DIRECTORY) != 0 {
		return secretCauseError(ErrAccessDenied, "key file has FILE_ATTRIBUTE_DIRECTORY")
	}
	if (fileInfo.FileAttributes & windows.FILE_ATTRIBUTE_REPARSE_POINT) != 0 {
		return secretCauseError(ErrAccessDenied, "key file has FILE_ATTRIBUTE_REPARSE_POINT")
	}
	if fileSize != uint64(keyFileBytes) {
		return secretCauseError(ErrAccessDenied, "key file size = %d, want %d", fileSize, keyFileBytes)
	}
	if err := verifyOwnerAndProtectedDACL("key file", fileHandle); err != nil {
		return err
	}

	// Read up to keyFileBytes+1 bytes to detect growth between stat and read.
	total := 0
	for total < len(keyBuf) {
		var n uint32
		rerr := windows.ReadFile(fileHandle, keyBuf[total:], &n, nil)
		if n > 0 {
			total += int(n)
		}
		if rerr != nil {
			if errors.Is(rerr, windows.ERROR_HANDLE_EOF) {
				break
			}
			return fmt.Errorf("ReadFile(key file): %w", rerr)
		}
		if n == 0 {
			break
		}
	}
	if total != keyFileBytes {
		return secretCauseError(ErrAccessDenied, "key file read %d bytes, want %d", total, keyFileBytes)
	}
	if !bytes.Equal(keyBuf[:len(keyFileHeader)], keyFileHeader[:]) {
		return secretCauseError(ErrAccessDenied, "key file header mismatch")
	}
	return nil
}

// openWindowsNoFollow opens path read-only with FILE_FLAG_OPEN_REPARSE_POINT so
// symlinks and junctions are opened without following them and subsequently
// rejected by the FILE_ATTRIBUTE_REPARSE_POINT check.
func openWindowsNoFollow(path string, extraFlags uint32) (windows.Handle, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return windows.InvalidHandle, fmt.Errorf("UTF16PtrFromString: %w", err)
	}
	h, err := windows.CreateFile(
		p,
		windows.FILE_GENERIC_READ|windows.READ_CONTROL,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_OPEN_REPARSE_POINT|extraFlags,
		0,
	)
	if err == nil {
		return h, nil
	}
	switch {
	case errors.Is(err, windows.ERROR_FILE_NOT_FOUND),
		errors.Is(err, windows.ERROR_PATH_NOT_FOUND):
		return windows.InvalidHandle, nil
	case errors.Is(err, windows.ERROR_ACCESS_DENIED),
		errors.Is(err, windows.ERROR_SHARING_VIOLATION),
		errors.Is(err, windows.ERROR_CANT_ACCESS_FILE),
		errors.Is(err, windows.ERROR_REPARSE_TAG_INVALID),
		errors.Is(err, windows.ERROR_INVALID_NAME):
		return windows.InvalidHandle, secretCauseError(ErrAccessDenied, "CreateFile(%q, flags=0x%x): %v", path, extraFlags, err)
	default:
		return windows.InvalidHandle, fmt.Errorf("CreateFile(%q, flags=0x%x): %w", path, extraFlags, err)
	}
}

type tokenOwner struct {
	Owner *windows.SID
}

// currentTokenOwners returns the current process token's user SID and default
// owner SID (TokenOwner). On elevated Windows processes (such as CI runners),
// newly created files/directories are owned by TokenOwner (e.g.
// BUILTIN\Administrators) rather than TokenUser.
func currentTokenOwners() (userSID, ownerSID *windows.SID, err error) {
	token, err := windows.OpenCurrentProcessToken()
	if err != nil {
		return nil, nil, fmt.Errorf("OpenCurrentProcessToken: %w", err)
	}
	defer token.Close()

	tu, err := token.GetTokenUser()
	if err != nil {
		return nil, nil, fmt.Errorf("GetTokenUser: %w", err)
	}
	userSID, err = tu.User.Sid.Copy()
	if err != nil {
		return nil, nil, fmt.Errorf("copy TokenUser SID: %w", err)
	}

	ownerSID, err = getTokenOwnerSID(token)
	if err != nil {
		return nil, nil, fmt.Errorf("GetTokenInformation(TokenOwner): %w", err)
	}
	return userSID, ownerSID, nil
}

func getTokenOwnerSID(token windows.Token) (*windows.SID, error) {
	n := uint32(64)
	for {
		buf := make([]byte, n)
		err := windows.GetTokenInformation(token, windows.TokenOwner, &buf[0], uint32(len(buf)), &n)
		if err == nil {
			to := (*tokenOwner)(unsafe.Pointer(&buf[0]))
			if to.Owner == nil {
				return nil, errors.New("TokenOwner SID is nil")
			}
			sid, err := to.Owner.Copy()
			runtime.KeepAlive(buf)
			return sid, err
		}
		if !errors.Is(err, windows.ERROR_INSUFFICIENT_BUFFER) {
			return nil, err
		}
		if n <= uint32(len(buf)) {
			return nil, err
		}
	}
}

// setOwnerOnlyACL applies an explicit owner (TokenUser) and a protected
// owner-only DACL (no inherited ACEs; full control granted to TokenUser, and
// also to TokenOwner when distinct, e.g. elevated BUILTIN\Administrators).
// Setting OWNER_SECURITY_INFORMATION fails without SeRestorePrivilege if the
// caller tries to set an arbitrary owner, whereas setting it to TokenUser or
// TokenOwner is always permitted for the current process token.
func setOwnerOnlyACL(path string) error {
	userSID, ownerSID, err := currentTokenOwners()
	if err != nil {
		return err
	}
	entries := []windows.EXPLICIT_ACCESS{
		{
			AccessPermissions: windows.GENERIC_ALL,
			AccessMode:        windows.GRANT_ACCESS,
			Inheritance:       windows.NO_INHERITANCE,
			Trustee: windows.TRUSTEE{
				TrusteeForm:  windows.TRUSTEE_IS_SID,
				TrusteeType:  windows.TRUSTEE_IS_USER,
				TrusteeValue: windows.TrusteeValueFromSID(userSID),
			},
		},
	}
	if ownerSID != nil && !ownerSID.Equals(userSID) {
		entries = append(entries, windows.EXPLICIT_ACCESS{
			AccessPermissions: windows.GENERIC_ALL,
			AccessMode:        windows.GRANT_ACCESS,
			Inheritance:       windows.NO_INHERITANCE,
			Trustee: windows.TRUSTEE{
				TrusteeForm:  windows.TRUSTEE_IS_SID,
				TrusteeType:  windows.TRUSTEE_IS_UNKNOWN,
				TrusteeValue: windows.TrusteeValueFromSID(ownerSID),
			},
		})
	}
	acl, err := windows.ACLFromEntries(entries, nil)
	if err != nil {
		return fmt.Errorf("ACLFromEntries: %w", err)
	}
	err = windows.SetNamedSecurityInfo(
		path,
		windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		userSID,
		nil,
		acl,
		nil,
	)
	if err != nil {
		// Fallback: if setting explicit owner SID is refused by policy, still
		// apply the protected DACL (verifyOwnerAndProtectedDACL accepts both
		// TokenUser and TokenOwner).
		err2 := windows.SetNamedSecurityInfo(
			path,
			windows.SE_FILE_OBJECT,
			windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
			nil,
			nil,
			acl,
			nil,
		)
		if err2 != nil {
			return fmt.Errorf("SetNamedSecurityInfo(%q): with owner: %v; dacl-only: %w", path, err, err2)
		}
	}
	return nil
}

// verifyOwnerAndProtectedDACL checks that handle is owned by the current
// process's TokenUser or TokenOwner (for elevated administrator processes) and
// carries a protected DACL with no inherited permissions.
func verifyOwnerAndProtectedDACL(label string, handle windows.Handle) error {
	userSID, ownerSID, err := currentTokenOwners()
	if err != nil {
		return err
	}
	sd, err := windows.GetSecurityInfo(
		handle,
		windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION,
	)
	if err != nil {
		if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			return secretCauseError(ErrAccessDenied, "GetSecurityInfo(%s): %v", label, err)
		}
		return fmt.Errorf("GetSecurityInfo(%s): %w", label, err)
	}
	owner, _, err := sd.Owner()
	if err != nil {
		return secretCauseError(ErrAccessDenied, "sd.Owner(%s): %v", label, err)
	}
	if owner == nil || (!owner.Equals(userSID) && (ownerSID == nil || !owner.Equals(ownerSID))) {
		return secretCauseError(
			ErrAccessDenied,
			"%s owner %v does not match token user %v or token owner %v",
			label, owner, userSID, ownerSID,
		)
	}
	ctrl, _, err := sd.Control()
	if err != nil {
		return secretCauseError(ErrAccessDenied, "sd.Control(%s): %v", label, err)
	}
	if (ctrl & windows.SE_DACL_PROTECTED) == 0 {
		return secretCauseError(ErrAccessDenied, "%s DACL is not protected (control=0x%x)", label, ctrl)
	}
	dacl, _, err := sd.DACL()
	if err != nil || dacl == nil {
		return secretCauseError(ErrAccessDenied, "%s missing DACL (err=%v)", label, err)
	}
	return nil
}

func createKey(path string, material []byte) error {
	dir := filepath.Dir(path)
	if exists, err := lstatExists(dir); err != nil {
		return err
	} else if exists {
		return nil
	}
	staged, err := os.MkdirTemp(filepath.Dir(dir), ".secrets-key-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(staged) }()

	if err := setOwnerOnlyACL(staged); err != nil {
		return err
	}
	if err := writeKeyFile(filepath.Join(staged, keyFileName), material); err != nil {
		return err
	}
	if exists, err := lstatExists(dir); err != nil {
		return err
	} else if exists {
		return nil
	}
	if err := os.Rename(staged, dir); err != nil {
		if exists, statErr := lstatExists(dir); statErr == nil && exists {
			return nil
		}
		return err
	}
	return nil
}

func writeKeyFile(path string, material []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	keyBuf := make([]byte, keyFileBytes)
	defer func() {
		ZeroBytes(keyBuf)
		_ = f.Close()
	}()

	if err := fillKeyFileBuffer(keyBuf, material); err != nil {
		return err
	}
	if _, err := f.Write(keyBuf); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return setOwnerOnlyACL(path)
}

// syncDirectory is a no-op on Windows (matching internal/base/files_windows.go:48),
// since Windows does not support FlushFileBuffers on directory handles without
// administrative privileges.
func syncDirectory(_ string) error {
	return nil
}
