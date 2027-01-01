//go:build windows

package base

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Windows filepath.Rel compares names without regard to case and rejects different volumes.
func insideFolder(path, folder string) bool {
	rel, err := filepath.Rel(folder, path)
	return err == nil && rel != "." && !strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel)
}

func checkDataDir(dataDir string) (fs.FileMode, error) {
	homeRaw, err := os.UserHomeDir()
	if err != nil {
		return 0, err
	}
	home, err := filepath.EvalSymlinks(homeRaw)
	if err != nil {
		return 0, err
	}
	dataDir, err = filepath.Abs(dataDir)
	if err != nil {
		return 0, err
	}
	if strings.EqualFold(dataDir, home) || filepath.Dir(dataDir) == dataDir {
		return 0, fmt.Errorf("pig-roam: the data directory %s must be a directory of PiG Roam's own", dataDir)
	}
	info, err := os.Stat(dataDir)
	if err != nil {
		return 0, err
	}
	if err := CheckSocketPaths(dataDir); err != nil {
		return 0, err
	}
	// Outside the profile, the owner may already have restricted the directory. Warn without changing its ACL.
	if !insideFolder(dataDir, home) {
		fmt.Fprintf(os.Stderr, "pig-roam: the data directory %s is outside your profile (%s); Windows may let other users read it and the key of its saved values beside it; keep it in your profile, or restrict it yourself (icacls)\n", dataDir, home)
	}
	return info.Mode(), nil
}

func checkPrivateMode(_ string, _ fs.FileMode) error {
	return nil
}

func chmodPrivateDir(_ string) error {
	return nil
}

func chmodPrivateFile(_ string) error {
	return nil
}

func syncDir(_ string) error {
	return nil
}
