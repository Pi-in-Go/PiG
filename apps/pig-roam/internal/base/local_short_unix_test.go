//go:build !windows

// SPDX-License-Identifier: MIT

package base

import (
	"context"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func withTestLinkFolder(t *testing.T, runtimeDir string) {
	t.Helper()
	prev := linkFolder
	linkFolder = func() (string, error) {
		if runtimeDir == "" {
			return "", nil
		}
		return filepath.Join(runtimeDir, "pi"), nil
	}
	t.Cleanup(func() { linkFolder = prev })
}

// setupLongDir creates a directory whose supervisor.sock path exceeds MaxSocketPathBytes
// by extraBytes, together with an isolated private runtime directory for short links.
func setupLongDir(t *testing.T, extraBytes int) (longDir string, runtimeDir string) {
	t.Helper()
	baseDir := shortTempDir(t, "roam-sh-")
	if real, err := filepath.EvalSymlinks(baseDir); err == nil {
		baseDir = real
	}
	runtimeDir = filepath.Join(baseDir, "r")
	if err := os.Mkdir(runtimeDir, 0o700); err != nil {
		t.Fatalf("mkdir runtime dir: %v", err)
	}
	withTestLinkFolder(t, runtimeDir)

	// `<dataDir>/supervisor.sock`: 16 bytes after the directory, the longest socket path.
	need := MaxSocketPathBytes - len("/supervisor.sock") - len(baseDir) - 1 + extraBytes
	if need < 1 {
		need = 1
	}
	longDir = filepath.Join(baseDir, strings.Repeat("d", need))
	if err := os.Mkdir(longDir, 0o700); err != nil {
		t.Fatalf("mkdir long dir: %v", err)
	}
	return longDir, runtimeDir
}

func TestCheckSocketPaths(t *testing.T) {
	withTestLinkFolder(t, "")
	tooLong := "/" + strings.Repeat("a", MaxSocketPathBytes)
	if err := CheckSocketPaths(tooLong); err == nil || !strings.Contains(err.Error(), fmt.Sprintf("longer than the %d this system allows", MaxSocketPathBytes)) {
		t.Fatalf("expected too-long socket path error, got %v", err)
	}

	fits := "/" + strings.Repeat("d", MaxSocketPathBytes-len("/supervisor.sock")-1)
	if err := CheckSocketPaths(fits); err != nil {
		t.Fatalf("expected path at exact limit to fit, got %v", err)
	}
	err := CheckSocketPaths(fits + "x")
	want := fmt.Sprintf("longer than the %d this system allows, and XDG_RUNTIME_DIR", MaxSocketPathBytes)
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("expected error containing %q, got %v", want, err)
	}
	// Byte length, not rune count: "ä" is 2 UTF-8 bytes.
	err = CheckSocketPaths(fits[:len(fits)-1] + "ä")
	if err == nil || !strings.Contains(err.Error(), "bytes, longer") {
		t.Fatalf("expected multi-byte length refusal, got %v", err)
	}

	// Also refused when the short link path itself would exceed MaxSocketPathBytes.
	withTestLinkFolder(t, "/"+strings.Repeat("r", MaxSocketPathBytes))
	err = CheckSocketPaths(fits + "x")
	if err == nil || !strings.Contains(err.Error(), "and so is its short link") {
		t.Fatalf("expected short-link-too-long error, got %v", err)
	}

	if runtime.GOOS != "darwin" {
		linkFolder = systemLinkFolder
		t.Setenv("XDG_RUNTIME_DIR", "")
		if err := CheckSocketPaths(fits + "x"); err == nil || !strings.Contains(err.Error(), "XDG_RUNTIME_DIR") {
			t.Fatalf("expected XDG_RUNTIME_DIR error when unset, got %v", err)
		}
		t.Setenv("XDG_RUNTIME_DIR", "relative/dir")
		if err := CheckSocketPaths(fits + "x"); err == nil || !strings.Contains(err.Error(), "XDG_RUNTIME_DIR") {
			t.Fatalf("expected XDG_RUNTIME_DIR error when relative, got %v", err)
		}
	}
}

func TestDarwinUserTempReadOnly(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS only")
	}
	temp, err := darwinUserTemp()
	if err != nil {
		t.Fatalf("darwinUserTemp: %v", err)
	}
	if !strings.HasPrefix(temp, "/") {
		t.Fatalf("expected absolute DARWIN_USER_TEMP_DIR, got %q", temp)
	}
	folder, err := linkFolder()
	if err != nil {
		t.Fatalf("linkFolder: %v", err)
	}
	if want := filepath.Join(temp, "pi"); folder != want {
		t.Fatalf("expected linkFolder %q, got %q", want, folder)
	}
}

func TestLongSocketExactLimit(t *testing.T) {
	for _, extra := range []int{0, 2} {
		dir, _ := setupLongDir(t, extra)
		path := SupervisorSocketPath(dir)
		if extra != 0 {
			// Exercise bind of a 13-byte temporary basename at the exact limit.
			path = ServerSocketPath(dir)
		}
		withTestLinkFolder(t, "")
		taken, err := TakeSocket(path, t.Context(), func(v any) (any, error) { return v, nil })
		if err != nil || taken.Kind != TakeTaken {
			t.Fatalf("take %q: %v, %v", path, taken.Kind, err)
		}
		defer taken.Socket.Release()
		if other, err := TakeSocket(path, t.Context(), nil); err != nil || other.Kind != TakeHeld {
			t.Fatalf("second take %q: %v, %v", path, other.Kind, err)
		}
		if reply, err := Exchange(path, "hello", AskTimeout); err != nil || reply.Kind != ReplyAnswered || reply.Answer != "hello" {
			t.Fatalf("exchange %q: %+v, %v", path, reply, err)
		}
	}
}

func TestLongSocketBindAskAndRelease(t *testing.T) {
	// server.sock is 4 bytes shorter than supervisor.sock: +5 makes server.sock 1 byte too long itself.
	longDir, _ := setupLongDir(t, 5)
	if err := CheckSocketPaths(longDir); err != nil {
		t.Fatalf("expected long path to fit via short link, got %v", err)
	}

	path := ServerSocketPath(longDir)
	ctx := context.Background()
	taken, err := TakeSocket(path, ctx, func(req any) (any, error) {
		return map[string]any{"echo": req}, nil
	})
	if err != nil {
		t.Fatalf("TakeSocket on long path: %v", err)
	}
	if taken.Kind != TakeTaken {
		t.Fatalf("expected taken, got %s", taken.Kind)
	}
	defer taken.Socket.Release()

	second, err := TakeSocket(path, ctx, nil)
	if err != nil || second.Kind != TakeHeld {
		t.Fatalf("expected TakeHeld while long socket is held, got (%v, %v)", second, err)
	}

	info, err := os.Lstat(path)
	if err != nil || info.Mode()&fs.ModeSocket == 0 {
		t.Fatalf("expected socket file at original path %s, got (%v, %v)", path, info, err)
	}
	entries, err := os.ReadDir(longDir)
	if err != nil || len(entries) != 1 || entries[0].Name() != "server.sock" {
		t.Fatalf("expected only server.sock in %s, got (%v, %v)", longDir, entries, err)
	}

	reply, err := Exchange(path, 1, AskTimeout)
	if err != nil || reply.Kind != ReplyAnswered {
		t.Fatalf("Exchange on long path: got (%v, %v)", reply, err)
	}
	ansMap, _ := reply.Answer.(map[string]any)
	if ansMap["echo"] != float64(1) {
		t.Fatalf("unexpected echo: %#v", reply.Answer)
	}

	link, err := shortLink(longDir)
	if err != nil {
		t.Fatalf("shortLink: %v", err)
	}
	target, err := os.Readlink(link)
	if err != nil || target != longDir {
		t.Fatalf("expected short link -> %s, got (%q, %v)", longDir, target, err)
	}
	if sup := filepath.Join(link, "supervisor.sock"); len(sup) > MaxSocketPathBytes {
		t.Fatalf("short link supervisor.sock %q (%d bytes) exceeds limit %d", sup, len(sup), MaxSocketPathBytes)
	}

	if err := taken.Socket.Release(); err != nil {
		t.Fatalf("Release: %v", err)
	}
	entries, err = os.ReadDir(longDir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("expected empty dir after release, got (%v, %v)", entries, err)
	}
	after, err := Exchange(path, 1, AskTimeout)
	if err != nil || after.Kind != ReplyNone {
		t.Fatalf("expected ReplyNone after release, got (%v, %v)", after, err)
	}
}

func TestLongSocketRebuildsMissingOrRepointedShortLink(t *testing.T) {
	longDir, _ := setupLongDir(t, 40)
	path := ServerSocketPath(longDir)
	ctx := context.Background()

	taken, err := TakeSocket(path, ctx, func(_ any) (any, error) { return "here", nil })
	if err != nil || taken.Kind != TakeTaken {
		t.Fatalf("TakeSocket: (%v, %v)", taken, err)
	}
	defer taken.Socket.Release()

	link, err := shortLink(longDir)
	if err != nil {
		t.Fatalf("shortLink: %v", err)
	}

	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	rep, err := Exchange(path, map[string]any{}, AskTimeout)
	if err != nil || rep.Kind != ReplyAnswered || rep.Answer != "here" {
		t.Fatalf("expected missing link to be rebuilt, got (%v, %v)", rep, err)
	}

	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(longDir), link); err != nil {
		t.Fatal(err)
	}
	rep, err = Exchange(path, map[string]any{}, AskTimeout)
	if err != nil || rep.Kind != ReplyAnswered || rep.Answer != "here" {
		t.Fatalf("expected repointed link to be restored, got (%v, %v)", rep, err)
	}
	if target, err := os.Readlink(link); err != nil || target != longDir {
		t.Fatalf("expected link target %s, got (%q, %v)", longDir, target, err)
	}

	if err := taken.Socket.Release(); err != nil {
		t.Fatalf("Release: %v", err)
	}

	// Stale socket on a long path is replaced cleanly.
	addr, err := socketAddress(path)
	if err != nil {
		t.Fatalf("socketAddress: %v", err)
	}
	ln, err := net.Listen("unix", addr)
	if err != nil {
		t.Fatalf("create stale long socket: %v", err)
	}
	if uln, ok := ln.(*net.UnixListener); ok {
		uln.SetUnlinkOnClose(false)
	}
	_ = ln.Close()

	retaken, err := TakeSocket(path, ctx, func(_ any) (any, error) { return "reborn", nil })
	if err != nil || retaken.Kind != TakeTaken {
		t.Fatalf("expected stale long socket takeover, got (%v, %v)", retaken, err)
	}
	_ = retaken.Socket.Release()

	// Regular file on a long path is refused with exact message and left untouched.
	if err := os.WriteFile(path, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := TakeSocket(path, ctx, nil); err == nil || !strings.Contains(err.Error(), "is not a socket") {
		t.Fatalf("expected regular-file refusal, got %v", err)
	}
}

func TestShortLinkRefusesInsecureOrInvalidLinkFolder(t *testing.T) {
	t.Run("in_a_folder_others_may_change", func(t *testing.T) {
		longDir, runtimeDir := setupLongDir(t, 40)
		if err := os.Chmod(runtimeDir, 0o755); err != nil {
			t.Fatal(err)
		}
		_, err := Exchange(ServerSocketPath(longDir), map[string]any{}, AskTimeout)
		if err == nil || !strings.Contains(err.Error(), "is not private to this user (mode 755)") {
			t.Fatalf("expected non-private folder error, got %v", err)
		}
	})

	t.Run("that_is_no_directory", func(t *testing.T) {
		longDir, runtimeDir := setupLongDir(t, 40)
		piPath := filepath.Join(runtimeDir, "pi")
		_ = os.RemoveAll(piPath)
		if err := os.WriteFile(piPath, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := Exchange(ServerSocketPath(longDir), map[string]any{}, AskTimeout)
		if err == nil || !strings.Contains(err.Error(), "is not a directory of this user's") {
			t.Fatalf("expected non-directory link folder error, got %v", err)
		}
	})

	t.Run("missing_parent_not_swallowed_as_none", func(t *testing.T) {
		longDir, runtimeDir := setupLongDir(t, 40)
		if err := os.RemoveAll(runtimeDir); err != nil {
			t.Fatal(err)
		}
		_, err := Exchange(ServerSocketPath(longDir), map[string]any{}, AskTimeout)
		if err == nil || !strings.Contains(err.Error(), "is not private to this user") {
			t.Fatalf("expected error for missing link parent, got %v", err)
		}
	})
}
