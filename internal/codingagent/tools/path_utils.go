// Path resolution utilities for all file tools.
//
// Mirrors upstream path-utils.ts: ~ expansion, read candidate spellings
// (Unicode spaces, macOS NFD, curly quotes, AM/PM screenshot paths),
// and probed lookups (findExisting, findFile).
//
// upstream: coding-agent/src/core/tools/path-utils.ts
package tools

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"slices"
	"strings"

	"github.com/Pi-in-Go/PiG/internal/lazyregexp"

	"golang.org/x/text/unicode/norm"

	"github.com/Pi-in-Go/PiG/internal/resolvepath"
)

// narrowNoBreakSpace is the character macOS uses before AM/PM in
// screenshot filenames (e.g. "Screenshot 2024-01-01 at 10\u202FAM.png").
const narrowNoBreakSpace = "\u202F"

// normalizeUnicodeSpaces replaces the non-standard Unicode spaces that LLMs sometimes emit when quoting file paths (NBSP, en-space, em-space, etc.) with an ASCII space.
func normalizeUnicodeSpaces(s string) string {
	return resolvepath.NormalizeUnicodeSpaces(s)
}

// expandPath expands ~ to home directory, otherwise as written.
// On Windows a Git Bash, MSYS, Cygwin or WSL drive path such
// as /c/Users becomes C:\Users, and ~\ expands like ~/.
//
// upstream: path-utils.ts expandPath, utils/paths.ts normalizePath
func expandPath(filePath string) string {
	// Pi's normalizePath throws for an invalid file URL; this string-only form keeps the path as written then.
	if expanded, err := resolvepath.Normalize(filePath); err == nil {
		return expanded
	}
	return filePath
}

// NormalizeWindowsShellPath converts a Git Bash, MSYS, Cygwin or WSL drive
// path to the form native Windows APIs accept.
//
// upstream: utils/paths.ts normalizeWindowsShellPath
func NormalizeWindowsShellPath(filePath string) string {
	return resolvepath.NormalizeWindowsShellPath(filePath)
}

// resolveToCwd resolves a file path relative to cwd, as written: what `write` creates.
// Handles ~ expansion and absolute paths.
//
// upstream: path-utils.ts resolveToCwd, utils/paths.ts resolvePath
func resolveToCwd(filePath, cwd string) (string, error) {
	return resolvepath.Resolve(filePath, cwd)
}

// PathCandidate is one spelling of a path a tool was given, and where it places.
// Mirrors upstream path-utils.ts PathCandidate.
type PathCandidate struct {
	Spelling     string
	AbsolutePath string
}

// ReadCandidates returns where a path given to a tool that needs an existing entry may name one,
// in the order tried: the path as written, then its variants, then the path with its Unicode spaces
// as plain ones and that path's variants. Deduplicated by place; the first is the path as written.
//
// upstream: path-utils.ts readCandidates
func ReadCandidates(filePath, cwd string) ([]PathCandidate, error) {
	return readCandidates(filePath, cwd)
}

func readCandidates(filePath, cwd string) ([]PathCandidate, error) {
	var candidates []PathCandidate
	names := spellings(filePath)
	for i, spelling := range names {
		// Most of the ten forms coincide. Resolve each spelling only once, then deduplicate aliases by place.
		if slices.Contains(names[:i], spelling) {
			continue
		}
		absPath, err := resolveToCwd(spelling, cwd)
		if err != nil {
			if i == 0 {
				return nil, err
			}
			continue
		}
		if !slices.ContainsFunc(candidates, func(c PathCandidate) bool { return c.AbsolutePath == absPath }) {
			candidates = append(candidates, PathCandidate{Spelling: spelling, AbsolutePath: absPath})
		}
	}
	return candidates, nil
}

// spellings returns filePath's spellings in the order tried, the path as written first;
// a file URL as given, then its forms.
func spellings(filePath string) []string {
	if strings.HasPrefix(filePath, "file://") {
		return slices.Concat([]string{filePath}, urlForms(filePath))
	}
	// ASCII without an apostrophe or space is already in every variant's final form.
	for i := range len(filePath) {
		if c := filePath[i]; c >= 0x80 || c == '\'' || c == ' ' {
			if plain := normalizeUnicodeSpaces(filePath); plain != filePath {
				return slices.Concat(variants(filePath), variants(plain))
			}
			return variants(filePath)
		}
	}
	return []string{filePath}
}

// urlForms returns the changed spellings of file URL href: the forms of its decoded path,
// name by name, each name written back percent-encoded (preserving ':' for drive letters).
// None for a malformed URL, which placing reports as before.
func urlForms(href string) []string {
	u, err := url.Parse(href)
	if err != nil || u.Scheme != "file" {
		return nil
	}
	rawPath := u.EscapedPath()
	segments := strings.Split(rawPath, "/")
	names := make([][]string, len(segments))
	for i, seg := range segments {
		decoded, err := url.PathUnescape(seg)
		if err != nil {
			return nil
		}
		names[i] = forms(decoded)
	}
	if len(names) == 0 || len(names[0]) == 0 {
		return nil
	}
	seen := make(map[string]struct{})
	var changed []string
	numForms := len(names[0])
	for form := 1; form < numForms; form++ {
		same := true
		for _, name := range names {
			if name[form] != name[0] {
				same = false
				break
			}
		}
		if same {
			continue
		}
		encodedSegs := make([]string, len(names))
		for i, name := range names {
			encodedSegs[i] = encodeURIComponentPreserveColon(name[form])
		}
		varied := *u
		varied.RawPath = strings.Join(encodedSegs, "/")
		varied.Path, _ = url.PathUnescape(varied.RawPath)
		variedHref := varied.String()
		if _, dup := seen[variedHref]; !dup {
			seen[variedHref] = struct{}{}
			changed = append(changed, variedHref)
		}
	}
	return changed
}

// encodeURIComponentPreserveColon encodes s like JS encodeURIComponent(s).replace(/%3A/gi, ":").
func encodeURIComponentPreserveColon(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	const hex = "0123456789ABCDEF"
	for i := range len(s) {
		c := s[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.' || c == '!' || c == '~' || c == '*' || c == '\'' || c == '(' || c == ')' || c == ':' {
			b.WriteByte(c)
		} else {
			b.WriteByte('%')
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&0x0F])
		}
	}
	return b.String()
}

// forms returns path's variants, then those of path with its Unicode spaces as plain ones:
// as many for every path, in that order (repeats included), so a file URL's names are varied
// alike, form by form. Callers drop the repeats.
func forms(p string) []string {
	v1 := variants(p)
	v2 := variants(normalizeUnicodeSpaces(p))
	return slices.Concat(v1, v2)
}

// variants returns filePath and the spellings macOS gives names a model types otherwise:
// a narrow no-break space before AM/PM in screenshot names, decomposed (NFD) accents,
// and a curly apostrophe (`Capture d'écran`). NFD is only looked up, never written.
func variants(filePath string) []string {
	decomposed := tryNFDVariant(filePath)
	return []string{
		filePath,
		tryMacOSScreenshotPath(filePath),
		decomposed,
		tryCurlyQuoteVariant(filePath),
		tryCurlyQuoteVariant(decomposed),
	}
}

// PathLookupKind is the outcome of findExisting.
type PathLookupKind int

const (
	pathLookupUnchecked PathLookupKind = iota
	pathLookupFound
	pathLookupMissing
	pathLookupFailed
)

// PathLookup is what findExisting found.
type PathLookup[T any] struct {
	Kind      PathLookupKind
	Candidate PathCandidate
	Answer    T
	Absence   error
	Err       error
}

// PathProbe asks whether a place names an entry: (answer, true, nil) if so;
// (zero, false, nil) or (zero, false, ENOENT) if it names nothing.
// Any other error ends the lookup.
type PathProbe[T any] func(absolutePath string) (T, bool, error)

var errOperationAborted = errors.New("Operation aborted")

// findExisting returns the first of candidates (from readCandidates) that probe says names an entry,
// asked one at a time in order. Returns errOperationAborted once ctx is done, before and after every probe.
func findExisting[T any](ctx context.Context, candidates []PathCandidate, probe PathProbe[T]) (PathLookup[T], error) {
	written := candidates[0]
	if len(candidates) == 1 {
		return PathLookup[T]{Kind: pathLookupUnchecked, Candidate: written}, nil
	}
	var absence error
	for _, candidate := range candidates {
		if ctx.Err() != nil {
			return PathLookup[T]{}, errOperationAborted
		}
		answer, ok, err := probe(candidate.AbsolutePath)
		if ctx.Err() != nil {
			return PathLookup[T]{}, errOperationAborted
		}
		if err != nil {
			if !isAbsence(err) {
				return PathLookup[T]{Kind: pathLookupFailed, Candidate: candidate, Err: err}, nil
			}
			if absence == nil {
				absence = err
			}
			continue
		}
		if ok {
			return PathLookup[T]{Kind: pathLookupFound, Candidate: candidate, Answer: answer}, nil
		}
	}
	return PathLookup[T]{Kind: pathLookupMissing, Candidate: written, Absence: absence}, nil
}

// isAbsence reports whether err says a path names nothing: code ENOENT.
// ENOTDIR is not: a file where a folder was expected is an entry, and the lookup stops there.
func isAbsence(err error) bool {
	return err != nil && (nodeErrorCode(err) == "ENOENT" || errors.Is(err, fs.ErrNotExist))
}

// localEntry probes the local file system with lstat, so a folder or a dangling symlink named
// as written wins over another spelling and the tool then reports why it can't use it.
func localEntry(absolutePath string) (string, bool, error) {
	//perf:ok probing local fs entry existence for tool path resolution
	if _, err := os.Lstat(absolutePath); err != nil {
		return "", false, err
	}
	return "entry", true, nil
}

// accessible wraps a custom operations' access check as a PathProbe.
func accessible(check func(string) error) PathProbe[string] {
	return func(absolutePath string) (string, bool, error) {
		if err := check(absolutePath); err != nil {
			return "", false, err
		}
		return "accessible", true, nil
	}
}

// existing wraps a custom operations' exists check as a PathProbe.
func existing(check func(string) (bool, error)) PathProbe[string] {
	return func(absolutePath string) (string, bool, error) {
		ok, err := check(absolutePath)
		if err != nil {
			return "", false, err
		}
		if !ok {
			return "", false, nil
		}
		return "exists", true, nil
	}
}

// fileLookup is the file read, edit and edit's preview work on, or what failed, and on which spelling.
type fileLookup struct {
	OK        bool
	Candidate PathCandidate
	Err       error
}

// findFile finds the first of candidates that names an entry, asked of the local file system by lstat
// (custom == false) or of custom operations through access (custom == true), then checked with access
// unless that was the probe.
func findFile(ctx context.Context, candidates []PathCandidate, access func(string) error, custom bool) (fileLookup, error) {
	probe := localEntry
	if custom {
		probe = accessible(access)
	}
	lookup, err := findExisting(ctx, candidates, probe)
	if err != nil {
		return fileLookup{}, err
	}
	if ctx.Err() != nil {
		return fileLookup{}, errOperationAborted
	}
	switch lookup.Kind {
	case pathLookupFailed:
		return fileLookup{OK: false, Candidate: lookup.Candidate, Err: lookup.Err}, nil
	case pathLookupMissing:
		return fileLookup{OK: false, Candidate: lookup.Candidate, Err: lookup.Absence}, nil
	case pathLookupFound:
		if lookup.Answer == "accessible" {
			return fileLookup{OK: true, Candidate: lookup.Candidate}, nil
		}
	}
	if err := access(lookup.Candidate.AbsolutePath); err != nil {
		return fileLookup{OK: false, Candidate: lookup.Candidate, Err: err}, nil
	}
	return fileLookup{OK: true, Candidate: lookup.Candidate}, nil
}

// lookupFailure formats the error a tool reports when asking about candidate failed for another reason than its absence.
func lookupFailure(candidate PathCandidate, err error) error {
	return fmt.Errorf("Could not check %s: %w", candidate.AbsolutePath, err)
}

// accessErrorText formats an access failure as edit and its preview report it: its code when it has one.
func accessErrorText(err error) string {
	if code := nodeErrorCode(err); code != "" {
		return "Error code: " + code
	}
	return "Error: " + err.Error()
}

// resolveReadPath returns the first place of filePath in cwd that names a local entry
// (see readCandidates), else the path as written. For CLI @file arguments, which then check it themselves.
//
// upstream: path-utils.ts resolveReadPath
func resolveReadPath(filePath, cwd string) (string, error) {
	written, err := resolveToCwd(filePath, cwd)
	if err != nil {
		return "", err
	}
	// Fast path: probe the path as written before generating macOS/Unicode spelling variants.
	//perf:ok probing candidate paths for CLI @file argument resolution
	if _, err := os.Lstat(written); err == nil || !isAbsence(err) {
		return written, nil
	}
	candidates, err := readCandidates(filePath, cwd)
	if err != nil {
		return "", err
	}
	for _, candidate := range candidates[1:] {
		//perf:ok probing candidate paths for CLI @file argument resolution
		if _, err := os.Lstat(candidate.AbsolutePath); err == nil || !isAbsence(err) {
			return candidate.AbsolutePath, nil
		}
	}
	return written, nil
}

// amPmRE matches " AM." or " PM." (case-insensitive) in screenshot filenames.
var amPmRE = lazyregexp.New(`(?i) (AM|PM)\.`)

// tryMacOSScreenshotPath replaces the regular space before AM/PM with
// a narrow no-break space, matching macOS's screenshot naming convention.
func tryMacOSScreenshotPath(filePath string) string {
	return amPmRE.ReplaceAllStringFunc(filePath, func(m string) string {
		// m is like " AM." or " PM.": replace leading space with NNBSP
		return narrowNoBreakSpace + strings.TrimLeft(m, " ")
	})
}

// tryNFDVariant converts the path to NFD (decomposed) form, which is
// how macOS HFS+/APFS stores filenames internally.
func tryNFDVariant(filePath string) string {
	return norm.NFD.String(filePath)
}

// tryCurlyQuoteVariant replaces straight apostrophes with right single
// quotation marks (U+2019), matching macOS French screenshot names like
// "Capture d\u2019écran".
func tryCurlyQuoteVariant(filePath string) string {
	return strings.ReplaceAll(filePath, "'", "\u2019")
}

// ResolveToCwd is upstream path-utils.ts resolveToCwd for other packages.
func ResolveToCwd(filePath, cwd string) (string, error) { return resolveToCwd(filePath, cwd) }

// fileExists returns true if the path exists (regular file or dir).
func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// ResolveReadPath is upstream path-utils.ts resolveReadPath for other packages.
func ResolveReadPath(filePath, cwd string) (string, error) { return resolveReadPath(filePath, cwd) }
