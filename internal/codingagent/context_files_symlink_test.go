package codingagent

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/Pi-in-Go/PiG/internal/testenv"
)

// Ports packages/coding-agent/test/resource-loader.test.ts "should load the worktree's context once when it symlinks to the main repo's file" and "should skip the main repo's duplicate when the main repo's file is a symlink" (pi issue 10681, 42a3497d): the shadowed main-repo file is compared by the directory's real path plus the file name, so a symlinked AGENTS.md is not mistaken for the shadowed file.
func TestLoadProjectContextFilesNestedWorktreeSymlinkedContext(t *testing.T) {
	setup := func(t *testing.T) (outer, mainDir, worktree, leaf string) {
		t.Helper()
		outer = t.TempDir()
		mainDir = filepath.Join(outer, "main")
		worktree = filepath.Join(mainDir, "worktrees", "feat")
		leaf = filepath.Join(worktree, "src")
		gitDir := filepath.Join(mainDir, ".git", "worktrees", "feat")
		for _, dir := range []string{leaf, gitDir} {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		writeContextFile(t, filepath.Join(mainDir, ".git", "HEAD"), "ref: refs/heads/main\n")
		writeContextFile(t, filepath.Join(gitDir, "HEAD"), "ref: refs/heads/feat\n")
		writeContextFile(t, filepath.Join(gitDir, "commondir"), "../..")
		writeContextFile(t, filepath.Join(worktree, ".git"), "gitdir: "+gitDir+"\n")
		return outer, mainDir, worktree, leaf
	}
	paths := func(files []ContextFile) []string {
		out := []string{}
		for _, file := range files {
			out = append(out, file.Path)
		}
		return out
	}
	t.Run("worktree file symlinks to the main repo's file", func(t *testing.T) {
		_, mainDir, worktree, leaf := setup(t)
		writeContextFile(t, filepath.Join(mainDir, "AGENTS.md"), "main repo instructions")
		testenv.Symlink(t, filepath.Join(mainDir, "AGENTS.md"), filepath.Join(worktree, "AGENTS.md"))
		got := paths(LoadProjectContextFiles(leaf, ""))
		if want := []string{filepath.Join(worktree, "AGENTS.md")}; !reflect.DeepEqual(got, want) {
			t.Fatalf("paths = %v, want %v", got, want)
		}
	})
	t.Run("main repo's file is a symlink", func(t *testing.T) {
		outer, mainDir, worktree, leaf := setup(t)
		shared := filepath.Join(outer, "shared-agents.md")
		writeContextFile(t, shared, "shared instructions")
		for _, dir := range []string{mainDir, worktree} {
			testenv.Symlink(t, shared, filepath.Join(dir, "AGENTS.md"))
		}
		got := paths(LoadProjectContextFiles(leaf, ""))
		if want := []string{filepath.Join(worktree, "AGENTS.md")}; !reflect.DeepEqual(got, want) {
			t.Fatalf("paths = %v, want %v", got, want)
		}
	})
}

// .upstream/main ef78485a9 packages/coding-agent/test/resource-loader.test.ts (#13027)
func TestLoadProjectContextFilesSameFileThroughDifferentPaths(t *testing.T) {
	paths := func(files []ContextFile) []string {
		out := make([]string, len(files))
		for i, file := range files {
			out[i] = file.Path
		}
		return out
	}
	// https://github.com/earendil-works/pi/issues/12534
	t.Run("loads the global context once when the agent dir is a symlink to an ancestor", func(t *testing.T) {
		tempDir := t.TempDir()
		sharedDir := filepath.Join(tempDir, "shared")
		projectDir := filepath.Join(sharedDir, "project")
		linkedAgentDir := filepath.Join(tempDir, "linked-agent")
		if err := os.MkdirAll(projectDir, 0o755); err != nil {
			t.Fatal(err)
		}
		writeContextFile(t, filepath.Join(sharedDir, "AGENTS.md"), "shared instructions")
		testenv.RequireDirectoryLink(t, sharedDir, linkedAgentDir)

		files := LoadProjectContextFiles(projectDir, linkedAgentDir)
		if got, want := paths(files), []string{filepath.Join(linkedAgentDir, "AGENTS.md")}; !reflect.DeepEqual(got, want) {
			t.Fatalf("paths = %v, want %v", got, want)
		}
	})
	// https://github.com/earendil-works/pi/issues/8116
	t.Run("loads an ancestor context once when it symlinks to the global file", func(t *testing.T) {
		tempDir := t.TempDir()
		agentDir := filepath.Join(tempDir, "agent")
		cwd := filepath.Join(tempDir, "project")
		for _, dir := range []string{agentDir, cwd} {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		writeContextFile(t, filepath.Join(agentDir, "AGENTS.md"), "global instructions")
		testenv.Symlink(t, filepath.Join(agentDir, "AGENTS.md"), filepath.Join(cwd, "AGENTS.md"))

		files := LoadProjectContextFiles(cwd, agentDir)
		if got, want := paths(files), []string{filepath.Join(agentDir, "AGENTS.md")}; !reflect.DeepEqual(got, want) {
			t.Fatalf("paths = %v, want %v", got, want)
		}
	})
	t.Run("keeps distinct files with identical content", func(t *testing.T) {
		tempDir := t.TempDir()
		agentDir := filepath.Join(tempDir, "agent")
		cwd := filepath.Join(tempDir, "project")
		for _, dir := range []string{agentDir, cwd} {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		writeContextFile(t, filepath.Join(agentDir, "AGENTS.md"), "same instructions")
		writeContextFile(t, filepath.Join(cwd, "AGENTS.md"), "same instructions")

		files := LoadProjectContextFiles(cwd, agentDir)
		if got, want := paths(files), []string{filepath.Join(agentDir, "AGENTS.md"), filepath.Join(cwd, "AGENTS.md")}; !reflect.DeepEqual(got, want) {
			t.Fatalf("paths = %v, want %v", got, want)
		}
	})
}
