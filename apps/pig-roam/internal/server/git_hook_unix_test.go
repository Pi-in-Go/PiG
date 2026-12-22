// SPDX-License-Identifier: MIT
//go:build !windows

package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The commit is made: a hook that leaves a process holding git's output must not turn it into a failure.
func TestCommitSucceedsWhenAHookStaysInTheBackground(t *testing.T) {
	root := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		out, err := runGitCmd(t.Context(), root, append([]string{"-c", "user.name=T", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return out
	}
	git("init", "-b", "main")
	hooks := filepath.Join(root, ".git", "hooks")
	if err := os.MkdirAll(hooks, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hooks, "post-commit"), []byte("#!/bin/sh\nsleep 20 &\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	git("-c", "core.hooksPath="+hooks, "commit", "--allow-empty", "-m", "made")
	if log := git("log", "--format=%s"); strings.TrimSpace(log) != "made" {
		t.Fatalf("log = %q", log)
	}
}
