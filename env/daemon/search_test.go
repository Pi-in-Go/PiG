package daemon

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

// Pi test: packages/env/daemon/src/search.rs (mod tests).

type searchTreeFixture struct {
	t    *testing.T
	root string
}

func newSearchTree(t *testing.T, files ...string) *searchTreeFixture {
	t.Helper()
	isolated := t.TempDir()
	t.Setenv("HOME", isolated)
	t.Setenv("USERPROFILE", isolated)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(isolated, "config"))
	t.Setenv("GIT_CONFIG_GLOBAL", "")
	t.Setenv("GIT_CONFIG_SYSTEM", filepath.Join(isolated, "no-system-gitconfig"))
	tree := &searchTreeFixture{t: t, root: filepath.Join(t.TempDir(), "tree")}
	if err := os.MkdirAll(tree.root, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		tree.write(file, "")
	}
	return tree
}

func (f *searchTreeFixture) write(path, content string) {
	f.t.Helper()
	full := filepath.Join(f.root, filepath.FromSlash(path))
	if strings.HasSuffix(path, "/") {
		if err := os.MkdirAll(full, 0o755); err != nil {
			f.t.Fatal(err)
		}
		return
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func defaultSearchOptions() searchOptions {
	return searchOptions{
		gitignore:  true,
		maxEntries: 500_000,
	}
}

// open starts one walker, so the order of reads is the queue's.
func (f *searchTreeFixture) open(options searchOptions) *fileSearch {
	f.t.Helper()
	search := startSearch(f.root, options, 1)
	f.t.Cleanup(search.close)
	settleSearch(f.t, search)
	return search
}

func settleSearch(t *testing.T, search *fileSearch) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !search.complete() {
		if time.Now().After(deadline) {
			t.Fatal("search walk did not settle before deadline")
		}
		time.Sleep(time.Millisecond)
	}
}

type searchQueryResult struct {
	Matches   []searchMatchResult `json:"matches"`
	Scanned   int                 `json:"scanned"`
	Complete  bool                `json:"complete"`
	Truncated bool                `json:"truncated"`
}

type searchMatchResult struct {
	Path  string   `json:"path"`
	Dir   bool     `json:"dir"`
	Marks []uint64 `json:"marks"`
}

func querySearch(t *testing.T, search *fileSearch, query string, limit int) searchQueryResult {
	t.Helper()
	raw, failure := search.query(Object{"query": query, "limit": float64(limit)})
	if failure != nil {
		t.Fatalf("query(%q, %d): %v", query, limit, failure)
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		t.Fatalf("marshal query(%q, %d): %v", query, limit, err)
	}
	var decoded searchQueryResult
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("unmarshal query(%q, %d): %v", query, limit, err)
	}
	return decoded
}

// searchMarked returns the matched characters of each result, in brackets.
func searchMarked(t *testing.T, search *fileSearch, query string, limit int) []string {
	t.Helper()
	result := querySearch(t, search, query, limit)
	out := make([]string, 0, len(result.Matches))
	for _, entry := range result.Matches {
		var text strings.Builder
		var offset uint64
		for _, r := range entry.Path {
			if slices.Contains(entry.Marks, offset) {
				text.WriteByte('[')
				text.WriteRune(r)
				text.WriteByte(']')
			} else {
				text.WriteRune(r)
			}
			offset += uint64(utf16.RuneLen(r))
		}
		out = append(out, text.String())
	}
	return out
}

func searchPaths(t *testing.T, search *fileSearch, query string, limit int) []string {
	t.Helper()
	result := querySearch(t, search, query, limit)
	out := make([]string, 0, len(result.Matches))
	for _, entry := range result.Matches {
		if entry.Dir {
			out = append(out, entry.Path+"/")
		} else {
			out = append(out, entry.Path)
		}
	}
	return out
}

// Rust: an_exact_folder_name_comes_first_then_file_names
func TestSearchExactFolderNameComesFirstThenFileNames(t *testing.T) {
	tree := newSearchTree(
		t,
		".cache/x/Development-notes/a",
		"Development/pi/README.md",
		"Development/pi/DEVELOPMENT.md",
		"Documents/devel.txt",
	)
	search := tree.open(defaultSearchOptions())
	found := searchPaths(t, search, "Development", 3)
	if len(found) < 2 || found[0] != "Development/" || found[1] != "Development/pi/DEVELOPMENT.md" {
		t.Fatalf("found = %q, want first two [\"Development/\" \"Development/pi/DEVELOPMENT.md\"]", found)
	}
}

// Rust: a_shallow_name_starting_with_the_query_comes_before_deeper_ones_named_so
func TestSearchShallowNameStartingWithQueryComesBeforeDeeperOnes(t *testing.T) {
	tree := newSearchTree(
		t,
		"Development/pi/apps/p2/DEV.md",
		"Development/other/src/dev.js",
		"Documents/notes.txt",
	)
	search := tree.open(defaultSearchOptions())
	want := []string{
		"Development/",
		"Development/other/src/dev.js",
		"Development/pi/apps/p2/DEV.md",
	}
	if got := searchPaths(t, search, "Dev", 3); !slices.Equal(got, want) {
		t.Fatalf("paths(Dev) = %q, want %q", got, want)
	}
}

// Rust: at_the_same_depth_a_name_that_is_the_query_comes_before_one_starting_with_it
func TestSearchAtSameDepthExactNameComesBeforePrefix(t *testing.T) {
	tree := newSearchTree(t, "src/indexer.ts", "src/index.ts", "src/zindex.ts")
	search := tree.open(defaultSearchOptions())
	want := []string{"src/index.ts", "src/indexer.ts"}
	if got := searchPaths(t, search, "index", 2); !slices.Equal(got, want) {
		t.Fatalf("paths(index) = %q, want %q", got, want)
	}
}

// Rust: file_names_outrank_many_folders_of_the_same_name
func TestSearchFileNamesOutrankManyFoldersOfSameName(t *testing.T) {
	files := []string{"feature/src/ChatViewModel.kt", "viewmodel/build.gradle"}
	for i := range 40 {
		files = append(files, fmt.Sprintf("parent-%d/viewmodel/", i))
	}
	tree := newSearchTree(t, files...)
	search := tree.open(defaultSearchOptions())
	want := []string{"viewmodel/", "feature/src/ChatViewModel.kt"}
	if got := searchPaths(t, search, "ViewModel", 2); !slices.Equal(got, want) {
		t.Fatalf("paths(ViewModel) = %q, want %q", got, want)
	}
	wantVM := []string{"feature/src/ChatViewModel.kt"}
	if got := searchPaths(t, search, "VM", 1); !slices.Equal(got, wantVM) {
		t.Fatalf("paths(VM) = %q, want %q", got, wantVM)
	}
}

// Rust: names_the_query_is_scattered_over_rank_by_their_path
func TestSearchScatteredQueryRanksByPath(t *testing.T) {
	tree := newSearchTree(t, "Photos/database/DataModelVersion.plist", "Development/pi/x")
	search := tree.open(defaultSearchOptions())
	want := []string{"Development/pi/"}
	if got := searchPaths(t, search, "devpi", 1); !slices.Equal(got, want) {
		t.Fatalf("paths(devpi) = %q, want %q", got, want)
	}
}

// Rust: descendants_of_a_matching_folder_rank_by_their_own_name
func TestSearchDescendantsOfMatchingFolderRankByOwnName(t *testing.T) {
	tree := newSearchTree(
		t,
		"Development/a/b/c.txt",
		"Development/a/notes.md",
		"deep/x/y/README",
		"docs/README.md",
		"Development/a/development-notes.md",
	)
	search := tree.open(defaultSearchOptions())
	wantDev := []string{"Development/", "Development/a/development-notes.md"}
	if got := searchPaths(t, search, "Development", 10); !slices.Equal(got, wantDev) {
		t.Fatalf("paths(Development) = %q, want %q", got, wantDev)
	}
	wantReadme := []string{"docs/README.md", "deep/x/y/README"}
	if got := searchPaths(t, search, "readme", 10); !slices.Equal(got, wantReadme) {
		t.Fatalf("paths(readme) = %q, want %q", got, wantReadme)
	}
}

// Rust: a_folder_whose_name_matches_well_ranks_with_such_files
func TestSearchWellMatchingFolderRanksWithFiles(t *testing.T) {
	tree := newSearchTree(t, "p2/docs/plugin-hooks.md", "p2/plugins/x/worker.ts")
	search := tree.open(defaultSearchOptions())
	want := []string{"p2/plugins/"}
	if got := searchPaths(t, search, "p2/plug", 1); !slices.Equal(got, want) {
		t.Fatalf("paths(p2/plug) = %q, want %q", got, want)
	}
}

// Rust: a_named_directory_scopes_the_query_and_lists_its_entries
func TestSearchNamedDirectoryScopesQueryAndListsEntries(t *testing.T) {
	tree := newSearchTree(
		t,
		"Development/pi/packages/tui/src/index.ts",
		"Development/pi/README.md",
		"Development/other/packages/x.ts",
		"packages/root.ts",
		"Development/.hidden",
	)
	search := tree.open(defaultSearchOptions())
	wantDir := []string{
		"Development/other/",
		"Development/pi/",
		"Development/.hidden",
	}
	if got := searchPaths(t, search, "Development/", 10); !slices.Equal(got, wantDir) {
		t.Fatalf("paths(Development/) = %q, want %q", got, wantDir)
	}
	wantPack := []string{"Development/pi/packages/"}
	if got := searchPaths(t, search, "development/pi/pack", 1); !slices.Equal(got, wantPack) {
		t.Fatalf("paths(development/pi/pack) = %q, want %q", got, wantPack)
	}
	// No directory of that name: the whole path is matched.
	wantReadme := []string{"Development/pi/README.md"}
	if got := searchPaths(t, search, "dev/pi/readme", 1); !slices.Equal(got, wantReadme) {
		t.Fatalf("paths(dev/pi/readme) = %q, want %q", got, wantReadme)
	}
	// A directory found, the next segment not: the rest is matched below the one found.
	wantTui := []string{"Development/pi/packages/tui/"}
	if got := searchPaths(t, search, "Development/pi/pkgs/tui", 1); !slices.Equal(got, wantTui) {
		t.Fatalf("paths(Development/pi/pkgs/tui) = %q, want %q", got, wantTui)
	}
	wantRoot := []string{"Development/", "packages/"}
	if got := searchPaths(t, search, "", 2); !slices.Equal(got, wantRoot) {
		t.Fatalf("paths('') = %q, want %q", got, wantRoot)
	}
}

// Rust: marks_the_matched_characters_in_utf16_offsets
func TestSearchMarksMatchedCharactersInUTF16Offsets(t *testing.T) {
	tree := newSearchTree(
		t,
		"src/ChatViewModel.kt",
		"Développement/pi/x.md",
		"docs/a/notes.md",
		"a😀b/y.md",
	)
	search := tree.open(defaultSearchOptions())
	// Ranked by its name: the name's characters.
	if got, want := searchMarked(t, search, "vm", 1), []string{"src/Chat[V]iew[M]odel.kt"}; !slices.Equal(got, want) {
		t.Fatalf("marked(vm) = %q, want %q", got, want)
	}
	// A path query: the path's characters; the named folder is matched whole.
	if got, want := searchMarked(t, search, "dpx", 1), []string{"[D]éveloppement/[p]i/[x].md"}; !slices.Equal(got, want) {
		t.Fatalf("marked(dpx) = %q, want %q", got, want)
	}
	// Offsets count UTF-16 units: the emoji takes two.
	if got, want := searchMarked(t, search, "by", 1), []string{"a😀[b]/[y].md"}; !slices.Equal(got, want) {
		t.Fatalf("marked(by) = %q, want %q", got, want)
	}
	if got, want := searchMarked(t, search, "docs/nts", 1), []string{"[d][o][c][s][/]a/[n]o[t]e[s].md"}; !slices.Equal(got, want) {
		t.Fatalf("marked(docs/nts) = %q, want %q", got, want)
	}
	if got, want := searchMarked(t, search, "docs/", 1), []string{"[d][o][c][s][/]a"}; !slices.Equal(got, want) {
		t.Fatalf("marked(docs/) = %q, want %q", got, want)
	}
}

// Rust: deferred_directories_are_read_once_a_query_names_them
func TestSearchDeferredDirectoriesReadOnceQueryNamesThem(t *testing.T) {
	tree := newSearchTree(
		t,
		"node_modules/left-pad/index.js",
		"App.app/Contents/x",
		"src/a.ts",
	)
	options := defaultSearchOptions()
	options.deferNames = []string{"node_modules", "*.app"}
	search := tree.open(options)
	if got := searchPaths(t, search, "index", 5); len(got) != 0 {
		t.Fatalf("paths(index) before focus = %q, want empty", got)
	}
	if got, want := searchPaths(t, search, "node", 5), []string{"node_modules/"}; !slices.Equal(got, want) {
		t.Fatalf("paths(node) = %q, want %q", got, want)
	}
	// Naming it reads it; the walk was over, so a walker starts again.
	searchPaths(t, search, "node_modules/", 5)
	settleSearch(t, search)
	if got, want := searchPaths(t, search, "node_modules/", 5), []string{"node_modules/left-pad/"}; !slices.Equal(got, want) {
		t.Fatalf("paths(node_modules/) = %q, want %q", got, want)
	}
	if got, want := searchPaths(t, search, "index", 5), []string{"node_modules/left-pad/index.js"}; !slices.Equal(got, want) {
		t.Fatalf("paths(index) after focus = %q, want %q", got, want)
	}
	if got := searchPaths(t, search, "Contents", 5); len(got) != 0 {
		t.Fatalf("paths(Contents) = %q, want empty", got)
	}
}

// Rust: hidden_directories_are_read_after_deeper_visible_ones
func TestSearchHiddenDirectoriesReadAfterDeeperVisibleOnes(t *testing.T) {
	tree := newSearchTree(t, ".cache/a/b/c", "x/y/z/w")
	options := defaultSearchOptions()
	options.maxEntries = 5
	search := tree.open(options)
	search.mu.RLock()
	truncated := search.corpus.truncated
	listed := make([]string, len(search.corpus.entries))
	for i := range search.corpus.entries {
		listed[i] = search.corpus.path(uint32(i))
	}
	search.mu.RUnlock()
	if !truncated {
		t.Fatalf("truncated = false, want true (listed = %q)", listed)
	}
	if !slices.Contains(listed, "x/y/z") {
		t.Fatalf("listed = %q, want it to contain %q", listed, "x/y/z")
	}
	if slices.Contains(listed, ".cache/a/b") {
		t.Fatalf("listed = %q, want it not to contain %q", listed, ".cache/a/b")
	}
}

// Rust: skips_what_git_ignores_only_in_work_trees
func TestSearchSkipsWhatGitIgnoresOnlyInWorkTrees(t *testing.T) {
	tree := newSearchTree(t, "keep.txt", "out/x.js", "sub/drop.log", "sub/keep.log")
	tree.write(".gitignore", "out/\n*.log\n")
	tree.write("sub/.gitignore", "!keep.log\n")
	search := tree.open(defaultSearchOptions())
	if got, want := searchPaths(t, search, "x.js", 5), []string{"out/x.js"}; !slices.Equal(got, want) {
		t.Fatalf("paths(x.js) outside work tree = %q, want %q", got, want)
	}
	tree.write(".git/HEAD", "ref: refs/heads/main\n")
	search = tree.open(defaultSearchOptions())
	if got := searchPaths(t, search, "x.js", 5); len(got) != 0 {
		t.Fatalf("paths(x.js) inside work tree = %q, want empty", got)
	}
	if got, want := searchPaths(t, search, "log", 5), []string{"sub/keep.log"}; !slices.Equal(got, want) {
		t.Fatalf("paths(log) inside work tree = %q, want %q", got, want)
	}
	if got := searchPaths(t, search, "HEAD", 5); len(got) != 0 {
		t.Fatalf("paths(HEAD) inside work tree = %q, want empty", got)
	}
	// A subdirectory of a work tree applies the rules of its parents.
	sub := startSearch(filepath.Join(tree.root, "sub"), defaultSearchOptions(), 1)
	t.Cleanup(sub.close)
	settleSearch(t, sub)
	if got, want := searchPaths(t, sub, "log", 5), []string{"keep.log"}; !slices.Equal(got, want) {
		t.Fatalf("paths(log) in sub = %q, want %q", got, want)
	}
}

// Rust: fails_on_missing_roots_and_files
func TestSearchFailsOnMissingRootsAndFiles(t *testing.T) {
	tree := newSearchTree(t, "file")
	missing, failure := openSearch(Object{"path": filepath.Join(tree.root, "missing")})
	if missing != nil {
		t.Cleanup(missing.close)
	}
	if failure == nil || failure.Code != "ENOENT" {
		t.Fatalf("openSearch(missing) failure = %v, want ENOENT", failure)
	}
	file, failure := openSearch(Object{"path": filepath.Join(tree.root, "file")})
	if file != nil {
		t.Cleanup(file.close)
	}
	if failure == nil || failure.Code != "ENOTDIR" {
		t.Fatalf("openSearch(file) failure = %v, want ENOTDIR", failure)
	}
}
