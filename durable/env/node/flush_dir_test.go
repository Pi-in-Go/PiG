package node

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	durableenv "github.com/Pi-in-Go/PiG/durable/env"
)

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
