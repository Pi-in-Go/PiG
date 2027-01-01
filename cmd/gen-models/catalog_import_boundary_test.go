package main

import (
	"os/exec"
	"strings"
	"testing"
)

// packages/ai/test/catalog-import-boundary.test.ts:26. The generator must build before the runtime catalog exists. Inspect the production dependency graph, not this test binary: generation tests also exercise the runtime.
func TestCatalogImportBoundary(t *testing.T) {
	cmd := exec.CommandContext(t.Context(), "go", "list", "-deps", "-f", `{{if .Module}}{{if .Module.Main}}{{.ImportPath}}{{end}}{{end}}`, ".")
	output, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	const root = "github.com/Pi-in-Go/PiG/"
	var found bool
	for path := range strings.Lines(string(output)) {
		path = strings.TrimSpace(path)
		switch {
		case path == root+"cmd/gen-models":
			found = true
		case strings.HasPrefix(path, root+"internal/"), strings.HasPrefix(path, root+"third_party/"):
		case path != "":
			t.Errorf("catalog generation pulls in workspace package %s", path)
		}
	}
	if !found {
		t.Fatal("dependency graph omitted cmd/gen-models")
	}
}
