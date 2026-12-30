// Package files ports packages/chord/src/node/files (`@earendil-works/chord/files`, design §21;
// decision "The file watcher, exported"): trees and directories kept current by filesystem watch events
// that only say "look again", wanted files compared by their contents, the shared read limiter, and FlushDir.
package files

import (
	"os"
	"strings"
)

// ScanTarget is what a scan covers: a tree (a directory and everything under it), or a directory's own entries;
// a directory target naming a file is that entry alone (a rescan's part).
type ScanTarget struct {
	Kind string // "tree" or "directory"
	Path string
}

// Ignored are the directories never listed in a tree: dependencies change by an install, a repository's metadata is no code.
var Ignored = map[string]struct{}{
	"node_modules": {},
	".git":         {},
}

// MaxLinkHops is how many links a path's resolution follows before it counts as a loop (Linux's limit before ELOOP).
const MaxLinkHops = 40

const pathSep = string(os.PathSeparator)

// targetKey returns the map key of target: its kind and path.
func targetKey(target ScanTarget) string {
	return target.Kind + ":" + target.Path
}

// covers reports whether target covers path: a tree its directory and everything under it but ignored ones;
// a directory itself and its own entries.
func covers(target ScanTarget, path string) bool {
	if path == target.Path {
		return true
	}
	if !under(target.Path, path) {
		return false
	}
	rest := path[len(dirPrefix(target.Path)):]
	if target.Kind == "directory" {
		return !strings.Contains(rest, pathSep)
	}
	return !isIgnored(rest)
}

// under reports whether path lies under directory dir.
func under(dir, path string) bool {
	return len(path) > len(dir) && strings.HasPrefix(path, dirPrefix(dir))
}

// joinPath joins name in directory dir without normalizing (the watcher's paths are normalized).
func joinPath(dir, name string) string {
	return dirPrefix(dir) + name
}

// isIgnored reports whether path (absolute, or relative to a tree) is or lies under an ignored directory.
func isIgnored(path string) bool {
	parts := pathSep + path + pathSep
	for name := range Ignored {
		if strings.Contains(parts, pathSep+name+pathSep) {
			return true
		}
	}
	return false
}

// sameSet reports whether two sets of names hold the same members.
func sameSet(a, b map[string]struct{}) bool {
	if len(a) != len(b) {
		return false
	}
	for k := range a {
		if _, ok := b[k]; !ok {
			return false
		}
	}
	return true
}

// dirPrefix returns dir with a trailing path separator (a root such as "/" already has one).
func dirPrefix(dir string) string {
	if strings.HasSuffix(dir, pathSep) {
		return dir
	}
	return dir + pathSep
}
