package node

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"

	durableenv "github.com/Pi-in-Go/PiG/durable/env"
)

func stubSyncFile(t *testing.T, fn func(orig func(*os.File) error, file *os.File) error) {
	t.Helper()
	original := syncFile
	t.Cleanup(func() { syncFile = original })
	syncFile = func(file *os.File) error {
		return fn(original, file)
	}
}

func assertHandleClosed(t *testing.T, file *os.File) {
	t.Helper()
	// Windows Stat can report ERROR_INVALID_HANDLE. A second Close checks os.File's closed state on every platform.
	if err := file.Close(); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("directory handle after FlushDir: second Close() = %v, want os.ErrClosed", err)
	}
}

func TestNodeExecutionEnvFlushDir(t *testing.T) {
	root := t.TempDir()
	env := NewNodeExecutionEnv(NodeExecutionEnvOptions{Cwd: root})
	dir := filepath.Join(root, "sub")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "file.txt")
	if err := os.WriteFile(file, []byte("hi"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := env.FlushDir(context.Background(), "sub"); err != nil {
		t.Fatalf("FlushDir(sub) = %v, want nil", err)
	}
	expectFileError(t, env.FlushDir(context.Background(), "file.txt"), durableenv.FileErrorNotDirectory, file)
	expectFileError(t, env.FlushDir(context.Background(), "missing"), durableenv.FileErrorNotFound, filepath.Join(root, "missing"))

	aborted, cancel := context.WithCancel(context.Background())
	cancel()
	expectFileError(t, env.FlushDir(aborted, "sub"), durableenv.FileErrorAborted, dir)

	// Exercise FlushDir and OpenFileSearch through both FileSystem and ExecutionEnv interfaces.
	var fs durableenv.FileSystem = env
	var execEnv durableenv.ExecutionEnv = env
	if err := fs.FlushDir(context.Background(), "sub"); err != nil {
		t.Fatalf("FileSystem.FlushDir(sub) = %v, want nil", err)
	}
	if err := execEnv.FlushDir(context.Background(), "sub"); err != nil {
		t.Fatalf("ExecutionEnv.FlushDir(sub) = %v, want nil", err)
	}
	_, err := fs.OpenFileSearch(context.Background(), ".", &durableenv.FileSearchOptions{})
	expectFileError(t, err, durableenv.FileErrorNotSupported, "")
	_, err = execEnv.OpenFileSearch(context.Background(), ".", nil)
	expectFileError(t, err, durableenv.FileErrorNotSupported, "")
}

// Pi: packages/durable/test/env-node.test.ts:437-466, packages/durable/src/env/node.ts:1154-1182. A successful sync observes cancellation; a failed sync reports its own error first.
func TestFilesystemFlushDirHandleAndCancellation(t *testing.T) {
	env, root := newTestEnv(t)
	var fs durableenv.ExecutionEnv = env
	mustDo(t, fs.CreateDir(background, "dir", nil))
	mustDo(t, fs.WriteFile(background, "dir/file.txt", "durable"))
	dir := filepath.Join(root, "dir")
	for _, tc := range []struct {
		name, path string
		cancel     bool
		failure    error
		code       durableenv.FileErrorCode
		message    string
	}{
		{name: "relative", path: "dir"},
		{name: "absolute", path: dir},
		{name: "parent", path: "dir/../dir"},
		{name: "abort during sync", path: "dir", cancel: true, code: durableenv.FileErrorAborted, message: "aborted"},
		{name: "permission denied", path: "dir", failure: syscall.EACCES, code: durableenv.FileErrorPermissionDenied, message: "EACCES: permission denied, fsync"},
		{name: "failed sync", path: "dir", failure: syscall.EIO, code: durableenv.FileErrorUnknown, message: "EIO: i/o error, fsync"},
		{name: "failed sync wins over cancellation", path: "dir", cancel: true, failure: syscall.EIO, code: durableenv.FileErrorUnknown, message: "EIO: i/o error, fsync"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := cancellable()
			defer cancel()
			want := must(os.Stat(dir))
			var synced *os.File
			stubSyncFile(t, func(original func(*os.File) error, file *os.File) error {
				if synced != nil || !os.SameFile(must(file.Stat()), want) {
					t.Fatalf("expected one sync on directory %q; got %q", dir, file.Name())
				}
				synced = file
				if tc.cancel {
					cancel()
				}
				if tc.failure != nil {
					return tc.failure
				}
				return original(file)
			})
			err := fs.FlushDir(ctx, tc.path)
			if tc.code == "" {
				mustDo(t, err)
			} else if got := fileError(t, err); got.Code != tc.code || got.Path != dir || got.Message != tc.message {
				t.Fatalf("FlushDir = %+v, want %s at %s: %s", got, tc.code, dir, tc.message)
			}
			if synced == nil {
				t.Fatal("the directory was never synced")
			}
			assertHandleClosed(t, synced)
		})
	}
	stubSyncFile(t, func(_ func(*os.File) error, file *os.File) error {
		t.Fatalf("unexpected sync of %q", file.Name())
		return nil
	})
	for _, input := range []string{"dir", "dir/file.txt", "missing"} {
		expectFileError(t, fs.FlushDir(abortedContext(), input), durableenv.FileErrorAborted, filepath.Join(root, input))
	}
	err := fs.FlushDir(background, "dir/file.txt")
	expectFileError(t, err, durableenv.FileErrorNotDirectory, filepath.Join(dir, "file.txt"))
	if runtime.GOOS == "windows" && fileError(t, err).Message != "Not a directory" {
		t.Fatalf("wrong Windows directory error: %v", err)
	}
	expectFileError(t, fs.FlushDir(background, "missing"), durableenv.FileErrorNotFound, filepath.Join(root, "missing"))
	if got := must(fs.ReadTextFile(background, "dir/file.txt")); got != "durable" || must(fs.Exists(background, "missing")) {
		t.Fatalf("flush changed the directory contents: %q", got)
	}
}
