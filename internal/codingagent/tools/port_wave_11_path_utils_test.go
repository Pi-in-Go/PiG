package tools

// pi: packages/coding-agent/src/core/tools/path-utils.ts

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestPortWave11PathUtils(t *testing.T) {
	// EvalSymlinks gives the long form of a Windows 8.3 temp path
	// (C:\Users\RUNNER~1\...), whose "~" is not a home prefix.
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("PIG_HOME", home)
	t.Setenv("PIG_CODING_AGENT_DIR", t.TempDir())
	t.Setenv("PI_CODING_AGENT_DIR", t.TempDir())

	t.Run("expandPath", func(t *testing.T) {
		t.Parallel()
		// upstream: packages/coding-agent/test/path-utils.test.ts:9
		t.Run("should expand ~ to home directory", func(t *testing.T) {
			if result := expandPath("~"); strings.Contains(result, "~") {
				t.Fatalf("expandPath(~) = %q, must not contain ~", result)
			}
		})

		// upstream: packages/coding-agent/test/path-utils.test.ts:14
		t.Run("should expand ~/path to home directory", func(t *testing.T) {
			if result := expandPath("~/Documents/file.txt"); strings.Contains(result, "~/") {
				t.Fatalf("expandPath(~/Documents/file.txt) = %q, must not contain ~/", result)
			}
		})

		// upstream: packages/coding-agent/test/path-utils.test.ts:19
		t.Run("should keep tilde-prefixed filenames literal", func(t *testing.T) {
			for _, input := range []string{"~draft.md", "@~draft.md"} {
				if result := expandPath(input); result != input {
					t.Fatalf("expandPath(%q) = %q, want %q", input, result, input)
				}
			}
		})

		// upstream: packages/coding-agent/test/path-utils.test.ts:46
		t.Run("should keep a leading @", func(t *testing.T) {
			if result := expandPath("@types/global.d.ts"); result != "@types/global.d.ts" {
				t.Fatalf("expandPath(@types/global.d.ts) = %q, want literal", result)
			}
		})

		// upstream: packages/coding-agent/test/path-utils.test.ts:51
		t.Run("should keep Unicode spaces literal in expandPath", func(t *testing.T) {
			for _, input := range []string{"file\u00a0name.txt", "会議\u3000メモ.md"} {
				if result := expandPath(input); result != input {
					t.Fatalf("expandPath(%q) = %q, want %q", input, result, input)
				}
			}
		})
	})

	t.Run("resolveToCwd", func(t *testing.T) {
		t.Parallel()
		// upstream: packages/coding-agent/test/path-utils.test.ts:33
		t.Run("should resolve absolute paths as-is", func(t *testing.T) {
			absolutePath, err := filepath.Abs(filepath.Join(os.TempDir(), "absolute", "path", "file.txt"))
			if err != nil {
				t.Fatal(err)
			}
			cwd, err := filepath.Abs(filepath.Join(os.TempDir(), "some", "cwd"))
			if err != nil {
				t.Fatal(err)
			}
			if result := mustResolveToCwd(t, absolutePath, cwd); result != absolutePath {
				t.Fatalf("resolveToCwd = %q, want %q", result, absolutePath)
			}
		})

		// upstream: packages/coding-agent/test/path-utils.test.ts:39
		t.Run("should resolve relative paths against cwd", func(t *testing.T) {
			want, err := filepath.Abs(filepath.Join("/some/cwd", "relative/file.txt"))
			if err != nil {
				t.Fatal(err)
			}
			if result := mustResolveToCwd(t, "relative/file.txt", "/some/cwd"); result != want {
				t.Fatalf("resolveToCwd = %q, want %q", result, want)
			}
		})

		// upstream: packages/coding-agent/test/path-utils.test.ts:44
		t.Run("should resolve tilde-prefixed filenames against cwd", func(t *testing.T) {
			cwd := filepath.Join(os.TempDir(), "pi-path-utils-cwd")
			for _, input := range []string{"~draft.md", "@~draft.md"} {
				want, err := filepath.Abs(filepath.Join(cwd, input))
				if err != nil {
					t.Fatal(err)
				}
				if result := mustResolveToCwd(t, input, cwd); result != want {
					t.Fatalf("resolveToCwd(%q) = %q, want %q", input, result, want)
				}
			}
		})

		// upstream: packages/coding-agent/test/path-utils.test.ts:75,81
		t.Run("should resolve @-prefixed and Unicode-space paths as written", func(t *testing.T) {
			cwd := filepath.Join(os.TempDir(), "pi-path-utils-cwd")
			for _, input := range []string{"@types/global.d.ts", "会議\u3000メモ.md", "my\u00a0notes.md"} {
				want, err := filepath.Abs(filepath.Join(cwd, input))
				if err != nil {
					t.Fatal(err)
				}
				if result := mustResolveToCwd(t, input, cwd); result != want {
					t.Fatalf("resolveToCwd(%q) = %q, want %q", input, result, want)
				}
			}
		})
	})

	t.Run("resolveReadPath", func(t *testing.T) {
		// findRegressionTree changes HOME and XDG_CONFIG_HOME, so this group stays serial.
		// upstream: packages/coding-agent/test/path-utils.test.ts:71
		t.Run("should resolve existing file path", func(t *testing.T) {
			fileName := "test-file.txt"
			tempDir := findRegressionTree(t, map[string]string{fileName: "content"})
			if result := mustResolveReadPath(t, fileName, tempDir); result != filepath.Join(tempDir, fileName) {
				t.Fatalf("resolveReadPath = %q, want %q", result, filepath.Join(tempDir, fileName))
			}
		})

		// upstream: packages/coding-agent/test/path-utils.test.ts:79
		t.Run("should handle NFC vs NFD Unicode normalization (macOS filenames with accents)", func(t *testing.T) {
			nfdFileName := "file\u0065\u0301.txt"
			nfcFileName := "file\u00e9.txt"
			if nfdFileName == nfcFileName {
				t.Fatal("NFD and NFC names must differ")
			}
			if bytes.Equal([]byte(nfdFileName), []byte(nfcFileName)) {
				t.Fatal("NFD and NFC byte sequences must differ")
			}
			tempDir := findRegressionTree(t, map[string]string{nfdFileName: "content"})
			result := mustResolveReadPath(t, nfcFileName, tempDir)
			if !strings.Contains(result, tempDir) {
				t.Fatalf("resolveReadPath = %q, must contain %q", result, tempDir)
			}
			if !regexp.MustCompile(`file.+\.txt$`).MatchString(result) {
				t.Fatalf("resolveReadPath = %q, must match file.+\\.txt$", result)
			}
		})

		// upstream: packages/coding-agent/test/path-utils.test.ts:107
		t.Run("should handle curly quotes vs straight quotes (macOS filenames)", func(t *testing.T) {
			curlyQuoteName := "Capture d\u2019cran.txt"
			straightQuoteName := "Capture d'cran.txt"
			if curlyQuoteName == straightQuoteName {
				t.Fatal("curly and straight quote names must differ")
			}
			tempDir := findRegressionTree(t, map[string]string{curlyQuoteName: "content"})
			if result := mustResolveReadPath(t, straightQuoteName, tempDir); result != filepath.Join(tempDir, curlyQuoteName) {
				t.Fatalf("resolveReadPath = %q, want %q", result, filepath.Join(tempDir, curlyQuoteName))
			}
		})

		// upstream: packages/coding-agent/test/path-utils.test.ts:127
		t.Run("should handle combined NFC + curly quote (French macOS screenshots)", func(t *testing.T) {
			nfcCurlyName := "Capture d\u2019\u00e9cran.txt"
			nfcStraightName := "Capture d'\u00e9cran.txt"
			if nfcCurlyName == nfcStraightName {
				t.Fatal("NFC curly and straight quote names must differ")
			}
			tempDir := findRegressionTree(t, map[string]string{nfcCurlyName: "content"})
			if result := mustResolveReadPath(t, nfcStraightName, tempDir); result != filepath.Join(tempDir, nfcCurlyName) {
				t.Fatalf("resolveReadPath = %q, want %q", result, filepath.Join(tempDir, nfcCurlyName))
			}
		})

		// upstream: packages/coding-agent/test/path-utils.test.ts:144
		t.Run("should handle macOS screenshot AM/PM variant with narrow no-break space", func(t *testing.T) {
			macosName := "Screenshot 2024-01-01 at 10.00.00\u202fAM.png"
			userName := "Screenshot 2024-01-01 at 10.00.00 AM.png"
			tempDir := findRegressionTree(t, map[string]string{macosName: "content"})
			if result := mustResolveReadPath(t, userName, tempDir); result != filepath.Join(tempDir, macosName) {
				t.Fatalf("resolveReadPath = %q, want %q", result, filepath.Join(tempDir, macosName))
			}
		})

		// upstream: packages/coding-agent/test/path-utils.test.ts:195
		for _, tc := range []struct{ name, plain string }{
			{"会議\u3000メモ.md", "会議 メモ.md"},
			{"my\u00a0notes.md", "my notes.md"},
			{"Screenshot 2024-01-01 at 10.00.00\u202fAM.png", "Screenshot 2024-01-01 at 10.00.00 AM.png"},
		} {
			t.Run("should find "+tc.name+" as written, not its plain-space sibling", func(t *testing.T) {
				tempDir := findRegressionTree(t, map[string]string{tc.name: "real", tc.plain: "sibling"})
				want := filepath.Join(tempDir, tc.name)
				if got := mustResolveReadPath(t, tc.name, tempDir); got != want {
					t.Fatalf("resolveReadPath = %q, want %q", got, want)
				}
				if got := lookUpLocal(t, tc.name, tempDir); got != want {
					t.Fatalf("lookUp = %q, want %q", got, want)
				}
			})
		}

		// upstream: packages/coding-agent/test/path-utils.test.ts:208,215,221
		t.Run("should fall back to plain-space spellings and variants or return path as written", func(t *testing.T) {
			curly := "Capture d\u2019\u00e9cran 2024-01-01.png"
			tempDir := findRegressionTree(t, map[string]string{"my notes.md": "notes", "会議 メモ.md": "memo", curly: "capture"})
			if got, want := mustResolveReadPath(t, "my\u00a0notes.md", tempDir), filepath.Join(tempDir, "my notes.md"); got != want {
				t.Fatalf("resolveReadPath(NBSP) = %q, want %q", got, want)
			}
			if got, want := lookUpLocal(t, "会議\u3000メモ.md", tempDir), filepath.Join(tempDir, "会議 メモ.md"); got != want {
				t.Fatalf("lookUp(ideographic) = %q, want %q", got, want)
			}
			if got, want := mustResolveReadPath(t, "Capture d'\u00e9cran\u00a02024-01-01.png", tempDir), filepath.Join(tempDir, curly); got != want {
				t.Fatalf("resolveReadPath(NBSP+curly) = %q, want %q", got, want)
			}
			emptyDir := findRegressionTree(t, nil)
			if got, want := mustResolveReadPath(t, "会議\u3000メモ.md", emptyDir), filepath.Join(emptyDir, "会議\u3000メモ.md"); got != want {
				t.Fatalf("resolveReadPath(missing) = %q, want %q", got, want)
			}
			if got, want := lookUpLocal(t, "my\u00a0notes.md", emptyDir), filepath.Join(emptyDir, "my\u00a0notes.md"); got != want {
				t.Fatalf("lookUp(missing) = %q, want %q", got, want)
			}
		})

		// upstream: packages/coding-agent/test/path-utils.test.ts:226
		t.Run("should ask the given check instead of the local file system", func(t *testing.T) {
			tempDir := findRegressionTree(t, nil)
			plain := filepath.Join(tempDir, "my notes.md")
			candidates := mustCandidates(t, "my\u00a0notes.md", tempDir)
			var asked []string
			found, err := findExisting(t.Context(), candidates, func(candidate string) (bool, bool, error) {
				asked = append(asked, candidate)
				return candidate == plain, candidate == plain, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			want := PathLookup[bool]{Kind: pathLookupFound, Candidate: PathCandidate{Spelling: "my notes.md", AbsolutePath: plain}, Answer: true}
			if found != want {
				t.Fatalf("findExisting = %+v, want %+v", found, want)
			}
			if wantAsked := []string{filepath.Join(tempDir, "my\u00a0notes.md"), plain}; !slices.Equal(asked, wantAsked) {
				t.Fatalf("asked = %q, want %q", asked, wantAsked)
			}
		})

		// upstream: packages/coding-agent/test/path-utils.test.ts:159
		t.Run("should handle macOS screenshot lowercase am/pm variant (en_AU locale)", func(t *testing.T) {
			macosName := "Screenshot 2024-01-01 at 10.00.00\u202fam.png"
			userName := "Screenshot 2024-01-01 at 10.00.00 am.png"
			tempDir := findRegressionTree(t, map[string]string{macosName: "content"})
			if result := mustResolveReadPath(t, userName, tempDir); result != filepath.Join(tempDir, macosName) {
				t.Fatalf("resolveReadPath = %q, want %q", result, filepath.Join(tempDir, macosName))
			}
		})
	})
}
