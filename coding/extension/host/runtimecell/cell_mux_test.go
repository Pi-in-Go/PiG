package runtimecell

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// A new SDK on disk must not change the addresses passed to an old runner,
// nor can a second copy of the Rust SDK join the first copy's registry.
func TestRustCellMuxBuildEvidence(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	put := func(dir, file, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	publish := func(key, lock string) RustPackedCell {
		t.Helper()
		runner := packedRunnerName(runtime.GOOS, "rust")
		entry, err := PublishArtifact(t.Context(), filepath.Join(t.TempDir(), key), runner, key, "rust", func(dir string) (string, error) {
			put(dir, "Cargo.toml", renderRustCargoToml(nil, root, "runner"))
			put(dir, "Cargo.lock", lock)
			put(dir, runner, "compiled")
			return filepath.Join(dir, runner), nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return RustPackedCell{Hash: key, CacheDir: entry.Dir, BinaryPath: entry.ArtifactPath, Extensions: []RustExtension{{Name: "a"}, {Name: "b"}}}
	}
	const local = "[[package]]\nname = \"pig-sdk\"\nversion = \"0.1.0\"\n"
	legacy := publish("old", local)
	put(root, "src/packed_cell.rs", "// pig:cell-mux-v1\n")
	mixed := publish("mixed", local+"[[package]]\nname = \"pig-sdk\"\nsource = \"registry+https://example.org\"\n")
	current := publish("current", local)
	put(root, "src/packed_cell.rs", "// replaced after build\n")
	if legacy.SupportsCellMux() || mixed.SupportsCellMux() || !current.SupportsCellMux() {
		t.Fatal("multiplexing must use the single SDK linked at publication")
	}
	current.Hash = "prebuilt:" + current.BinaryPath
	if current.SupportsCellMux() {
		t.Fatal("prebuilt runner was passed routed addresses")
	}
}

func TestPythonCellMuxVendoredSDK(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "pig_sdk"), 0o755); err != nil {
		t.Fatal(err)
	}
	members := []PythonExtension{{Root: t.TempDir()}, {Root: t.TempDir()}}
	if err := os.WriteFile(filepath.Join(root, "pig_sdk", "_cell.py"), []byte("# pig:cell-mux-v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !pythonCellMux(root, members) || pythonCellMux(root, members[:1]) {
		t.Fatal("only the packed pair should receive routed addresses")
	}
	if err := os.WriteFile(filepath.Join(members[1].Root, "pig_sdk.py"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if pythonCellMux(root, members) {
		t.Fatal("a shadowed SDK cannot establish cell capabilities")
	}
}
