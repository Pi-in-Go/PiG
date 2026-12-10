package model

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// ResolvePath is Node's `path.resolve(dir, path)` for an absolute dir.
func ResolvePath(dir, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(dir, path)
}

// Inside reports whether path lies inside directory dir (both absolute; not dir itself, however spelled):
// a `..` component leaves it, a name starting with `..` (`..generated`) does not.
func Inside(dir, path string) bool {
	if runtime.GOOS == "windows" {
		cwd, err := os.Getwd()
		if err != nil {
			return false
		}
		return insideWin32(resolveWin32(cwd, dir), resolveWin32(cwd, path))
	}
	rest, err := Relative(dir, path)
	return err == nil && rest != "" && !leavesRel(rest)
}

// Within reports whether path is directory dir (however spelled: a trailing separator, a case the platform ignores)
// or inside it.
func Within(dir, path string) bool {
	if runtime.GOOS == "windows" {
		cwd, err := os.Getwd()
		if err != nil {
			return false
		}
		return withinWin32(resolveWin32(cwd, dir), resolveWin32(cwd, path))
	}
	rest, err := Relative(dir, path)
	return err == nil && !leavesRel(rest)
}

// leavesRel reports whether rest, a path relative to a directory, leaves it:
// a `..` component (not a name starting with `..`) or another root.
func leavesRel(rest string) bool {
	return rest == ".." || strings.HasPrefix(rest, ".."+string(filepath.Separator)) || filepath.IsAbs(rest)
}

// Relative is Node's `path.relative(from, to)`: both resolved against the working directory first.
func Relative(from, to string) (string, error) {
	absoluteFrom, err := filepath.Abs(from)
	if err != nil {
		return "", err
	}
	absoluteTo, err := filepath.Abs(to)
	if err != nil {
		return "", err
	}
	rest, err := filepath.Rel(absoluteFrom, absoluteTo)
	if rest == "." {
		// Node's is empty for the same path.
		rest = ""
	}
	return rest, err
}

// resolveWin32 resolves p against cwd lexically following Node's path.win32.resolve rules, without calling
// Windows GetFullPathNameW (which strips trailing dots from segments such as `...`).
func resolveWin32(cwd, p string) string {
	norm := strings.ReplaceAll(p, "/", `\`)
	if strings.HasPrefix(norm, `\\`) || (len(norm) >= 3 && isASCIIAlpha(norm[0]) && norm[1] == ':' && norm[2] == '\\') {
		return norm
	}
	cwdRoot, _, ok := splitWin32Abs(cwd)
	if !ok {
		return norm
	}
	if strings.HasPrefix(norm, `\`) {
		return cwdRoot + norm
	}
	return strings.ReplaceAll(cwd, "/", `\`) + `\` + norm
}

// insideWin32 implements Inside under Windows path rules (drive letters, UNC shares, case-insensitive comparison,
// `\` and `/` separators, `..` components vs `..x` names) so both Windows builds and cross-OS tests exercise it.
func insideWin32(dir, path string) bool {
	rest, ok := relWin32(dir, path)
	return ok && rest != "" && rest != ".." && !strings.HasPrefix(rest, `..\`)
}

// withinWin32 implements Within under Windows path rules.
func withinWin32(dir, path string) bool {
	rest, ok := relWin32(dir, path)
	return ok && rest != ".." && !strings.HasPrefix(rest, `..\`)
}

// relWin32 computes the relative path from absolute Windows path from to absolute Windows path to
// following Node's path.win32.relative rules (case-insensitive matching across drive letters and UNC roots).
// Returns ("", false) when either path is not an absolute Windows path or they lie on different roots/volumes.
func relWin32(from, to string) (string, bool) {
	fromRoot, fromSegs, ok := splitWin32Abs(from)
	if !ok {
		return "", false
	}
	toRoot, toSegs, ok := splitWin32Abs(to)
	if !ok {
		return "", false
	}
	if !strings.EqualFold(fromRoot, toRoot) {
		return "", false
	}
	common := 0
	for common < len(fromSegs) && common < len(toSegs) && strings.EqualFold(fromSegs[common], toSegs[common]) {
		common++
	}
	ups := len(fromSegs) - common
	parts := make([]string, 0, ups+len(toSegs)-common)
	for range ups {
		parts = append(parts, "..")
	}
	parts = append(parts, toSegs[common:]...)
	return strings.Join(parts, `\`), true
}

// splitWin32Abs parses an absolute Windows path (drive root `C:\...` or UNC `\\server\share\...`) into
// its root key and normalized path segments (collapsing `.` and `..`).
func splitWin32Abs(p string) (root string, segs []string, ok bool) {
	norm := strings.ReplaceAll(p, "/", `\`)
	var rest string
	switch {
	case strings.HasPrefix(norm, `\\`):
		// UNC path: \\server\share[\...]
		trimmed := strings.TrimLeft(norm, `\`)
		server, afterServer, hasShare := strings.Cut(trimmed, `\`)
		if !hasShare || server == "" {
			return "", nil, false
		}
		share, afterShare, _ := strings.Cut(afterServer, `\`)
		if share == "" {
			return "", nil, false
		}
		root = `\\` + server + `\` + share
		rest = afterShare
	case len(norm) >= 2 && isASCIIAlpha(norm[0]) && norm[1] == ':':
		if len(norm) == 2 || norm[2] != '\\' {
			return "", nil, false
		}
		root = norm[:2]
		rest = norm[3:]
	default:
		return "", nil, false
	}
	for seg := range strings.SplitSeq(rest, `\`) {
		switch seg {
		case "", ".":
			continue
		case "..":
			if len(segs) > 0 {
				segs = segs[:len(segs)-1]
			}
		default:
			segs = append(segs, seg)
		}
	}
	return root, segs, true
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// Extname is Node's `path.extname`: the last `.` of the base name on, empty when it is the name's first character.
func Extname(path string) string {
	base := filepath.Base(path)
	i := strings.LastIndex(base, ".")
	if i <= 0 {
		return ""
	}
	return base[i:]
}
