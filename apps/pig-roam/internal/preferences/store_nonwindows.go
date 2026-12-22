//go:build !windows

package preferences

import "os"

func createPrivatePreferenceTemp(dir string) (*os.File, error) {
	file, err := os.CreateTemp(dir, ".prefs-*.tmp")
	if err != nil {
		return nil, err
	}
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		_ = os.Remove(file.Name())
		return nil, err
	}
	return file, nil
}
