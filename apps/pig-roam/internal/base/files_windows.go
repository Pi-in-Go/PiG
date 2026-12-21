//go:build windows

package base

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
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
	vol := filepath.VolumeName(dataDir)
	root := vol + string(filepath.Separator)
	if dataDir == home || dataDir == root {
		return 0, fmt.Errorf("pig-roam: the data directory %s must be a directory of PiG Roam's own", dataDir)
	}
	info, err := os.Stat(dataDir)
	if err != nil {
		return 0, err
	}
	if err := CheckSocketPaths(dataDir); err != nil {
		return 0, err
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
