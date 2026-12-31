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

func TestPluginMirrorReadFailureKeepsPreviousAsset(t *testing.T) {
	root := t.TempDir()
	source, target := filepath.Join(root, "source"), filepath.Join(root, "target")
	if err := os.WriteFile(source, []byte("a longer replacement"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(source)
	if err != nil {
		t.Fatal(err)
	}
	// Between discovery and copy, the source still opens, but no longer reads as a file.
	if err := os.Remove(source); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(source, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := copyFileIfChanged(target, source, info); err == nil {
		t.Fatal("copied a directory as a file")
	}
	if raw, err := os.ReadFile(target); err != nil || string(raw) != "original" {
		t.Fatalf("failed copy changed published asset: %q, %v", raw, err)
	}
	if files, err := os.ReadDir(root); err != nil || len(files) != 2 {
		t.Fatalf("copy left temporary files: %v, %v", files, err)
	}
}

func TestPluginMirrorSkipsNameRedirectsAtBothDepths(t *testing.T) {
	root := t.TempDir()
	source, target, outside := filepath.Join(root, "plugins"), filepath.Join(root, "mirror"), filepath.Join(root, "outside")
	if err := os.MkdirAll(filepath.Join(source, "notes"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "external"), []byte("external"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "notes", "asset"), []byte("local"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"linked", filepath.Join("notes", "linked")} {
		if err := seedLegacyPluginsLinkForTest(filepath.Join(source, rel), outside); err != nil {
			t.Fatal(err)
		}
	}
	if err := ensureUserPluginsBinding(target, source); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"linked", filepath.Join("notes", "linked")} {
		if _, err := os.Lstat(filepath.Join(target, rel)); !os.IsNotExist(err) {
			t.Fatalf("mirrored link %q: %v", rel, err)
		}
	}
	if raw, err := os.ReadFile(filepath.Join(target, "notes", "asset")); err != nil || string(raw) != "local" {
		t.Fatalf("sibling asset: %q, %v", raw, err)
	}
}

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
