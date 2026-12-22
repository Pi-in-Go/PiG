package runtimecell

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

// pig additive (D20): a source capability of the SDK selected for this
// runner, not a wire negotiation. Unknown SDKs keep ordinary member sockets.
func sdkCellMux(root, file, comment string) bool {
	source, err := os.ReadFile(filepath.Join(root, file))
	if err != nil {
		return false
	}
	marker := []byte(comment + " pig:cell-mux-v1")
	for line := range bytes.Lines(source) {
		if bytes.Equal(bytes.TrimSpace(line), marker) {
			return true
		}
	}
	return false
}

// The runner directly depends on a local pig-sdk. Cargo may also have
// resolved a member's dependency to a different version or source. Two
// copies cannot share the same socket registry, even if both support mux.
func rustRunnerMux(dir string) bool {
	var runner struct {
		Dependencies struct {
			SDK struct{ Path string } `toml:"pig-sdk"`
		}
	}
	if _, err := toml.DecodeFile(filepath.Join(dir, "Cargo.toml"), &runner); err != nil {
		return false
	}
	root := runner.Dependencies.SDK.Path
	if !filepath.IsAbs(root) || !sdkCellMux(root, "src/packed_cell.rs", "//") {
		return false
	}
	var lock struct {
		Package []struct{ Name, Source string }
	}
	if _, err := toml.DecodeFile(filepath.Join(dir, "Cargo.lock"), &lock); err != nil {
		return false
	}
	found := false
	for _, pkg := range lock.Package {
		if pkg.Name == "pig-sdk" {
			if found || pkg.Source != "" {
				return false
			}
			found = true
		}
	}
	return found
}

// SupportsCellMux uses the published runner's build evidence, not whichever
// source tree happens to be selected at admission or reload time.
func (cell *RustPackedCell) SupportsCellMux() bool {
	if len(cell.Extensions) < 2 || cell.CacheDir == "" || strings.HasPrefix(cell.Hash, "prebuilt:") {
		return false
	}
	meta, ok := readReadyMetadata(cell.CacheDir)
	return ok && meta.Multiplexed && meta.Language == "rust" && meta.InputDigest == cell.Hash &&
		filepath.Join(cell.CacheDir, meta.Artifact) == cell.BinaryPath
}
