//go:build windows

// SPDX-License-Identifier: MIT

package runtime

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The Windows Overlay Filter stores compressed data under the file's own name. Unlike a junction it has no redirect target.
func TestPluginMirrorRetainsWindowsCompressedData(t *testing.T) {
	root := t.TempDir()
	src, dst := filepath.Join(root, "plugins"), filepath.Join(root, "mirror")
	if err := os.MkdirAll(filepath.Join(src, "notes"), 0o700); err != nil {
		t.Fatal(err)
	}
	asset := filepath.Join("notes", "notes.txt")
	path := filepath.Join(src, asset)
	content := bytes.Repeat([]byte("plugin data in a compressed file\n"), 4096)
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ensureUserPluginsBinding(dst, src); err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	// wofapi.h: WOF_PROVIDER_FILE, WOF_FILE_COMPRESSION_INFO_V1 with XPRESS4K and zero flags.
	const fileProvider = 2
	var compression struct{ Algorithm, Flags uint32 }
	compress := windows.NewLazySystemDLL("wofutil.dll").NewProc("WofSetFileDataLocation")
	hr, _, _ := compress.Call(file.Fd(), fileProvider, uintptr(unsafe.Pointer(&compression)), unsafe.Sizeof(compression))
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if int32(hr) < 0 {
		t.Fatalf("WofSetFileDataLocation: HRESULT %#x", uint32(hr))
	}
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	attrs, err := windows.GetFileAttributes(name)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("compressed asset mode=%v attributes=%#x", info.Mode(), attrs)
	if err := ensureUserPluginsBinding(dst, src); err != nil {
		t.Fatal(err)
	}
	check := func() {
		t.Helper()
		got, err := os.ReadFile(filepath.Join(dst, asset))
		if err != nil || !bytes.Equal(got, content) {
			t.Fatalf("mirrored compressed asset: %d bytes, want %d, err=%v", len(got), len(content), err)
		}
	}
	check()
	if err := os.Remove(filepath.Join(dst, asset)); err != nil {
		t.Fatal(err)
	}
	if err := ensureUserPluginsBinding(dst, src); err != nil {
		t.Fatal(err)
	}
	check()
}
