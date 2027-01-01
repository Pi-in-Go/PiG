// SPDX-License-Identifier: MIT

package server

import (
	"cmp"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/kernel/admission"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
)

// maxListedFolders bounds one listing, as a page of the file browser is.
const maxListedFolders = 200

// errFolderOutside refuses a folder a caller from another machine may not reach.
var errFolderOutside = errors.New("remote folder outside opened workspaces requires --allow-remote-terminal")

// mayUseFolder reports whether the caller of r may name folder, a resolved path. Another machine reaches only what is
// inside the workspaces already opened here, unless --allow-remote-terminal is enabled.
func (s *Server) mayUseFolder(r *http.Request, folder string) bool {
	origin := s.requestOrigin(r)
	if admission.Decide(admission.Input{
		Origin:              origin,
		Action:              admission.ActionWorkspaceFolder,
		AllowRemoteTerminal: s.cfg.AllowRemoteTerminal,
	}).Allowed {
		return true
	}
	cur := s.currentCWD()
	roots := []string{cur}
	for _, rec := range s.listRecentWorkspaces(cur) {
		roots = append(roots, rec.Path)
	}
	withinOpened := false
	for _, root := range roots {
		if root == "" {
			continue
		}
		abs, err := filepath.Abs(root)
		if err == nil && pathWithinDir(folder, resolvedFolder(abs)) {
			withinOpened = true
			break
		}
	}
	return admission.Decide(admission.Input{
		Origin:              origin,
		Action:              admission.ActionWorkspaceFolder,
		AllowRemoteTerminal: s.cfg.AllowRemoteTerminal,
		FolderWithinOpened:  withinOpened,
	}).Allowed
}

// typedFolder answers the full path a person typed, "~" being home.
func typedFolder(typed, home string) (string, error) {
	typed = strings.TrimSpace(typed)
	if rest, ok := strings.CutPrefix(typed, "~"); ok && home != "" && (rest == "" || os.IsPathSeparator(rest[0])) {
		typed = home + rest
	}
	return runtime.ValidateAbsFolderPath(typed)
}

// nearestFolder answers the deepest folder on the way to path that is there, resolved, and the names below it that are not.
func nearestFolder(path string) (string, []string, error) {
	var missing []string
	for at := path; ; at = filepath.Dir(at) {
		_, err := os.Lstat(at)
		if err == nil {
			real, err := filepath.EvalSymlinks(at)
			if err != nil {
				return "", nil, errors.New("folder is not accessible")
			}
			info, err := os.Stat(real)
			if err != nil {
				return "", nil, errors.New("folder is not accessible")
			}
			if !info.IsDir() {
				return "", nil, errors.New("not a folder: " + at)
			}
			return real, missing, nil
		}
		if !errors.Is(err, os.ErrNotExist) || filepath.Dir(at) == at {
			return "", nil, errors.New("folder is not accessible")
		}
		missing = append([]string{filepath.Base(at)}, missing...)
	}
}

// handleWorkspaceFolders serves /api/workspace/folders, the folders of this machine for the folder browser
// (upstream Files.complete, nearestFolder and makeFolder, apps/p4/plugins/sessions/location-page.tsx).
//
// GET without a path answers the home folder and the folders used last. GET ?path= answers the subfolders of the folder
// the path names whose names start with what follows its last separator, and how many folders of the path are missing.
// POST {path} makes the folder and those on its way.
func (s *Server) handleWorkspaceFolders(w http.ResponseWriter, r *http.Request) {
	home, err := os.UserHomeDir()
	if err != nil {
		home = ""
	} else if home = resolvedFolder(home); !s.mayUseFolder(r, home) {
		home = ""
	}
	switch r.Method {
	case http.MethodGet:
		out := map[string]any{"home": home, "separator": string(filepath.Separator)}
		typed := r.URL.Query().Get("path")
		if strings.TrimSpace(typed) == "" {
			recent := []string{}
			for _, rec := range s.listRecentWorkspaces(s.currentCWD()) {
				if info, err := os.Stat(rec.Path); err == nil && info.IsDir() {
					recent = append(recent, rec.Path)
				}
			}
			out["recent"] = recent
			writeJSON(w, http.StatusOK, out)
			return
		}
		path, err := typedFolder(typed, home)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		nearest, missing, err := nearestFolder(path)
		if err != nil {
			writeJSONError(w, http.StatusForbidden, err.Error())
			return
		}
		if !s.mayUseFolder(r, nearest) {
			writeJSONError(w, http.StatusForbidden, errFolderOutside.Error())
			return
		}
		out["path"], out["missing"] = filepath.Join(append([]string{nearest}, missing...)...), len(missing)
		folder, prefix := nearest, ""
		if last := typed[len(typed)-1]; !os.IsPathSeparator(last) && strings.TrimSpace(typed) != "~" {
			// The last name is still being typed: its folder is listed, also when the name is one of a folder there.
			if parent, rest, err := nearestFolder(filepath.Dir(path)); err == nil && len(rest) == 0 {
				folder, prefix = parent, filepath.Base(path)
			}
		}
		out["folders"] = []string{}
		if len(missing) < 2 && s.mayUseFolder(r, folder) {
			folders, more, err := s.subfolders(r, folder, prefix)
			if err != nil {
				writeJSONError(w, http.StatusForbidden, "folder is not accessible")
				return
			}
			out["folders"], out["more"] = folders, more
		}
		writeJSON(w, http.StatusOK, out)
	case http.MethodPost:
		var req struct {
			Path string `json:"path"`
		}
		if !decodeJSON(w, r, 64*1024, &req) {
			return
		}
		path, err := typedFolder(req.Path, home)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		nearest, missing, err := nearestFolder(path)
		if err == nil && !s.mayUseFolder(r, nearest) {
			err = errFolderOutside
		}
		if err != nil {
			writeJSONError(w, http.StatusForbidden, err.Error())
			return
		}
		if len(missing) > 0 {
			// Made below the folder that was checked: a link put in the way since then can't lead out of it.
			root, err := os.OpenRoot(nearest)
			if err != nil {
				writeJSONError(w, http.StatusForbidden, "folder is not accessible")
				return
			}
			defer root.Close()
			if err := root.MkdirAll(filepath.Join(missing...), 0o755); err != nil {
				writeJSONError(w, http.StatusForbidden, "could not make the folder")
				return
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"folder": filepath.Join(append([]string{nearest}, missing...)...)})
	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// subfolders answers the full paths of the folders in folder whose names start with prefix, by name. A hidden one shows
// once its dot is typed, and a link once the caller may use where it leads.
func (s *Server) subfolders(r *http.Request, folder, prefix string) ([]string, bool, error) {
	dir, err := os.Open(folder)
	if err != nil {
		return nil, false, err
	}
	defer dir.Close()
	entries, err := dir.ReadDir(-1)
	if err != nil {
		return nil, false, err
	}
	slices.SortFunc(entries, func(a, b os.DirEntry) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Name()), strings.ToLower(b.Name())), strings.Compare(a.Name(), b.Name()))
	})
	out := []string{}
	for _, entry := range entries {
		name := entry.Name()
		if !utf8.ValidString(name) || len(name) < len(prefix) || !strings.EqualFold(name[:len(prefix)], prefix) ||
			(name[0] == '.' && prefix == "") {
			continue
		}
		path := filepath.Join(folder, name)
		if entry.Type()&os.ModeSymlink != 0 {
			real, err := filepath.EvalSymlinks(path)
			if err != nil || !s.mayUseFolder(r, real) {
				continue
			}
			if info, err := os.Stat(real); err != nil || !info.IsDir() {
				continue
			}
		} else if !entry.IsDir() {
			continue
		}
		if len(out) == maxListedFolders {
			return out, true, nil
		}
		out = append(out, path)
	}
	return out, false, nil
}
