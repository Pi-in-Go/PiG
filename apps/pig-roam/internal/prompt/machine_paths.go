package prompt

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Pi-in-Go/PiG/durable/env"
)

// Ported from apps/p4/plugins/prompt/machine-paths.ts, plus strict workspace-root containment.

// Where describes where on a machine to discover skills or prompt templates (machine-paths.ts:12).
// When AllowedRoots is non-empty, all filesystem access is strictly confined to those roots.
type Where struct {
	Env          env.ExecutionEnv
	Home         string
	Folder       string
	AllowedRoots []string
}

// Listed is one directory entry with its kind resolved through symlinks;
// Kind == "" indicates a broken symlink (machine-paths.ts:44).
type Listed struct {
	Name string
	Path string
	Kind env.FileKind
}

// IsAbsentError reports whether err represents a missing/inaccessible path rather than a
// machine transport failure (machine-paths.ts:15).
func IsAbsentError(err error) bool {
	if err == nil {
		return false
	}
	var fe *env.FileError
	if errors.As(err, &fe) {
		switch fe.Code {
		case env.FileErrorNotFound, env.FileErrorNotDirectory, env.FileErrorPermissionDenied:
			return true
		}
		return false
	}
	return os.IsNotExist(err) || os.IsPermission(err)
}

// Present interprets an ExecutionEnv result: (val, true, nil) on success,
// (zero, false, nil) on absence, or (zero, false, err) on machine failure (machine-paths.ts:18-22).
func Present[T any](val T, err error) (T, bool, error) {
	if err == nil {
		return val, true, nil
	}
	var zero T
	if IsAbsentError(err) {
		return zero, false, nil
	}
	return zero, false, err
}

// FromRoot returns folder and every ancestor above it from the filesystem root down to folder
// (machine-paths.ts:31-38).
func FromRoot(ctx context.Context, fs env.ExecutionEnv, folder string) ([]string, error) {
	folders := []string{folder}
	for {
		parent, err := fs.JoinPath(ctx, []string{folders[0], ".."})
		if err != nil {
			return nil, err
		}
		if parent == folders[0] {
			return folders, nil
		}
		folders = append([]string{parent}, folders...)
	}
}

// EntriesOf lists dir's entries sorted lexicographically by name, with each symlink's target kind
// resolved; returns (nil, false, nil) when dir is absent (machine-paths.ts:47-58).
func EntriesOf(ctx context.Context, fs env.ExecutionEnv, dir string) ([]Listed, bool, error) {
	raw, ok, err := Present(fs.ListDir(ctx, dir))
	if err != nil || !ok {
		return nil, false, err
	}
	entries := slices.Clone(raw)
	slices.SortFunc(entries, func(a, b env.FileInfo) int {
		if a.Name < b.Name {
			return -1
		}
		if a.Name > b.Name {
			return 1
		}
		return 0
	})
	out := make([]Listed, len(entries))
	for i, entry := range entries {
		kind, err := kindThroughLink(ctx, fs, entry)
		if err != nil {
			return nil, false, err
		}
		out[i] = Listed{
			Name: entry.Name,
			Path: entry.Path,
			Kind: kind,
		}
	}
	return out, true, nil
}

func kindThroughLink(ctx context.Context, fs env.ExecutionEnv, entry env.FileInfo) (env.FileKind, error) {
	if entry.Kind != env.FileKindSymlink {
		return entry.Kind, nil
	}
	realPath, ok, err := Present(fs.CanonicalPath(ctx, entry.Path))
	if err != nil || !ok {
		return "", err
	}
	info, ok, err := Present(fs.FileInfo(ctx, realPath))
	if err != nil || !ok {
		return "", err
	}
	return info.Kind, nil
}

// PathParts splits p on either POSIX '/' or Windows '\' separators (machine-paths.ts:69-71).
func PathParts(p string) []string {
	return splitPathParts(p)
}

// splitPathParts preserves empty segments identically to JS `path.split(/[\\/]/)`.
func splitPathParts(p string) []string {
	return strings.Split(strings.ReplaceAll(p, `\`, "/"), "/")
}

// PathWithinDir reports whether target lies within or equals root after path cleaning.
func PathWithinDir(target, root string) bool {
	cleanTarget := filepath.Clean(target)
	cleanRoot := filepath.Clean(root)
	if cleanTarget == cleanRoot {
		return true
	}
	rel, err := filepath.Rel(cleanRoot, cleanTarget)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return !filepath.IsAbs(rel)
}

// ContainedEnvOptions configures strict workspace-root containment for ContainedEnv.
type ContainedEnvOptions struct {
	// AllowedRoots are the directory roots to which all filesystem reads/stats/lists/watches are confined.
	AllowedRoots []string
	// Home optionally overrides "~" expansion so tests and sandboxed callers never touch real $HOME.
	Home string
}

// ContainedEnv wraps an env.ExecutionEnv and enforces strict root containment (including post-symlink
// canonical path verification) on every filesystem read, stat, directory listing, and watch.
type ContainedEnv struct {
	env.ExecutionEnv
	roots []string
	home  string
}

// NewContainedEnv wraps inner so only paths resolving inside opts.AllowedRoots may be accessed.
func NewContainedEnv(inner env.ExecutionEnv, opts ContainedEnvOptions) *ContainedEnv {
	roots := make([]string, 0, len(opts.AllowedRoots)*2)
	seen := make(map[string]struct{})
	addRoot := func(r string) {
		r = strings.TrimSpace(r)
		if r == "" {
			return
		}
		clean := filepath.Clean(r)
		if abs, err := filepath.Abs(clean); err == nil {
			clean = abs
		}
		if _, ok := seen[clean]; !ok {
			seen[clean] = struct{}{}
			roots = append(roots, clean)
		}
		if resolved, err := filepath.EvalSymlinks(clean); err == nil {
			resolved = filepath.Clean(resolved)
			if _, ok := seen[resolved]; !ok {
				seen[resolved] = struct{}{}
				roots = append(roots, resolved)
			}
		}
	}
	for _, r := range opts.AllowedRoots {
		addRoot(r)
	}
	return &ContainedEnv{
		ExecutionEnv: inner,
		roots:        roots,
		home:         opts.Home,
	}
}

func (c *ContainedEnv) withinRoots(p string) bool {
	if len(c.roots) == 0 {
		return false
	}
	for _, root := range c.roots {
		if PathWithinDir(p, root) {
			return true
		}
	}
	return false
}

func (c *ContainedEnv) expandPath(ctx context.Context, p string) (string, error) {
	if strings.ContainsRune(p, 0) {
		return "", env.NewFileError(env.FileErrorInvalid, "prompt: path contains null byte", p, nil)
	}
	if c.home != "" {
		if p == "~" {
			return filepath.Clean(c.home), nil
		}
		if strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
			return filepath.Join(c.home, p[2:]), nil
		}
	}
	return c.ExecutionEnv.AbsolutePath(ctx, p)
}

func (c *ContainedEnv) checkPath(ctx context.Context, p string) (string, error) {
	abs, err := c.expandPath(ctx, p)
	if err != nil {
		return "", err
	}
	if !c.withinRoots(abs) {
		return "", env.NewFileError(env.FileErrorPermissionDenied, "prompt: path escapes allowed workspace root", abs, nil)
	}
	// Verify post-symlink containment for the path or its deepest existing ancestor.
	realPath, err := c.ExecutionEnv.CanonicalPath(ctx, abs)
	if err == nil {
		if !c.withinRoots(realPath) {
			return "", env.NewFileError(env.FileErrorPermissionDenied, "prompt: symlink escapes allowed workspace root", abs, nil)
		}
		return abs, nil
	}
	if !IsAbsentError(err) {
		return "", err
	}
	// Walk up to check the deepest existing ancestor for escaping symlinks.
	cur := filepath.Dir(abs)
	for cur != "" && cur != abs {
		if !c.withinRoots(cur) {
			break
		}
		ancReal, ancErr := c.ExecutionEnv.CanonicalPath(ctx, cur)
		if ancErr == nil {
			if !c.withinRoots(ancReal) {
				return "", env.NewFileError(env.FileErrorPermissionDenied, "prompt: ancestor symlink escapes allowed workspace root", abs, nil)
			}
			break
		}
		if !IsAbsentError(ancErr) {
			return "", ancErr
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return abs, nil
}

// AbsolutePath resolves p, expanding "~" against Home when configured.
func (c *ContainedEnv) AbsolutePath(ctx context.Context, p string) (string, error) {
	return c.expandPath(ctx, p)
}

// CanonicalPath resolves symlinks and refuses targets outside AllowedRoots.
func (c *ContainedEnv) CanonicalPath(ctx context.Context, p string) (string, error) {
	abs, err := c.expandPath(ctx, p)
	if err != nil {
		return "", err
	}
	if !c.withinRoots(abs) {
		return "", env.NewFileError(env.FileErrorPermissionDenied, "prompt: path escapes allowed workspace root", abs, nil)
	}
	realPath, err := c.ExecutionEnv.CanonicalPath(ctx, abs)
	if err != nil {
		return "", err
	}
	if !c.withinRoots(realPath) {
		return "", env.NewFileError(env.FileErrorPermissionDenied, "prompt: symlink escapes allowed workspace root", abs, nil)
	}
	return realPath, nil
}

// FileInfo stats p only if contained within AllowedRoots.
func (c *ContainedEnv) FileInfo(ctx context.Context, p string) (env.FileInfo, error) {
	abs, err := c.checkPath(ctx, p)
	if err != nil {
		return env.FileInfo{}, err
	}
	return c.ExecutionEnv.FileInfo(ctx, abs)
}

// ListDir lists p only if contained within AllowedRoots.
func (c *ContainedEnv) ListDir(ctx context.Context, p string) ([]env.FileInfo, error) {
	abs, err := c.checkPath(ctx, p)
	if err != nil {
		return nil, err
	}
	return c.ExecutionEnv.ListDir(ctx, abs)
}

// ReadTextFile reads p only if contained within AllowedRoots (post-symlink).
func (c *ContainedEnv) ReadTextFile(ctx context.Context, p string) (string, error) {
	abs, err := c.checkPath(ctx, p)
	if err != nil {
		return "", err
	}
	return c.ExecutionEnv.ReadTextFile(ctx, abs)
}

// ReadBinaryFile reads p only if contained within AllowedRoots (post-symlink).
func (c *ContainedEnv) ReadBinaryFile(ctx context.Context, p string) ([]byte, error) {
	abs, err := c.checkPath(ctx, p)
	if err != nil {
		return nil, err
	}
	return c.ExecutionEnv.ReadBinaryFile(ctx, abs)
}

// Exists checks existence only if p is contained within AllowedRoots.
func (c *ContainedEnv) Exists(ctx context.Context, p string) (bool, error) {
	abs, err := c.checkPath(ctx, p)
	if err != nil {
		if IsAbsentError(err) {
			return false, nil
		}
		return false, err
	}
	return c.ExecutionEnv.Exists(ctx, abs)
}

// Watch watches only those targets that lie within AllowedRoots.
func (c *ContainedEnv) Watch(ctx context.Context, targets []env.WatchTarget, onChange func(env.FileChange)) (env.FileWatcher, error) {
	filtered := make([]env.WatchTarget, 0, len(targets))
	for _, t := range targets {
		abs, err := c.expandPath(ctx, t.Path)
		if err != nil || !c.withinRoots(abs) {
			continue
		}
		t.Path = abs
		filtered = append(filtered, t)
	}
	return c.ExecutionEnv.Watch(ctx, filtered, onChange)
}

func effectiveEnv(e env.ExecutionEnv, home string, allowedRoots []string) env.ExecutionEnv {
	if e == nil || len(allowedRoots) == 0 {
		return e
	}
	return NewContainedEnv(e, ContainedEnvOptions{
		AllowedRoots: allowedRoots,
		Home:         home,
	})
}
