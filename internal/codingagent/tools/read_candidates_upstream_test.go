package tools

// upstream: packages/coding-agent/test/path-utils.test.ts:260-421

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/Pi-in-Go/PiG/internal/nodeerrno"
	"github.com/Pi-in-Go/PiG/internal/nodeurl"
	"github.com/Pi-in-Go/PiG/internal/testenv"
	"golang.org/x/text/unicode/norm"
)

func oracleSpellings(path, plain string) []string {
	forms := func(p string) []string {
		nfd := norm.NFD.String(p)
		return []string{p, strings.Replace(p, " AM.", "\u202FAM.", 1), nfd, strings.Replace(p, "'", "\u2019", 1), strings.Replace(nfd, "'", "\u2019", 1)}
	}
	seen := make(map[string]struct{}, 10)
	var out []string
	for _, name := range append(forms(path), forms(plain)...) {
		if _, dup := seen[name]; !dup {
			seen[name] = struct{}{}
			out = append(out, name)
		}
	}
	return out
}

func mustCandidates(t *testing.T, path, cwd string) []PathCandidate {
	t.Helper()
	candidates, err := readCandidates(path, cwd)
	if err != nil {
		t.Fatalf("readCandidates(%q, %q): %v", path, cwd, err)
	}
	return candidates
}

func lookUpLocal(t *testing.T, name, cwd string) string {
	t.Helper()
	lookup, err := findExisting(t.Context(), mustCandidates(t, name, cwd), localEntry)
	if err != nil {
		t.Fatalf("findExisting(%q, %q): %v", name, cwd, err)
	}
	return lookup.Candidate.AbsolutePath
}

func TestReadCandidatesAndFindExisting(t *testing.T) {
	t.Parallel()

	t.Run("tries every spelling in order, deduplicated, and stops at the first that names an entry", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		const path = "d'\u00e9\u3000 AM.txt"
		names := oracleSpellings(path, "d'\u00e9  AM.txt")
		expected := make([]string, len(names))
		for i, name := range names {
			expected[i] = filepath.Join(dir, name)
		}
		candidates := mustCandidates(t, path, dir)
		for hit := 0; hit <= len(expected); hit++ {
			var asked []string
			lookup, err := findExisting(t.Context(), candidates, func(candidate string) (bool, bool, error) {
				asked = append(asked, candidate)
				return len(asked) == hit+1, len(asked) == hit+1, nil
			})
			if err != nil {
				t.Fatalf("hit=%d: %v", hit, err)
			}
			wantPath, wantKind := expected[0], pathLookupMissing
			if hit < len(expected) {
				wantPath, wantKind = expected[hit], pathLookupFound
			}
			if lookup.Candidate.AbsolutePath != wantPath || lookup.Kind != wantKind || !slices.Equal(asked, expected[:min(hit+1, len(expected))]) {
				t.Fatalf("hit=%d: got (%v, %q, asked=%v), want (%v, %q, asked=%v)", hit, lookup.Kind, lookup.Candidate.AbsolutePath, asked, wantKind, wantPath, expected[:min(hit+1, len(expected))])
			}
		}
	})

	t.Run("finds the first spelling still on disk, for every Unicode space", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		spaces := []rune{0x00A0, 0x2000, 0x2001, 0x2002, 0x2003, 0x2004, 0x2005, 0x2006, 0x2007, 0x2008, 0x2009, 0x200A, 0x202F, 0x205F, 0x3000}
		firstOnDisk := func(names []string) (string, bool) {
			for _, name := range names {
				if _, err := os.Lstat(filepath.Join(dir, name)); err == nil {
					return name, true
				} else if !os.IsNotExist(err) {
					t.Fatal(err)
				}
			}
			return "", false
		}
		for _, r := range spaces {
			space := string(r)
			path := "10 AM.d'\u00e9" + space + "memo"
			names := oracleSpellings(path, strings.ReplaceAll(path, space, " "))
			for _, name := range names {
				if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			for next, ok := firstOnDisk(names); ok; next, ok = firstOnDisk(names) {
				if got, want := lookUpLocal(t, path, dir), filepath.Join(dir, next); got != want {
					t.Fatalf("U+%04X: lookUp(%q) = %q, want %q", r, path, got, want)
				}
				if err := os.Remove(filepath.Join(dir, next)); err != nil {
					t.Fatal(err)
				}
			}
			if got, want := lookUpLocal(t, path, dir), filepath.Join(dir, path); got != want {
				t.Fatalf("U+%04X missing: lookUp(%q) = %q, want %q", r, path, got, want)
			}
		}
	})

	t.Run("finds the first spelling a normalization-insensitive store holds", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		const path = "10 AM.d'\u00e9\u2000memo"
		names := oracleSpellings(path, strings.ReplaceAll(path, "\u2000", " "))
		files := make(map[string]struct{}, len(names))
		for _, name := range names {
			files[norm.NFD.String(filepath.Join(dir, name))] = struct{}{}
		}
		candidates := mustCandidates(t, path, dir)
		firstHeld := func() (string, bool) {
			for _, name := range names {
				if _, ok := files[norm.NFD.String(filepath.Join(dir, name))]; ok {
					return name, true
				}
			}
			return "", false
		}
		for next, ok := firstHeld(); ok; next, ok = firstHeld() {
			lookup, err := findExisting(t.Context(), candidates, func(candidate string) (bool, bool, error) {
				_, exists := files[norm.NFD.String(candidate)]
				return exists, exists, nil
			})
			if err != nil || lookup.Kind != pathLookupFound || lookup.Candidate.AbsolutePath != filepath.Join(dir, next) {
				t.Fatalf("got (%+v, %v), want found %q", lookup, err, filepath.Join(dir, next))
			}
			delete(files, norm.NFD.String(filepath.Join(dir, next)))
		}
	})

	t.Run("varies only the given spelling, never the working folder or home", func(t *testing.T) {
		t.Parallel()
		cwd := filepath.Join(t.TempDir(), "O'Brien caf\u00e9 10 AM.d")
		if got := mustCandidates(t, "plan.md", cwd); len(got) != 1 || got[0].AbsolutePath != filepath.Join(cwd, "plan.md") {
			t.Fatalf("candidates = %+v, want single %q", got, filepath.Join(cwd, "plan.md"))
		}
		home := mustCandidates(t, "~/plan\u00A0b.md", cwd)
		spellings := make([]string, len(home))
		for i, c := range home {
			spellings[i] = c.Spelling
		}
		if want := []string{"~/plan\u00A0b.md", "~/plan b.md"}; !slices.Equal(spellings, want) {
			t.Fatalf("home spellings = %v, want %v", spellings, want)
		}
	})

	t.Run("asks nothing about a path with one spelling", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		lookup, err := findExisting(t.Context(), mustCandidates(t, "plan.md", dir), func(string) (string, bool, error) {
			t.Fatal("probe called for single-spelling path")
			return "", false, nil
		})
		want := PathCandidate{Spelling: "plan.md", AbsolutePath: filepath.Join(dir, "plan.md")}
		if err != nil || lookup.Kind != pathLookupUnchecked || lookup.Candidate != want {
			t.Fatalf("got (%+v, %v), want unchecked %+v", lookup, err, want)
		}
	})

	t.Run("takes a folder or a dangling link named as written, which lstat sees", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		for _, err := range []error{
			os.Mkdir(filepath.Join(dir, "a\u00A0b"), 0o755),
			os.WriteFile(filepath.Join(dir, "a b"), []byte("x"), 0o644),
			os.WriteFile(filepath.Join(dir, "c d"), []byte("x"), 0o644),
		} {
			if err != nil {
				t.Fatal(err)
			}
		}
		if got, want := lookUpLocal(t, "a\u00A0b", dir), filepath.Join(dir, "a\u00A0b"); got != want {
			t.Fatalf("dir lookUp = %q, want %q", got, want)
		}
		testenv.Symlink(t, "missing", filepath.Join(dir, "c\u00A0d"))
		if got, want := lookUpLocal(t, "c\u00A0d", dir), filepath.Join(dir, "c\u00A0d"); got != want {
			t.Fatalf("symlink lookUp = %q, want %q", got, want)
		}
		if got, want := mustResolveReadPath(t, "c\u00A0d", dir), filepath.Join(dir, "c\u00A0d"); got != want {
			t.Fatalf("resolveReadPath(symlink) = %q, want %q", got, want)
		}
	})

	t.Run("moves on only for absence (ENOENT): any other rejection, ENOTDIR too, ends the lookup on its spelling", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		candidates := mustCandidates(t, "a\u00A0b", dir)
		// The custom probe rejects with an explicit Node code. Windows syscall.ENOTDIR aliases ERROR_PATH_NOT_FOUND, which libuv translates to ENOENT.
		for _, code := range []string{"EIO", "ENOTDIR"} {
			var asked []string
			wantErr := &nodeerrno.FSError{Syscall: "lstat", Path: filepath.Join(dir, "a b"), Code: code}
			lookup, err := findExisting(t.Context(), candidates, func(candidate string) (string, bool, error) {
				asked = append(asked, candidate)
				if len(asked) == 1 {
					return "", false, &fs.PathError{Op: "lstat", Path: candidate, Err: syscall.ENOENT}
				}
				return "", false, wantErr
			})
			wantCand := PathCandidate{Spelling: "a b", AbsolutePath: filepath.Join(dir, "a b")}
			wantAsked := []string{filepath.Join(dir, "a\u00A0b"), filepath.Join(dir, "a b")}
			if err != nil || lookup.Kind != pathLookupFailed || lookup.Candidate != wantCand || lookup.Err != wantErr || !slices.Equal(asked, wantAsked) {
				t.Fatalf("%s: got (%+v, %v, asked=%v), want failed %+v err=%v asked=%v", code, lookup, err, asked, wantCand, wantErr, wantAsked)
			}
		}
	})

	t.Run("keeps a file URL drive in its forms", func(t *testing.T) {
		t.Parallel()
		got := mustCandidates(t, "file:///C:/notes/10%20AM.txt", t.TempDir())
		if len(got) < 2 || got[0].Spelling != "file:///C:/notes/10%20AM.txt" || got[1].Spelling != "file:///C:/notes/10%E2%80%AFAM.txt" {
			t.Fatalf("candidates = %+v", got)
		}
	})

	t.Run("varies a file URL decoded path, the URL as given first", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		got := mustCandidates(t, nodeurl.PathToFileURL(filepath.Join(dir, "caf\u00e9 10 AM.txt"), runtime.GOOS == "windows"), dir)
		places := make([]string, len(got))
		for i, c := range got {
			places[i] = c.AbsolutePath
		}
		if len(places) == 0 || places[0] != filepath.Join(dir, "caf\u00e9 10 AM.txt") ||
			!slices.Contains(places, filepath.Join(dir, "caf\u00e9 10\u202FAM.txt")) ||
			!slices.Contains(places, filepath.Join(dir, "cafe\u0301 10 AM.txt")) {
			t.Fatalf("places = %v", places)
		}
	})

	t.Run("keeps the first absence when every spelling misses", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		lookup, err := findExisting(t.Context(), mustCandidates(t, "a\u00A0b", dir), localEntry)
		if err != nil || lookup.Kind != pathLookupMissing || lookup.Candidate.Spelling != "a\u00A0b" ||
			lookup.Absence == nil || nodeErrorCode(lookup.Absence) != "ENOENT" || !strings.Contains(lookup.Absence.Error(), "a\u00A0b") {
			t.Fatalf("got (%+v, %v), want missing ENOENT naming a\\u00A0b", lookup, err)
		}
	})

	t.Run("stops once its signal aborts, before and between probes", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		candidates := mustCandidates(t, "a\u00A0b", dir)
		abortedCtx, cancelAborted := context.WithCancel(t.Context())
		cancelAborted()
		if _, err := findExisting(abortedCtx, candidates, localEntry); err == nil || err.Error() != "Operation aborted" {
			t.Fatalf("pre-aborted err = %v, want Operation aborted", err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var asked []string
		_, err := findExisting(ctx, candidates, func(candidate string) (string, bool, error) {
			asked = append(asked, candidate)
			cancel()
			return "", false, nil
		})
		if err == nil || err.Error() != "Operation aborted" || !slices.Equal(asked, []string{filepath.Join(dir, "a\u00A0b")}) {
			t.Fatalf("mid-probe got (err=%v, asked=%v), want Operation aborted after first probe", err, asked)
		}
	})
}
