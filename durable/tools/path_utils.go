package tools

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/Pi-in-Go/PiG/durable/env"

	"golang.org/x/text/unicode/norm"
)

// Ports packages/durable/src/tools/path-utils.ts.
//
// How the file tools turn a model's path into the file they touch: writes take the path as written; reads try it first,
// then the spellings a model commonly gets wrong (macOS screenshot and accent forms, Unicode spaces typed as plain ones
// or the reverse).

// ToolPath is a file a tool works on: the spelling that names it (the path as written, or one varied from it) and its place.
type ToolPath struct {
	Spelling     string
	AbsolutePath string
}

var unicodeSpaces = regexp.MustCompile("[\u00A0\u2000-\u200A\u202F\u205F\u3000]")

var meridiemAfterSpace = regexp.MustCompile(`(?i) (AM|PM)\.`)

const narrowNoBreakSpace = "\u202F"

// ResolveWriteToolPath places path in the environment exactly as written: what write creates or replaces.
func ResolveWriteToolPath(ctx context.Context, executionEnv env.ExecutionEnv, path string) (string, error) {
	return executionEnv.AbsolutePath(ctx, path)
}

func resolveWriteToolPath(ctx context.Context, executionEnv env.ExecutionEnv, path string) (string, error) {
	return ResolveWriteToolPath(ctx, executionEnv, path)
}

// ResolveReadToolPath finds the existing file path names, for tools that need one (read, edit): the path as written,
// then its variants, then the path with its Unicode spaces as plain ones and that path's variants; the first that
// exists wins. Only the given spelling is varied (a file:// URL's decoded path), never the working folder or home
// folder it is placed in; each is placed only once the ones before it named nothing. Without a match, or for a path
// with no other spelling (which is not looked up: opening it reports what is wrong), the path as written.
func ResolveReadToolPath(ctx context.Context, executionEnv env.ExecutionEnv, path string) (ToolPath, error) {
	candidates := spellings(path)
	written := candidates[0]
	writtenAbs, err := resolveWriteToolPath(ctx, executionEnv, written)
	if err != nil {
		return ToolPath{}, err
	}
	writtenPath := ToolPath{Spelling: written, AbsolutePath: writtenAbs}
	if len(candidates) == 1 {
		return writtenPath, nil
	}
	exists, err := executionEnv.Exists(ctx, writtenPath.AbsolutePath)
	if err != nil {
		return ToolPath{}, err
	}
	if exists {
		return writtenPath, nil
	}
	tried := map[string]bool{writtenPath.AbsolutePath: true}
	for _, spelling := range candidates[1:] {
		absolutePath, err := resolveWriteToolPath(ctx, executionEnv, spelling)
		if err != nil {
			return ToolPath{}, err
		}
		if tried[absolutePath] {
			continue
		}
		tried[absolutePath] = true
		exists, err := executionEnv.Exists(ctx, absolutePath)
		if err != nil {
			return ToolPath{}, err
		}
		if exists {
			return ToolPath{Spelling: spelling, AbsolutePath: absolutePath}, nil
		}
	}
	return writtenPath, nil
}

func resolveReadToolPath(ctx context.Context, executionEnv env.ExecutionEnv, path string) (ToolPath, error) {
	return ResolveReadToolPath(ctx, executionEnv, path)
}

// spellings returns path's spellings in the order tried, each once: the path as written first. A file:// URL as given,
// then its changed forms as URLs, so the environment still places each; a malformed one is an ordinary path, as the
// environment keeps it.
func spellings(path string) []string {
	var raw []string
	if strings.HasPrefix(path, "file://") {
		if urls, ok := urlForms(path); ok {
			raw = make([]string, 0, 1+len(urls))
			raw = append(raw, path)
			raw = append(raw, urls...)
		}
	}
	if raw == nil {
		raw = forms(path)
	}
	seen := make(map[string]bool, len(raw))
	out := make([]string, 0, len(raw))
	for _, s := range raw {
		if seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

// urlForms returns the changed spellings of file URL href: the forms of its decoded path, name by name, each name
// written back percent-encoded, so its %, \, ?, #, tab or an encoded / stays part of it, and the host and a drive (C:)
// stay as they are. Returns (nil, false) for a malformed URL.
func urlForms(href string) ([]string, bool) {
	parsed, err := url.Parse(href)
	if err != nil || parsed.Scheme != "file" {
		return nil, false
	}
	rawPath := parsed.EscapedPath()
	segments := strings.Split(rawPath, "/")
	names := make([][]string, len(segments))
	for i, seg := range segments {
		decoded, err := url.PathUnescape(seg)
		if err != nil {
			return nil, false
		}
		names[i] = forms(decoded)
	}
	var changed []string
	for form := 1; form < len(names[0]); form++ {
		anyDiff := false
		for _, name := range names {
			if name[form] != name[0] {
				anyDiff = true
				break
			}
		}
		if !anyDiff {
			continue
		}
		varied := *parsed
		decodedSegs := make([]string, len(names))
		encodedSegs := make([]string, len(names))
		for i, name := range names {
			decodedSegs[i] = name[form]
			encodedSegs[i] = encodeURIComponentKeepingColon(name[form])
		}
		varied.Path = strings.Join(decodedSegs, "/")
		varied.RawPath = strings.Join(encodedSegs, "/")
		changed = append(changed, varied.String())
	}
	return changed, true
}

// encodeURIComponentKeepingColon matches JS `encodeURIComponent(s).replace(/%3A/gi, ":")`.
func encodeURIComponentKeepingColon(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if isURIComponentUnescaped(c) || c == ':' {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func isURIComponentUnescaped(c byte) bool {
	if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
		return true
	}
	switch c {
	case '-', '_', '.', '!', '~', '*', '\'', '(', ')':
		return true
	}
	return false
}

// forms returns path's variants, then those of path with its Unicode spaces as plain ones: as many for every path, in
// that order (repeats included), so a file URL's names are varied alike, form by form. Callers drop the repeats.
func forms(path string) []string {
	v1 := variants(path)
	v2 := variants(unicodeSpaces.ReplaceAllString(path, " "))
	out := make([]string, 0, len(v1)+len(v2))
	out = append(out, v1...)
	out = append(out, v2...)
	return out
}

// variants returns path and the spellings macOS gives names a model types otherwise: a narrow no-break space before
// AM/PM in screenshot names, decomposed (NFD) accents, and a curly apostrophe (Capture d’écran). NFD is only looked up,
// never written.
func variants(path string) []string {
	decomposed := norm.NFD.String(path)
	return []string{
		path,
		meridiemAfterSpace.ReplaceAllString(path, narrowNoBreakSpace+"${1}."),
		decomposed,
		strings.ReplaceAll(path, "'", "\u2019"),
		strings.ReplaceAll(decomposed, "'", "\u2019"),
	}
}
