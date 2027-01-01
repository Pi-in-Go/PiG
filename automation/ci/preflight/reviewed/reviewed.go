// SPDX-License-Identifier: MIT

// Package reviewed holds the reviewed ledger of expected-value changes, test/parity/ledgers/testprune-reviewed.toml, and the one
// definition of when one of its entries is valid. The line lint (test/parity/cmd/testprune) and the pre-flight's
// test-expectation rule both admit a test's expected-value change by an entry of this ledger, so both call this package.
package reviewed

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
)

const (
	// File is the ledger's path in the repository.
	File = "test/parity/ledgers/testprune-reviewed.toml"
	// DivergenceDir is where the records of the divergences a DIVERGENCE entry cites live.
	DivergenceDir = "docs/parity/divergences"
	// MinCommitLen is the shortest commit prefix an entry may name; a shorter one matches nothing.
	MinCommitLen = 10
	// PortMap is the first of the inventories a CITE entry's Pi file must be named by.
	PortMap = "docs/parity/PORT_MAP.md"
	// PortMapRoam is the generated upstream apps/roam file map.
	PortMapRoam = "docs/parity/PORT_MAP_ROAM.md"
)

// DefaultInventories are the repository-relative globs of the tracked inventories that name upstream Pi and Roam files.
var DefaultInventories = []string{
	PortMap,
	PortMapRoam,
	"test/parity/interfaces/test-mapping-v*.json",
	"test/parity/upstream-sync/*.toml",
}

// Entry is one reviewed finding: it satisfies the expected-value finding of exactly its commit and path.
type Entry struct {
	Path   string `toml:"path"`
	Commit string `toml:"commit"`
	Class  string `toml:"class"`
	Cite   string `toml:"cite"`
	Reason string `toml:"reason"`
}

// Parse reads the ledger text. An empty text holds no entries.
func Parse(text string) ([]Entry, error) {
	var doc struct {
		Entry []Entry `toml:"entry"`
	}
	if _, err := toml.Decode(text, &doc); err != nil {
		return nil, fmt.Errorf("%s: %w", File, err)
	}
	return doc.Entry, nil
}

// DivergenceFile is the path of the record of divergence id.
func DivergenceFile(id string) string { return DivergenceDir + "/" + id + ".md" }

// Pinned reports whether the entry names a commit prefix long enough to match one.
func (e Entry) Pinned() bool { return len(e.Commit) >= MinCommitLen }

// NamesCommit reports whether sha, a full commit hash, starts with the entry's commit.
func (e Entry) NamesCommit(sha string) bool {
	return e.Pinned() && strings.HasPrefix(sha, e.Commit)
}

// Matches reports whether the entry is the review of commit's change to the test file path.
func (e Entry) Matches(commit, filePath string) bool {
	return e.NamesCommit(commit) && e.Path == filePath
}

var (
	packagesPathRE = regexp.MustCompile(`packages/[A-Za-z0-9_./-]+`)
	roamRowRE      = regexp.MustCompile("(?m)^\\|[ \\t]*`(apps/roam/[A-Za-z0-9_./-]+\\.tsx?)`[ \\t]*\\|[^\\n|]*\\|[^\\n|]*\\|[ \\t]*\\r?$")
	citeTokenRE    = regexp.MustCompile(`^([A-Za-z0-9_./-]+\.tsx?):([1-9][0-9]*)(?:-([1-9][0-9]*))?$`)
	trailerLineRE  = regexp.MustCompile(`(?m)^Pi-Behavior-Change:[ \t]*(\S+)`)
	inlineCiteRE   = regexp.MustCompile(`([A-Za-z0-9_./-]+\.tsx?):([^\s,;)\\\]"` + "`" + `'<>]+)`)
	divergenceRE   = regexp.MustCompile(`^D\d+$`)
)

// Sources holds the upstream Pi and Roam source/test file paths extracted from tracked inventories.
// Full paths (containing "/") match only exact inventory entries; basename-only names (no "/") match
// only when the basename is unambiguous across the loaded inventories.
type Sources struct {
	paths     map[string]bool
	baseCount map[string]int
}

// NewSources constructs a Sources set containing the given valid upstream paths.
func NewSources(paths ...string) *Sources {
	s := &Sources{
		paths:     map[string]bool{},
		baseCount: map[string]int{},
	}
	for _, p := range paths {
		s.AddPath(p)
	}
	return s
}

func isCleanCitePath(p string) bool {
	if p == "" || strings.HasPrefix(p, "/") || strings.HasPrefix(p, ".") || strings.Contains(p, "//") {
		return false
	}
	if !strings.HasSuffix(p, ".ts") && !strings.HasSuffix(p, ".tsx") {
		return false
	}
	if path.Clean(p) != p {
		return false
	}
	base := path.Base(p)
	return base != ".ts" && base != ".tsx"
}

func isCleanUpstreamPath(p string) bool {
	return (strings.HasPrefix(p, "packages/") || strings.HasPrefix(p, "apps/roam/")) && isCleanCitePath(p)
}

// AddPath adds a single exact upstream path if it is a clean packages/ or apps/roam/ .ts/.tsx path.
func (s *Sources) AddPath(p string) bool {
	if !isCleanUpstreamPath(p) {
		return false
	}
	if s.paths == nil {
		s.paths = map[string]bool{}
		s.baseCount = map[string]int{}
	}
	if !s.paths[p] {
		s.paths[p] = true
		s.baseCount[path.Base(p)]++
	}
	return true
}

// AddPackages extracts clean packages/.../*.ts(x) paths from inventory text.
func (s *Sources) AddPackages(text string) {
	for _, m := range packagesPathRE.FindAllString(text, -1) {
		s.AddPath(strings.TrimRight(m, "."))
	}
}

// AddRoamMap extracts pinned apps/roam/.../*.ts(x) paths from generated first-column markdown table rows only.
func (s *Sources) AddRoamMap(text string) {
	for _, m := range roamRowRE.FindAllStringSubmatch(text, -1) {
		s.AddPath(m[1])
	}
}

// AddInventory extracts upstream paths from text using the parser matching inventoryPath.
func (s *Sources) AddInventory(inventoryPath, text string) {
	norm := filepath.ToSlash(inventoryPath)
	if norm == PortMapRoam || path.Base(norm) == path.Base(PortMapRoam) {
		s.AddRoamMap(text)
		return
	}
	s.AddPackages(text)
}

// LoadSources reads the tracked inventories under root. When globs is empty, DefaultInventories is used.
// A glob that matches no files is skipped (for example, PortMapRoam before it is generated); an error is
// returned if a glob is invalid, a matched file cannot be read, or no upstream paths are found.
func LoadSources(root string, globs ...string) (*Sources, error) {
	if len(globs) == 0 {
		globs = DefaultInventories
	}
	sources := NewSources()
	for _, pattern := range globs {
		files, err := filepath.Glob(filepath.Join(root, filepath.FromSlash(pattern)))
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			data, err := os.ReadFile(f)
			if err != nil {
				return nil, err
			}
			rel := pattern
			if r, err := filepath.Rel(root, f); err == nil {
				rel = filepath.ToSlash(r)
			}
			sources.AddInventory(rel, string(data))
		}
	}
	if sources.Len() == 0 {
		return nil, fmt.Errorf("no Pi source names in %v", globs)
	}
	return sources, nil
}

// Len returns the number of distinct upstream paths in s.
func (s *Sources) Len() int {
	if s == nil {
		return 0
	}
	return len(s.paths)
}

// HasExact reports whether p is an exact full path present in s.
func (s *Sources) HasExact(p string) bool {
	return s != nil && s.paths[p]
}

// Has reports whether citePath names a known upstream file in s.
// Paths containing "/" must match an exact full path; basename-only names match only when unambiguous.
func (s *Sources) Has(citePath string) bool {
	if s == nil || citePath == "" {
		return false
	}
	if strings.Contains(citePath, "/") {
		return s.paths[citePath]
	}
	return s.baseCount[citePath] == 1
}

// ParseCite parses a single <path>:<line> or <path>:<start>-<end> citation token.
// Line numbers must be positive integers without leading zeroes (and end >= start for ranges).
func ParseCite(cite string) (file string, ok bool) {
	m := citeTokenRE.FindStringSubmatch(cite)
	if m == nil {
		return "", false
	}
	file = m[1]
	if !isCleanCitePath(file) {
		return "", false
	}
	start, err := strconv.Atoi(m[2])
	if err != nil || start <= 0 {
		return "", false
	}
	if m[3] != "" {
		end, err := strconv.Atoi(m[3])
		if err != nil || end < start {
			return "", false
		}
	}
	return file, true
}

// ValidCite reports whether cite is a well-formed <path>:<line> citation naming a known upstream source.
func (s *Sources) ValidCite(cite string) bool {
	file, ok := ParseCite(cite)
	return ok && s.Has(file)
}

// ExtractTrailerCites returns the raw citation tokens following every Pi-Behavior-Change: trailer line in text.
func ExtractTrailerCites(text string) []string {
	var out []string
	for _, m := range trailerLineRE.FindAllStringSubmatch(text, -1) {
		out = append(out, m[1])
	}
	return out
}

// ExtractCitedPaths returns the valid cited file paths (full path or basename, without line numbers) found in line.
// Invalid line numbers (such as :0 or :abc) and unclean paths (such as ../a.ts:1 or /abs/a.ts:1) are omitted.
func ExtractCitedPaths(line string) []string {
	var out []string
	for _, m := range inlineCiteRE.FindAllStringSubmatch(line, -1) {
		raw := m[1] + ":" + strings.TrimRight(m[2], ".:")
		if file, ok := ParseCite(raw); ok {
			out = append(out, file)
		}
	}
	return out
}

// Validate reports why the entry cannot stand for a review, or nil. sources holds the upstream Pi and Roam
// source/test paths named by the tracked inventories; divergenceRecorded tells whether the record of a
// divergence id exists.
func (e Entry) Validate(sources *Sources, divergenceRecorded func(id string) bool) error {
	if strings.TrimSpace(e.Reason) == "" {
		return fmt.Errorf("has no reason")
	}
	switch e.Class {
	case "CITE":
		if !sources.ValidCite(e.Cite) {
			return fmt.Errorf("cite %q does not name a Pi file:line of %s", e.Cite, PortMap)
		}
	case "DIVERGENCE":
		if !divergenceRE.MatchString(e.Cite) {
			return fmt.Errorf("cite %q is not a divergence id", e.Cite)
		}
		if !divergenceRecorded(e.Cite) {
			return fmt.Errorf("divergence %s has no %s", e.Cite, DivergenceFile(e.Cite))
		}
	case "NOBEHAVIOR", "message-only":
	default:
		return fmt.Errorf("unknown class %q", e.Class)
	}
	return nil
}
