// SPDX-License-Identifier: MIT

package git

import (
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// gitIn runs git in dir with a fixed author, so the tests need no configuration of the machine's.
func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=Ann", "GIT_AUTHOR_EMAIL=ann@example.com", "GIT_COMMITTER_NAME=Ann",
		"GIT_COMMITTER_EMAIL=ann@example.com", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func write(t *testing.T, dir, path, text string) {
	t.Helper()
	full := filepath.Join(dir, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// folder is a temporary one, placed through its links as git answers it.
func folder(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// topic is upstream's repository (git/test/backend.test.ts): two commits off main, an edit and a new file.
func topic(t *testing.T) string {
	t.Helper()
	dir := folder(t)
	gitIn(t, dir, "init", "-q", "-b", "main")
	write(t, dir, "a.txt", "one\ntwo\nthree\n")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-qm", "Base")
	gitIn(t, dir, "switch", "-qc", "topic")
	write(t, dir, "a.txt", "one\n2\nthree\n")
	gitIn(t, dir, "commit", "-qam", "Change two")
	write(t, dir, "b.txt", "bee\n")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-qm", "Add b")
	write(t, dir, "a.txt", "one\n2\nthree\nfour\n")
	write(t, dir, "new.txt", "fresh\n")
	return dir
}

func files(t *testing.T, root string, span Range, within string) *ChangedFiles {
	t.Helper()
	changed, err := Files(t.Context(), root, span, within)
	if err != nil {
		t.Fatal(err)
	}
	return changed
}

func lines(changed []ChangedFile) []string {
	found := []string{}
	for _, f := range changed {
		found = append(found, fmt.Sprintf("%s %s +%d -%d", f.Path, f.Status, f.Additions, f.Deletions))
	}
	return found
}

func equal(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s:\n got %v\nwant %v", what, got, want)
	}
}

func patch(t *testing.T, root string, span Range, path, previous string, full bool) string {
	t.Helper()
	out, err := Patch(t.Context(), root, span, path, previous, full)
	if err != nil {
		t.Fatal(err)
	}
	return out.Text
}

func contains(t *testing.T, text string, want ...string) {
	t.Helper()
	for _, line := range want {
		if !slices.Contains(strings.Split(text, "\n"), line) {
			t.Errorf("no line %q in\n%s", line, text)
		}
	}
}

func TestBackendReadsABranch(t *testing.T) {
	root := topic(t)
	found, err := Root(t.Context(), root)
	equal(t, "root", []any{found, err}, []any{root, nil})
	found, err = Root(t.Context(), folder(t))
	equal(t, "no root", []any{found, err}, []any{"", nil})

	stack, err := StackOf(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "branch", []string{stack.Branch, stack.Base.Name}, []string{"topic", "main"})
	var titles []string
	for _, r := range stack.Revisions {
		titles = append(titles, r.Kind+" "+r.Title)
	}
	equal(t, "revisions", titles, []string{"working ", "commit Add b", "commit Change two"})

	all := Range{From: stack.Revisions[2].Revision, To: Working}
	equal(t, "all changes", lines(files(t, root, all, "").Files), []string{"a.txt modified +2 -1", "b.txt added +1 -0", "new.txt added +1 -0"})

	one := Range{From: all.From, To: all.From}
	equal(t, "one commit", lines(files(t, root, one, "").Files), []string{"a.txt modified +1 -1"})
	text := patch(t, root, one, "a.txt", "", false)
	contains(t, text, "-two", "+2")
	if strings.Contains(text, "four") {
		t.Errorf("a commit's patch holds the working copy:\n%s", text)
	}

	working := Range{From: Working, To: Working}
	equal(t, "uncommitted", lines(files(t, root, working, "").Files), []string{"a.txt modified +1 -0", "new.txt added +1 -0"})
	contains(t, patch(t, root, working, "new.txt", "", false), "new file mode 100644", "+fresh")
	contains(t, patch(t, root, working, "a.txt", "", true), " one", "+four")

	for _, bad := range []Range{{"--output=x", Working}, {"abcdef12", Working}, {Working, "abcdef12"}} {
		if _, err := Files(t.Context(), root, bad, ""); err != errBadRevision {
			t.Errorf("range %v: %v", bad, err)
		}
	}
}

func TestBackendReadsARepositoryWithoutACommit(t *testing.T) {
	root := folder(t)
	gitIn(t, root, "init", "-q", "-b", "main")
	stack, err := StackOf(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "empty", []any{stack.Branch, stack.Base, len(stack.Revisions)}, []any{"main", (*Base)(nil), 0})
	write(t, root, "a.txt", "one\ntwo")
	write(t, root, "b.bin", "\x00")
	working := Range{From: Working, To: Working}
	changed := files(t, root, working, "").Files
	equal(t, "files", lines(changed), []string{"a.txt added +2 -0", "b.bin added +0 -0"})
	equal(t, "binary", changed[1].Binary, true)
	gitIn(t, root, "add", "a.txt")
	contains(t, patch(t, root, working, "a.txt", "", false), "+one", "+two")
	gitIn(t, root, "commit", "-qm", "First")
	head := strings.TrimSpace(gitIn(t, root, "rev-parse", "HEAD"))
	equal(t, "a root commit", lines(files(t, root, Range{From: head, To: head}, "").Files), []string{"a.txt added +2 -0"})
}

func TestBackendListsANewFolderOfManyFilesAsOne(t *testing.T) {
	root := folder(t)
	gitIn(t, root, "init", "-q", "-b", "main")
	write(t, root, "src/a.ts", "one\n")
	gitIn(t, root, "add", "-A")
	gitIn(t, root, "commit", "-qm", "Base")
	for at := range NewFolderFiles {
		write(t, root, fmt.Sprintf("out/run/%d.json", at), "{}\n")
	}
	write(t, root, "out/README.md", "runs\n")
	write(t, root, "src/b.ts", "new\n")
	write(t, root, "src/a.ts", "one\ntwo\n")
	working := Range{From: Working, To: Working}
	top := files(t, root, working, "")
	equal(t, "files", lines(top.Files), []string{"src/a.ts modified +1 -0", "src/b.ts added +1 -0"})
	equal(t, "folders", top.Folders, []NewFolder{{Path: "out", Files: NewFolderFiles + 1}})
	inner := files(t, root, working, "out")
	equal(t, "inner files", lines(inner.Files), []string{"out/README.md added +1 -0"})
	equal(t, "inner folders", inner.Folders, []NewFolder{{Path: "out/run", Files: NewFolderFiles}})
	gitIn(t, root, "add", "-A")
	gitIn(t, root, "commit", "-qm", "Runs")
	head := strings.TrimSpace(gitIn(t, root, "rev-parse", "HEAD"))
	equal(t, "committed", files(t, root, Range{From: head, To: head}, "").Folders, []NewFolder{{Path: "out", Files: NewFolderFiles + 1}})
	for at := range NewFolderFiles {
		write(t, root, fmt.Sprintf("out/run/more-%d.json", at), "{}\n")
	}
	more := files(t, root, working, "")
	equal(t, "in a folder that existed", []int{len(more.Files), len(more.Folders)}, []int{NewFolderFiles, 0})
}

func TestBackendReadsARenameAndACutPatch(t *testing.T) {
	root := topic(t)
	gitIn(t, root, "mv", "b.txt", "c d.txt")
	working := Range{From: Working, To: Working}
	changed := files(t, root, working, "").Files
	equal(t, "rename", []string{changed[1].Path, changed[1].Previous, changed[1].Status}, []string{"c d.txt", "b.txt", "renamed"})
	contains(t, patch(t, root, working, "c d.txt", "b.txt", false), "rename from b.txt", "rename to c d.txt")
	write(t, root, "new.txt", strings.Repeat("0123456789\n", PatchMax/10))
	out, err := Patch(t.Context(), root, working, "new.txt", "", false)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "cut at a line", []bool{out.Cut, strings.HasSuffix(out.Text, "+0123456789\n"), len(out.Text) <= PatchMax}, []bool{true, true, true})
}

// A repository's own configuration names no program that a review runs.
func TestBackendRunsNoFilterOfTheRepository(t *testing.T) {
	root := topic(t)
	ran := filepath.Join(folder(t), "ran")
	gitIn(t, root, "config", "filter.own.clean", "touch "+filepath.ToSlash(ran)+"; cat")
	gitIn(t, root, "config", "filter.own.required", "true")
	gitIn(t, root, "config", "diff.external", "touch "+filepath.ToSlash(ran))
	gitIn(t, root, "config", "core.fsmonitor", "touch "+filepath.ToSlash(ran))
	// A signed commit makes log run the program that checks it, where the repository asks for that.
	checks := filepath.Join(folder(t), "gpg")
	if err := os.WriteFile(checks, []byte("#!/bin/sh\ntouch '"+filepath.ToSlash(ran)+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	gitIn(t, root, "config", "gpg.program", filepath.ToSlash(checks))
	gitIn(t, root, "config", "log.showSignature", "true")
	head := gitIn(t, root, "cat-file", "commit", "HEAD")
	signed := filepath.Join(folder(t), "commit")
	if err := os.WriteFile(signed, []byte(strings.Replace(head, "\n\n", "\ngpgsig -----BEGIN PGP SIGNATURE-----\n \n x\n -----END PGP SIGNATURE-----\n\n", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	gitIn(t, root, "update-ref", "HEAD", strings.TrimSpace(gitIn(t, root, "hash-object", "-t", "commit", "-w", signed)))
	write(t, root, ".gitattributes", "*.txt filter=own\n")
	working := Range{From: Working, To: Working}
	if _, err := StackOf(t.Context(), root); err != nil {
		t.Fatal(err)
	}
	files(t, root, working, "")
	contains(t, patch(t, root, working, "a.txt", "", false), "+four")
	if _, err := Stamp(t.Context(), root); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(ran); !os.IsNotExist(err) {
		t.Errorf("a program of the repository's ran: %v", err)
	}
}

// The stamp is one value while nothing changes, and another after each change a review shows.
func TestStampChangesWithWhatAReviewShows(t *testing.T) {
	root := topic(t)
	stamp := func() string {
		t.Helper()
		value, err := Stamp(t.Context(), root)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	last := stamp()
	equal(t, "nothing changed", stamp(), last)
	for _, step := range []struct {
		what string
		do   func()
	}{
		{"an edit of a changed file", func() { write(t, root, "a.txt", "one\n2\nthree\nfour and more\n") }},
		{"an edit of an untracked file", func() { write(t, root, "new.txt", "fresher\n") }},
		{"a file in a new folder", func() { write(t, root, "deep/er/x.txt", "x\n") }},
		{"another beside it", func() { write(t, root, "deep/er/y.txt", "y\n") }},
		{"a commit", func() { gitIn(t, root, "add", "-A"); gitIn(t, root, "commit", "-qm", "More") }},
		{"a branch", func() { gitIn(t, root, "switch", "-qc", "other") }},
		{"the default branch", func() { gitIn(t, root, "branch", "-f", "main", "HEAD~1") }},
	} {
		step.do()
		now := stamp()
		if now == last {
			t.Errorf("%s left the stamp as it was", step.what)
		}
		last = now
	}
}

func TestGitsOutputRead(t *testing.T) {
	log := logRevisions("aaa\x00a1\x00Ann\x001700000000\x00First line\x1e\nbbb\x00b1\x00Bo\x001700000100\x00Second\x1e\n")
	equal(t, "log", log, []Revision{
		{Revision: "aaa", Kind: "commit", Short: "a1", Title: "First line", Author: "Ann", At: 1_700_000_000_000},
		{Revision: "bbb", Kind: "commit", Short: "b1", Title: "Second", Author: "Bo", At: 1_700_000_100_000},
	})
	equal(t, "statuses", nameStatus("M\x00src/a.ts\x00R087\x00old.md\x00new.md\x00A\x00b.ts\x00D\x00c.ts\x00"), []nameChange{
		{status: "modified", path: "src/a.ts"}, {status: "renamed", path: "new.md", previous: "old.md"},
		{status: "added", path: "b.ts"}, {status: "deleted", path: "c.ts"},
	})
	equal(t, "counts", numStats("3\t1\tsrc/a.ts\x000\t0\t\x00old.md\x00new.md\x00-\t-\tlogo.png\x00"), map[string]numStat{
		"src/a.ts": {additions: 3, deletions: 1}, "new.md": {}, "logo.png": {binary: true},
	})
	merged := changedFiles([]nameChange{{"modified", "z.ts", ""}, {"added", "logo.png", ""}, {"renamed", "b.md", "a.md"}}, numStats("2\t2\tz.ts\x00-\t-\tlogo.png\x00"))
	equal(t, "merged", merged, []ChangedFile{
		{Path: "b.md", Status: "renamed", Previous: "a.md"}, {Path: "logo.png", Status: "added", Binary: true},
		{Path: "z.ts", Status: "modified", Additions: 2, Deletions: 2},
	})
}

// Ports apps/p4/plugins/git/test/new-folders.test.ts.
func TestNewFolders(t *testing.T) {
	const n = NewFolderFiles
	added := func(folder string, count int) []ChangedFile {
		found := make([]ChangedFile, count)
		for at := range found {
			found[at] = ChangedFile{Path: fmt.Sprintf("%s/f%d.json", folder, at), Status: "added", Additions: 1}
		}
		return found
	}
	edit := ChangedFile{Path: "src/a.ts", Status: "modified", Additions: 1, Deletions: 1}
	equal(t, "by depth", newFolderCandidates(slices.Concat(added("eval/out/run1", n), added("src/new", 3), []ChangedFile{edit}), ""),
		[]map[string]int{{"eval": n}, {"eval/out": n}, {"eval/out/run1": n}})
	touched := edit
	touched.Path = "eval/README.md"
	equal(t, "another change under it", len(newFolderCandidates(append(added("eval", n), touched), "")), 0)
	below := newFolderCandidates(append(added("eval/out/run1", n), added("eval/out/run2", n)...), "eval/out")
	equal(t, "below the one asked", []any{len(below), slices.Sorted(maps.Keys(below[0]))}, []any{1, []string{"eval/out/run1", "eval/out/run2"}})
	kept, folders := grouped(append(added("eval/out", n), edit), map[string]int{"eval": n})
	equal(t, "kept", kept, []ChangedFile{edit})
	equal(t, "folders", folders, []NewFolder{{Path: "eval", Files: n}})
	chain := newFolderCandidates(append(added("eval/prompt-cull/out/a", n), added("eval/prompt-cull/out/b", 3)...), "")
	equal(t, "a chain", innermostOf(map[string]int{"eval": n + 3}, chain), map[string]int{"eval/prompt-cull/out": n + 3})
	set := map[string]int{"eval": 1}
	equal(t, "under", []bool{underAny("eval/a.json", set), underAny("evaluate/a.json", set), underAny("eval", set)}, []bool{true, false, false})
}
