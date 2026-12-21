package files

import (
	"net/url"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
)

// FilesSpot routing and tool-path resolution ported from apps/p4/plugins/files/spot.ts.

// FilesSpot identifies a machine and canonical path shown in the Files/File pane (spot.ts:10).
type FilesSpot struct {
	Machine base.ThingId `json:"machine"`
	Path    string       `json:"path"`
}

// ParseFilesRoute parses route segments [<machine>, <name1>, ...] into a FilesSpot.
// Empty segments returns (nil, true) meaning the default start location.
// Returns (_, false) when the machine segment is invalid or any path segment is "", ".", or ".."
// (spot.ts:13).
func ParseFilesRoute(segments []string) (*FilesSpot, bool) {
	if len(segments) == 0 {
		return nil, true
	}
	machine := segments[0]
	if !isValidMachineSegment(machine) {
		return nil, false
	}
	names := segments[1:]
	for _, name := range names {
		if name == "" || name == "." || name == ".." {
			return nil, false
		}
	}
	return &FilesSpot{
		Machine: base.ThingId(machine),
		Path:    "/" + strings.Join(names, "/"),
	}, true
}

func isValidMachineSegment(m string) bool {
	if len(m) < 1 || len(m) > 200 || m == "." || m == ".." {
		return false
	}
	return machineSegmentRe.MatchString(m)
}

// FormatFilesRoute formats spot into route segments [machine, seg1, ...] (spot.ts:22).
func FormatFilesRoute(spot *FilesSpot) []string {
	if spot == nil {
		return nil
	}
	parts := []string{string(spot.Machine)}
	for _, seg := range strings.Split(spot.Path, "/") {
		if seg != "" {
			parts = append(parts, seg)
		}
	}
	return parts
}

// FullPath resolves a tool-spelled path into a canonical absolute POSIX path:
// strips a leading "@", normalizes Unicode spaces to ASCII space, extracts file:// URL paths,
// resolves "." and ".." segments. Relative paths use folder; returns ("", false) for "~" paths
// or relative paths when folder is empty (spot.ts:31).
func FullPath(rawPath string, folder *string) (string, bool) {
	spelled := toolSpelling(rawPath)
	if strings.HasPrefix(spelled, "~") {
		return "", false
	}
	if !strings.HasPrefix(spelled, "/") && (folder == nil || *folder == "") {
		return "", false
	}
	joined := spelled
	if !strings.HasPrefix(spelled, "/") {
		joined = *folder + "/" + spelled
	}
	var names []string
	for _, seg := range strings.Split(joined, "/") {
		if seg == "" || seg == "." {
			continue
		}
		if seg == ".." {
			if len(names) > 0 {
				names = names[:len(names)-1]
			}
			continue
		}
		names = append(names, seg)
	}
	return "/" + strings.Join(names, "/"), true
}

func normalizeUnicodeSpaces(s string) string {
	return strings.Map(func(r rune) rune {
		if r == 0x00A0 || (r >= 0x2000 && r <= 0x200A) || r == 0x202F || r == 0x205F || r == 0x3000 {
			return ' '
		}
		return r
	}, s)
}

func toolSpelling(raw string) string {
	spaced := normalizeUnicodeSpaces(raw)
	named := strings.TrimPrefix(spaced, "@")
	if !strings.HasPrefix(named, "file://") {
		return named
	}
	u, err := url.Parse(named)
	if err != nil {
		return named
	}
	decoded, err := url.PathUnescape(u.EscapedPath())
	if err != nil {
		return named
	}
	if decoded == "" {
		return named
	}
	return decoded
}
