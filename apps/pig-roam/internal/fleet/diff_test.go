// SPDX-License-Identifier: MIT
package fleet

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestGitDiffStopsAHugeDiffOnACharacter(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "f.txt")
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("small\n")
	for _, args := range [][]string{{"init", "-q"}, {"add", "f.txt"}, {"-c", "user.name=T", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "commit", "-qm", "x"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	// Three lengths put the limit at each byte of a three-byte character.
	for pad := range 3 {
		write(strings.Repeat("x", pad) + strings.Repeat("界", 2<<20) + "\n")
		got := GitDiff(t.Context(), root)
		if got.Error != "" || !got.HasChanges {
			t.Fatalf("pad %d: error %q, changes %v", pad, got.Error, got.HasChanges)
		}
		if !utf8.ValidString(got.Diff) {
			t.Fatalf("pad %d: the diff was cut inside a character", pad)
		}
		if !strings.HasSuffix(got.Diff, "(diff truncated at 256 KiB)\n") || len(got.Diff) > maxDiffBytes+64 {
			t.Fatalf("pad %d: %d bytes, ends %q", pad, len(got.Diff), got.Diff[len(got.Diff)-40:])
		}
	}
}
