package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	maxAttachmentBytes  = 25 << 20 // ATTACH_MAX of upstream transcript/uploads.ts
	maxAttachmentFiles  = 128
	maxShellOutputBytes = 64 * 1024 // 64 KiB cap
	maxConcurrentShells = 4
	defaultShellTimeout = 30 * time.Second
)

var validGitRevisionRe = regexp.MustCompile(`^[A-Za-z0-9._/@^~-]+$`)

// AttachmentReceipt describes a file uploaded to the server for use in a prompt.
type AttachmentReceipt struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Path      string `json:"path"`
	Mime      string `json:"mime"`
	Size      int64  `json:"size"`
	CreatedAt string `json:"createdAt"`
}

// WorktreeInfo describes a git worktree for the active repository.
type WorktreeInfo struct {
	Path   string `json:"path"`
	Head   string `json:"head,omitempty"`
	Branch string `json:"branch,omitempty"`
	Bare   bool   `json:"bare,omitempty"`
}

type skinExtrasState struct {
	mu            sync.Mutex
	attachments   map[string]AttachmentReceipt
	attachOwners  map[string]string
	attachOrder   []string
	attachBuckets map[string][]string
	shellSem      chan struct{}
}

func (s *Server) cleanAttachmentsAtStart() {
	if dir, err := s.skinDataDir(); err == nil {
		_ = os.RemoveAll(filepath.Join(dir, "attachments"))
	}
}

func (s *Server) ensureSkinExtras() *skinExtrasState {
	s.extrasOnce.Do(func() {
		s.extras = &skinExtrasState{
			attachments:   make(map[string]AttachmentReceipt),
			attachOwners:  make(map[string]string),
			attachBuckets: make(map[string][]string),
			shellSem:      make(chan struct{}, maxConcurrentShells),
		}
	})
	return s.extras
}

func (s *Server) skinDataDir() (string, error) {
	if s.cfg.Runtime != nil {
		if d := strings.TrimSpace(s.cfg.Runtime.Liveness().DataDir); d != "" {
			return d, nil
		}
	}
	if strings.TrimSpace(s.cfg.IsolatedRoot) != "" {
		return filepath.Join(s.cfg.IsolatedRoot, "data"), nil
	}
	return "", errors.New("persistent data directory is not configured")
}

// requireStrictMutationHeaders enforces Content-Type and Origin / Sec-Fetch-Site: same-origin
// on sensitive mutating endpoints.
func (s *Server) requireStrictMutationHeaders(w http.ResponseWriter, r *http.Request, allowMultipart bool) bool {
	ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	if semi := strings.IndexByte(ct, ';'); semi >= 0 {
		ct = strings.TrimSpace(ct[:semi])
	}
	validCT := ct == "application/json" || (allowMultipart && ct == "multipart/form-data")
	if !validCT {
		writeJSONError(w, http.StatusUnsupportedMediaType, "Content-Type must be application/json")
		return false
	}
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	secFetch := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")))
	if origin != "" {
		if !sameOriginHost(origin, r.Host) {
			writeJSONError(w, http.StatusForbidden, "cross-origin mutation refused")
			return false
		}
		return true
	}
	if secFetch != "" {
		if secFetch != "same-origin" {
			writeJSONError(w, http.StatusForbidden, "cross-site mutation refused")
			return false
		}
		return true
	}
	writeJSONError(w, http.StatusForbidden, "Origin or Sec-Fetch-Site: same-origin header required")
	return false
}

// isHFSIgnorable mirrors git's utf8.c `is_hfs_ignorable` (HFS+ default-ignorable code points
// stripped by macOS HFS+ during filename comparison, e.g. U+200C..U+200F, U+202A..U+202E,
// U+206A..U+206F, U+FEFF).
func isHFSIgnorable(r rune) bool {
	switch {
	case r >= 0x200c && r <= 0x200f:
		return true
	case r >= 0x202a && r <= 0x202e:
		return true
	case r >= 0x206a && r <= 0x206f:
		return true
	case r == 0xfeff:
		return true
	}
	return false
}

// isDotGitSegment ports git's `is_hfs_dotgit` (utf8.c) and `is_ntfs_dotgit` (path.c):
//   - Case-insensitive `.git`
//   - HFS+ ignorable code points stripped (`is_hfs_dotgit` in git/utf8.c)
//   - NTFS alternate data streams after `:` stripped (`is_ntfs_dotgit` in git/path.c)
//   - NTFS trailing dots and spaces stripped (`is_ntfs_dotgit` in git/path.c)
//   - NTFS 8.3 short-name equivalents `git~<digits>` (`is_ntfs_dotgit` in git/path.c)
func isDotGitSegment(seg string) bool {
	// Strip NTFS alternate data stream suffix (anything from first ':') per git/path.c is_ntfs_dotgit.
	if idx := strings.IndexByte(seg, ':'); idx >= 0 {
		seg = seg[:idx]
	}
	// Strip HFS+ ignorable code points per git/utf8.c is_hfs_dotgit.
	var b strings.Builder
	b.Grow(len(seg))
	for _, r := range seg {
		if isHFSIgnorable(r) {
			continue
		}
		b.WriteRune(r)
	}
	// Strip trailing dots and spaces per git/path.c is_ntfs_dotgit.
	norm := strings.TrimRight(b.String(), ". ")
	if strings.EqualFold(norm, ".git") {
		return true
	}
	// Check NTFS 8.3 short name `git~<digits>` (optional extension) per git/path.c is_ntfs_dotgit.
	lower := strings.ToLower(norm)
	if strings.HasPrefix(lower, "git~") {
		rest := lower[4:]
		if dot := strings.IndexByte(rest, '.'); dot >= 0 {
			rest = rest[:dot]
		}
		if len(rest) > 0 {
			allDigits := true
			for i := 0; i < len(rest); i++ {
				if rest[i] < '0' || rest[i] > '9' {
					allDigits = false
					break
				}
			}
			if allDigits {
				return true
			}
		}
	}
	return false
}

// hasDotGitComponent checks every path segment against isDotGitSegment.
func hasDotGitComponent(relSlash string) bool {
	for _, seg := range strings.Split(relSlash, "/") {
		if seg != "" && isDotGitSegment(seg) {
			return true
		}
	}
	return false
}

// cleanRelWorkspacePath normalizes a relative path and rejects traversal, absolute paths,
// and `.git` segments before any filesystem operation.
func cleanRelWorkspacePath(raw string) (string, error) {
	rel := strings.TrimSpace(raw)
	if rel == "" {
		return "", errors.New("path is required")
	}
	if strings.ContainsRune(rel, 0) {
		return "", errors.New("invalid path")
	}
	if filepath.IsAbs(rel) || filepath.VolumeName(rel) != "" || strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, "\\") {
		return "", errors.New("path must be relative to workspace")
	}
	norm := strings.ReplaceAll(rel, "\\", "/")
	if len(norm) >= 2 && norm[1] == ':' && ((norm[0] >= 'a' && norm[0] <= 'z') || (norm[0] >= 'A' && norm[0] <= 'Z')) {
		return "", errors.New("path must be relative to workspace")
	}
	cleaned := path.Clean(norm)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return "", errors.New("path escapes workspace root")
	}
	if hasDotGitComponent(cleaned) {
		return "", errors.New("access to .git is not allowed")
	}
	return cleaned, nil
}

// verifyNoDotGitAfterSymlinks resolves symlinks in the existing prefix of cleaned inside
// workspaceRoot and rejects if the resolved relative path contains any `.git` segment
// (e.g. a committed symlink `x -> .git` accessed as `x/config`).
func verifyNoDotGitAfterSymlinks(workspaceRoot, cleaned string) error {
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
			// Remaining segments do not exist yet; already checked by hasDotGitComponent.
			break
		}
		if info.Mode()&os.ModeSymlink != 0 {
			resolved, rerr := filepath.EvalSymlinks(next)
			if rerr != nil {
				return errors.New("symlink target is not allowed")
			}
			if !pathWithinDir(resolved, evalRoot) {
				return errors.New("path escapes workspace root")
			}
			relFromRoot, rerr := filepath.Rel(evalRoot, resolved)
			if rerr != nil {
				return errors.New("path escapes workspace root")
			}
			if hasDotGitComponent(filepath.ToSlash(relFromRoot)) {
				return errors.New("access to .git is not allowed")
			}
			// Check the rest of the path anchored at resolved too.
			if i+1 < len(segs) {
				tail := strings.Join(segs[i+1:], "/")
				if hasDotGitComponent(tail) {
					return errors.New("access to .git is not allowed")
				}
			}
			cur = resolved
			continue
		}
		cur = next
	}
	return nil
}

// openActiveWorkspaceRoot opens the current workspace root via os.OpenRoot so every
// file mutation is kernel-confined to that directory (no symlink/.. escape, no TOCTOU).
func (s *Server) openActiveWorkspaceRoot() (*os.Root, string, error) {
	base := s.currentCWD()
	if base == "" {
		return nil, "", errors.New("workspace root is not configured")
	}
	absBase, err := filepath.Abs(base)
	if err != nil {
		return nil, "", err
	}
	root, err := os.OpenRoot(absBase)
	if err != nil {
		return nil, "", err
	}
	return root, absBase, nil
}

func (s *Server) requireRemoteTerminalOptIn(w http.ResponseWriter, r *http.Request, action string) bool {
	if r.RemoteAddr != "" && !isLoopbackRemoteAddr(r.RemoteAddr) && !s.cfg.AllowRemoteTerminal {
		writeJSONError(w, http.StatusForbidden, "remote "+action+" requires --allow-remote-terminal")
		return false
	}
	return true
}

// handleWorkspaceFileCreate creates a file inside the active workspace via *os.Root.
// Takes no caller cwd parameter; refuses existing files unless overwrite:true.
func (s *Server) handleWorkspaceFileCreate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if !s.requireStrictMutationHeaders(w, r, false) {
		return
	}
	if !s.requireRemoteTerminalOptIn(w, r, "file mutations") {
		return
	}
	var req struct {
		Path      string `json:"path"`
		Content   string `json:"content"`
		Overwrite bool   `json:"overwrite"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&req); err != nil {
		writeDecodeError(w, err)
		return
	}
	cleaned, err := cleanRelWorkspacePath(req.Path)
	if err != nil {
		writeJSONError(w, http.StatusForbidden, err.Error())
		return
	}
	root, absBase, err := s.openActiveWorkspaceRoot()
	if err != nil {
		writeJSONError(w, http.StatusForbidden, err.Error())
		return
	}
	defer func() { _ = root.Close() }()

	if err := verifyNoDotGitAfterSymlinks(absBase, cleaned); err != nil {
		writeJSONError(w, http.StatusForbidden, err.Error())
		return
	}
	if dir := path.Dir(cleaned); dir != "." && dir != "" {
		if err := root.MkdirAll(filepath.FromSlash(dir), 0o755); err != nil {
			writeJSONError(w, http.StatusForbidden, err.Error())
			return
		}
	}
	osRel := filepath.FromSlash(cleaned)
	if linfo, lerr := root.Lstat(osRel); lerr == nil && linfo.Mode()&os.ModeSymlink != 0 {
		writeJSONError(w, http.StatusForbidden, "symlink target is not allowed")
		return
	}
	flags := os.O_WRONLY | os.O_CREATE
	if req.Overwrite {
		flags |= os.O_TRUNC
	} else {
		flags |= os.O_EXCL
	}
	f, err := root.OpenFile(osRel, flags, 0o644)
	if err != nil {
		switch {
		case errors.Is(err, os.ErrExist):
			writeJSONError(w, http.StatusConflict, "file already exists (pass overwrite: true to replace)")
		default:
			writeJSONError(w, http.StatusForbidden, err.Error())
		}
		return
	}
	_, writeErr := f.WriteString(req.Content)
	closeErr := f.Close()
	if writeErr != nil {
		writeJSONError(w, http.StatusInternalServerError, writeErr.Error())
		return
	}
	if closeErr != nil {
		writeJSONError(w, http.StatusInternalServerError, closeErr.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "path": cleaned})
}

// handleWorkspaceFileRename renames a file inside the active workspace via *os.Root.
// Takes no caller cwd parameter; refuses overwriting an existing destination unless overwrite:true.
func (s *Server) handleWorkspaceFileRename(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if !s.requireStrictMutationHeaders(w, r, false) {
		return
	}
	if !s.requireRemoteTerminalOptIn(w, r, "file mutations") {
		return
	}
	var req struct {
		From      string `json:"from"`
		To        string `json:"to"`
		Overwrite bool   `json:"overwrite"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&req); err != nil {
		writeDecodeError(w, err)
		return
	}
	cleanFrom, err := cleanRelWorkspacePath(req.From)
	if err != nil {
		writeJSONError(w, http.StatusForbidden, err.Error())
		return
	}
	cleanTo, err := cleanRelWorkspacePath(req.To)
	if err != nil {
		writeJSONError(w, http.StatusForbidden, err.Error())
		return
	}
	root, absBase, err := s.openActiveWorkspaceRoot()
	if err != nil {
		writeJSONError(w, http.StatusForbidden, err.Error())
		return
	}
	defer func() { _ = root.Close() }()

	if err := verifyNoDotGitAfterSymlinks(absBase, cleanFrom); err != nil {
		writeJSONError(w, http.StatusForbidden, err.Error())
		return
	}
	if err := verifyNoDotGitAfterSymlinks(absBase, cleanTo); err != nil {
		writeJSONError(w, http.StatusForbidden, err.Error())
		return
	}
	osFrom := filepath.FromSlash(cleanFrom)
	osTo := filepath.FromSlash(cleanTo)
	if !req.Overwrite {
		if _, err := root.Lstat(osTo); err == nil {
			writeJSONError(w, http.StatusConflict, "destination already exists (pass overwrite: true to replace)")
			return
		}
	}
	if dir := path.Dir(cleanTo); dir != "." && dir != "" {
		if err := root.MkdirAll(filepath.FromSlash(dir), 0o755); err != nil {
			writeJSONError(w, http.StatusForbidden, err.Error())
			return
		}
	}
	if err := root.Rename(osFrom, osTo); err != nil {
		status := http.StatusForbidden
		if errors.Is(err, os.ErrNotExist) {
			status = http.StatusNotFound
		}
		s.writeError(w, status, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "path": cleanTo})
}

// handleWorkspaceFileDelete deletes a file inside the active workspace via *os.Root.
func (s *Server) handleWorkspaceFileDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost && r.Method != http.MethodDelete {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if !s.requireStrictMutationHeaders(w, r, false) {
		return
	}
	if !s.requireRemoteTerminalOptIn(w, r, "file mutations") {
		return
	}
	var req struct {
		Path string `json:"path"`
	}
	if r.Body != nil {
		if !decodeOptional(w, r, 64*1024, &req) {
			return
		}
	}
	cleaned, err := cleanRelWorkspacePath(req.Path)
	if err != nil {
		writeJSONError(w, http.StatusForbidden, err.Error())
		return
	}
	root, absBase, err := s.openActiveWorkspaceRoot()
	if err != nil {
		writeJSONError(w, http.StatusForbidden, err.Error())
		return
	}
	defer func() { _ = root.Close() }()

	if err := verifyNoDotGitAfterSymlinks(absBase, cleaned); err != nil {
		writeJSONError(w, http.StatusForbidden, err.Error())
		return
	}
	if err := root.Remove(filepath.FromSlash(cleaned)); err != nil {
		status := http.StatusForbidden
		if errors.Is(err, os.ErrNotExist) {
			status = http.StatusNotFound
		}
		s.writeError(w, status, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// resolveWorktreeTarget accepts ONLY a single new sibling directory name directly beside
// the repository root (no subdirectories like `.config/git`, no traversal, no leading '-').
// If an absolute path is supplied, it must be a direct child of filepath.Dir(repoRoot).
func resolveWorktreeTarget(repoRoot, rawPath string) (string, error) {
	p := strings.TrimSpace(rawPath)
	if p == "" {
		return "", errors.New("path is required")
	}
	if strings.HasPrefix(p, "-") {
		return "", errors.New("worktree name must not start with '-'")
	}
	evalRepo := repoRoot
	if r, err := filepath.EvalSymlinks(repoRoot); err == nil {
		evalRepo = r
	}
	parentDir := filepath.Dir(evalRepo)
	if evalParent, err := filepath.EvalSymlinks(parentDir); err == nil {
		parentDir = evalParent
	}

	var name string
	if filepath.IsAbs(p) {
		cleanAbs := filepath.Clean(p)
		absParent := filepath.Dir(cleanAbs)
		if evalAbsParent, err := filepath.EvalSymlinks(absParent); err == nil {
			absParent = evalAbsParent
		}
		if absParent != parentDir {
			return "", errors.New("worktree must be a single directory directly beside the repository")
		}
		name = filepath.Base(cleanAbs)
	} else {
		// Reject any path separator or nested path (e.g. ".config/git").
		if strings.ContainsAny(p, `/\`) {
			return "", errors.New("worktree must be a single directory name directly beside the repository")
		}
		name = p
	}
	if name == "" || name == "." || name == ".." || strings.HasPrefix(name, "-") || strings.HasPrefix(name, ".") {
		return "", errors.New("invalid worktree directory name")
	}
	candidate := filepath.Join(parentDir, name)
	if candidate == evalRepo {
		return "", errors.New("worktree path cannot equal repository root")
	}
	if linfo, err := os.Lstat(candidate); err == nil && linfo.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("worktree path cannot be a symlink")
	}
	return candidate, nil
}

func validateGitRefArg(raw, fieldName string) (string, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "", nil
	}
	if strings.HasPrefix(v, "-") || strings.Contains(v, "..") || !validGitRevisionRe.MatchString(v) {
		return "", fmt.Errorf("invalid %s", fieldName)
	}
	return v, nil
}

// handleWorkspaceWorktrees lists, creates, or removes git worktrees (/api/workspace/worktrees).
func (s *Server) handleWorkspaceWorktrees(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), gitOpTimeout)
	defer cancel()

	switch r.Method {
	case http.MethodGet:
		root, err := s.resolveTerminalCWD(r.URL.Query().Get("cwd"))
		if err != nil {
			writeJSONError(w, http.StatusForbidden, err.Error())
			return
		}
		out, err := runGitCmd(ctx, root, "worktree", "list", "--porcelain")
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"cwd":       root,
			"worktrees": parseGitWorktrees(out),
		})
	case http.MethodPost:
		if !s.requireStrictMutationHeaders(w, r, false) {
			return
		}
		if !s.requireRemoteTerminalOptIn(w, r, "worktree mutations") {
			return
		}
		var req struct {
			CWD    string `json:"cwd"`
			Path   string `json:"path"`
			Branch string `json:"branch"`
			Base   string `json:"base"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&req); err != nil {
			writeDecodeError(w, err)
			return
		}
		root, err := s.resolveTerminalCWD(req.CWD)
		if err != nil {
			writeJSONError(w, http.StatusForbidden, err.Error())
			return
		}
		wtPath, err := resolveWorktreeTarget(root, req.Path)
		if err != nil {
			writeJSONError(w, http.StatusForbidden, err.Error())
			return
		}
		branch, err := validateGitRefArg(req.Branch, "branch")
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		base, err := validateGitRefArg(req.Base, "base")
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		args := []string{"worktree", "add"}
		if branch != "" {
			args = append(args, "-b", branch)
		}
		args = append(args, "--", wtPath)
		if base != "" {
			args = append(args, base)
		}
		if _, err := runGitCmd(ctx, root, args...); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		out, _ := runGitCmd(ctx, root, "worktree", "list", "--porcelain")
		writeJSON(w, http.StatusCreated, map[string]any{
			"ok":        true,
			"path":      wtPath,
			"worktrees": parseGitWorktrees(out),
		})
	case http.MethodDelete:
		if !s.requireStrictMutationHeaders(w, r, false) {
			return
		}
		if !s.requireRemoteTerminalOptIn(w, r, "worktree mutations") {
			return
		}
		var req struct {
			CWD   string `json:"cwd"`
			Path  string `json:"path"`
			Force bool   `json:"force"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&req); err != nil {
			writeDecodeError(w, err)
			return
		}
		root, err := s.resolveTerminalCWD(req.CWD)
		if err != nil {
			writeJSONError(w, http.StatusForbidden, err.Error())
			return
		}
		wtPath, err := resolveWorktreeTarget(root, req.Path)
		if err != nil {
			writeJSONError(w, http.StatusForbidden, err.Error())
			return
		}
		args := []string{"worktree", "remove"}
		if req.Force {
			args = append(args, "--force")
		}
		args = append(args, "--", wtPath)
		if _, err := runGitCmd(ctx, root, args...); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		out, _ := runGitCmd(ctx, root, "worktree", "list", "--porcelain")
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"worktrees": parseGitWorktrees(out),
		})
	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func parseGitWorktrees(porcelain string) []WorktreeInfo {
	var out []WorktreeInfo
	var cur *WorktreeInfo
	for _, raw := range strings.Split(porcelain, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			if cur != nil {
				out = append(out, *cur)
				cur = nil
			}
			continue
		}
		switch {
		case strings.HasPrefix(line, "worktree "):
			if cur != nil {
				out = append(out, *cur)
			}
			cur = &WorktreeInfo{Path: strings.TrimSpace(strings.TrimPrefix(line, "worktree "))}
		case cur != nil && strings.HasPrefix(line, "HEAD "):
			cur.Head = strings.TrimSpace(strings.TrimPrefix(line, "HEAD "))
		case cur != nil && strings.HasPrefix(line, "branch "):
			br := strings.TrimSpace(strings.TrimPrefix(line, "branch "))
			cur.Branch = strings.TrimPrefix(br, "refs/heads/")
		case cur != nil && line == "bare":
			cur.Bare = true
		}
	}
	if cur != nil {
		out = append(out, *cur)
	}
	if out == nil {
		return []WorktreeInfo{}
	}
	return out
}

// handleAttachments uploads a file attachment (POST /api/attachments) or lists receipts (GET /api/attachments).
func (s *Server) handleAttachments(w http.ResponseWriter, r *http.Request) {
	// An owner lists them all. Whoever else may send somewhere adds files to what they send, and is not told where on
	// this computer they are.
	owner, _, status, msg := s.callerCanSend(r)
	bucketKey := "owner"
	if !owner {
		caller, _, known := s.callerForRequest(r)
		if status == http.StatusUnauthorized || !known {
			writeJSONError(w, http.StatusUnauthorized, signInFirstMsg)
			return
		}
		if r.Method != http.MethodPost || !s.cfg.Runtime.MaySendSomewhere(caller) {
			writeJSONError(w, http.StatusForbidden, msg)
			return
		}
		bucketKey = "person:" + caller.Person
	}
	ex := s.ensureSkinExtras()
	switch r.Method {
	case http.MethodGet:
		ex.mu.Lock()
		list := make([]AttachmentReceipt, 0, len(ex.attachOrder))
		for _, id := range ex.attachOrder {
			if rec, ok := ex.attachments[id]; ok {
				list = append(list, rec)
			}
		}
		ex.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"attachments": list})
	case http.MethodPost:
		if !s.requireStrictMutationHeaders(w, r, true) {
			return
		}
		dataDir, err := s.skinDataDir()
		if err != nil {
			writeJSONError(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxAttachmentBytes+64*1024)
		if !strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "multipart/form-data") {
			writeJSONError(w, http.StatusUnsupportedMediaType, "multipart/form-data upload required")
			return
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				writeJSONError(w, http.StatusRequestEntityTooLarge, "the file is larger than 25 MB")
				return
			}
			writeJSONError(w, http.StatusBadRequest, "invalid multipart upload")
			return
		}
		f, hdr, err := r.FormFile("file")
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, "missing file field")
			return
		}
		defer func() { _ = f.Close() }()
		filename := filepath.Base(strings.TrimSpace(hdr.Filename))
		data, err := io.ReadAll(io.LimitReader(f, maxAttachmentBytes+1))
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		if len(data) == 0 {
			writeJSONError(w, http.StatusBadRequest, "empty attachment")
			return
		}
		if len(data) > maxAttachmentBytes {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "the file is larger than 25 MB")
			return
		}
		if filename == "" || filename == "." || filename == "/" {
			filename = "attachment.bin"
		}
		mimeType := http.DetectContentType(data)
		var randBuf [8]byte
		_, _ = rand.Read(randBuf[:])
		id := "att-" + hex.EncodeToString(randBuf[:])
		dir := filepath.Join(dataDir, "attachments")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			s.writeError(w, http.StatusInternalServerError, err)
			return
		}
		safeName := strings.Map(func(r rune) rune {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '-' || r == '_' {
				return r
			}
			return '_'
		}, filename)
		fullPath := filepath.Join(dir, id+"-"+safeName)
		if err := os.WriteFile(fullPath, data, 0o600); err != nil {
			s.writeError(w, http.StatusInternalServerError, err)
			return
		}
		rec := AttachmentReceipt{
			ID:        id,
			Name:      filename,
			Path:      fullPath,
			Mime:      mimeType,
			Size:      int64(len(data)),
			CreatedAt: time.Now().UTC().Format(time.RFC3339),
		}
		ex.mu.Lock()
		ex.attachments[id] = rec
		ex.attachOwners[id] = bucketKey
		ex.attachOrder = append(ex.attachOrder, id)
		ex.attachBuckets[bucketKey] = append(ex.attachBuckets[bucketKey], id)
		for len(ex.attachBuckets[bucketKey]) > maxAttachmentFiles {
			oldID := ex.attachBuckets[bucketKey][0]
			ex.attachBuckets[bucketKey] = ex.attachBuckets[bucketKey][1:]
			if oldRec, ok := ex.attachments[oldID]; ok {
				_ = os.Remove(oldRec.Path)
				delete(ex.attachments, oldID)
			}
			delete(ex.attachOwners, oldID)
			ex.attachOrder = slices.DeleteFunc(ex.attachOrder, func(each string) bool { return each == oldID })
		}
		ex.mu.Unlock()
		if !owner {
			rec.Path = ""
		}
		writeJSON(w, http.StatusCreated, rec)
	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

type cappedBuffer struct {
	mu        sync.Mutex
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	rem := c.limit - c.buf.Len()
	if rem > 0 {
		if len(p) <= rem {
			_, _ = c.buf.Write(p)
		} else {
			_, _ = c.buf.Write(p[:rem])
			c.truncated = true
		}
	} else if len(p) > 0 {
		c.truncated = true
	}
	return len(p), nil
}

func (c *cappedBuffer) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.buf.String()
	if c.truncated {
		s += "\n[output truncated]"
	}
	return s
}

// formatWindowsChatShellCmdLine builds the raw Windows command line for cmd.exe
// so Go's os/exec does not escape nested double quotes into \".
func formatWindowsChatShellCmdLine(cmdStr string) string {
	return `cmd.exe /D /S /C "` + cmdStr + `"`
}

// handleChatShell executes a local shell command in the confined workspace without invoking an LLM (POST /api/chat/shell).
// Enforces loopback-only execution unless --allow-remote-terminal is set, terminal CWD jail,
// minimal buildTerminalEnv, process-group kill on exit/timeout/disconnect, 64 KiB output cap, and concurrency cap.
func (s *Server) handleChatShell(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if !s.requireStrictMutationHeaders(w, r, false) {
		return
	}
	if !s.requireRemoteTerminalOptIn(w, r, "shell commands") {
		return
	}
	var req struct {
		Command               string `json:"command"`
		CWD                   string `json:"cwd"`
		DurableConversationID string `json:"durableConversationId"`
		TimeoutMs             int    `json:"timeoutMs"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&req); err != nil {
		writeDecodeError(w, err)
		return
	}
	cmdStr := strings.TrimSpace(req.Command)
	if cmdStr == "" {
		writeJSONError(w, http.StatusBadRequest, "command is required")
		return
	}
	root, err := s.resolveTerminalCWD(req.CWD)
	if err != nil {
		writeJSONError(w, http.StatusForbidden, err.Error())
		return
	}
	ex := s.ensureSkinExtras()
	select {
	case ex.shellSem <- struct{}{}:
		defer func() { <-ex.shellSem }()
	default:
		writeJSONError(w, http.StatusTooManyRequests, "too many concurrent shell commands")
		return
	}

	timeout := defaultShellTimeout
	if req.TimeoutMs > 0 && time.Duration(req.TimeoutMs)*time.Millisecond < timeout {
		timeout = time.Duration(req.TimeoutMs) * time.Millisecond
	}
	open, closeOpen := s.untilSignedOut(r)
	defer closeOpen()
	if s.life.Err() != nil {
		writeJSONError(w, http.StatusServiceUnavailable, "server is stopping")
		return
	}
	ctx, cancel := context.WithTimeout(open, timeout)
	defer cancel()

	cmd := newChatShellCommand(cmdStr)
	cmd.Dir = root
	cmd.Env = s.buildTerminalEnv()
	configureShellProcessGroup(cmd)

	outBuf := &cappedBuffer{limit: maxShellOutputBytes}
	pr, pw, err := os.Pipe()
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err)
		return
	}
	cmd.Stdout = pw
	cmd.Stderr = pw

	if err := cmd.Start(); err != nil {
		_ = pr.Close()
		_ = pw.Close()
		s.writeError(w, http.StatusInternalServerError, err)
		return
	}
	_ = pw.Close()

	copyDone := make(chan struct{})
	go func() {
		_, _ = io.Copy(outBuf, pr)
		_ = pr.Close()
		close(copyDone)
	}()

	waitDone := make(chan error, 1)
	go func() {
		waitDone <- cmd.Wait()
	}()

	var runErr error
	timedOut := false
	select {
	case runErr = <-waitDone:
		// Shell exited; wait briefly for pipe drain, else kill background children holding pipe open.
		select {
		case <-copyDone:
		case <-ctx.Done():
			timedOut = true
		case <-time.After(150 * time.Millisecond):
		}
	case <-ctx.Done():
		timedOut = true
		killShellProcessGroup(cmd)
		_ = pr.Close()
		runErr = <-waitDone
	}
	// Always kill the process group so orphaned background children (e.g. `sleep 99999 &`)
	// cannot outlive the handler, hold stdout open, or leak concurrency slots.
	killShellProcessGroup(cmd)
	_ = pr.Close()
	<-copyDone

	exitCode := 0
	if timedOut {
		exitCode = -1
	} else if runErr != nil {
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			exitCode = -1
		}
	}
	output := outBuf.String()
	if timedOut {
		output += "\n[command timed out]"
	}
	if convID := strings.TrimSpace(req.DurableConversationID); convID != "" && s.cfg.Runtime != nil {
		pCtx, pCancel := context.WithTimeout(context.Background(), 5*time.Second)
		_, _ = s.cfg.Runtime.AppendDurableShellEntry(pCtx, convID, cmdStr, output, exitCode)
		pCancel()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"command":   cmdStr,
		"cwd":       root,
		"output":    output,
		"exitCode":  exitCode,
		"truncated": outBuf.truncated,
		"timedOut":  timedOut,
	})
}
