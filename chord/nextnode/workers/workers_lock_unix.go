//go:build unix

package workers

// Ports packages/chord/src/node/workers/lock.ts

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
)

func init() {
	takeDirectoryHook = platformTakeDirectory
	directoryStateHook = platformDirectoryState
	closeFDHook = platformCloseFD
	lockFlockUnreachableHook = lockFlockUnreachable
	lockLegacyNobodyHook = lockLegacyNobody
}

// maxSocketPathBytes: sun_path holds 104 bytes on macOS and the BSDs, the terminating NUL included.
const maxSocketPathBytes = 103

// platformLockLocation is `lockAddress`'s choice of where the lock lives:
// Linux and Android: an abstract socket (Node's `\0chord-lock-<key>`, written @ by Go).
// macOS and the BSDs: an exclusive flock on a directory per name with a socket in it.
// Other Unixes (AIX, SunOS): refuse, naming the platform.
func platformLockLocation(key string) (lockLocation, error) {
	if loc, forced := forcedLockFileLocation(key); forced {
		return loc, nil
	}
	if runtime.GOOS == "linux" || runtime.GOOS == "android" {
		return lockLocation{kind: lockAbstract, address: "@chord-lock-" + key}, nil
	}
	if !isFlockPlatform(runtime.GOOS) {
		return lockLocation{}, fmt.Errorf("processLock: no process locks on %s", runtime.GOOS)
	}
	var base string
	if runtime.GOOS == "darwin" {
		dir, err := darwinUserTemp()
		if err != nil {
			return lockLocation{}, err
		}
		base = filepath.Join(dir, "chord-lock")
	} else {
		base = "/tmp/chord-lock-" + strconv.Itoa(os.Getuid())
	}
	directory := filepath.Join(base, key)
	address := filepath.Join(directory, "s.sock")
	//portlint:allow utf16units lock.ts measures the same unit: Buffer.byteLength(address) > MAX_SOCKET_PATH_BYTES, the sun_path limit is in bytes
	if len(address) > maxSocketPathBytes {
		return lockLocation{}, fmt.Errorf("processLock: the socket path %s is longer than %d bytes", address, maxSocketPathBytes)
	}
	return lockLocation{
		kind:      lockFlock,
		base:      base,
		directory: directory,
		address:   address,
		legacy:    legacySocket(key),
	}, nil
}

func isFlockPlatform(goos string) bool {
	switch goos {
	case "darwin", "freebsd", "openbsd", "netbsd":
		return true
	default:
		return false
	}
}

var (
	darwinUserTempOnce sync.Once
	darwinUserTempDir  string
	darwinUserTempErr  error
)

// darwinUserTemp returns macOS's per-user temporary directory, private to the user whatever the environment.
// Asked once, a failure kept (no fallback to TMPDIR).
func darwinUserTemp() (string, error) {
	darwinUserTempOnce.Do(func() {
		out, err := exec.Command("/usr/bin/getconf", "DARWIN_USER_TEMP_DIR").Output()
		if err != nil {
			darwinUserTempErr = err
			return
		}
		said := strings.TrimSpace(string(out))
		if !strings.HasPrefix(said, "/") {
			darwinUserTempErr = fmt.Errorf("processLock: getconf DARWIN_USER_TEMP_DIR said %q", said)
			return
		}
		darwinUserTempDir = said
	})
	return darwinUserTempDir, darwinUserTempErr
}

// legacySocket (one release): the previous release's socket file of the lock key.
func legacySocket(key string) string {
	file := "chord-lock-" + key + ".sock"
	preferred := filepath.Join(os.TempDir(), file)
	//portlint:allow utf16units lock.ts measures the same unit: Buffer.byteLength(preferred) <= MAX_SOCKET_PATH_BYTES
	if len(preferred) <= maxSocketPathBytes {
		return preferred
	}
	return filepath.Join("/tmp/chord-lock-"+strconv.Itoa(os.Getuid()), file)
}

// socketPath is a lock socket's path: in the temporary directory, or, when that does not fit in sun_path (a deep TMPDIR),
// in a private per-user directory under /tmp that only its owner can reach. Kept for unix test coverage.
func socketPath(file string) (string, error) {
	preferred := filepath.Join(os.TempDir(), file)
	//portlint:allow utf16units lock.ts measures the same unit: Buffer.byteLength(preferred) <= MAX_SOCKET_PATH_BYTES, the sun_path limit is in bytes
	if len(preferred) <= maxSocketPathBytes {
		return preferred, nil
	}
	uid := os.Getuid()
	directory := "/tmp/chord-lock-" + strconv.Itoa(uid)
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return "", err
	}
	info, err := os.Lstat(directory)
	if err != nil {
		return "", err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !info.IsDir() || !ok || int(stat.Uid) != uid || info.Mode().Perm()&0o077 != 0 {
		return "", fmt.Errorf("lock directory %s must be a directory only its owner can access", directory)
	}
	return filepath.Join(directory, file), nil
}

type openedKind int

const (
	openedOK openedKind = iota
	openedHeld
	openedGone
)

// platformTakeDirectory takes an exclusive flock on location.directory and listens on its socket,
// or returns (nil, nil) while another process holds it.
func platformTakeDirectory(location lockLocation) (*takenDirectory, error) {
	for {
		if err := makeDirectory(location.base); err != nil {
			return nil, err
		}
		if err := privateBase(location.base); err != nil {
			return nil, err
		}
		if err := makeDirectory(location.directory); err != nil {
			return nil, err
		}
		fd, status, err := openDirectoryFlock(location.directory, syscall.LOCK_EX|syscall.LOCK_NB)
		if err != nil {
			return nil, err
		}
		if status == openedHeld {
			return nil, nil
		}
		if status == openedGone {
			continue
		}
		// A release removes the directory: this open may have locked a removed one while another process locks a new
		// one at the same path.
		same, err := sameDirectory(fd, location.directory)
		if err != nil {
			_ = syscall.Close(fd)
			return nil, err
		}
		if !same {
			_ = syscall.Close(fd)
			continue
		}
		// A holder killed by a signal left its socket file; only the flock's owner binds here.
		if err := removeFile(location.address); err != nil {
			_ = syscall.Close(fd)
			return nil, err
		}
		listener, err := platformListenLock(location)
		if err != nil {
			_ = syscall.Close(fd)
			if lockInUse(err) {
				return nil, fmt.Errorf("processLock: %s was made by another process", location.address)
			}
			return nil, err
		}
		return &takenDirectory{listener: listener, fd: fd}, nil
	}
}

// platformDirectoryState takes and drops a shared flock: it fails only while a holder has the exclusive one.
func platformDirectoryState(location lockLocation) (LockState, error) {
	if err := privateBase(location.base); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return ProcessLockFree, nil
		}
		return "", err
	}
	fd, status, err := openDirectoryFlock(location.directory, syscall.LOCK_SH|syscall.LOCK_NB)
	if err != nil {
		return "", err
	}
	switch status {
	case openedHeld:
		return ProcessLockHeld, nil
	case openedGone:
		return ProcessLockFree, nil
	default:
		_ = syscall.Close(fd)
		return ProcessLockFree, nil
	}
}

func makeDirectory(path string) error {
	if err := os.Mkdir(path, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	return nil
}

// privateBase refuses a lock base another user could have made: not a directory of this user's alone.
func privateBase(base string) error {
	info, err := os.Lstat(base)
	if err != nil {
		return err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !info.IsDir() || !ok || int(stat.Uid) != os.Getuid() || info.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("processLock: %s must be a directory only its owner can access", base)
	}
	return nil
}

// openDirectoryFlock opens path O_RDONLY|O_DIRECTORY|O_CLOEXEC and acquires a non-blocking flock(2).
func openDirectoryFlock(path string, how int) (int, openedKind, error) {
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
	if err != nil {
		if errors.Is(err, syscall.ENOENT) {
			return -1, openedGone, nil
		}
		return -1, 0, err
	}
	if err := syscall.Flock(fd, how); err != nil {
		_ = syscall.Close(fd)
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return -1, openedHeld, nil
		}
		return -1, 0, err
	}
	return fd, openedOK, nil
}

// sameDirectory reports whether the descriptor fd is still the directory path names.
func sameDirectory(fd int, path string) (bool, error) {
	var openStat syscall.Stat_t
	if err := syscall.Fstat(fd, &openStat); err != nil {
		return false, err
	}
	var namedStat syscall.Stat_t
	if err := syscall.Lstat(path, &namedStat); err != nil {
		if errors.Is(err, syscall.ENOENT) {
			return false, nil
		}
		return false, err
	}
	return namedStat.Ino == openStat.Ino && namedStat.Dev == openStat.Dev, nil
}

func removeFile(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func platformCloseFD(fd int) {
	if fd >= 0 {
		_ = syscall.Close(fd)
	}
}

func platformListenLock(location lockLocation) (net.Listener, error) {
	return net.Listen("unix", location.address)
}

func platformDialLock(location lockLocation, ctx context.Context) (net.Conn, error) {
	var dialer net.Dialer
	return dialer.DialContext(ctx, "unix", location.address)
}

func lockInUse(err error) bool { return errors.Is(err, syscall.EADDRINUSE) }

func lockFlockUnreachable(err error) bool {
	return errors.Is(err, syscall.ENOENT) ||
		errors.Is(err, syscall.ECONNREFUSED) ||
		errors.Is(err, syscall.EAGAIN) ||
		errors.Is(err, syscall.EWOULDBLOCK) ||
		errors.Is(err, syscall.ENOTSOCK)
}

func lockLegacyNobody(err error) bool {
	return errors.Is(err, syscall.ECONNREFUSED) ||
		errors.Is(err, syscall.ENOENT) ||
		errors.Is(err, syscall.ENOTSOCK)
}

// lockRefused reports that nobody accepts on the lock's address: connect(2) fails with ECONNREFUSED to a socket file nothing listens on, and to a plain file (a crashed holder's leftover) with ECONNREFUSED on Linux and ENOTSOCK on macOS and the BSDs. Any other error means the holder is gone or going, so the waiter takes the lock again.
func lockRefused(err error) bool {
	return errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ENOTSOCK)
}
