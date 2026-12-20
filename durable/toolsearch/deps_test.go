package toolsearch_test

import (
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// TestNoCodemodeOrWazeroDependency verifies durable/toolsearch stays lightweight
// and never pulls codemode (QuickJS WASM) or wazero into stripped consumers (#669).
func TestNoCodemodeOrWazeroDependency(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", ".").CombinedOutput()
	if err != nil {
		t.Fatalf("go list -deps .: %v\n%s", err, out)
	}
	deps := strings.Fields(string(out))
	for _, forbidden := range []string{
		"github.com/Pi-in-Go/PiG/codemode",
		"github.com/tetratelabs/wazero",
	} {
		if slices.Contains(deps, forbidden) {
			t.Fatalf("durable/toolsearch transitively depends on forbidden package %s", forbidden)
		}
	}
}
