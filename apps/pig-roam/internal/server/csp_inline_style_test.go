package server

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	inlineStyle         = "style" + "="
	scriptEval          = "unsafe-" + "eval"
	wasmEval            = "wasm-" + scriptEval
	functionConstructor = "new " + "Function"
)

func TestNoInlineStyleAttributesInInternal(t *testing.T) {
	internalRoot := filepath.Clean("..")
	var offenders []string
	err := filepath.WalkDir(internalRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "node_modules" || d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		raw, rerr := os.ReadFile(path)
		if rerr != nil {
			return rerr
		}
		if strings.Contains(string(raw), inlineStyle) {
			rel, _ := filepath.Rel(internalRoot, path)
			offenders = append(offenders, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk internal/: %v", err)
	}
	if len(offenders) > 0 {
		t.Fatalf("found forbidden inline style attributes in internal/: %v", offenders)
	}
}
