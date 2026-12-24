// SPDX-License-Identifier: MIT

// Package git reads a repository as a review shows it: a branch's commits since it left the default branch, newest
// first, after the working copy (staged, unstaged and untracked changes together, the entry Working) while it has
// changes. A range's diff goes from the commit before its oldest end (the repository's empty tree before a root commit;
// HEAD before the working copy) to its newest end (the work tree for Working). A folder the range made with many files
// is one entry in place of its files.
//
// Ports apps/p4/plugins/git/backend.ts, and the shapes it answers from apps/p4/plugins/vcs/contract.ts.
package git

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// Working is the working copy's revision id: not a commit, so no hash can be it.
	Working = "working"
	// KindWorking and KindCommit are what an entry of a stack is.
	KindWorking = "working"
	KindCommit  = "commit"

	// StackMax is the most revisions a stack lists.
	StackMax = 200
	// FilesMax is the most files a range lists.
	FilesMax = 3000
	// NewFolderFiles is the fewest added files under a folder new in a range that make it one entry.
	NewFolderFiles = 100
	// PatchMax is the most bytes of a file's patch: a longer one is cut at a line and says so.
	PatchMax = 1024 * 1024
)

type (
	// Revision is one entry of a stack: a commit, or the working copy. At is when it was made, in epoch milliseconds.
	Revision struct {
		Revision string `json:"revision"`
		Kind     string `json:"kind"`
		Short    string `json:"short"`
		Title    string `json:"title"`
		Author   string `json:"author"`
		At       int64  `json:"at"`
	}
	// Base is the branch a stack is compared against, and the revision it left it at.
	Base struct {
		Name     string `json:"name"`
		Revision string `json:"revision"`
	}
	// Stack is a repository as a review shows it. Branch is "" on a detached head; Base is nil without one.
	Stack struct {
		Root      string     `json:"root"`
		Backend   string     `json:"backend"`
		Branch    string     `json:"branch"`
		Base      *Base      `json:"base"`
		Revisions []Revision `json:"revisions"`
		Cut       bool       `json:"cut"`
	}
	// Range is the changes from From to To, both entries of a stack and both included.
	Range struct{ From, To string }
	// ChangedFile is a file a range changed.
	ChangedFile struct {
		Path      string `json:"path"`
		Previous  string `json:"previous,omitempty"`
		Status    string `json:"status"`
		Additions int    `json:"additions"`
		Deletions int    `json:"deletions"`
		Binary    bool   `json:"binary"`
	}
	// NewFolder is a folder a range made holding many files: one entry with its count.
	NewFolder struct {
		Path  string `json:"path"`
		Files int    `json:"files"`
	}
	// ChangedFiles are the files a range changed and the new folders standing for theirs, each in path order.
	ChangedFiles struct {
		Files   []ChangedFile `json:"files"`
		Folders []NewFolder   `json:"folders"`
		Cut     bool          `json:"cut"`
	}
	// FilePatch is one file's patch for a range: a unified diff.
	FilePatch struct {
		Text string `json:"text"`
		Cut  bool   `json:"cut"`
	}
)

// Root finds the repository holding folder; "" outside any.
func Root(ctx context.Context, folder string) (string, error) {
	out, err := (&repository{dir: folder}).run(ctx, 64*1024, "rev-parse", "--show-toplevel")
	if err != nil || out.exitCode != 0 {
		return "", err
	}
	return filepath.FromSlash(strings.TrimRight(out.stdout, "\r\n")), nil
}

// baseCandidates are the candidates for a repository's default branch after origin/HEAD, in order.
var baseCandidates = []string{"origin/main", "origin/master", "main", "master"}

// StackOf reads repository root's stack.
func StackOf(ctx context.Context, root string) (*Stack, error) {
	r, err := open(ctx, root)
	if err != nil {
		return nil, err
	}
	stack := &Stack{Root: root, Backend: "git", Revisions: []Revision{}}
	branch, err := r.run(ctx, 4096, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		return nil, err
	}
	if branch.exitCode == 0 {
		stack.Branch = strings.TrimSpace(branch.stdout)
	}
	dirty, err := r.run(ctx, 1, "status", "--porcelain", "-z", "--untracked-files=normal")
	if err != nil {
		return nil, err
	}
	if dirty.stdout != "" {
		stack.Revisions = append(stack.Revisions, Revision{Revision: Working, Kind: KindWorking, At: time.Now().UnixMilli()})
	}
	head, err := r.commit(ctx, "HEAD")
	if err != nil || head == "" {
		return stack, err
	}
	if stack.Base, err = r.baseOf(ctx, stack.Branch); err != nil {
		return nil, err
	}
	span := "HEAD"
	if stack.Base != nil {
		span = stack.Base.Revision + "..HEAD"
	}
	log, err := r.must(ctx, 4*1024*1024, "log", logFormat, "-n", strconv.Itoa(StackMax+1), span, "--")
	if err != nil {
		return nil, err
	}
	commits := logRevisions(log.stdout)
	stack.Cut = len(commits) > StackMax
	stack.Revisions = append(stack.Revisions, commits[:min(len(commits), StackMax)]...)
	return stack, nil
}

// commit is the hash name stands for; "" for no commit.
func (r *repository) commit(ctx context.Context, name string) (string, error) {
	out, err := r.run(ctx, 4096, "rev-parse", "--verify", "--quiet", name+"^{commit}")
	if err != nil || out.exitCode != 0 {
		return "", err
	}
	return strings.TrimSpace(out.stdout), nil
}

// baseOf finds where the branch left the default branch: origin/HEAD's, else the first of baseCandidates that exists.
func (r *repository) baseOf(ctx context.Context, branch string) (*Base, error) {
	names := baseCandidates
	origin, err := r.run(ctx, 4096, "symbolic-ref", "--quiet", "--short", "refs/remotes/origin/HEAD")
	if err != nil {
		return nil, err
	}
	if origin.exitCode == 0 {
		names = append([]string{strings.TrimSpace(origin.stdout)}, names...)
	}
	for _, name := range names {
		// The branch is no base of itself: on a local `main` alone, its review reaches back through its history.
		if name == branch {
			continue
		}
		exists, err := r.commit(ctx, name)
		if err != nil {
			return nil, err
		}
		if exists == "" {
			continue
		}
		merge, err := r.run(ctx, 4096, "merge-base", "HEAD", name)
		if err != nil {
			return nil, err
		}
		if merge.exitCode == 0 {
			return &Base{Name: name, Revision: strings.TrimSpace(merge.stdout)}, nil
		}
	}
	return nil, nil
}

// commitID is a commit's id as a range names it: hexadecimal, so no argument of git's reads it as an option.
var commitID = regexp.MustCompile(`^[0-9a-f]{4,64}$`)

var errBadRevision = &Error{Message: "This range isn't part of the repository's revisions now: refresh."}

// endsOf gives what a range's diff compares: the tree before it, and its newest commit (none: the work tree).
func (r *repository) endsOf(ctx context.Context, span Range) ([]string, error) {
	for _, end := range []string{span.From, span.To} {
		if end != Working && !commitID.MatchString(end) {
			return nil, errBadRevision
		}
	}
	before := "HEAD"
	if span.From != Working {
		before = span.From + "^"
	}
	tree, err := r.commit(ctx, before)
	if err != nil {
		return nil, err
	}
	if tree == "" {
		// The commit before a root commit (or before the working copy of a repository without one): the empty tree.
		if span.From != Working {
			if exists, err := r.commit(ctx, span.From); err != nil {
				return nil, err
			} else if exists == "" {
				return nil, errBadRevision
			}
		}
		empty, err := r.must(ctx, 4096, "hash-object", "-t", "tree", os.DevNull)
		if err != nil {
			return nil, err
		}
		tree = strings.TrimSpace(empty.stdout)
	}
	if span.To == Working {
		return []string{tree}, nil
	}
	if exists, err := r.commit(ctx, span.To); err != nil {
		return nil, err
	} else if exists == "" {
		return nil, errBadRevision
	}
	return []string{tree, span.To}, nil
}

const listMax = 8 * 1024 * 1024

// Files lists the files span changed in repository root (folder: under it alone; "": everywhere), with the untracked
// ones when it ends at the working copy, a new folder of many files as one entry.
func Files(ctx context.Context, root string, span Range, folder string) (*ChangedFiles, error) {
	r, err := open(ctx, root)
	if err != nil {
		return nil, err
	}
	ends, err := r.endsOf(ctx, span)
	if err != nil {
		return nil, err
	}
	paths := []string{"--"}
	if folder != "" {
		paths = append(paths, folder)
	}
	diff := func(form string) (output, error) {
		return r.must(ctx, listMax, slices.Concat([]string{"diff", "--no-ext-diff", "--no-textconv", "-M", form, "-z"}, ends, paths)...)
	}
	statuses, err := diff("--name-status")
	if err != nil {
		return nil, err
	}
	counts, err := diff("--numstat")
	if err != nil {
		return nil, err
	}
	all := changedFiles(nameStatus(statuses.stdout), numStats(counts.stdout))
	untracked := map[string]bool{}
	if span.To == Working {
		others, err := r.must(ctx, listMax, append([]string{"ls-files", "--others", "--exclude-standard", "-z"}, paths...)...)
		if err != nil {
			return nil, err
		}
		for path := range strings.SplitSeq(others.stdout, "\x00") {
			if path != "" {
				untracked[path] = true
				all = append(all, ChangedFile{Path: path, Status: "added"})
			}
		}
	}
	made, err := r.newFolders(ctx, ends[0], all, folder)
	if err != nil {
		return nil, err
	}
	files, folders := grouped(all, made)
	count(root, files, untracked)
	sortFiles(files)
	return &ChangedFiles{
		Files:   files[:min(len(files), FilesMax)],
		Folders: folders[:min(len(folders), FilesMax)],
		Cut:     len(files) > FilesMax || len(folders) > FilesMax || statuses.cut || counts.cut,
	}, nil
}

// newFolders finds the topmost folders under within that tree before has none of, among those holding many of files, all
// added, with their counts. Asked depth by depth from the top: `ls-tree` given a folder and one inside it answers the
// inner one alone, and a new folder's inner ones need no asking.
func (r *repository) newFolders(ctx context.Context, before string, files []ChangedFile, within string) (map[string]int, error) {
	byDepth := newFolderCandidates(files, within)
	found := map[string]int{}
	for _, candidates := range byDepth {
		var asked []string
		for path := range candidates {
			if !underAny(path, found) {
				asked = append(asked, path)
			}
		}
		if len(asked) == 0 {
			continue
		}
		out, err := r.must(ctx, 4*1024*1024, append([]string{"ls-tree", "-d", "--name-only", "-z", before, "--"}, asked...)...)
		if err != nil {
			return nil, err
		}
		existed := strings.Split(out.stdout, "\x00")
		for _, path := range asked {
			if !slices.Contains(existed, path) {
				found[path] = candidates[path]
			}
		}
	}
	return innermostOf(found, byDepth), nil
}

const (
	countedMax    = 200
	countedBytes  = 1024 * 1024
	countedAtOnce = 8
)

// count counts the lines of the first countedMax untracked of files (git counts the tracked ones), a few at a time.
func count(root string, files []ChangedFile, untracked map[string]bool) {
	var readers sync.WaitGroup
	slots := make(chan struct{}, countedAtOnce)
	reads := 0
	for i := range files {
		if !untracked[files[i].Path] {
			continue
		}
		if reads++; reads > countedMax {
			break
		}
		slots <- struct{}{}
		readers.Go(func() {
			countLines(root, &files[i])
			<-slots
		})
	}
	readers.Wait()
}

// countLines counts the lines of file, when it is a small text file.
func countLines(root string, file *ChangedFile) {
	full := filepath.Join(root, filepath.FromSlash(file.Path))
	info, err := os.Lstat(full)
	if err != nil || !info.Mode().IsRegular() || info.Size() > countedBytes {
		return
	}
	text, err := os.ReadFile(full)
	if err != nil {
		return
	}
	if bytes.IndexByte(text, 0) >= 0 {
		file.Binary = true
		return
	}
	file.Additions = bytes.Count(text, []byte("\n"))
	if len(text) > 0 && text[len(text)-1] != '\n' {
		file.Additions++
	}
}

// Patch reads file path's patch for span; an untracked file's against nothing. previous is its path before a rename or
// copy ("": none); full asks for all its context.
func Patch(ctx context.Context, root string, span Range, path, previous string, full bool) (*FilePatch, error) {
	r, err := open(ctx, root)
	if err != nil {
		return nil, err
	}
	ends, err := r.endsOf(ctx, span)
	if err != nil {
		return nil, err
	}
	lines := "--unified=3"
	if full {
		lines = "--unified=1000000000"
	}
	flags := []string{"--no-color", "--no-ext-diff", "--no-textconv", "-M", lines}
	if span.To == Working {
		untracked, err := r.must(ctx, 64*1024, "ls-files", "--others", "--exclude-standard", "-z", "--", path)
		if err != nil {
			return nil, err
		}
		if untracked.stdout == path+"\x00" {
			// `--no-index` exits 1 when the files differ: that is its answer, not a failure.
			out, err := r.run(ctx, PatchMax, slices.Concat([]string{"diff", "--no-index"}, flags, []string{"--", os.DevNull, path})...)
			if err == nil && out.exitCode > 1 {
				err = failed(strings.TrimSpace(out.stderr))
			}
			return patchOf(out), err
		}
	}
	paths := []string{"--", path}
	if previous != "" {
		paths = []string{"--", previous, path}
	}
	out, err := r.must(ctx, PatchMax, slices.Concat([]string{"diff"}, flags, ends, paths)...)
	return patchOf(out), err
}

func patchOf(out output) *FilePatch {
	if out.cut {
		out.stdout = out.stdout[:strings.LastIndexByte(out.stdout, '\n')+1]
	}
	return &FilePatch{Text: out.stdout, Cut: out.cut}
}

// Stamp stands for what a review of repository root shows: it changes with the branch, a commit, the default branch and
// any changed file's text, so a page can ask for it alone and read the rest when it differs.
func Stamp(ctx context.Context, root string) (string, error) {
	r, err := open(ctx, root)
	if err != nil {
		return "", err
	}
	status, err := r.must(ctx, listMax, "status", "--porcelain=v2", "--branch", "-z", "--untracked-files=all", "--no-renames")
	if err != nil {
		return "", err
	}
	refs, err := r.must(ctx, 64*1024, "for-each-ref", "--format=%(objectname) %(refname)",
		"refs/remotes/origin/HEAD", "refs/remotes/origin/main", "refs/remotes/origin/master", "refs/heads/main", "refs/heads/master")
	if err != nil {
		return "", err
	}
	sum := sha256.New()
	_, _ = fmt.Fprint(sum, root, "\x00", refs.stdout, "\x00", status.stdout)
	for i, entry := range strings.Split(status.stdout, "\x00") {
		if i > FilesMax {
			break
		}
		// "1 XY sub mH mI mW hH hI path", "u XY sub m1 m2 m3 mW h1 h2 h3 path" and "? path".
		fields := map[byte]int{'1': 9, 'u': 11, '?': 2}
		if entry == "" || fields[entry[0]] == 0 {
			continue
		}
		parts := strings.SplitN(entry, " ", fields[entry[0]])
		if info, err := os.Lstat(filepath.Join(root, filepath.FromSlash(parts[len(parts)-1]))); err == nil {
			_, _ = fmt.Fprint(sum, "\x00", i, " ", info.Size(), " ", info.ModTime().UnixNano())
		}
	}
	return hex.EncodeToString(sum.Sum(nil)[:16]), nil
}
