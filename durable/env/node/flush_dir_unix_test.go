//go:build unix

package node

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	durableenv "github.com/Pi-in-Go/PiG/durable/env"
)

// Pi: packages/durable/test/env-node.test.ts:468-477. Without O_DIRECTORY, opening the FIFO would wait for a writer.
func TestFilesystemFlushDirRefusesFIFOWithoutBlocking(t *testing.T) {
	env, root := newTestEnv(t)
	var execEnv durableenv.ExecutionEnv = env
	var fs durableenv.FileSystem = env

	fifoPath := filepath.Join(root, "pipe")
	mustDo(t, syscall.Mkfifo(fifoPath, 0o600))
	fifoLinkPath := filepath.Join(root, "pipe-link")
	mustDo(t, os.Symlink("pipe", fifoLinkPath))

	var syncCalls atomic.Int32
	stubSyncFile(t, func(orig func(*os.File) error, file *os.File) error {
		syncCalls.Add(1)
		return orig(file)
	})

	cases := []struct {
		name     string
		input    string
		resolved string
		call     func(context.Context, string) error
	}{
		{name: "direct FIFO via ExecutionEnv", input: "pipe", resolved: fifoPath, call: execEnv.FlushDir},
		{name: "symlink to FIFO via FileSystem", input: "pipe-link", resolved: fifoLinkPath, call: fs.FlushDir},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			done := make(chan error, 1)
			go func() {
				done <- tc.call(background, tc.input)
			}()

			timer := time.NewTimer(3 * time.Second)
			defer timer.Stop()

			select {
			case err := <-done:
				expectFileError(t, err, durableenv.FileErrorNotDirectory, tc.resolved)
			case <-timer.C:
				// Unblock a regression that opened the FIFO without O_DIRECTORY so the goroutine exits cleanly.
				if peer, openErr := os.OpenFile(fifoPath, os.O_RDWR|syscall.O_NONBLOCK, 0); openErr == nil {
					_ = peer.Close()
				}
				drain := time.NewTimer(2 * time.Second)
				defer drain.Stop()
				select {
				case <-done:
				case <-drain.C:
				}
				t.Fatalf("FlushDir(%q) blocked on FIFO instead of failing immediately with not_directory", tc.input)
			}
		})
	}

	if got := syncCalls.Load(); got != 0 {
		t.Fatalf("syncFile called %d times for FIFO paths, want 0", got)
	}
}

// Pi: packages/durable/src/env/node.ts:1170-1181 (O_RDONLY | O_DIRECTORY follows a symlink to a directory,
// refuses a symlink to a regular file with not_directory, and refuses a dangling symlink with not_found).
func TestFilesystemFlushDirSymlinkTargetsUnix(t *testing.T) {
	env, root := newTestEnv(t)
	var execEnv durableenv.ExecutionEnv = env
	var fs durableenv.FileSystem = env

	mustDo(t, execEnv.CreateDir(background, "target-dir", nil))
	mustDo(t, execEnv.WriteFile(background, "target-file", "durable"))
	mustDo(t, os.Symlink("target-dir", filepath.Join(root, "dir-link")))
	mustDo(t, os.Symlink("target-file", filepath.Join(root, "file-link")))
	mustDo(t, os.Symlink("no-such-target", filepath.Join(root, "dangling-link")))

	targetDirInfo, err := os.Stat(filepath.Join(root, "target-dir"))
	if err != nil {
		t.Fatalf("stat target-dir: %v", err)
	}

	var synced []*os.File
	var syncedInfos []os.FileInfo
	stubSyncFile(t, func(orig func(*os.File) error, file *os.File) error {
		info, statErr := file.Stat()
		if statErr != nil {
			t.Errorf("Stat() on directory handle during sync: %v", statErr)
		}
		synced = append(synced, file)
		syncedInfos = append(syncedInfos, info)
		return orig(file)
	})

	mustDo(t, execEnv.FlushDir(background, "dir-link"))
	if len(synced) != 1 {
		t.Fatalf("syncFile called %d times for dir-link, want 1", len(synced))
	}
	if syncedInfos[0] == nil || !syncedInfos[0].IsDir() || !os.SameFile(syncedInfos[0], targetDirInfo) {
		t.Fatalf("synced handle = %v, want target-dir", syncedInfos[0])
	}
	assertHandleClosed(t, synced[0])

	expectFileError(t, fs.FlushDir(background, "file-link"), durableenv.FileErrorNotDirectory, filepath.Join(root, "file-link"))
	expectFileError(t, execEnv.FlushDir(background, "dangling-link"), durableenv.FileErrorNotFound, filepath.Join(root, "dangling-link"))
	if len(synced) != 1 {
		t.Fatalf("syncFile called %d times after refused symlinks, want 1", len(synced))
	}
}
