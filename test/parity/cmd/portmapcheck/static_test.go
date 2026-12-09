// SPDX-License-Identifier: MIT

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCheckShardFilteredStaticValidatesMutantsWithoutReplay(t *testing.T) {
	root := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	write("docs/parity/PORT_MAP.md", "| `packages/fx/src/a.ts` | `fx/a.go` | ✅ |\n")
	write("test/parity/interfaces/upstream-v1.json", `{"version":"1","rows":[]}`)
	write("test/parity/interfaces/mapping-v1.json", `{"version":"1","mappings":[]}`)
	write("test/parity/ledgers/portmap-reviewed.json", `{}`)
	write("fx/a.go", "package fx\nfunc Run() int { return 1 }\n")
	write("fx/a_test.go", "package fx\n// pi: packages/fx/src/a.ts\nfunc TestA() {}\n")

	// Missing mutant entry -> unproven in static mode.
	write("test/parity/ledgers/portmap-mutants.json", `{}`)
	res, err := checkShardFilteredStatic(root, false, true, shardSpec{}, rowFilter{}, false)
	if err != nil {
		t.Fatalf("static check (no mutants): %v", err)
	}
	if len(res) != 1 || res[0].Proven {
		t.Fatalf("expected unproven row without mutant entry, got %+v", res)
	}

	// Valid unique mutant entry -> proven in static mode without invoking go test.
	write("test/parity/ledgers/portmap-mutants.json", `{"packages/fx/src/a.ts":[{"file":"fx/a.go","old":"return 1","new":"return 2"}]}`)
	res, err = checkShardFilteredStatic(root, false, true, shardSpec{}, rowFilter{}, false)
	if err != nil {
		t.Fatalf("static check (valid mutant): %v", err)
	}
	if len(res) != 1 || !res[0].Proven {
		t.Fatalf("expected proven row with valid static mutant, got %+v", res)
	}

	// Non-matching Old -> unproven in static mode.
	write("test/parity/ledgers/portmap-mutants.json", `{"packages/fx/src/a.ts":[{"file":"fx/a.go","old":"return 999","new":"return 2"}]}`)
	res, err = checkShardFilteredStatic(root, false, true, shardSpec{}, rowFilter{}, false)
	if err != nil {
		t.Fatalf("static check (missing Old): %v", err)
	}
	if len(res) != 1 || res[0].Proven {
		t.Fatalf("expected unproven row when mutant Old does not occur, got %+v", res)
	}
}
