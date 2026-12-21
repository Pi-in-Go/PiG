package files

import (
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Strict workspace-root path containment aligned with internal/server/files_download.go
// and internal/server/skin_extras.go.

var (
	ErrPathRequired      = errors.New("path is required")
	ErrPathInvalid       = errors.New("invalid path")
	ErrPathNotRelative   = errors.New("path must be relative to workspace")
	ErrPathEscapesRoot   = errors.New("path escapes workspace root")
	ErrPathDotGitBlocked = errors.New("access to .git is not allowed")
	ErrWorkspaceRoot     = errors.New("workspace root unavailable")
	ErrTargetNotFound    = errors.New("file not found")
)

// ContainOptions configures ResolveContainedPath behavior.
type ContainOptions struct {
	AllowDotGit      bool
	AllowNonExistent bool
}

// HasDotGitComponent reports whether any slash-separated path segment is ".git" (case-insensitive).
func HasDotGitComponent(relSlash string) bool {
	for _, seg := range strings.Split(relSlash, "/") {
		if strings.EqualFold(seg, ".git") {
			return true
		}
	}
	return false
}

// CleanRelWorkspacePath normalizes a relative path and rejects null bytes, absolute paths,
// drive/UNC prefixes, traversal escapes (".."), and ".git" components.
func CleanRelWorkspacePath(raw string, allowDotGit ...bool) (string, error) {
	rel := strings.TrimSpace(raw)
	if rel == "" {
		return "", ErrPathRequired
	}
	if strings.ContainsRune(rel, 0) {
		return "", ErrPathInvalid
	}
	if filepath.IsAbs(rel) || filepath.VolumeName(rel) != "" || strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, "\\") {
		return "", ErrPathNotRelative
	}
	norm := strings.ReplaceAll(rel, "\\", "/")
	if len(norm) >= 2 && norm[1] == ':' && ((norm[0] >= 'a' && norm[0] <= 'z') || (norm[0] >= 'A' && norm[0] <= 'Z')) {
		return "", ErrPathNotRelative
	}
	cleaned := path.Clean(norm)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return "", ErrPathEscapesRoot
	}
	allowGit := len(allowDotGit) > 0 && allowDotGit[0]
	if !allowGit && HasDotGitComponent(cleaned) {
		return "", ErrPathDotGitBlocked
	}
	return cleaned, nil
}

// PathWithinDir reports whether target lies within or equals root (using filepath.Rel after Clean).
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
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// VerifyNoDotGitAfterSymlinks resolves symlinks in the existing prefix of cleaned inside
// workspaceRoot and rejects if any resolved prefix escapes workspaceRoot or enters a .git directory.
func VerifyNoDotGitAfterSymlinks(workspaceRoot, cleaned string) error {
	evalRoot := workspaceRoot
	if r, err := filepath.EvalSymlinks(workspaceRoot); err == nil {
		evalRoot = r
	}
	segs := strings.Split(cleaned, "/")
	cur := evalRoot
	for i, seg := range segs {
		next := filepath.Join(cur, seg)
		info, err := os.Lstat(next)
		if err != nil {
			break
		}
		if info.Mode()&os.ModeSymlink != 0 {
			resolved, rerr := filepath.EvalSymlinks(next)
			if rerr != nil {
				return ErrPathEscapesRoot
			}
			if !PathWithinDir(resolved, evalRoot) {
				return ErrPathEscapesRoot
			}
			relFromRoot, rerr := filepath.Rel(evalRoot, resolved)
			if rerr != nil {
				return ErrPathEscapesRoot
			}
			if HasDotGitComponent(filepath.ToSlash(relFromRoot)) {
				return ErrPathDotGitBlocked
			}
			if i+1 < len(segs) {
				tail := strings.Join(segs[i+1:], "/")
				if HasDotGitComponent(tail) {
					return ErrPathDotGitBlocked
				}
			}
			cur = resolved
			continue
		}
		cur = next
	}
	return nil
}

// ResolveContainedPath resolves rawPath strictly inside workspaceRoot, rejecting null bytes,
// traversal escapes, absolute paths, and symlinks resolving outside workspaceRoot.
// Returns (resolvedRoot, cleanedRelSlash, evalFullPath, err).
func ResolveContainedPath(workspaceRoot, rawPath string, opts ...ContainOptions) (string, string, string, error) {
	var opt ContainOptions
	if len(opts) > 0 {
		opt = opts[0]
	}
	cleaned, err := CleanRelWorkspacePath(rawPath, opt.AllowDotGit)
	if err != nil {
		return "", "", "", err
	}
	trimmedRoot := strings.TrimSpace(workspaceRoot)
	if trimmedRoot == "" || strings.ContainsRune(trimmedRoot, 0) {
		return "", "", "", ErrWorkspaceRoot
	}
	absRoot, err := filepath.Abs(trimmedRoot)
	if err != nil {
		return "", "", "", ErrWorkspaceRoot
	}
	resolvedRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return "", "", "", ErrWorkspaceRoot
	}
	if !opt.AllowDotGit {
		if err := VerifyNoDotGitAfterSymlinks(resolvedRoot, cleaned); err != nil {
			return "", "", "", err
		}
	}
	full := filepath.Join(resolvedRoot, filepath.FromSlash(cleaned))
	evalTarget, err := filepath.EvalSymlinks(full)
	if err != nil {
		if !os.IsNotExist(err) {
			return "", "", "", ErrPathEscapesRoot
		}
		if !opt.AllowNonExistent {
			return "", "", "", ErrTargetNotFound
		}
		// For non-existent targets (e.g. upload destination), verify deepest existing ancestor
		// resolves strictly within resolvedRoot and has no symlink escape along its prefix.
		ancestorEval, tailParts, aerr := resolveDeepestAncestor(resolvedRoot, full)
		if aerr != nil {
			return "", "", "", aerr
		}
		if !PathWithinDir(ancestorEval, resolvedRoot) {
			return "", "", "", ErrPathEscapesRoot
		}
		joined := ancestorEval
		for _, p := range tailParts {
			joined = filepath.Join(joined, p)
		}
		return resolvedRoot, cleaned, joined, nil
	}
	if !PathWithinDir(evalTarget, resolvedRoot) {
		return "", "", "", ErrPathEscapesRoot
	}
	if !opt.AllowDotGit {
		relEval, rerr := filepath.Rel(resolvedRoot, evalTarget)
		if rerr != nil || HasDotGitComponent(filepath.ToSlash(relEval)) {
			return "", "", "", ErrPathDotGitBlocked
		}
	}
	return resolvedRoot, cleaned, evalTarget, nil
}

func resolveDeepestAncestor(resolvedRoot, full string) (string, []string, error) {
	cur := full
	var tail []string
	for {
		eval, err := filepath.EvalSymlinks(cur)
		if err == nil {
			// Reverse tail
			for i, j := 0, len(tail)-1; i < j; i, j = i+1, j-1 {
				tail[i], tail[j] = tail[j], tail[i]
			}
			return eval, tail, nil
		}
		if !os.IsNotExist(err) {
			return "", nil, ErrPathEscapesRoot
		}
		if filepath.Clean(cur) == filepath.Clean(resolvedRoot) {
			return "", nil, ErrWorkspaceRoot
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", nil, ErrPathEscapesRoot
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
}
