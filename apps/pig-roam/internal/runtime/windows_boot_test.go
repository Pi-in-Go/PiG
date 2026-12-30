package runtime

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestRuntimeBootsChordWithUserPlugin(t *testing.T) {
	homeDir := t.TempDir()
	workDir := t.TempDir()
	const instanceName = "win-boot-test"

	dataDir, err := InstanceDir(instanceName, "", homeDir)
	if err != nil {
		t.Fatalf("InstanceDir: %v", err)
	}
	userPluginsDir := filepath.Join(dataDir, "plugins")
	chordDir := filepath.Join(dataDir, "chord")
	demoDir := filepath.Join(userPluginsDir, "demo-plugin")
	if err := os.MkdirAll(demoDir, 0o755); err != nil {
		t.Fatalf("mkdir demo plugin: %v", err)
	}
	if err := os.MkdirAll(chordDir, 0o755); err != nil {
		t.Fatalf("mkdir chord dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(demoDir, "package.json"), []byte(`{"name":"demo-plugin","version":"1.0.0"}`), 0o644); err != nil {
		t.Fatalf("write demo package.json: %v", err)
	}
	if err := os.WriteFile(filepath.Join(demoDir, "server.ts"), []byte("export default () => ({});\n"), 0o644); err != nil {
		t.Fatalf("write demo server.ts: %v", err)
	}

	// Simulate an upgrade from 0.2.3/0.2.4 where chord/plugins was a symlink/NTFS junction.
	chordPluginsPath := filepath.Join(chordDir, "plugins")
	if err := seedLegacyPluginsLinkForTest(chordPluginsPath, userPluginsDir); err != nil {
		t.Fatalf("seedLegacyPluginsLinkForTest: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	rt, err := Start(ctx, Options{
		Name:    instanceName,
		HomeDir: homeDir,
		CWD:     workDir,
	})
	if err != nil {
		t.Fatalf("runtime.Start: %v", err)
	}
	defer func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer closeCancel()
		if err := rt.Close(closeCtx); err != nil {
			t.Errorf("runtime.Close: %v", err)
		}
	}()

	st := rt.Status()
	if !st.ChordActive {
		t.Fatalf("expected ChordActive=true, err=%q", st.ChordError)
	}
	if st.ChordError != "" {
		t.Fatalf("expected empty ChordError, got %q", st.ChordError)
	}
	if st.OwnerLink == "" {
		t.Fatalf("expected non-empty OwnerLink")
	}

	if runtime.GOOS == "windows" {
		info, err := os.Lstat(chordPluginsPath)
		if err != nil {
			t.Fatalf("lstat chord/plugins: %v", err)
		}
		if isPluginsBindingLink(chordPluginsPath, info) {
			t.Fatalf("expected chord/plugins to be a real directory after Windows upgrade, mode=%v", info.Mode())
		}
		if _, err := os.Stat(filepath.Join(chordPluginsPath, "demo-plugin", "package.json")); err != nil {
			t.Fatalf("expected mirrored demo-plugin manifest: %v", err)
		}
	}
}
