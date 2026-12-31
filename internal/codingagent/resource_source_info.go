package codingagent

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/Pi-in-Go/PiG/internal/resolvepath"
)

// ResourceSourceInfo tracks where a loaded resource came from.
// Mirrors upstream PathMetadata / SourceInfo flow used by resource-loader.ts
// and interactive-mode.ts to annotate startup context and collision
// diagnostics with package origin + scope.
// Ports packages/coding-agent/src/core/source-info.ts
type ResourceSourceInfo struct {
	Path         string
	ResourceType string // "extensions" | "skills" | "prompts" | "themes"
	Enabled      bool
	Scope        string // "user" | "project"
	Origin       string // "package" | "top-level"
	Source       string // package source string or "local"
	BaseDir      string // package root for package-relative shortening
	// ChangelogPath is the changelog file of the package that supplied the resource, or "" (package-manager.ts PathMetadata.changelogPath).
	ChangelogPath string
}

// DisplayName derives the path-based resource name used for collision grouping. A skill entry file uses its parent directory, matching Pi's default skill name.
func (i ResourceSourceInfo) DisplayName() string {
	switch i.ResourceType {
	case "skills":
		path := i.Path
		if strings.HasSuffix(path, ".md") {
			path = filepath.Dir(path)
		}
		return filepath.Base(path)
	case "extensions":
		return filepath.Base(i.Path)
	case "prompts", "themes":
		base := filepath.Base(i.Path)
		return strings.TrimSuffix(base, filepath.Ext(base))
	default:
		return filepath.Base(i.Path)
	}
}

// BuiltinPathPrefix is the prefix of built-in tool and extension paths, such as `builtin:read` or `builtin:mcp`.
// Ports .upstream/v0.99.1/packages/coding-agent/src/core/source-info.ts:14-15.
const BuiltinPathPrefix = "builtin:"

// SyntheticPathSource is the source of a path that names no file: "builtin" for `builtin:<name>`, or the prefix of an angle-bracket path such as "inline" for `<inline:name>`. It is empty for file paths.
// Ports .upstream/v0.99.1/packages/coding-agent/src/core/source-info.ts:17-25.
func SyntheticPathSource(path string) string {
	if strings.HasPrefix(path, BuiltinPathPrefix) {
		return "builtin"
	}
	if strings.HasPrefix(path, "<") && strings.HasSuffix(path, ">") {
		if source, _, _ := strings.Cut(path[1:len(path)-1], ":"); source != "" {
			return source
		}
		return "temporary"
	}
	return ""
}

// ResourcePathKey is Pi's getResourcePathKey, the key that deduplicates resource paths: a synthetic path (`builtin:<name>`, `<inline:...>`) as it is, because it names no file and its lookup is case-sensitive, and a file path by its real path in the platform's casing (resolvepath.ComparisonKey).
func ResourcePathKey(path string) string {
	if IsSyntheticPath(path) {
		return path
	}
	return resolvepath.ComparisonKey(CanonicalizePath(path))
}

// ResourcePathKeyCache memoizes ResourcePathKey and parent-directory realpaths
// within a single resource resolution or skill load pass.
type ResourcePathKeyCache struct {
	keys map[string]string
	dirs map[string]string
}

// NewResourcePathKeyCache returns an empty cache sized for capacity paths.
func NewResourcePathKeyCache(capacity int) *ResourcePathKeyCache {
	return &ResourcePathKeyCache{
		keys: make(map[string]string, capacity),
		dirs: make(map[string]string),
	}
}

// Key returns ResourcePathKey(path), reusing cached parent directory realpaths on POSIX.
func (c *ResourcePathKeyCache) Key(path string) string {
	if IsSyntheticPath(path) {
		return path
	}
	if key, ok := c.keys[path]; ok {
		return key
	}
	var key string
	if runtime.GOOS != "windows" && filepath.IsAbs(path) && filepath.Clean(path) == path {
		if realPath, ok := c.resolvePOSIX(path); ok {
			key = resolvepath.ComparisonKey(realPath)
		}
	}
	if key == "" {
		key = resolvepath.ComparisonKey(CanonicalizePath(path))
	}
	c.keys[path] = key
	return key
}

func (c *ResourcePathKeyCache) resolvePOSIX(path string) (string, bool) {
	if realPath, ok := c.dirs[path]; ok {
		return realPath, realPath != ""
	}
	dir := filepath.Dir(path)
	if dir == path {
		return path, true
	}
	realDir, ok := c.resolvePOSIXDir(dir, filepath.Base(path) != "SKILL.md")
	if !ok || realDir == "" {
		return "", false
	}
	candidate := filepath.Join(realDir, filepath.Base(path))
	fi, err := os.Lstat(candidate) //perf:ok single-component symlink check avoiding full EvalSymlinks walk
	if err != nil || fi.Mode()&os.ModeSymlink != 0 {
		return "", false
	}
	return candidate, true
}

func (c *ResourcePathKeyCache) resolvePOSIXDir(dir string, cacheDir bool) (string, bool) {
	if realDir, ok := c.dirs[dir]; ok {
		return realDir, realDir != ""
	}
	parent := filepath.Dir(dir)
	if parent != dir {
		realParent, ok := c.dirs[parent]
		if !ok {
			realParent, ok = c.evalAndCacheDir(parent)
		}
		if ok && realParent != "" {
			candidate := filepath.Join(realParent, filepath.Base(dir))
			if fi, err := os.Lstat(candidate); err == nil && fi.Mode()&os.ModeSymlink == 0 && fi.IsDir() { //perf:ok single-component symlink check under cached parent dir
				if cacheDir {
					c.dirs[dir] = candidate
				}
				return candidate, true
			}
		}
	}
	return c.evalAndCacheDir(dir)
}

func (c *ResourcePathKeyCache) evalAndCacheDir(dir string) (string, bool) {
	canonical := CanonicalizePath(dir)
	// Verify canonical actually resolved (CanonicalizePath returns raw dir on error).
	if canonical == dir {
		if _, err := os.Lstat(dir); err != nil { //perf:ok cold cache-miss check verifying dir exists before memoizing
			c.dirs[dir] = ""
			return "", false
		}
	}
	c.dirs[dir] = canonical
	return canonical, true
}

// IsSyntheticPath reports whether path names no file: `builtin:<name>` or an angle-bracket path.
// Ports .upstream/v0.99.1/packages/coding-agent/src/core/source-info.ts:27-29.
func IsSyntheticPath(path string) bool {
	return strings.HasPrefix(path, BuiltinPathPrefix) || strings.HasPrefix(path, "<")
}
