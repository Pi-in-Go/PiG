package server

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

const maxWorkspaceDownloadBytes int64 = 32 << 20 // 32 MiB

var inertMediaMIMEs = map[string]string{
	"png":  "image/png",
	"jpg":  "image/jpeg",
	"jpeg": "image/jpeg",
	"gif":  "image/gif",
	"webp": "image/webp",
	"avif": "image/avif",
	"bmp":  "image/bmp",
	"ico":  "image/x-icon",
	"mp3":  "audio/mpeg",
	"m4a":  "audio/mp4",
	"aac":  "audio/aac",
	"wav":  "audio/wav",
	"flac": "audio/flac",
	"ogg":  "audio/ogg",
	"oga":  "audio/ogg",
	"opus": "audio/ogg",
	"mp4":  "video/mp4",
	"m4v":  "video/mp4",
	"mov":  "video/quicktime",
	"webm": "video/webm",
	"ogv":  "video/ogg",
}

// inertDownloadMIME returns an inert raster/audio/video MIME type by extension,
// falling back to application/octet-stream for all other types (including HTML/SVG/JS).
func inertDownloadMIME(name string) string {
	dot := strings.LastIndexByte(name, '.')
	if dot <= 0 || dot+1 >= len(name) {
		return "application/octet-stream"
	}
	ext := strings.ToLower(name[dot+1:])
	if m, ok := inertMediaMIMEs[ext]; ok {
		return m
	}
	return "application/octet-stream"
}

func resolveJailedWorkspaceDownload(workspaceRoot, rawPath string) (string, string, int, error) {
	if strings.TrimSpace(rawPath) == "" {
		return "", "", http.StatusBadRequest, errors.New("missing path query parameter")
	}
	cleaned, err := cleanRelWorkspacePath(rawPath)
	if err != nil {
		msg := err.Error()
		if strings.Contains(msg, "required") || strings.Contains(msg, "invalid") {
			return "", "", http.StatusBadRequest, err
		}
		return "", "", http.StatusForbidden, err
	}
	absRoot, err := filepath.Abs(strings.TrimSpace(workspaceRoot))
	if err != nil {
		return "", "", http.StatusForbidden, errors.New("workspace root unavailable")
	}
	resolvedRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return "", "", http.StatusForbidden, errors.New("workspace root unavailable")
	}
	if err := verifyNoDotGitAfterSymlinks(resolvedRoot, cleaned); err != nil {
		return "", "", http.StatusForbidden, err
	}
	full := filepath.Join(resolvedRoot, filepath.FromSlash(cleaned))
	evalTarget, err := filepath.EvalSymlinks(full)
	if err != nil {
		if os.IsNotExist(err) {
			return "", "", http.StatusNotFound, errors.New("file not found")
		}
		return "", "", http.StatusForbidden, errors.New("path escapes workspace root")
	}
	if !pathWithinDir(evalTarget, resolvedRoot) {
		return "", "", http.StatusForbidden, errors.New("path escapes workspace root")
	}
	relEval, err := filepath.Rel(resolvedRoot, evalTarget)
	if err != nil || hasDotGitComponent(filepath.ToSlash(relEval)) {
		return "", "", http.StatusForbidden, errors.New("access to .git is not allowed")
	}
	return resolvedRoot, cleaned, 0, nil
}

// handleWorkspaceFileDownload serves GET/HEAD /api/workspace/file/download?path=... (AudienceOwner).
// Files are strictly path-jailed via os.OpenRoot + filepath.EvalSymlinks with .git denial,
// bounded size, nosniff, and Content-Disposition: attachment.
func (s *Server) handleWorkspaceFileDownload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	rawCWD := strings.TrimSpace(r.URL.Query().Get("cwd"))
	rootDir := s.currentCWD()
	if rawCWD != "" {
		strictDir, ok := s.resolveStrictRequestCWD(rawCWD)
		if !ok {
			writeJSONError(w, http.StatusForbidden, "workspace is not accessible")
			return
		}
		rootDir = strictDir
	}
	resolvedRoot, cleaned, status, err := resolveJailedWorkspaceDownload(rootDir, r.URL.Query().Get("path"))
	if err != nil {
		writeJSONError(w, status, err.Error())
		return
	}
	root, err := os.OpenRoot(resolvedRoot)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "failed to open workspace root")
		return
	}
	defer root.Close()

	f, err := root.Open(cleaned)
	if err != nil {
		if os.IsNotExist(err) {
			writeJSONError(w, http.StatusNotFound, "file not found")
			return
		}
		writeJSONError(w, http.StatusForbidden, "file is not accessible")
		return
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "failed to stat file")
		return
	}
	if info.IsDir() {
		writeJSONError(w, http.StatusBadRequest, "path is a directory")
		return
	}
	if info.Size() > maxWorkspaceDownloadBytes {
		writeJSONError(w, http.StatusRequestEntityTooLarge, "file exceeds maximum download size")
		return
	}

	baseName := filepath.Base(cleaned)
	disp := mime.FormatMediaType("attachment", map[string]string{"filename": baseName})
	if disp == "" {
		disp = "attachment"
	}
	w.Header().Set("Content-Type", inertDownloadMIME(baseName))
	w.Header().Set("Content-Disposition", disp)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")

	http.ServeContent(w, r, baseName, info.ModTime(), io.NewSectionReader(f, 0, info.Size()))
}
