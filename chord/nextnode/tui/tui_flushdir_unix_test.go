//go:build !windows

package tui

// pi: packages/chord/src/node/files/flush-dir.ts

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestFlushDir(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "entry"), []byte("ok\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := flushDir(dir); err != nil {
		t.Fatalf("flushDir(%q) = %v, want nil", dir, err)
	}

	missing := filepath.Join(dir, "does-not-exist")
	if err := flushDir(missing); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("flushDir(%q) = %v, want ErrNotExist", missing, err)
	}

	if os.Geteuid() != 0 {
		unreadable := filepath.Join(dir, "no-access")
		if err := os.Mkdir(unreadable, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(unreadable, 0o000); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(unreadable, 0o700) })
		if err := flushDir(unreadable); err != nil {
			t.Fatalf("flushDir(unreadable) = %v, want nil on EACCES", err)
		}
	}
}
