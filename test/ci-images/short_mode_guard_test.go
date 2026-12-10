// SPDX-License-Identifier: MIT

package ciimages

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/internal/testenv"
)

// TestNoQueueOrFullRunCIJobUsesShortMode guarantees zero merge-time weakening:
// no tier=queue job, no full-run CI target, and no workflow in .github/workflows/
// may pass -short, PIG_SHORT=1, or invoke the local-only fast-unit target.
func TestNoQueueOrFullRunCIJobUsesShortMode(t *testing.T) {
	root := repoRoot(t)
	shortFlag := regexp.MustCompile(`(?m)(?:^|\s)-short(?:\s|$)`)
	pigShort := regexp.MustCompile(`PIG_SHORT\s*=\s*1\b`)
	fastUnit := regexp.MustCompile(`\b(?:test-fast-unit|test-grouped\.sh\s+fast-unit)\b`)

	// 1. No GitHub workflow may pass -short, PIG_SHORT=1, or invoke fast-unit.
	workflows, err := filepath.Glob(filepath.Join(root, ".github", "workflows", "*.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(workflows) == 0 {
		t.Fatal("found no .github/workflows/*.yml files")
	}
	for _, wf := range workflows {
		data, err := os.ReadFile(wf)
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		rel, _ := filepath.Rel(root, wf)
		if m := shortFlag.FindString(text); m != "" {
			t.Errorf("%s passes %q; CI workflows must never run go test -short", rel, strings.TrimSpace(m))
		}
		if m := pigShort.FindString(text); m != "" {
			t.Errorf("%s sets %q; CI workflows must never enable PIG_SHORT=1", rel, m)
		}
		if m := fastUnit.FindString(text); m != "" {
			t.Errorf("%s invokes %q; fast-unit is local-only and must never run in CI", rel, m)
		}
	}
	// 2. No ci-tiers.txt row (queue or full-run) may reference fast-unit or short,
	//    and none of their Makefile recipes may pass -short or PIG_SHORT=1.
	makefileBytes, err := os.ReadFile(filepath.Join(root, "Makefile"))
	if err != nil {
		t.Fatal(err)
	}
	recipes := parseMakefileRecipes(string(makefileBytes))
	for _, row := range tierRows(t) {
		for _, field := range []string{row.shard, row.lightTarget} {
			if strings.Contains(field, "fast-unit") || strings.Contains(field, "short") {
				t.Errorf("ci-tiers.txt row %s/%s (%s) references %q; short/fast-unit is forbidden in CI tiers", row.job, row.shard, row.tier, field)
			}
		}
		if row.job != "linux" {
			continue
		}
		targets := []string{"ci-" + row.shard}
		if row.lightTarget != "" && row.tier == "queue" {
			targets = append(targets, row.lightTarget)
		}
		for _, target := range targets {
			recipe, ok := recipes[target]
			if !ok {
				continue
			}
			if m := shortFlag.FindString(recipe); m != "" {
				t.Errorf("Makefile target %s (tier=%s) passes %q", target, row.tier, strings.TrimSpace(m))
			}
			if m := pigShort.FindString(recipe); m != "" {
				t.Errorf("Makefile target %s (tier=%s) sets %q", target, row.tier, m)
			}
			if m := fastUnit.FindString(recipe); m != "" {
				t.Errorf("Makefile target %s (tier=%s) invokes %q", target, row.tier, m)
			}
		}
	}

	// 3. Makefile exposes test-fast-unit wired to automation/ci/test-grouped.sh fast-unit.
	recipe, ok := recipes["test-fast-unit"]
	if !ok {
		t.Fatal("Makefile does not define test-fast-unit")
	}
	if !strings.Contains(recipe, "./automation/ci/test-grouped.sh fast-unit") {
		t.Errorf("Makefile test-fast-unit recipe = %q, want ./automation/ci/test-grouped.sh fast-unit", recipe)
	}
}

// parseMakefileRecipes extracts target -> recipe body mappings from a Makefile
// without invoking make (so it runs hermetically without requiring external tools).
func parseMakefileRecipes(text string) map[string]string {
	recipes := map[string]string{}
	var current []string
	for line := range strings.SplitSeq(text, "\n") {
		if strings.HasPrefix(line, "\t") {
			for _, target := range current {
				recipes[target] += line + "\n"
			}
			continue
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		current = nil
		lhs, _, ok := strings.Cut(line, ":")
		if !ok || strings.ContainsAny(lhs, "=?") {
			continue
		}
		for name := range strings.FieldsSeq(lhs) {
			if name != "" && !strings.HasPrefix(name, ".") {
				current = append(current, name)
				if _, exists := recipes[name]; !exists {
					recipes[name] = ""
				}
			}
		}
	}
	return recipes
}

// TestGroupedFastUnitPassesShortAndFullModesDoNot proves that test-grouped.sh
// passes -short ONLY in fast-unit mode, never in full modes like fast-parallel.
func TestGroupedFastUnitPassesShortAndFullModesDoNot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fixture fake go is a bash script found through PATH")
	}
	root := groupedTestFixture(t)

	runMode := func(mode string, extraEnv ...string) string {
		t.Helper()
		argsLog := filepath.Join(root, "args-"+mode)
		pkgLog := filepath.Join(root, "pkgs-"+mode)
		writeCIFixture(t, root, "args-"+mode, "")
		writeCIFixture(t, root, "pkgs-"+mode, "")
		cmd := exec.CommandContext(t.Context(), testenv.Bash(t), filepath.Join(root, "automation/ci/test-grouped.sh"), mode)
		cmd.Dir = root
		cmd.Env = append(
			os.Environ(),
			"PATH="+filepath.Join(root, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"),
			"TMPDIR="+t.TempDir(),
			"TEST_LOG="+pkgLog,
			"ARGS_LOG="+argsLog,
		)
		cmd.Env = append(cmd.Env, extraEnv...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("test-grouped.sh %s: %v\n%s", mode, err, out)
		}
		data, err := os.ReadFile(argsLog)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}

	fastParallelArgs := runMode("fast-parallel")
	if strings.Contains(fastParallelArgs, "-short") {
		t.Errorf("test-grouped.sh fast-parallel unexpectedly passed -short: %s", fastParallelArgs)
	}

	fastUnitArgs := runMode("fast-unit", "CI_TEST_FIXTURES=ready")
	if !strings.Contains(fastUnitArgs, "-short") {
		t.Errorf("test-grouped.sh fast-unit did not pass -short: %s", fastUnitArgs)
	}
}
