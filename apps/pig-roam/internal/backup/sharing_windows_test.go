//go:build windows

package backup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// holdExclusive opens path with no sharing, as a rename in progress does.
func holdExclusive(t *testing.T, path string) windows.Handle {
	t.Helper()
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(p, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatalf("exclusive open: %v", err)
	}
	return h
}

func TestLocalSyncFSReadsWaitForAFileHeldByAWriter(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "slot.json")
	if err := os.WriteFile(path, []byte("slot"), 0o600); err != nil {
		t.Fatal(err)
	}

	reads := map[string]func() (string, error){
		"ReadTextFile": func() (string, error) { return LocalSyncFS{}.ReadTextFile(ctx, path) },
		"ReadBinaryFile": func() (string, error) {
			b, err := LocalSyncFS{}.ReadBinaryFile(ctx, path)
			return string(b), err
		},
		"OpenBinaryReader": func() (string, error) {
			r, err := LocalSyncFS{}.OpenBinaryReader(ctx, path, nil)
			if err != nil {
				return "", err
			}
			defer func() { _ = r.Close(ctx) }()
			b, err := r.Read(ctx, 0, 4)
			return string(b), err
		},
	}
	for name, read := range reads {
		t.Run(name, func(t *testing.T) {
			h := holdExclusive(t, path)
			released := make(chan struct{})
			go func() {
				time.Sleep(50 * time.Millisecond)
				_ = windows.CloseHandle(h)
				close(released)
			}()
			got, err := read()
			<-released
			if err != nil || got != "slot" {
				t.Fatalf("read = (%q, %v), want slot", got, err)
			}
		})
	}

	t.Run("a cancelled context stops the wait", func(t *testing.T) {
		h := holdExclusive(t, path)
		defer func() { _ = windows.CloseHandle(h) }()
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		start := time.Now()
		_, err := LocalSyncFS{}.ReadBinaryFile(cancelled, path)
		if !errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
			t.Fatalf("err = %v, want a sharing violation", err)
		}
		if waited := time.Since(start); waited > sharingWait/2 {
			t.Fatalf("waited %v after cancellation", waited)
		}
	})
}
