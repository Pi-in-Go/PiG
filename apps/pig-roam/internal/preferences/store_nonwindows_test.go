//go:build !windows

package preferences

import (
	"os"
	"testing"
)

func assertPrivatePreferenceFile(t *testing.T, path string) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat file: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("file perm = %o, want 0600", info.Mode().Perm())
	}
}
