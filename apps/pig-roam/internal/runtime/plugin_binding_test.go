package runtime

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestEnsureUserPluginsBinding(t *testing.T) {
	t.Parallel()

	t.Run("creates binding and exposes user plugins", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		userPluginsDir := filepath.Join(root, "plugins")
		chordDir := filepath.Join(root, "chord")
		chordPluginsPath := filepath.Join(chordDir, "plugins")

		pluginDir := filepath.Join(userPluginsDir, "project-desk")
		if err := os.MkdirAll(pluginDir, 0o755); err != nil {
			t.Fatalf("mkdir plugin dir: %v", err)
		}
		if err := os.MkdirAll(chordDir, 0o755); err != nil {
			t.Fatalf("mkdir chord dir: %v", err)
		}
		manifest := `{"name":"project-desk","version":"1.0.0"}`
		if err := os.WriteFile(filepath.Join(pluginDir, "package.json"), []byte(manifest), 0o644); err != nil {
			t.Fatalf("write manifest: %v", err)
		}

		if err := ensureUserPluginsBinding(chordPluginsPath, userPluginsDir); err != nil {
			t.Fatalf("ensureUserPluginsBinding: %v", err)
		}

		info, err := os.Lstat(chordPluginsPath)
		if err != nil {
			t.Fatalf("lstat chordPluginsPath: %v", err)
		}
		if runtime.GOOS == "windows" {
			if isPluginsBindingLink(chordPluginsPath, info) {
				t.Fatalf("expected %s to be a real directory on Windows, mode=%v", chordPluginsPath, info.Mode())
			}
			if !info.IsDir() {
				t.Fatalf("expected %s to be a directory on Windows, mode=%v", chordPluginsPath, info.Mode())
			}
		} else {
			if !isPluginsBindingLink(chordPluginsPath, info) {
				t.Fatalf("expected %s to be a binding link, mode=%v", chordPluginsPath, info.Mode())
			}
		}
		got, err := os.ReadFile(filepath.Join(chordPluginsPath, "project-desk", "package.json"))
		if err != nil {
			t.Fatalf("read plugin through binding: %v", err)
		}
		if string(got) != manifest {
			t.Fatalf("manifest through binding = %q, want %q", string(got), manifest)
		}

		// Idempotent re-run keeps plugins exposed.
		if err := ensureUserPluginsBinding(chordPluginsPath, userPluginsDir); err != nil {
			t.Fatalf("second ensureUserPluginsBinding: %v", err)
		}

		if runtime.GOOS == "windows" {
			// Removing the source plugin prunes the mirrored copy on next sync.
			if err := os.RemoveAll(pluginDir); err != nil {
				t.Fatalf("remove source plugin: %v", err)
			}
			if err := ensureUserPluginsBinding(chordPluginsPath, userPluginsDir); err != nil {
				t.Fatalf("prune ensureUserPluginsBinding: %v", err)
			}
			if _, err := os.Lstat(filepath.Join(chordPluginsPath, "project-desk")); !os.IsNotExist(err) {
				t.Fatalf("expected stale mirrored plugin to be removed, err=%v", err)
			}
		}
	})

	t.Run("replaces empty plain directory", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		userPluginsDir := filepath.Join(root, "plugins")
		chordDir := filepath.Join(root, "chord")
		chordPluginsPath := filepath.Join(chordDir, "plugins")

		if err := os.MkdirAll(filepath.Join(userPluginsDir, "project-desk"), 0o755); err != nil {
			t.Fatalf("mkdir user plugins: %v", err)
		}
		if err := os.WriteFile(filepath.Join(userPluginsDir, "project-desk", "package.json"), []byte(`{"name":"project-desk"}`), 0o644); err != nil {
			t.Fatalf("write manifest: %v", err)
		}
		if err := os.MkdirAll(chordPluginsPath, 0o700); err != nil {
			t.Fatalf("mkdir empty chordPluginsPath: %v", err)
		}

		if err := ensureUserPluginsBinding(chordPluginsPath, userPluginsDir); err != nil {
			t.Fatalf("ensureUserPluginsBinding: %v", err)
		}

		info, err := os.Lstat(chordPluginsPath)
		if err != nil {
			t.Fatalf("lstat chordPluginsPath: %v", err)
		}
		if runtime.GOOS == "windows" {
			if isPluginsBindingLink(chordPluginsPath, info) || !info.IsDir() {
				t.Fatalf("expected real directory on Windows, mode=%v", info.Mode())
			}
		} else if !isPluginsBindingLink(chordPluginsPath, info) {
			t.Fatalf("expected empty plain directory to be replaced with binding link, mode=%v", info.Mode())
		}
		if _, err := os.Stat(filepath.Join(chordPluginsPath, "project-desk", "package.json")); err != nil {
			t.Fatalf("expected user plugin to be discoverable after replacing empty dir: %v", err)
		}
	})

	t.Run("replaces stale binding link", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		oldDir := filepath.Join(root, "old-plugins")
		userPluginsDir := filepath.Join(root, "plugins")
		chordDir := filepath.Join(root, "chord")
		chordPluginsPath := filepath.Join(chordDir, "plugins")

		for _, d := range []string{oldDir, userPluginsDir, chordDir} {
			if err := os.MkdirAll(d, 0o755); err != nil {
				t.Fatalf("mkdir %s: %v", d, err)
			}
		}
		if err := os.WriteFile(filepath.Join(userPluginsDir, "demo.txt"), []byte("ok"), 0o644); err != nil {
			t.Fatalf("write user file: %v", err)
		}
		if err := seedLegacyPluginsLinkForTest(chordPluginsPath, oldDir); err != nil {
			t.Fatalf("seed stale binding: %v", err)
		}

		if err := ensureUserPluginsBinding(chordPluginsPath, userPluginsDir); err != nil {
			t.Fatalf("ensureUserPluginsBinding: %v", err)
		}
		info, err := os.Lstat(chordPluginsPath)
		if err != nil {
			t.Fatalf("lstat chordPluginsPath: %v", err)
		}
		if runtime.GOOS == "windows" {
			if isPluginsBindingLink(chordPluginsPath, info) {
				t.Fatalf("expected legacy link to be replaced with real directory on Windows")
			}
		} else if !isPluginsBindingLink(chordPluginsPath, info) {
			t.Fatalf("expected binding link on Unix")
		}
		if got, err := os.ReadFile(filepath.Join(chordPluginsPath, "demo.txt")); err != nil || string(got) != "ok" {
			t.Fatalf("expected user plugin content after replacing stale link, got=%q err=%v", got, err)
		}
	})

	if runtime.GOOS != "windows" {
		t.Run("preserves non-empty plain directory on Unix", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			userPluginsDir := filepath.Join(root, "plugins")
			chordPluginsPath := filepath.Join(root, "chord", "plugins")

			if err := os.MkdirAll(userPluginsDir, 0o755); err != nil {
				t.Fatalf("mkdir user plugins: %v", err)
			}
			if err := os.MkdirAll(chordPluginsPath, 0o755); err != nil {
				t.Fatalf("mkdir chord plugins: %v", err)
			}
			marker := filepath.Join(chordPluginsPath, "keep.txt")
			if err := os.WriteFile(marker, []byte("keep"), 0o644); err != nil {
				t.Fatalf("write marker: %v", err)
			}

			if err := ensureUserPluginsBinding(chordPluginsPath, userPluginsDir); err != nil {
				t.Fatalf("ensureUserPluginsBinding: %v", err)
			}
			info, err := os.Lstat(chordPluginsPath)
			if err != nil {
				t.Fatalf("lstat chordPluginsPath: %v", err)
			}
			if isPluginsBindingLink(chordPluginsPath, info) {
				t.Fatalf("expected non-empty plain directory to be preserved, got binding link")
			}
			if _, err := os.Stat(marker); err != nil {
				t.Fatalf("expected marker file to be preserved: %v", err)
			}
		})
	}
}
