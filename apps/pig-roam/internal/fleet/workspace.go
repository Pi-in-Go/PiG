package fleet

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

// DefaultMaxPreviewBytes caps workspace file previews at 128 KiB.
const DefaultMaxPreviewBytes = 128 * 1024

// ErrPathOutsideWorkspace is returned when a requested path escapes the workspace root.
var ErrPathOutsideWorkspace = errors.New("path escapes workspace root")

// FileEntry describes a file or directory in the workspace tree.
type FileEntry struct {
	Path  string `json:"path"`
	Name  string `json:"name"`
	IsDir bool   `json:"isDir"`
	Size  int64  `json:"size"`
}

// FilePreview holds a safely bounded workspace file preview.
type FilePreview struct {
	Path      string `json:"path"`
	Content   string `json:"content"`
	Size      int64  `json:"size"`
	Truncated bool   `json:"truncated"`
	Binary    bool   `json:"binary"`
}

// DiffResult holds the workspace git diff output.
type DiffResult struct {
	CWD        string `json:"cwd"`
	Diff       string `json:"diff"`
	HasChanges bool   `json:"hasChanges"`
	Error      string `json:"error,omitempty"`
}

// SearchMatch represents a single filename or content match from SearchFiles.
type SearchMatch struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	Text string `json:"text"`
}

// GitStatusFile describes one modified or untracked file from git status.
type GitStatusFile struct {
	Path   string `json:"path"`
	Status string `json:"status"`
	Staged bool   `json:"staged"`
}

// GitStatusResult holds the workspace git branch, dirty flag, and changed files.
type GitStatusResult struct {
	CWD    string          `json:"cwd"`
	Branch string          `json:"branch"`
	Dirty  bool            `json:"dirty"`
	Files  []GitStatusFile `json:"files"`
	Error  string          `json:"error,omitempty"`
}

// DefaultMaxSearchMatches caps SearchFiles results at 100 matches.
const DefaultMaxSearchMatches = 100

// maxSearchFileBytes caps individual files scanned by SearchFiles (512 KiB).
const maxSearchFileBytes = 512 * 1024

var skippedDirs = map[string]bool{
	".git":         true,
	".devcache":    true,
	".claude":      true,
	".omp":         true,
	".cache":       true,
	"node_modules": true,
	"vendor":       true,
	"dist":         true,
	"build":        true,
	"target":       true,
	".next":        true,
	"__pycache__":  true,
	".venv":        true,
}

// ListFiles walks root safely and returns up to maxEntries workspace entries.
func ListFiles(ctx context.Context, root string, maxEntries int) ([]FileEntry, error) {
	if maxEntries <= 0 {
		maxEntries = 400
	}
	absRoot, err := resolveRoot(root)
	if err != nil {
		return nil, err
	}

	var entries []FileEntry
	err = filepath.WalkDir(absRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err // The browser left or asked again: stop reading the disk for it.
		}
		if walkErr != nil {
			return nil
		}
		if path == absRoot {
			return nil
		}
		name := d.Name()
		if d.IsDir() && skippedDirs[name] {
			return filepath.SkipDir
		}
		rel, rerr := filepath.Rel(absRoot, path)
		if rerr != nil {
			return nil
		}
		var size int64
		if !d.IsDir() {
			if info, ierr := d.Info(); ierr == nil {
				size = info.Size()
			}
		}
		entries = append(entries, FileEntry{
			Path:  filepath.ToSlash(rel),
			Name:  name,
			IsDir: d.IsDir(),
			Size:  size,
		})
		if len(entries) >= maxEntries {
			return fs.SkipAll
		}
		return nil
	})
	if err != nil && !errors.Is(err, fs.SkipAll) {
		return nil, err
	}

	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		return entries[i].Path < entries[j].Path
	})
	return entries, nil
}

// ReadFilePreview reads a workspace file safely contained under root, capped at maxBytes (default 128 KiB).
func ReadFilePreview(root, relPath string, maxBytes int64) (FilePreview, error) {
	if maxBytes <= 0 {
		maxBytes = DefaultMaxPreviewBytes
	}
	target, cleanRel, err := SafeContainPath(root, relPath)
	if err != nil {
		return FilePreview{}, err
	}

	info, err := os.Stat(target)
	if err != nil {
		return FilePreview{}, err
	}
	if info.IsDir() {
		return FilePreview{}, errors.New("path is a directory")
	}

	f, err := os.Open(target)
	if err != nil {
		return FilePreview{}, err
	}
	defer f.Close()

	buf, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return FilePreview{}, err
	}

	truncated := int64(len(buf)) > maxBytes
	if truncated {
		buf = buf[:maxBytes]
	}

	sampleLen := len(buf)
	if sampleLen > 512 {
		sampleLen = 512
	}
	if bytes.IndexByte(buf[:sampleLen], 0) >= 0 {
		return FilePreview{
			Path:      cleanRel,
			Size:      info.Size(),
			Truncated: truncated,
			Binary:    true,
		}, nil
	}

	return FilePreview{
		Path:      cleanRel,
		Content:   string(buf),
		Size:      info.Size(),
		Truncated: truncated,
		Binary:    false,
	}, nil
}

// SafeContainPath resolves relPath inside root and rejects directory traversal or symlink escapes.
func SafeContainPath(root, relPath string) (string, string, error) {
	if strings.TrimSpace(relPath) == "" {
		return "", "", ErrPathOutsideWorkspace
	}
	absRoot, err := resolveRoot(root)
	if err != nil {
		return "", "", err
	}
	if filepath.IsAbs(relPath) {
		return "", "", ErrPathOutsideWorkspace
	}
	cleaned := filepath.Clean(relPath)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return "", "", ErrPathOutsideWorkspace
	}

	joined := filepath.Join(absRoot, cleaned)
	relCheck, err := filepath.Rel(absRoot, joined)
	if err != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
		return "", "", ErrPathOutsideWorkspace
	}

	resolved, err := filepath.EvalSymlinks(joined)
	if err != nil {
		// If file does not exist yet, return os.ErrNotExist via caller or check parent.
		if os.IsNotExist(err) {
			return "", "", err
		}
		return "", "", ErrPathOutsideWorkspace
	}
	relResolved, err := filepath.Rel(absRoot, resolved)
	if err != nil || relResolved == ".." || strings.HasPrefix(relResolved, ".."+string(filepath.Separator)) {
		return "", "", ErrPathOutsideWorkspace
	}
	return resolved, filepath.ToSlash(relResolved), nil
}

// SearchFiles performs a bounded case-insensitive filename and text search under root,
// skipping ignored directories and binary/oversized files.
func SearchFiles(ctx context.Context, root, query string, limit int) ([]SearchMatch, error) {
	if limit <= 0 || limit > DefaultMaxSearchMatches {
		limit = DefaultMaxSearchMatches
	}
	absRoot, err := resolveRoot(root)
	if err != nil {
		return nil, err
	}
	needle := strings.ToLower(strings.TrimSpace(query))
	if needle == "" {
		return []SearchMatch{}, nil
	}

	matches := make([]SearchMatch, 0, min(limit, 32))
	err = filepath.WalkDir(absRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err // The browser left or asked again: stop reading the disk for it.
		}
		if walkErr != nil {
			return nil
		}
		if path == absRoot {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if skippedDirs[name] {
				return filepath.SkipDir
			}
			return nil
		}
		// Skip symlinks to avoid escaping workspace root.
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		rel, rerr := filepath.Rel(absRoot, path)
		if rerr != nil {
			return nil
		}
		slashRel := filepath.ToSlash(rel)

		if strings.Contains(strings.ToLower(slashRel), needle) {
			matches = append(matches, SearchMatch{
				Path: slashRel,
				Line: 0,
				Text: slashRel,
			})
			if len(matches) >= limit {
				return fs.SkipAll
			}
		}

		info, ierr := d.Info()
		if ierr != nil || info.Size() == 0 || info.Size() > maxSearchFileBytes {
			return nil
		}
		f, ferr := os.Open(path)
		if ferr != nil {
			return nil
		}
		defer f.Close()

		// Peek first 512 bytes to skip binary files.
		var sniff [512]byte
		n, rerr := f.Read(sniff[:])
		if rerr != nil && !errors.Is(rerr, io.EOF) {
			return nil
		}
		if bytes.IndexByte(sniff[:n], 0) >= 0 {
			return nil
		}

		reader := io.MultiReader(bytes.NewReader(sniff[:n]), f)
		scanner := bufio.NewScanner(reader)
		scanner.Buffer(make([]byte, 0, 64*1024), maxSearchFileBytes)
		lineNo := 0
		for scanner.Scan() {
			lineNo++
			line := scanner.Text()
			if strings.Contains(strings.ToLower(line), needle) {
				text := strings.TrimSpace(line)
				if len(text) > 240 {
					text = strings.ToValidUTF8(text[:240], "") + "…"
				}
				matches = append(matches, SearchMatch{
					Path: slashRel,
					Line: lineNo,
					Text: text,
				})
				if len(matches) >= limit {
					return fs.SkipAll
				}
			}
		}
		return nil
	})
	if err != nil && !errors.Is(err, fs.SkipAll) {
		return nil, err
	}
	return matches, nil
}

// GitStatus runs read-only git status using --no-optional-locks in root.
func GitStatus(ctx context.Context, root string) GitStatusResult {
	absRoot, err := resolveRoot(root)
	if err != nil {
		return GitStatusResult{CWD: root, Files: []GitStatusFile{}, Error: err.Error()}
	}

	out, err := runGitDiffCmd(ctx, absRoot, "--no-optional-locks", "status", "--porcelain=v1", "-b")
	if err != nil {
		return GitStatusResult{CWD: absRoot, Files: []GitStatusFile{}, Error: strings.TrimSpace(err.Error())}
	}

	branch := ""
	files := make([]GitStatusFile, 0)
	lines := strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n")
	for _, line := range lines {
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "## ") {
			b := strings.TrimSpace(strings.TrimPrefix(line, "## "))
			if idx := strings.Index(b, "..."); idx >= 0 {
				b = b[:idx]
			}
			b = strings.TrimPrefix(b, "No commits yet on ")
			b = strings.TrimPrefix(b, "Initial commit on ")
			if idx := strings.Index(b, " "); idx >= 0 {
				b = b[:idx]
			}
			branch = strings.TrimSpace(b)
			continue
		}
		if len(line) < 4 {
			continue
		}
		x := line[0]
		y := line[1]
		rawPath := strings.TrimSpace(line[3:])
		if idx := strings.Index(rawPath, " -> "); idx >= 0 {
			rawPath = strings.TrimSpace(rawPath[idx+4:])
		}
		rawPath = strings.Trim(rawPath, "\"")
		status := strings.TrimSpace(string([]byte{x, y}))
		if x == '?' && y == '?' {
			status = "??"
		}
		staged := x != ' ' && x != '?'
		files = append(files, GitStatusFile{
			Path:   filepath.ToSlash(rawPath),
			Status: status,
			Staged: staged,
		})
	}

	return GitStatusResult{
		CWD:    absRoot,
		Branch: branch,
		Dirty:  len(files) > 0,
		Files:  files,
	}
}

// GitDiff runs read-only git diff using --no-optional-locks in root.
func GitDiff(ctx context.Context, root string) DiffResult {
	return GitDiffFile(ctx, root, "")
}

// GitDiffFile runs read-only git diff using --no-optional-locks in root,
// optionally filtered to a single workspace-relative file path.
func GitDiffFile(ctx context.Context, root, file string) DiffResult {
	absRoot, err := resolveRoot(root)
	if err != nil {
		return DiffResult{CWD: root, Error: err.Error()}
	}

	headArgs := []string{"--no-optional-locks", "diff", "--no-ext-diff", "--no-textconv", "HEAD"}
	fallbackArgs := []string{"--no-optional-locks", "diff", "--no-ext-diff", "--no-textconv"}

	file = strings.TrimSpace(file)
	if file != "" {
		cleaned := filepath.Clean(file)
		if filepath.IsAbs(file) || cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
			return DiffResult{CWD: absRoot, Error: ErrPathOutsideWorkspace.Error()}
		}
		slashFile := filepath.ToSlash(cleaned)
		headArgs = append(headArgs, "--", slashFile)
		fallbackArgs = append(fallbackArgs, "--", slashFile)
	}

	out, err := runGitDiffCmd(ctx, absRoot, headArgs...)
	if err != nil {
		// Fallback for repos without an initial commit.
		fallback, ferr := runGitDiffCmd(ctx, absRoot, fallbackArgs...)
		if ferr != nil {
			return DiffResult{CWD: absRoot, Error: strings.TrimSpace(err.Error())}
		}
		out = fallback
	}

	if len(out) > maxDiffBytes {
		cut := maxDiffBytes
		for cut > 0 && !utf8.RuneStart(out[cut]) {
			cut--
		}
		out = out[:cut] + "\n... (diff truncated at 256 KiB)\n"
	}
	trimmed := strings.TrimSpace(out)
	return DiffResult{
		CWD:        absRoot,
		Diff:       out,
		HasChanges: trimmed != "",
	}
}

const maxDiffBytes = 256 * 1024

// diffOutput keeps one byte more than is shown, then ends git: the rest of a huge diff is neither made nor held.
type diffOutput struct {
	bytes.Buffer
	stop context.CancelFunc
}

func (d *diffOutput) full() bool { return d.Len() > maxDiffBytes }

func (d *diffOutput) Write(p []byte) (int, error) {
	if room := maxDiffBytes + 1 - d.Len(); room > 0 {
		d.Buffer.Write(p[:min(room, len(p))])
	}
	if d.full() {
		d.stop()
	}
	return len(p), nil
}

func runGitDiffCmd(ctx context.Context, dir string, args ...string) (string, error) {
	fullArgs := make([]string, 0, len(args)+4)
	fullArgs = append(fullArgs, "-c", "safe.bareRepository=explicit", "-c", "core.fsmonitor=false")
	fullArgs = append(fullArgs, args...)
	runCtx, stop := context.WithCancel(ctx)
	defer stop()
	cmd := exec.CommandContext(runCtx, "git", fullArgs...)
	cleanup := configureFleetProcessGroup(cmd, defaultFleetKillGrace)
	defer cleanup()
	cmd.Dir = dir
	stdout := &diffOutput{stop: stop}
	var stderr bytes.Buffer
	cmd.Stdout = stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil && (ctx.Err() != nil || !stdout.full()) {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", errors.New(msg)
	}
	return stdout.String(), nil
}

func resolveRoot(root string) (string, error) {
	if root == "" {
		var err error
		root, err = os.Getwd()
		if err != nil {
			return "", err
		}
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		return real, nil
	}
	return abs, nil
}
