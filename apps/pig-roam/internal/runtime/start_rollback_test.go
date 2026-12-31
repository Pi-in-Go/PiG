package runtime

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
)

func shortSocketTempDir(t *testing.T, prefix string) string {
	t.Helper()
	// Use /tmp on Unix so server.sock / supervisor.sock stay below macOS's 103-byte limit.
	baseDir := os.TempDir()
	if runtime.GOOS != "windows" {
		if _, err := os.Stat("/tmp"); err == nil {
			baseDir = "/tmp"
		}
	}
	dir, err := os.MkdirTemp(baseDir, prefix)
	if err != nil {
		t.Fatalf("create short temp dir: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	if realDir, err := filepath.EvalSymlinks(dir); err == nil {
		dir = realDir
	}
	return dir
}

func TestStartRefusesUnreachableInstance(t *testing.T) {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		t.Skip("the platform supplies an address independently of XDG_RUNTIME_DIR")
	}
	t.Setenv("XDG_RUNTIME_DIR", "")
	dir := filepath.Join(t.TempDir(), strings.Repeat("d", base.MaxSocketPathBytes))
	rt, err := Start(t.Context(), Options{DataDir: dir, DisableChord: true})
	if err == nil {
		_ = rt.Close(context.Background())
		t.Fatal("started an instance without owning its control channel")
	}
	if !strings.Contains(err.Error(), "XDG_RUNTIME_DIR") {
		t.Fatalf("wrong failure for the unreachable channel: %v", err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatalf("unreachable instance populated its directory: %v, %v", entries, err)
	}
}

func TestStartOwnsLongInstanceChannel(t *testing.T) {
	dir := filepath.Join(t.TempDir(), strings.Repeat("d", base.MaxSocketPathBytes))
	opts := Options{DataDir: dir, DisableChord: true}
	rt, err := Start(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close(context.Background())
	if other, err := Start(t.Context(), opts); err == nil {
		_ = other.Close(context.Background())
		t.Fatal("a second instance acquired the same data directory")
	} else if !strings.Contains(err.Error(), "another server runs") {
		t.Fatal(err)
	}
	reply, err := base.AskServer(rt.DataDir(), base.ServerRequest{Kind: "status"}, base.AskTimeout)
	if err != nil || reply.Kind != base.ReplyAnswered || reply.Answer.PID != os.Getpid() {
		t.Fatalf("original instance no longer answers: %+v, %v", reply, err)
	}
}

func TestStartRollbackReleasesServerSocketOnDurableOpenFailure(t *testing.T) {
	dataDir := shortSocketTempDir(t, "roam-rb-")
	if err := base.CheckSocketPaths(dataDir); err != nil {
		t.Fatalf("expected short temp dir to fit socket path limits: %v", err)
	}

	instanceFile := filepath.Join(dataDir, "instance.json")
	sentinel := []byte(`{"sentinel":"preserve-preexisting-instance"}`)
	if err := os.WriteFile(instanceFile, sentinel, 0o600); err != nil {
		t.Fatalf("write instance.json sentinel: %v", err)
	}

	durablePath := filepath.Join(dataDir, "durable.sqlite")
	if err := os.MkdirAll(durablePath, 0o700); err != nil {
		t.Fatalf("create durable.sqlite blocker directory: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	opts := Options{
		DataDir:      dataDir,
		CWD:          dataDir,
		DisableChord: true,
	}

	rt, err := Start(ctx, opts)
	if err == nil {
		_ = rt.Close(context.Background())
		t.Fatalf("expected Start to fail when durable.sqlite is a directory")
	}
	if !strings.Contains(err.Error(), "open durable storage") {
		t.Fatalf("startup failed before opening Durable: %v", err)
	}

	// Pre-existing instance.json must survive a failed Start that never wrote it.
	gotSentinel, err := os.ReadFile(instanceFile)
	if err != nil {
		t.Fatalf("read instance.json sentinel after failed Start: %v", err)
	}
	if string(gotSentinel) != string(sentinel) {
		t.Fatalf("instance.json sentinel modified after failed Start: got %q, want %q", gotSentinel, sentinel)
	}

	// Failed Start must release server.sock so no listener or socket file remains.
	sockPath := base.ServerSocketPath(dataDir)
	if _, err := os.Lstat(sockPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected server.sock removed after failed Start, lstat err=%v", err)
	}
	reply, err := base.AskServer(dataDir, base.ServerRequest{Kind: "status"}, base.AskTimeout)
	if err != nil || reply.Kind != base.ReplyNone {
		t.Fatalf("expected ReplyNone after failed Start, got (%+v, %v)", reply, err)
	}

	// Removing the blocker must allow an immediate valid retry and clean Close.
	if err := os.RemoveAll(durablePath); err != nil {
		t.Fatalf("remove durable.sqlite blocker directory: %v", err)
	}

	rt, err = Start(ctx, opts)
	if err != nil {
		t.Fatalf("expected immediate retry Start to succeed after rollback: %v", err)
	}
	defer func() { _ = rt.Close(context.Background()) }()

	reply, err = base.AskServer(dataDir, base.ServerRequest{Kind: "status"}, base.AskTimeout)
	if err != nil || reply.Kind != base.ReplyAnswered || reply.Answer.PID != os.Getpid() {
		t.Fatalf("expected live server.sock status answer on retry, got (%+v, %v)", reply, err)
	}

	if err := rt.Close(ctx); err != nil {
		t.Fatalf("runtime.Close: %v", err)
	}
	if _, err := os.Lstat(sockPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected server.sock removed after Close, lstat err=%v", err)
	}
	afterClose, err := base.AskServer(dataDir, base.ServerRequest{Kind: "status"}, base.AskTimeout)
	if err != nil || afterClose.Kind != base.ReplyNone {
		t.Fatalf("expected ReplyNone after Close, got (%+v, %v)", afterClose, err)
	}
}

func TestStartRefusesOccupiedRegularFileAtServerSocket(t *testing.T) {
	dataDir := shortSocketTempDir(t, "roam-sockfile-")
	if err := base.CheckSocketPaths(dataDir); err != nil {
		t.Fatal(err)
	}

	sockPath := base.ServerSocketPath(dataDir)
	sentinel := []byte("keep-regular-file-at-socket-path")
	if err := os.WriteFile(sockPath, sentinel, 0o600); err != nil {
		t.Fatalf("write regular file at server.sock: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	rt, err := Start(ctx, Options{
		DataDir:      dataDir,
		CWD:          dataDir,
		DisableChord: true,
	})
	if err == nil {
		_ = rt.Close(context.Background())
		t.Fatalf("expected Start to refuse occupied regular file at %s", sockPath)
	}
	if !strings.Contains(err.Error(), "is not a socket") {
		t.Fatalf("expected 'is not a socket' error, got %v", err)
	}

	info, err := os.Lstat(sockPath)
	if err != nil {
		t.Fatalf("expected regular file preserved at %s: %v", sockPath, err)
	}
	if !info.Mode().IsRegular() {
		t.Fatalf("expected regular file mode preserved at %s, got %v", sockPath, info.Mode())
	}
	got, err := os.ReadFile(sockPath)
	if err != nil {
		t.Fatalf("read preserved regular file at %s: %v", sockPath, err)
	}
	if string(got) != string(sentinel) {
		t.Fatalf("regular file content modified at %s: got %q, want %q", sockPath, got, sentinel)
	}
}
