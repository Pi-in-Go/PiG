// SPDX-License-Identifier: MIT
package server

import (
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/files"
)

func (s *Server) workspaceFilesRoot(w http.ResponseWriter, r *http.Request) (string, bool) {
	cwd := strings.TrimSpace(r.URL.Query().Get("cwd"))
	if cwd == "" {
		return s.currentCWD(), true
	}
	root, ok := s.resolveStrictRequestCWD(cwd)
	if !ok {
		writeJSONError(w, http.StatusForbidden, "workspace is not accessible")
	}
	return root, ok
}

// handleFilesTop says which of the folders above the asked one open: the path of the Files pane stops at `top`.
func (s *Server) handleFilesTop(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	cwd, ok := s.workspaceFilesRoot(w, r)
	if !ok {
		return
	}
	folder := resolvedFolder(cwd)
	writeJSON(w, http.StatusOK, map[string]string{
		"folder": filepath.ToSlash(folder),
		"top":    filepath.ToSlash(s.topFolder(folder)),
		"home":   filepath.ToSlash(resolvedFolder(s.cfg.HomeDir)),
	})
}

// topFolder walks up from folder for as long as the rule that answers every listing opens the folder above.
func (s *Server) topFolder(folder string) string {
	for {
		above := filepath.Dir(folder)
		if above == folder {
			return folder
		}
		if _, ok := s.resolveStrictRequestCWD(above); !ok {
			return folder
		}
		folder = above
	}
}

// Entries is a single directory, not the bounded recursive search used by mentions.
// Cursor paths and results stay relative to the selected workspace, even below links.
func (s *Server) handleFilesEntries(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	cwd, ok := s.workspaceFilesRoot(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	after, folder := q.Get("after"), q.Get("folder")
	if q.Has("after") || q.Has("folder") {
		if !files.IsValidFileName(after) || (folder != "true" && folder != "false") {
			writeJSONError(w, http.StatusBadRequest, "invalid folder cursor")
			return
		}
	}
	resolved, _, dir, status, err := resolveWorkspaceSubdir(cwd, q.Get("dir"))
	if err != nil {
		s.writeError(w, status, err)
		return
	}
	root, err := os.OpenRoot(resolved)
	if err != nil {
		writeJSONError(w, http.StatusForbidden, "workspace is not accessible")
		return
	}
	defer root.Close()
	entries, err := fs.ReadDir(root.FS(), dir)
	if err != nil {
		writeJSONError(w, http.StatusForbidden, "folder is not accessible")
		return
	}
	page := files.FilesPage{Entries: make([]files.FileEntry, 0, min(len(entries), files.FilesPageSize))}
	// ReadDir sorts by name. Walk that order first for folders, then files and links.
	for _, dirs := range []bool{true, false} {
		if dirs && folder == "false" {
			continue
		}
		for _, item := range entries {
			if item.IsDir() != dirs || (after != "" && dirs == (folder == "true") && item.Name() <= after) {
				continue
			}
			name := item.Name()
			if !files.IsValidFileName(name) || !utf8.ValidString(name) || strings.EqualFold(name, ".git") {
				continue
			}
			rel := path.Join(dir, name)
			if item.Type()&fs.ModeSymlink != 0 && files.VerifyNoDotGitAfterSymlinks(resolved, rel) != nil {
				continue
			}
			info, err := root.Lstat(rel)
			if err != nil || !(info.IsDir() || info.Mode().IsRegular() || info.Mode()&fs.ModeSymlink != 0) {
				continue
			}
			if len(page.Entries) == files.FilesPageSize {
				last := page.Entries[len(page.Entries)-1]
				page.Next = &files.FilesCursor{Name: last.Name, Folder: last.Kind == files.KindDirectory}
				writeJSON(w, http.StatusOK, page)
				return
			}
			page.Entries = append(page.Entries, workspaceFileEntry(rel, info))
		}
	}
	writeJSON(w, http.StatusOK, page)
}

func workspaceFileEntry(rel string, info fs.FileInfo) files.FileEntry {
	kind := files.KindFile
	if info.IsDir() {
		kind = files.KindDirectory
	} else if info.Mode()&fs.ModeSymlink != 0 {
		kind = files.KindSymlink
	}
	return files.FileEntry{Name: path.Base(rel), Path: rel, Kind: kind, Size: info.Size(), Modified: base.EpochOf(info.ModTime().UnixMilli())}
}

// Unlike viewer-pick (extension classification only), info must fail for missing paths.
func (s *Server) handleFilesInfo(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	root, entry, ok := s.statWorkspaceEntry(w, r)
	if !ok {
		return
	}
	defer root.Close()
	writeJSON(w, http.StatusOK, entry)
}

func (s *Server) statWorkspaceEntry(w http.ResponseWriter, r *http.Request) (*os.Root, files.FileEntry, bool) {
	cwd, ok := s.workspaceFilesRoot(w, r)
	if !ok {
		return nil, files.FileEntry{}, false
	}
	resolved, rel, _, err := files.ResolveContainedPath(cwd, r.URL.Query().Get("path"))
	if err != nil {
		writeJSONError(w, fileContainStatus(err), err.Error())
		return nil, files.FileEntry{}, false
	}
	root, err := os.OpenRoot(resolved)
	if err != nil {
		writeJSONError(w, http.StatusForbidden, "workspace is not accessible")
		return nil, files.FileEntry{}, false
	}
	info, err := root.Stat(rel)
	if err != nil || (!info.IsDir() && !info.Mode().IsRegular()) {
		root.Close()
		writeJSONError(w, http.StatusForbidden, "file is not accessible")
		return nil, files.FileEntry{}, false
	}
	return root, workspaceFileEntry(rel, info), true
}
