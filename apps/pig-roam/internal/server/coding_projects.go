package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
)

// handleCodingProjects serves GET / POST /api/coding/projects
// (upstream apps/p4/plugins/coding/contract.ts:18-49, starter.ts:70, project.ts:32).
// Guarded by wrapAPIHostGuard + guardMutation (Host DNS-rebinding, same-origin, remote sign-in,
// application/json Content-Type on mutations). Non-loopback project creation is confined to
// already-opened workspaces unless --allow-remote-terminal is enabled, and every folder is
// verified via os.OpenRoot inside Runtime.CreateCodingProject.
func (s *Server) handleCodingProjects(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Runtime == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "runtime not initialized")
		return
	}
	switch r.Method {
	case http.MethodGet:
		reader, all, ok := s.readerOf(w, r)
		if !ok {
			return
		}
		if all && r.URL.Query().Get("archived") == "true" {
			projects, err := s.cfg.Runtime.ArchivedCodingProjects()
			if err != nil {
				s.writeError(w, http.StatusInternalServerError, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"projects": projects})
			return
		}
		var tree runtime.CodingTree
		var err error
		if all {
			tree, err = s.cfg.Runtime.ListCodingTree()
		} else {
			tree, err = s.cfg.Runtime.SharedProjects(reader)
		}
		if err != nil {
			s.writeError(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, tree)
	case http.MethodPost:
		var req struct {
			Name    string `json:"name"`
			Folder  string `json:"folder"`
			Model   string `json:"model"`
			Machine string `json:"machine"`
			Private bool   `json:"private"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&req); err != nil {
			writeDecodeError(w, err)
			return
		}
		cleanFolder, err := runtime.ValidateAbsFolderPath(req.Folder)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		absFolder, err := filepath.Abs(cleanFolder)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, runtime.FullPathRequiredMessage())
			return
		}
		resolvedFolder, err := filepath.EvalSymlinks(absFolder)
		if err != nil {
			writeJSONError(w, http.StatusForbidden, "folder not accessible")
			return
		}
		resolvedFolder = filepath.Clean(resolvedFolder)
		// Non-loopback callers may only create projects inside already-known workspaces
		// unless --allow-remote-terminal is enabled. Check and store the resolved path so
		// a symlink retargeted later cannot move the project outside what was checked.
		if !s.mayUseFolder(r, resolvedFolder) {
			writeJSONError(w, http.StatusForbidden, "remote project folder outside opened workspaces requires --allow-remote-terminal")
			return
		}
		proj, err := s.cfg.Runtime.MakeCodingProject(runtime.CodingProjectInput{Name: req.Name, Folder: resolvedFolder, Model: req.Model, Machine: req.Machine, Private: req.Private})
		if err != nil {
			status := http.StatusBadRequest
			if strings.Contains(err.Error(), "not accessible") {
				status = http.StatusForbidden
			} else if strings.Contains(err.Error(), "limit reached") {
				status = http.StatusConflict
			}
			s.writeError(w, status, err)
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"project": proj})
	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// handleCodingProjectItem serves GET / PATCH / DELETE /api/coding/projects/<id>
// (upstream apps/p4/plugins/coding/project-screen.tsx:20-28).
func (s *Server) handleCodingProjectItem(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Runtime == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "runtime not initialized")
		return
	}
	id := strings.TrimSpace(strings.TrimPrefix(r.URL.Path, "/api/coding/projects/"))
	if id == "" || strings.Contains(id, "/") {
		writeJSONError(w, http.StatusNotFound, "Not available")
		return
	}
	switch r.Method {
	case http.MethodGet:
		reader, all, ok := s.readerOf(w, r)
		if !ok {
			return
		}
		var proj runtime.CodingProject
		var err error
		if all {
			proj, err = s.cfg.Runtime.GetCodingProject(id)
		} else {
			proj, err = s.cfg.Runtime.SharedProject(reader, id)
		}
		if err != nil {
			if errors.Is(err, runtime.ErrCodingProjectNotFound) {
				writeJSONError(w, http.StatusNotFound, "Not available")
				return
			}
			s.writeError(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"project": proj})
	case http.MethodPatch:
		var req struct {
			Name     string `json:"name"`
			Archived *bool  `json:"archived"` // false restores it
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&req); err != nil {
			writeDecodeError(w, err)
			return
		}
		change := func() (runtime.CodingProject, error) { return s.cfg.Runtime.RenameCodingProject(id, req.Name) }
		if req.Archived != nil {
			if *req.Archived || req.Name != "" {
				writeJSONError(w, http.StatusBadRequest, "a project is archived with DELETE, and restored alone")
				return
			}
			change = func() (runtime.CodingProject, error) { return s.cfg.Runtime.RestoreCodingProject(id) }
		}
		proj, err := change()
		if err != nil {
			if errors.Is(err, runtime.ErrCodingProjectNotFound) {
				writeJSONError(w, http.StatusNotFound, "Not available")
				return
			}
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"project": proj})
	case http.MethodDelete:
		if err := s.cfg.Runtime.ArchiveCodingProject(id); err != nil {
			if errors.Is(err, runtime.ErrCodingProjectNotFound) {
				writeJSONError(w, http.StatusNotFound, "Not available")
				return
			}
			s.writeError(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id})
	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}
