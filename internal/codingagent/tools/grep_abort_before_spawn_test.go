package tools

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// packages/coding-agent/test/grep-abort-before-spawn.test.ts:21-37. TestMain records a real child start in the isolated working directory.
func TestGrepAbortBeforeRipgrepStarts(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	t.Setenv("PIG_TEST_REPORT_RG_START", "1")
	marker := filepath.Join(dir, "rg-started")
	params := json.RawMessage(`{"pattern":"a","path":"meeting\u3000notes"}`)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var checked []string
	tool := &GrepTool{CWD: dir, RgPath: self, Operations: &GrepOperations{IsDirectory: func(path string) (bool, error) {
		checked = append(checked, path)
		cancel()
		return false, &os.PathError{Op: "stat", Path: path, Err: os.ErrNotExist}
	}}}
	result, err := tool.Execute(ctx, "call-1", params, nil)
	if err != nil || !result.IsError || !result.Thrown || result.Text() != "Operation aborted" {
		t.Fatalf("lookup cancellation: %+v, %v", result, err)
	}
	if len(checked) != 1 || checked[0] != filepath.Join(dir, "meeting\u3000notes") {
		t.Fatalf("probed %q, want only the original spelling", checked)
	}
	if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected no child after cancellation, marker stat: %v", err)
	}
	tool.Operations.IsDirectory = func(string) (bool, error) { return false, nil }
	result, err = tool.Execute(t.Context(), "call-2", params, nil)
	if err != nil || result.IsError || result.Text() != "No matches found" {
		t.Fatalf("non-cancelled search: %+v, %v", result, err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("non-cancelled search did not start the child: %v", err)
	}
}
