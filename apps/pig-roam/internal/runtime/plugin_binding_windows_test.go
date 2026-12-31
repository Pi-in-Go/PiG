//go:build windows

package runtime

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Non-link NTFS reparse points (such as cloud-files placeholders) are not
// exercised here because Windows does not provide a supported standard
// user-space fixture without fabricating arbitrary custom reparse tags.

func assertFileContent(t *testing.T, path string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %q: %v", path, err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("content of %q = %q, want %q", path, got, want)
	}
}

func TestWindowsPluginMirror_BindingLinkClassification(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	emptyDir := filepath.Join(root, "empty-dir")
	nonEmptyDir := filepath.Join(root, "non-empty-dir")
	regularFile := filepath.Join(nonEmptyDir, "plugin.json")
	missingPath := filepath.Join(root, "does-not-exist")
	linkTarget := filepath.Join(root, "link-target")
	linkPath := filepath.Join(root, "legacy-link")

	for _, dir := range []string{emptyDir, nonEmptyDir, linkTarget} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir %q: %v", dir, err)
		}
	}
	if err := os.WriteFile(regularFile, []byte(`{"name":"regular"}`), 0o644); err != nil {
		t.Fatalf("write regular file: %v", err)
	}
	if err := seedLegacyPluginsLinkForTest(linkPath, linkTarget); err != nil {
		t.Fatalf("seedLegacyPluginsLinkForTest: %v", err)
	}
	t.Cleanup(func() { _ = os.Remove(linkPath) })

	for _, tc := range []struct {
		name string
		path string
		want bool
	}{
		{name: "empty regular directory", path: emptyDir, want: false},
		{name: "non-empty regular directory", path: nonEmptyDir, want: false},
		{name: "regular file", path: regularFile, want: false},
		{name: "missing path", path: missingPath, want: false},
		{name: "legacy directory link", path: linkPath, want: true},
	} {
		info, err := os.Lstat(tc.path)
		if tc.path != missingPath && err != nil {
			t.Fatalf("Lstat(%s): %v", tc.name, err)
		}
		if got := isPluginsBindingLink(tc.path, info); got != tc.want {
			t.Errorf("isPluginsBindingLink(%s, info) = %v, want %v", tc.name, got, tc.want)
		}
		if got := isPluginsBindingLink(tc.path, nil); got != tc.want {
			t.Errorf("isPluginsBindingLink(%s, nil) = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestWindowsPluginMirror_SyncLifecycle(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	userPluginsDir := filepath.Join(root, "plugins")
	chordDir := filepath.Join(root, "chord")
	chordPluginsPath := filepath.Join(chordDir, "plugins")

	// Initial mirror: plugins, nested files/directories, and a top-level plain file.
	writePlugin(t, userPluginsDir, "alpha", "export const v = 1;\n")
	writePlugin(t, userPluginsDir, "beta", "export const v = 2;\n")

	alphaNested := filepath.Join(userPluginsDir, "alpha", "src", "util.ts")
	if err := os.MkdirAll(filepath.Dir(alphaNested), 0o755); err != nil {
		t.Fatalf("mkdir alpha/src: %v", err)
	}
	if err := os.WriteFile(alphaNested, []byte("export const util = 'v1';\n"), 0o644); err != nil {
		t.Fatalf("write alpha/src/util.ts: %v", err)
	}
	alphaAssets := filepath.Join(userPluginsDir, "alpha", "assets")
	if err := os.MkdirAll(alphaAssets, 0o755); err != nil {
		t.Fatalf("mkdir alpha/assets: %v", err)
	}
	binPayload := []byte{0x00, 0x01, 0x7f, 0x80, 0xff, 0x10}
	if err := os.WriteFile(filepath.Join(alphaAssets, "icon.bin"), binPayload, 0o644); err != nil {
		t.Fatalf("write alpha/assets/icon.bin: %v", err)
	}
	registryNote := filepath.Join(userPluginsDir, "registry.txt")
	if err := os.WriteFile(registryNote, []byte("registry-v1"), 0o644); err != nil {
		t.Fatalf("write registry.txt: %v", err)
	}

	if err := ensureUserPluginsBinding(chordPluginsPath, userPluginsDir); err != nil {
		t.Fatalf("initial ensureUserPluginsBinding: %v", err)
	}

	mirrorInfo, err := os.Lstat(chordPluginsPath)
	if err != nil {
		t.Fatalf("lstat mirror root: %v", err)
	}
	if !mirrorInfo.IsDir() || isPluginsBindingLink(chordPluginsPath, mirrorInfo) {
		t.Fatalf("mirror root %q should be a real directory, mode=%v", chordPluginsPath, mirrorInfo.Mode())
	}

	assertFileContent(t, filepath.Join(chordPluginsPath, "alpha", "server.ts"), []byte("export const v = 1;\n"))
	assertFileContent(t, filepath.Join(chordPluginsPath, "alpha", "src", "util.ts"), []byte("export const util = 'v1';\n"))
	assertFileContent(t, filepath.Join(chordPluginsPath, "alpha", "assets", "icon.bin"), binPayload)
	assertFileContent(t, filepath.Join(chordPluginsPath, "beta", "server.ts"), []byte("export const v = 2;\n"))
	assertFileContent(t, filepath.Join(chordPluginsPath, "registry.txt"), []byte("registry-v1"))

	// Modified contents (size change and same-size mtime change) and file<->directory transitions.
	if err := os.WriteFile(filepath.Join(userPluginsDir, "alpha", "server.ts"), []byte("export const v = 100;\n"), 0o644); err != nil {
		t.Fatalf("modify alpha/server.ts: %v", err)
	}
	updatedUtil := []byte("export const util = 'v2';\n")
	if err := os.WriteFile(alphaNested, updatedUtil, 0o644); err != nil {
		t.Fatalf("modify alpha/src/util.ts: %v", err)
	}
	futureTime := time.Now().Add(5 * time.Second).Truncate(time.Second)
	if err := os.Chtimes(alphaNested, futureTime, futureTime); err != nil {
		t.Fatalf("chtimes alpha/src/util.ts: %v", err)
	}
	if err := os.Remove(registryNote); err != nil {
		t.Fatalf("remove registry.txt before dir transition: %v", err)
	}
	if err := os.MkdirAll(registryNote, 0o755); err != nil {
		t.Fatalf("mkdir registry.txt dir transition: %v", err)
	}
	if err := os.WriteFile(filepath.Join(registryNote, "inside.txt"), []byte("now-a-dir"), 0o644); err != nil {
		t.Fatalf("write inside transitioned dir: %v", err)
	}
	if err := os.RemoveAll(alphaAssets); err != nil {
		t.Fatalf("remove alpha/assets before file transition: %v", err)
	}
	if err := os.WriteFile(alphaAssets, []byte("now-a-file"), 0o644); err != nil {
		t.Fatalf("write alpha/assets file transition: %v", err)
	}
	writePlugin(t, userPluginsDir, "gamma", "export const v = 3;\n")

	if err := ensureUserPluginsBinding(chordPluginsPath, userPluginsDir); err != nil {
		t.Fatalf("modified ensureUserPluginsBinding: %v", err)
	}

	assertFileContent(t, filepath.Join(chordPluginsPath, "alpha", "server.ts"), []byte("export const v = 100;\n"))
	assertFileContent(t, filepath.Join(chordPluginsPath, "alpha", "src", "util.ts"), updatedUtil)
	assertFileContent(t, filepath.Join(chordPluginsPath, "registry.txt", "inside.txt"), []byte("now-a-dir"))
	assertFileContent(t, filepath.Join(chordPluginsPath, "alpha", "assets"), []byte("now-a-file"))
	assertFileContent(t, filepath.Join(chordPluginsPath, "gamma", "server.ts"), []byte("export const v = 3;\n"))

	// bindRunningPlugins excludes leftOut plugins from mirror without removing source.
	if err := bindRunningPlugins(chordPluginsPath, chordDir, userPluginsDir, map[string]string{"@t/beta": "exited"}); err != nil {
		t.Fatalf("bindRunningPlugins(leftOut=@t/beta): %v", err)
	}
	if _, err := os.Lstat(filepath.Join(chordPluginsPath, "beta")); !os.IsNotExist(err) {
		t.Fatalf("expected left-out plugin beta to be pruned from mirror, lstat err=%v", err)
	}
	assertFileContent(t, filepath.Join(userPluginsDir, "beta", "server.ts"), []byte("export const v = 2;\n"))

	if err := bindRunningPlugins(chordPluginsPath, chordDir, userPluginsDir, nil); err != nil {
		t.Fatalf("bindRunningPlugins(leftOut=nil): %v", err)
	}
	assertFileContent(t, filepath.Join(chordPluginsPath, "beta", "server.ts"), []byte("export const v = 2;\n"))

	// Prune removed source entries (top-level and nested) as well as stale mirror-only entries.
	if err := os.RemoveAll(filepath.Join(userPluginsDir, "gamma")); err != nil {
		t.Fatalf("remove gamma source: %v", err)
	}
	if err := os.Remove(alphaNested); err != nil {
		t.Fatalf("remove alpha/src/util.ts source: %v", err)
	}
	staleFile := filepath.Join(chordPluginsPath, "stale.txt")
	staleDir := filepath.Join(chordPluginsPath, "stale-plugin")
	if err := os.WriteFile(staleFile, []byte("stale"), 0o644); err != nil {
		t.Fatalf("write stale mirror file: %v", err)
	}
	if err := os.MkdirAll(staleDir, 0o755); err != nil {
		t.Fatalf("mkdir stale mirror dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(staleDir, "old.txt"), []byte("old"), 0o644); err != nil {
		t.Fatalf("write stale mirror dir file: %v", err)
	}

	if err := ensureUserPluginsBinding(chordPluginsPath, userPluginsDir); err != nil {
		t.Fatalf("prune ensureUserPluginsBinding: %v", err)
	}

	for _, gone := range []string{
		filepath.Join(chordPluginsPath, "gamma"),
		filepath.Join(chordPluginsPath, "alpha", "src", "util.ts"),
		staleFile,
		staleDir,
	} {
		if _, err := os.Lstat(gone); !os.IsNotExist(err) {
			t.Fatalf("expected %q to be pruned from mirror, lstat err=%v", gone, err)
		}
	}
	assertFileContent(t, filepath.Join(userPluginsDir, "alpha", "server.ts"), []byte("export const v = 100;\n"))
	assertFileContent(t, filepath.Join(userPluginsDir, "beta", "server.ts"), []byte("export const v = 2;\n"))
}

func TestWindowsPluginMirror_LegacyJunctionPreservesExternalSource(t *testing.T) {
	t.Parallel()

	t.Run("replaces legacy link to external directory without touching target", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		legacyTarget := filepath.Join(root, "legacy-target")
		userPluginsDir := filepath.Join(root, "plugins")
		chordDir := filepath.Join(root, "chord")
		chordPluginsPath := filepath.Join(chordDir, "plugins")

		for _, dir := range []string{legacyTarget, chordDir} {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatalf("mkdir %q: %v", dir, err)
			}
		}
		sentinel := filepath.Join(legacyTarget, "keep-me.txt")
		if err := os.WriteFile(sentinel, []byte("legacy-source-intact"), 0o644); err != nil {
			t.Fatalf("write legacy sentinel: %v", err)
		}
		writePlugin(t, userPluginsDir, "desk", "export default 1;\n")

		if err := seedLegacyPluginsLinkForTest(chordPluginsPath, legacyTarget); err != nil {
			t.Fatalf("seedLegacyPluginsLinkForTest: %v", err)
		}
		t.Cleanup(func() { _ = os.Remove(chordPluginsPath) })

		if err := ensureUserPluginsBinding(chordPluginsPath, userPluginsDir); err != nil {
			t.Fatalf("ensureUserPluginsBinding over legacy link: %v", err)
		}

		afterInfo, err := os.Lstat(chordPluginsPath)
		if err != nil {
			t.Fatalf("lstat mirror after upgrade: %v", err)
		}
		if isPluginsBindingLink(chordPluginsPath, afterInfo) || !afterInfo.IsDir() {
			t.Fatalf("expected real directory after replacing legacy link, mode=%v", afterInfo.Mode())
		}
		assertFileContent(t, filepath.Join(chordPluginsPath, "desk", "server.ts"), []byte("export default 1;\n"))
		assertFileContent(t, sentinel, []byte("legacy-source-intact"))
		assertFileContent(t, filepath.Join(userPluginsDir, "desk", "server.ts"), []byte("export default 1;\n"))
	})

	t.Run("replaces legacy link pointing directly at userPluginsDir without removing source", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		userPluginsDir := filepath.Join(root, "plugins")
		chordDir := filepath.Join(root, "chord")
		chordPluginsPath := filepath.Join(chordDir, "plugins")

		if err := os.MkdirAll(chordDir, 0o755); err != nil {
			t.Fatalf("mkdir chordDir: %v", err)
		}
		writePlugin(t, userPluginsDir, "weather", "export const ok = true;\n")

		if err := seedLegacyPluginsLinkForTest(chordPluginsPath, userPluginsDir); err != nil {
			t.Fatalf("seedLegacyPluginsLinkForTest: %v", err)
		}
		t.Cleanup(func() { _ = os.Remove(chordPluginsPath) })

		if err := ensureUserPluginsBinding(chordPluginsPath, userPluginsDir); err != nil {
			t.Fatalf("ensureUserPluginsBinding over legacy link to source: %v", err)
		}

		afterInfo, err := os.Lstat(chordPluginsPath)
		if err != nil {
			t.Fatalf("lstat mirror after link replacement: %v", err)
		}
		if isPluginsBindingLink(chordPluginsPath, afterInfo) || !afterInfo.IsDir() {
			t.Fatalf("expected real directory after replacing legacy link, mode=%v", afterInfo.Mode())
		}
		assertFileContent(t, filepath.Join(chordPluginsPath, "weather", "server.ts"), []byte("export const ok = true;\n"))
		assertFileContent(t, filepath.Join(userPluginsDir, "weather", "server.ts"), []byte("export const ok = true;\n"))
	})

	t.Run("pruning or skipping nested links never removes external targets", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		userPluginsDir := filepath.Join(root, "plugins")
		chordPluginsPath := filepath.Join(root, "chord", "plugins")
		externalMirrorTarget := filepath.Join(root, "external-mirror-target")
		externalSourceTarget := filepath.Join(root, "external-source-target")

		for _, dir := range []string{externalMirrorTarget, externalSourceTarget, chordPluginsPath} {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatalf("mkdir %q: %v", dir, err)
			}
		}
		mirrorSentinel := filepath.Join(externalMirrorTarget, "do-not-delete.txt")
		sourceSentinel := filepath.Join(externalSourceTarget, "source-do-not-delete.txt")
		if err := os.WriteFile(mirrorSentinel, []byte("mirror-target-safe"), 0o644); err != nil {
			t.Fatalf("write mirror sentinel: %v", err)
		}
		if err := os.WriteFile(sourceSentinel, []byte("source-target-safe"), 0o644); err != nil {
			t.Fatalf("write source sentinel: %v", err)
		}
		writePlugin(t, userPluginsDir, "core", "export const core = 1;\n")

		staleMirrorLink := filepath.Join(chordPluginsPath, "stale-link")
		if err := seedLegacyPluginsLinkForTest(staleMirrorLink, externalMirrorTarget); err != nil {
			t.Fatalf("seed stale mirror link: %v", err)
		}
		t.Cleanup(func() { _ = os.Remove(staleMirrorLink) })

		sourceLink := filepath.Join(userPluginsDir, "linked-plugin")
		if err := seedLegacyPluginsLinkForTest(sourceLink, externalSourceTarget); err != nil {
			t.Fatalf("seed source link: %v", err)
		}
		t.Cleanup(func() { _ = os.Remove(sourceLink) })

		if err := ensureUserPluginsBinding(chordPluginsPath, userPluginsDir); err != nil {
			t.Fatalf("ensureUserPluginsBinding with nested links: %v", err)
		}

		if _, err := os.Lstat(staleMirrorLink); !os.IsNotExist(err) {
			t.Fatalf("expected stale link in mirror to be pruned, lstat err=%v", err)
		}
		if _, err := os.Lstat(filepath.Join(chordPluginsPath, "linked-plugin")); !os.IsNotExist(err) {
			t.Fatalf("expected source link not to be mirrored, lstat err=%v", err)
		}
		assertFileContent(t, mirrorSentinel, []byte("mirror-target-safe"))
		assertFileContent(t, sourceSentinel, []byte("source-target-safe"))
		assertFileContent(t, filepath.Join(chordPluginsPath, "core", "server.ts"), []byte("export const core = 1;\n"))
	})
}
