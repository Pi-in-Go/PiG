package files

import (
	"os"
	"path/filepath"
	goruntime "runtime"
	"testing"
)

func TestCleanRelWorkspacePathSecurity(t *testing.T) {
	bad := []string{
		"",
		"   ",
		"a\x00b.txt",
		"/etc/passwd",
		`\windows\system32`,
		`C:\secret.txt`,
		`C:/secret.txt`,
		".",
		"..",
		"../outside.txt",
		"sub/../../outside.txt",
		".git/config",
		"sub/.GIT/HEAD",
		".git",
	}
	for _, raw := range bad {
		if got, err := CleanRelWorkspacePath(raw); err == nil {
			t.Fatalf("CleanRelWorkspacePath(%q) succeeded with %q, want error", raw, got)
		}
	}

	good := map[string]string{
		"README.md":         "README.md",
		"./src/app.ts":      "src/app.ts",
		"src\\nested\\a.go": "src/nested/a.go",
		"dir/../keep.txt":   "keep.txt",
	}
	for raw, want := range good {
		got, err := CleanRelWorkspacePath(raw)
		if err != nil {
			t.Fatalf("CleanRelWorkspacePath(%q) failed: %v", raw, err)
		}
		if got != want {
			t.Fatalf("CleanRelWorkspacePath(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestResolveContainedPathSymlinkAndTraversal(t *testing.T) {
	workDir := t.TempDir()
	outsideDir := t.TempDir()

	if err := os.MkdirAll(filepath.Join(workDir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(workDir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, ".git", "config"), []byte("[core]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "sub", "ok.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	outsideFile := filepath.Join(outsideDir, "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Valid path inside workspace.
	root, rel, evalFull, err := ResolveContainedPath(workDir, "sub/ok.txt")
	if err != nil {
		t.Fatalf("valid path failed: %v", err)
	}
	if rel != "sub/ok.txt" || !PathWithinDir(evalFull, root) {
		t.Fatalf("unexpected resolved path: root=%q rel=%q full=%q", root, rel, evalFull)
	}

	// Traversal, null byte, and .git rejections.
	for _, p := range []string{"../secret.txt", "sub/../../secret.txt", "sub/\x00ok.txt", ".git/config"} {
		if _, _, _, err := ResolveContainedPath(workDir, p); err == nil {
			t.Fatalf("expected %q to be rejected", p)
		}
	}

	// Non-existent allowed only when AllowNonExistent is set.
	if _, _, _, err := ResolveContainedPath(workDir, "sub/new.txt"); err == nil {
		t.Fatalf("expected missing file to fail by default")
	}
	if _, rel, _, err := ResolveContainedPath(workDir, "sub/new.txt", ContainOptions{AllowNonExistent: true}); err != nil || rel != "sub/new.txt" {
		t.Fatalf("AllowNonExistent failed: rel=%q err=%v", rel, err)
	}

	if goruntime.GOOS != "windows" {
		// Symlink escaping workspace root (file and dir).
		if err := os.Symlink(outsideFile, filepath.Join(workDir, "escape.txt")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outsideDir, filepath.Join(workDir, "escapedir")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(workDir, ".git"), filepath.Join(workDir, "gitlink")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(workDir, "sub", "ok.txt"), filepath.Join(workDir, "inside-link.txt")); err != nil {
			t.Fatal(err)
		}

		for _, p := range []string{"escape.txt", "escapedir/secret.txt", "gitlink/config"} {
			if _, _, _, err := ResolveContainedPath(workDir, p); err == nil {
				t.Fatalf("expected symlink escape %q to be rejected", p)
			}
		}
		// Upload destination through escaping directory symlink must also be rejected!
		if _, _, _, err := ResolveContainedPath(workDir, "escapedir/new.txt", ContainOptions{AllowNonExistent: true}); err == nil {
			t.Fatalf("expected AllowNonExistent through escaping dir symlink to be rejected")
		}
		// Internal symlink staying inside workspace is allowed.
		if _, _, _, err := ResolveContainedPath(workDir, "inside-link.txt"); err != nil {
			t.Fatalf("expected internal symlink to succeed: %v", err)
		}
	}
}
