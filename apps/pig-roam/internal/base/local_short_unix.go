//go:build !windows

// SPDX-License-Identifier: MIT

package base

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
)

// Ports apps/roam/src/local-socket.ts. The file stays in the data directory even when the address needs a short link.
func checkSocketPaths(dataDir string) error {
	path := SupervisorSocketPath(dataDir)
	if len(path) <= MaxSocketPathBytes {
		return nil
	}
	folder, err := linkFolder()
	if err != nil {
		return err
	}
	var linked string
	if folder != "" {
		linked = filepath.Join(linkIn(folder, dataDir), filepath.Base(path))
		if len(linked) <= MaxSocketPathBytes {
			return nil
		}
	}
	why := "and XDG_RUNTIME_DIR names no folder for a short link to it"
	if linked != "" {
		why = fmt.Sprintf("and so is its short link %s", linked)
	}
	return fmt.Errorf(
		"pig-roam: the socket path %s is %d bytes, longer than the %d this system allows, %s; use a data directory with a shorter path",
		path, len(path), MaxSocketPathBytes, why,
	)
}

// Linux accepts 108 bytes, but Go reserves the last byte of a pathname for NUL. Keep the directory open through bind or connect so the shorter descriptor path names the same file.
func socketEndpoint(path string) (string, *os.File, error) {
	address, err := socketAddress(path)
	if err != nil || runtime.GOOS != "linux" && runtime.GOOS != "android" || len(address) != MaxSocketPathBytes {
		return address, nil, err
	}
	dir, err := os.Open(filepath.Dir(address))
	if err != nil {
		return "", nil, err
	}
	return fmt.Sprintf("/proc/self/fd/%d/%s", dir.Fd(), filepath.Base(address)), dir, nil
}

// socketAddress returns the address the socket file path is bound and connected by:
// path itself when it fits within MaxSocketPathBytes, else the same filename through
// the short link to its directory (apps/roam/src/local-socket.ts:329).
func socketAddress(path string) (string, error) {
	if len(path) <= MaxSocketPathBytes {
		return path, nil
	}
	link, err := shortLink(filepath.Dir(path))
	if err != nil {
		return "", err
	}
	return filepath.Join(link, filepath.Base(path)), nil
}

// shortLink returns the short symlink to dir, creating or atomically replacing it
// when missing or pointing elsewhere: <linkFolder>/<first 16 hex digits of SHA-256(dir)>.
func shortLink(dir string) (string, error) {
	folder, err := linkFolder()
	if err != nil {
		return "", err
	}
	if folder == "" {
		return "", fmt.Errorf("pig-roam: no folder for a short link to %s: XDG_RUNTIME_DIR is not set", dir)
	}
	if err := checkPrivate(filepath.Dir(folder)); err != nil {
		return "", err
	}
	if err := os.Mkdir(folder, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return "", err
	}
	// Its parent is the user's alone: anything there that is not a directory of this user's is refused.
	found, err := os.Lstat(folder)
	if err != nil {
		return "", err
	}
	st, ok := found.Sys().(*syscall.Stat_t)
	if !found.IsDir() || !ok || st.Uid != uint32(os.Getuid()) {
		return "", fmt.Errorf("pig-roam: %s is not a directory of this user's; remove it", folder)
	}
	if err := chmodPrivateDir(folder); err != nil {
		return "", err
	}
	link := linkIn(folder, dir)
	target, err := os.Readlink(link)
	if err == nil && target == dir {
		return link, nil
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.EINVAL) {
		return "", err
	}
	// Made beside it, then renamed into place so another process never sees the link missing or half-made.
	var rnd [9]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return "", err
	}
	temporary := filepath.Join(folder, "."+base64.RawURLEncoding.EncodeToString(rnd[:]))
	if err := os.Symlink(dir, temporary); err != nil {
		return "", err
	}
	if err := os.Rename(temporary, link); err != nil {
		_ = os.Remove(temporary)
		return "", err
	}
	return link, nil
}

// checkPrivate verifies that dir (following symlinks) is a directory owned by the
// current user with no group/other permission bits set.
func checkPrivate(dir string) error {
	info, err := os.Stat(dir)
	if err != nil {
		// Format with %v so a missing XDG_RUNTIME_DIR is not misclassified by Exchange as ReplyNone.
		return fmt.Errorf("pig-roam: %s is not private to this user: %v", dir, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("pig-roam: %s is not a directory of this user's; it can hold no short link", dir)
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return fmt.Errorf("pig-roam: cannot inspect ownership of %s", dir)
	}
	perm := info.Mode().Perm()
	if st.Uid == uint32(os.Getuid()) && perm&0o077 == 0 {
		return nil
	}
	return fmt.Errorf("pig-roam: %s is not private to this user (mode %o); it can hold no short link", dir, perm)
}

func linkIn(folder, dir string) string {
	sum := sha256.Sum256([]byte(dir))
	return filepath.Join(folder, hex.EncodeToString(sum[:])[:16])
}

var linkFolder = systemLinkFolder

func systemLinkFolder() (string, error) {
	if runtime.GOOS == "darwin" {
		temp, err := darwinUserTemp()
		if err != nil {
			return "", err
		}
		return filepath.Join(temp, "pi"), nil
	}
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir != "" && filepath.IsAbs(dir) {
		return filepath.Join(dir, "pi"), nil
	}
	return "", nil
}

// Use the per-user directory, never an inherited TMPDIR. Keep a failed lookup as well as a successful one.
var darwinUserTemp = sync.OnceValues(func() (string, error) {
	cmd := exec.Command("/usr/bin/getconf", "DARWIN_USER_TEMP_DIR")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	said := strings.TrimSpace(string(out))
	if !filepath.IsAbs(said) {
		return "", fmt.Errorf("pig-roam: getconf DARWIN_USER_TEMP_DIR said %q", said)
	}
	return said, nil
})
