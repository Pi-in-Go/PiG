//go:build unix

package secrets

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

func readKeyFile(path string) (string, []byte, error) {
	dirPath := filepath.Dir(path)
	dirFD, err := openVaultPath(dirPath, syscall.O_DIRECTORY)
	if err != nil {
		return "", nil, err
	}
	if dirFD < 0 {
		return "", nil, SecretError(ErrKeyMissing)
	}

	keyBuf := make([]byte, keyFileBytes+1)
	defer ZeroBytes(keyBuf)

	var dirStat syscall.Stat_t
	err = func() error {
		defer syscall.Close(dirFD)
		if err := syscall.Fstat(dirFD, &dirStat); err != nil {
			return err
		}
		if int(dirStat.Uid) != os.Getuid() || (dirStat.Mode&0o7777) != 0o700 {
			return SecretError(ErrAccessDenied)
		}
		return readKeyContents(path, dirStat, keyBuf)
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

func readKeyContents(path string, openedDir syscall.Stat_t, keyBuf []byte) error {
	// O_NONBLOCK lets the type check reject a FIFO without waiting for a writer.
	fd, err := openVaultPath(path, syscall.O_NONBLOCK)
	if err != nil {
		return err
	}
	if fd < 0 {
		return SecretError(ErrKeyMissing)
	}
	defer syscall.Close(fd)

	// Verify the parent directory still names the exact private directory we opened.
	var curDir syscall.Stat_t
	if err := syscall.Lstat(filepath.Dir(path), &curDir); err != nil {
		if errors.Is(err, syscall.ENOENT) {
			return SecretError(ErrKeyMissing)
		}
		return err
	}
	if curDir.Dev != openedDir.Dev ||
		curDir.Ino != openedDir.Ino ||
		curDir.Uid != openedDir.Uid ||
		curDir.Mode != openedDir.Mode {
		return SecretError(ErrAccessDenied)
	}

	var fileStat syscall.Stat_t
	if err := syscall.Fstat(fd, &fileStat); err != nil {
		return err
	}
	fileMode := fileStat.Mode & 0o7777
	isRegular := (fileStat.Mode & syscall.S_IFMT) == syscall.S_IFREG
	if !isRegular ||
		fileStat.Uid != openedDir.Uid ||
		(fileMode != 0o400 && fileMode != 0o600) ||
		fileStat.Size != int64(keyFileBytes) {
		return SecretError(ErrAccessDenied)
	}

	// Read up to keyFileBytes+1 bytes to detect growth between stat and read.
	total := 0
	for total < len(keyBuf) {
		n, rerr := syscall.Read(fd, keyBuf[total:])
		if n > 0 {
			total += n
		}
		if rerr != nil {
			if errors.Is(rerr, syscall.EINTR) {
				continue
			}
			return rerr
		}
		if n == 0 {
			break
		}
	}
	if total != keyFileBytes || !bytes.Equal(keyBuf[:len(keyFileHeader)], keyFileHeader[:]) {
		return SecretError(ErrAccessDenied)
	}
	return nil
}

// openVaultPath opens path read-only with O_NOFOLLOW | flags. Returns (-1, nil)
// on ENOENT, and access-denied on ELOOP/ENOTDIR/EACCES/EPERM/ENXIO.
// Upstream: apps/p4/plugins/secrets/file-vault.ts:135-150.
func openVaultPath(path string, flags int) (int, error) {
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|flags, 0)
	if err == nil {
		return fd, nil
	}
	switch {
	case errors.Is(err, syscall.ENOENT):
		return -1, nil
	case errors.Is(err, syscall.ELOOP),
		errors.Is(err, syscall.ENOTDIR),
		errors.Is(err, syscall.EACCES),
		errors.Is(err, syscall.EPERM),
		errors.Is(err, syscall.ENXIO):
		return -1, SecretError(ErrAccessDenied)
	default:
		return -1, err
	}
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

	if err := os.Chmod(staged, 0o700); err != nil {
		return err
	}
	if err := writeKeyFile(filepath.Join(staged, keyFileName), material); err != nil {
		return err
	}
	if err := syncDirectory(staged); err != nil {
		return err
	}
	// POSIX rename cannot replace a nonempty key directory. Do not replace any
	// preexisting path; the caller validates the path that won a concurrent race.
	if exists, err := lstatExists(dir); err != nil {
		return err
	} else if exists {
		return nil
	}
	if err := os.Rename(staged, dir); err != nil {
		switch {
		case errors.Is(err, syscall.EEXIST),
			errors.Is(err, syscall.ENOTEMPTY),
			errors.Is(err, syscall.ENOTDIR),
			errors.Is(err, syscall.EISDIR):
			return nil
		default:
			return err
		}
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
	// A restrictive umask can make the file unreadable to its owner; force 0600.
	if err := f.Chmod(0o600); err != nil {
		return err
	}
	if _, err := f.Write(keyBuf); err != nil {
		return err
	}
	return f.Sync()
}

func syncDirectory(path string) error {
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	defer syscall.Close(fd)
	return syscall.Fsync(fd)
}
