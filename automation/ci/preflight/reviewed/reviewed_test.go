// SPDX-License-Identifier: MIT

package reviewed

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	good := "[[entry]]\npath = \"a/a_test.go\"\ncommit = \"0123456789abcdef\"\nclass = \"NOBEHAVIOR\"\ncite = \"\"\nreason = \"r\"\n"
	entries, err := Parse(good)
	if err != nil || len(entries) != 1 || entries[0].Path != "a/a_test.go" || entries[0].Class != "NOBEHAVIOR" {
		t.Fatalf("Parse(good) = %+v, %v", entries, err)
	}
	if entries, err := Parse(""); err != nil || len(entries) != 0 {
		t.Fatalf("an empty ledger holds no entries: %+v, %v", entries, err)
	}
	if _, err := Parse("[[entry]\npath = "); err == nil || !strings.Contains(err.Error(), File) {
		t.Fatalf("a malformed ledger must be an error naming %s: %v", File, err)
	}
}

func TestMatches(t *testing.T) {
	e := Entry{Path: "a/a_test.go", Commit: "0123456789"}
	full := "0123456789abcdef0123456789abcdef01234567"
	for _, tc := range []struct {
		name   string
		e      Entry
		commit string
		path   string
		want   bool
	}{
		{"prefix and path", e, full, "a/a_test.go", true},
		{"another path", e, full, "a/b_test.go", false},
		{"another commit", e, "ffffffffff" + full[10:], "a/a_test.go", false},
		{"prefix shorter than the minimum", Entry{Path: "a/a_test.go", Commit: "012345678"}, full, "a/a_test.go", false},
		{"no commit", Entry{Path: "a/a_test.go"}, full, "a/a_test.go", false},
	} {
		if got := tc.e.Matches(tc.commit, tc.path); got != tc.want {
			t.Errorf("%s: Matches = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestValidate(t *testing.T) {
	sources := NewSources(
		"packages/coding-agent/src/core/agent.ts",
		"packages/ai/src/index.ts",
		"packages/agent/src/index.ts",
		"apps/roam/plugins/harness/tool-allowlist.ts",
		"apps/roam/plugins/auth/sign-in-form.tsx",
	)
	recorded := func(id string) bool { return id == "D12" }
	for _, tc := range []struct {
		name string
		e    Entry
		want string
	}{
		{"CITE known packages path", Entry{Class: "CITE", Cite: "packages/coding-agent/src/core/agent.ts:9", Reason: "r"}, ""},
		{"CITE known roam ts path", Entry{Class: "CITE", Cite: "apps/roam/plugins/harness/tool-allowlist.ts:33", Reason: "r"}, ""},
		{"CITE known roam tsx path", Entry{Class: "CITE", Cite: "apps/roam/plugins/auth/sign-in-form.tsx:42", Reason: "r"}, ""},
		{"CITE valid line range", Entry{Class: "CITE", Cite: "apps/roam/plugins/harness/tool-allowlist.ts:33-40", Reason: "r"}, ""},
		{"CITE unambiguous basename", Entry{Class: "CITE", Cite: "tool-allowlist.ts:33", Reason: "r"}, ""},
		{"CITE ambiguous basename", Entry{Class: "CITE", Cite: "index.ts:12", Reason: "r"}, "does not name a Pi file"},
		{"CITE fake path with known basename", Entry{Class: "CITE", Cite: "fake/dir/tool-allowlist.ts:33", Reason: "r"}, "does not name a Pi file"},
		{"CITE wrong packages dir with known basename", Entry{Class: "CITE", Cite: "packages/wrong/src/agent.ts:9", Reason: "r"}, "does not name a Pi file"},
		{"CITE made-up roam dir", Entry{Class: "CITE", Cite: "apps/roam/made-up/tool-allowlist.ts:33", Reason: "r"}, "does not name a Pi file"},
		{"CITE unknown Pi file", Entry{Class: "CITE", Cite: "packages/x/src/invented.ts:9", Reason: "r"}, "does not name a Pi file"},
		{"CITE without a line", Entry{Class: "CITE", Cite: "packages/coding-agent/src/core/agent.ts", Reason: "r"}, "does not name a Pi file"},
		{"CITE zero line", Entry{Class: "CITE", Cite: "apps/roam/plugins/harness/tool-allowlist.ts:0", Reason: "r"}, "does not name a Pi file"},
		{"CITE leading zero line", Entry{Class: "CITE", Cite: "apps/roam/plugins/harness/tool-allowlist.ts:03", Reason: "r"}, "does not name a Pi file"},
		{"CITE negative line", Entry{Class: "CITE", Cite: "apps/roam/plugins/harness/tool-allowlist.ts:-1", Reason: "r"}, "does not name a Pi file"},
		{"CITE non-numeric line", Entry{Class: "CITE", Cite: "apps/roam/plugins/harness/tool-allowlist.ts:abc", Reason: "r"}, "does not name a Pi file"},
		{"CITE inverted line range", Entry{Class: "CITE", Cite: "apps/roam/plugins/harness/tool-allowlist.ts:40-33", Reason: "r"}, "does not name a Pi file"},
		{"CITE trailing junk after line", Entry{Class: "CITE", Cite: "apps/roam/plugins/harness/tool-allowlist.ts:33abc", Reason: "r"}, "does not name a Pi file"},
		{"CITE arbitrary extension", Entry{Class: "CITE", Cite: "apps/roam/plugins/harness/tool-allowlist.js:33", Reason: "r"}, "does not name a Pi file"},
		{"CITE unclean path", Entry{Class: "CITE", Cite: "apps/roam/../apps/roam/plugins/harness/tool-allowlist.ts:33", Reason: "r"}, "does not name a Pi file"},
		{"DIVERGENCE recorded", Entry{Class: "DIVERGENCE", Cite: "D12", Reason: "r"}, ""},
		{"DIVERGENCE without a record", Entry{Class: "DIVERGENCE", Cite: "D13", Reason: "r"}, "docs/parity/divergences/D13.md"},
		{"DIVERGENCE not an id", Entry{Class: "DIVERGENCE", Cite: "12", Reason: "r"}, "not a divergence id"},
		{"NOBEHAVIOR", Entry{Class: "NOBEHAVIOR", Reason: "r"}, ""},
		{"message-only", Entry{Class: "message-only", Reason: "r"}, ""},
		{"no reason", Entry{Class: "NOBEHAVIOR", Reason: " \t"}, "no reason"},
		{"unknown class", Entry{Class: "OTHER", Reason: "r"}, `unknown class "OTHER"`},
		{"empty class", Entry{Reason: "r"}, "unknown class"},
	} {
		err := tc.e.Validate(sources, recorded)
		switch {
		case tc.want == "" && err != nil:
			t.Errorf("%s: %v", tc.name, err)
		case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
			t.Errorf("%s: error %v, want one naming %q", tc.name, err, tc.want)
		}
	}
}

func TestSourcesAddRoamMapAndLoadSources(t *testing.T) {
	roamDoc := strings.Join([]string{
		"# PORT_MAP_ROAM",
		"Prose mentioning `apps/roam/plugins/harness/prose.ts` must not count.",
		"## `apps/roam/plugins/harness/heading.ts`",
		"| upstream | pig-roam | status |",
		"|---|---|---|",
		"| `apps/roam/plugins/harness/tool-allowlist.ts` | (unassessed) | ⬜ |",
		"| `apps/roam/plugins/auth/sign-in-form.tsx` | `apps/pig-roam/x.go` | 🟡 |",
		"| `apps/roam/plugins/harness/real.ts` | `apps/roam/plugins/harness/second-col.ts` | ⬜ |",
		"| `apps/roam/plugins/harness/not-ts.js` | (unassessed) | ⬜ |",
		"| `apps/roam/plugins/harness/backup.ts.bak` | (unassessed) | ⬜ |",
		"| `apps/p4/plugins/sign-in/owner.ts` | `apps/pig-roam/x.go` | ✅ |",
		"| `apps/roam/../packages/ai/src/escape.ts` | (unassessed) | ⬜ |",
		"| apps/roam/plugins/harness/unquoted.ts | (unassessed) | ⬜ |",
	}, "\n")

	s := NewSources()
	s.AddInventory(PortMapRoam, roamDoc)

	for _, want := range []string{
		"apps/roam/plugins/harness/tool-allowlist.ts",
		"apps/roam/plugins/auth/sign-in-form.tsx",
		"apps/roam/plugins/harness/real.ts",
	} {
		if !s.HasExact(want) {
			t.Errorf("missing expected roam path %q", want)
		}
	}
	for _, reject := range []string{
		"apps/roam/plugins/harness/prose.ts",
		"apps/roam/plugins/harness/heading.ts",
		"apps/roam/plugins/harness/second-col.ts",
		"apps/roam/plugins/harness/not-ts.js",
		"apps/roam/plugins/harness/backup.ts.bak",
		"apps/p4/plugins/sign-in/owner.ts",
		"apps/roam/../packages/ai/src/escape.ts",
		"packages/ai/src/escape.ts",
		"apps/roam/plugins/harness/unquoted.ts",
	} {
		if s.HasExact(reject) {
			t.Errorf("unexpectedly accepted roam path %q", reject)
		}
	}

	root := t.TempDir()
	if _, err := LoadSources(root); err == nil {
		t.Fatal("LoadSources on empty dir must fail")
	}
	if err := os.MkdirAll(filepath.Join(root, "docs", "parity"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, PortMap), []byte("| `packages/ai/src/agent.ts` | `ai/agent.go` | ✅ |\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadSources(root)
	if err != nil {
		t.Fatalf("LoadSources without optional PORT_MAP_ROAM.md: %v", err)
	}
	if !loaded.HasExact("packages/ai/src/agent.ts") {
		t.Fatalf("expected packages/ai/src/agent.ts to be loaded")
	}
	if err := os.WriteFile(filepath.Join(root, PortMapRoam), []byte(roamDoc), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err = LoadSources(root)
	if err != nil {
		t.Fatalf("LoadSources with PORT_MAP_ROAM.md: %v", err)
	}
	if !loaded.HasExact("apps/roam/plugins/harness/tool-allowlist.ts") || !loaded.HasExact("apps/roam/plugins/auth/sign-in-form.tsx") {
		t.Fatalf("expected roam paths to be loaded from %s", PortMapRoam)
	}
}

func TestExtractCitations(t *testing.T) {
	trailers := ExtractTrailerCites("msg\n\nPi-Behavior-Change: apps/roam/plugins/harness/tool-allowlist.ts:33\nPi-Behavior-Change: fake/dir/tool-allowlist.ts:0\n")
	wantTrailers := []string{"apps/roam/plugins/harness/tool-allowlist.ts:33", "fake/dir/tool-allowlist.ts:0"}
	if !slices.Equal(trailers, wantTrailers) {
		t.Fatalf("ExtractTrailerCites = %v, want %v", trailers, wantTrailers)
	}

	line := "// See apps/roam/plugins/harness/tool-allowlist.ts:33, fake/dir/tool-allowlist.ts:33, extensions/sdk-ts/src/index.ts:3, resource-loader.ts:610-612, bad.ts:0, bad.js:9, ../escape.ts:1, /abs/a.ts:1."
	got := ExtractCitedPaths(line)
	want := []string{
		"apps/roam/plugins/harness/tool-allowlist.ts",
		"fake/dir/tool-allowlist.ts",
		"extensions/sdk-ts/src/index.ts",
		"resource-loader.ts",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("ExtractCitedPaths = %v, want %v", got, want)
	}
}
