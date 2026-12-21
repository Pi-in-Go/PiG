//go:build !windows

package base

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

func checkDataDir(dataDir string) (fs.FileMode, error) {
	homeRaw, err := userHomeDir()
	if err != nil {
		return 0, err
	}
	home, err := filepath.EvalSymlinks(homeRaw)
	if err != nil {
		home = homeRaw
	}
	if dataDir == home || dataDir == string(filepath.Separator) {
		return 0, fmt.Errorf("pig-roam: the data directory %s must be a directory of PiG Roam's own", dataDir)
	}
	info, err := os.Stat(dataDir)
	if err != nil {
		return 0, err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return info.Mode(), nil
	}
	own := uint32(os.Getuid())
	if st.Uid != own {
		return 0, fmt.Errorf("pig-roam: the data directory %s belongs to another user (uid %d)", dataDir, st.Uid)
	}
	if err := checkParent(dataDir, own); err != nil {
		return 0, err
	}
	if err := CheckSocketPaths(dataDir); err != nil {
		return 0, err
	}
	return info.Mode(), nil
}

func checkParent(dataDir string, own uint32) error {
	parent := filepath.Dir(dataDir)
	info, err := os.Stat(parent)
	if err != nil {
		return err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return nil
	}
	mode := st.Mode
	othersWrite := (mode&0o002) != 0 && (mode&0o1000) == 0
	if (st.Uid == own || st.Uid == 0) && !othersWrite {
		return nil
	}
	return fmt.Errorf("pig-roam: the data directory %s is in %s, which other users may change; choose another", dataDir, parent)
}

func checkPrivateMode(dataDir string, mode fs.FileMode) error {
	perm := mode.Perm()
	if perm&0o077 != 0 {
		return fmt.Errorf("pig-roam: the data directory %s is not private (mode %o; PiG Roam makes it 0700 at every start)", dataDir, perm)
	}
	return nil
}

func chmodPrivateDir(dir string) error {
	return os.Chmod(dir, 0o700)
}

func chmodPrivateFile(path string) error {
	return os.Chmod(path, 0o600)
}

func syncDir(dir string) error {
	f, err := os.Open(dir)
	if err != nil {
		return nil
	}
	defer f.Close()
	_ = f.Sync()
	return nil
}
