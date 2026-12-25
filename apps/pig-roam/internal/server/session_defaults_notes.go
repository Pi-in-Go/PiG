package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/sessions"
)

// handleSessionsDefaults serves GET/POST/PATCH /api/sessions/defaults (AudienceSignedIn).
// Upstream: apps/p4/plugins/sessions/defaults-form.tsx (DefaultsMake / DefaultsSettings).
func (s *Server) handleSessionsDefaults(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Runtime == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "runtime not initialized")
		return
	}
	caller, _, ok := s.callerForRequest(r)
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	switch r.Method {
	case http.MethodGet:
		ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
		snap, err := s.cfg.Runtime.SessionDefaultsAt(ctx, caller, ws)
		if err != nil {
			writeThingsError(w, err)
			return
		}
		resp := map[string]any{
			"ok":        true,
			"workspace": snap.Workspace,
			"thing":     snap.Thing,
			"name":      snap.Name,
			"depth":     snap.Depth,
			"here":      snap.Here,
			"first":     snap.First,
			"defaults":  snap.Defaults,
			"canEdit":   snap.CanEdit,
			"mayMake":   snap.MayMake,
			"machines":  snap.Machines,
		}
		canSend, _, _, _ := s.callerCanSend(r)
		if s.isOwner(r) || canSend || snap.CanEdit || snap.MayMake {
			resp["models"] = s.discoverModels()
		}
		writeJSON(w, http.StatusOK, resp)

	case http.MethodPost:
		var req struct {
			Workspace string                   `json:"workspace"`
			Name      string                   `json:"name"`
			Defaults  sessions.SessionDefaults `json:"defaults"`
		}
		if status, msg := decodeLimitedJSON(r, maxPeopleBodyBytes, &req); status != 0 {
			writeJSONError(w, status, msg)
			return
		}
		snap, err := s.cfg.Runtime.MakeSessionDefaults(ctx, caller, req.Workspace, req.Name, req.Defaults)
		if err != nil {
			writeThingsError(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{
			"ok":        true,
			"workspace": snap.Workspace,
			"thing":     snap.Thing,
			"name":      snap.Name,
			"depth":     snap.Depth,
			"here":      snap.Here,
			"first":     snap.First,
			"defaults":  snap.Defaults,
			"canEdit":   snap.CanEdit,
			"mayMake":   snap.MayMake,
			"machines":  snap.Machines,
		})

	case http.MethodPatch:
		var req struct {
			Workspace string           `json:"workspace"`
			Thing     string           `json:"thing"`
			Model     *json.RawMessage `json:"model,omitempty"`
			Location  *json.RawMessage `json:"location,omitempty"`
			Shared    *bool            `json:"shared,omitempty"`
		}
		if status, msg := decodeLimitedJSON(r, maxPeopleBodyBytes, &req); status != 0 {
			writeJSONError(w, status, msg)
			return
		}
		req.Thing = strings.TrimSpace(req.Thing)
		if req.Thing == "" {
			writeJSONError(w, http.StatusBadRequest, "thing is required")
			return
		}
		if req.Model == nil && req.Location == nil && req.Shared == nil {
			writeJSONError(w, http.StatusBadRequest, "specify model, location, or shared")
			return
		}
		var fields runtime.SessionDefaultsFields
		if req.Model != nil {
			fields.HasModel = true
			if string(*req.Model) != "null" {
				var mc sessions.ModelChoice
				if err := json.Unmarshal(*req.Model, &mc); err != nil {
					writeJSONError(w, http.StatusBadRequest, "invalid model choice")
					return
				}
				fields.Model = &mc
			}
		}
		if req.Location != nil {
			fields.HasLocation = true
			if string(*req.Location) != "null" {
				var loc sessions.Location
				if err := json.Unmarshal(*req.Location, &loc); err != nil {
					writeJSONError(w, http.StatusBadRequest, "invalid location")
					return
				}
				fields.Location = &loc
			}
		}
		if req.Shared != nil {
			fields.HasShared = true
			fields.Shared = *req.Shared
		}
		snap, err := s.cfg.Runtime.SetSessionDefaultsFields(ctx, caller, req.Workspace, req.Thing, fields)
		if err != nil {
			writeThingsError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"workspace": snap.Workspace,
			"thing":     snap.Thing,
			"name":      snap.Name,
			"depth":     snap.Depth,
			"here":      snap.Here,
			"first":     snap.First,
			"defaults":  snap.Defaults,
			"canEdit":   snap.CanEdit,
			"mayMake":   snap.MayMake,
			"machines":  snap.Machines,
		})

	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// handleWorkspacesFollowFolder serves GET/POST /api/things/workspaces/follow-folder
// (upstream apps/p4/plugins/sessions/follow-folder.ts).
func (s *Server) handleWorkspacesFollowFolder(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Runtime == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "runtime not initialized")
		return
	}
	caller, _, ok := s.callerForRequest(r)
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	switch r.Method {
	case http.MethodGet:
		ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
		to := strings.TrimSpace(r.URL.Query().Get("to"))
		offer, err := s.cfg.Runtime.CheckFollowFolder(ctx, caller, ws, to)
		if err != nil {
			writeThingsError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    true,
			"offer": offer,
		})

	case http.MethodPost:
		var req struct {
			Workspace string `json:"workspace"`
			To        string `json:"to"`
		}
		if status, msg := decodeLimitedJSON(r, maxPeopleBodyBytes, &req); status != 0 {
			writeJSONError(w, status, msg)
			return
		}
		offer, err := s.cfg.Runtime.ApplyFollowFolder(ctx, caller, req.Workspace, req.To)
		if err != nil {
			writeThingsError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    true,
			"offer": offer,
		})

	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// handleNotesNotebooks serves GET/POST /api/notes/notebooks (AudienceSignedIn).
func (s *Server) handleNotesNotebooks(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Runtime == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "runtime not initialized")
		return
	}
	caller, _, ok := s.callerForRequest(r)
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	switch r.Method {
	case http.MethodGet:
		ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
		snap, err := s.cfg.Runtime.ListNotebooks(caller, ws)
		if err != nil {
			writeThingsError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"workspace": snap.Workspace,
			"notebooks": snap.Notebooks,
			"mayMake":   snap.MayMake,
		})

	case http.MethodPost:
		var req struct {
			Workspace string `json:"workspace"`
			Name      string `json:"name"`
			Text      string `json:"text,omitempty"`
		}
		if status, msg := decodeLimitedJSON(r, maxPeopleBodyBytes, &req); status != 0 {
			writeJSONError(w, status, msg)
			return
		}
		nb, err := s.cfg.Runtime.MakeNotebook(ctx, caller, req.Workspace, req.Name, req.Text)
		if err != nil {
			writeThingsError(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{
			"ok":       true,
			"notebook": nb,
		})

	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// handleNotesItems serves GET/POST/PATCH/DELETE /api/notes (AudienceSignedIn).
// Upstream: apps/p4/plugins/notes/notes-view.tsx.
func (s *Server) handleNotesItems(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Runtime == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "runtime not initialized")
		return
	}
	caller, _, ok := s.callerForRequest(r)
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	switch r.Method {
	case http.MethodGet:
		ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
		nb := strings.TrimSpace(r.URL.Query().Get("notebook"))
		after := strings.TrimSpace(r.URL.Query().Get("after"))
		if nb == "" {
			writeJSONError(w, http.StatusBadRequest, "notebook is required")
			return
		}
		page, err := s.cfg.Runtime.NotesPage(ctx, caller, ws, nb, after)
		if err != nil {
			writeThingsError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"workspace": page.Workspace,
			"notebook":  page.Notebook,
			"order":     page.Order,
			"rows":      page.Rows,
			"next":      page.Next,
			"moreAfter": page.Next != "",
			"canWrite":  page.CanWrite,
		})

	case http.MethodPost:
		var req struct {
			Workspace string `json:"workspace"`
			Notebook  string `json:"notebook"`
			Text      string `json:"text"`
		}
		if status, msg := decodeLimitedJSON(r, maxPeopleBodyBytes, &req); status != 0 {
			writeJSONError(w, status, msg)
			return
		}
		id, err := s.cfg.Runtime.AddNote(ctx, caller, req.Workspace, strings.TrimSpace(req.Notebook), req.Text)
		if err != nil {
			writeThingsError(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "note": id})

	case http.MethodPatch:
		var req struct {
			Workspace string `json:"workspace"`
			Notebook  string `json:"notebook"`
			Note      string `json:"note"`
			Text      string `json:"text"`
		}
		if status, msg := decodeLimitedJSON(r, maxPeopleBodyBytes, &req); status != 0 {
			writeJSONError(w, status, msg)
			return
		}
		if err := s.cfg.Runtime.EditNote(ctx, caller, req.Workspace, strings.TrimSpace(req.Notebook), strings.TrimSpace(req.Note), req.Text); err != nil {
			writeThingsError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})

	case http.MethodDelete:
		var req struct {
			Workspace string `json:"workspace"`
			Notebook  string `json:"notebook"`
			Note      string `json:"note"`
		}
		if r.Body != nil && r.ContentLength != 0 {
			if status, msg := decodeLimitedJSON(r, maxPeopleBodyBytes, &req); status != 0 {
				writeJSONError(w, status, msg)
				return
			}
		} else {
			req.Workspace = strings.TrimSpace(r.URL.Query().Get("workspace"))
			req.Notebook = strings.TrimSpace(r.URL.Query().Get("notebook"))
			req.Note = strings.TrimSpace(r.URL.Query().Get("note"))
		}
		if err := s.cfg.Runtime.RemoveNote(ctx, caller, req.Workspace, strings.TrimSpace(req.Notebook), strings.TrimSpace(req.Note)); err != nil {
			writeThingsError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})

	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// handleNotesOrder serves PUT /api/notes/order (AudienceSignedIn).
// Upstream: apps/p4/plugins/notes/notes-settings.tsx.
func (s *Server) handleNotesOrder(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if s.cfg.Runtime == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "runtime not initialized")
		return
	}
	caller, _, ok := s.callerForRequest(r)
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	var req struct {
		Workspace string `json:"workspace"`
		Notebook  string `json:"notebook"`
		Order     string `json:"order"`
	}
	if status, msg := decodeLimitedJSON(r, maxPeopleBodyBytes, &req); status != 0 {
		writeJSONError(w, status, msg)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	if err := s.cfg.Runtime.SetNotesOrder(ctx, caller, req.Workspace, strings.TrimSpace(req.Notebook), strings.TrimSpace(req.Order)); err != nil {
		writeThingsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "order": strings.TrimSpace(req.Order)})
}

// handleBackupSettings serves GET/PUT/DELETE /api/backup/settings (AudienceSignedIn).
// Upstream: apps/p4/plugins/backup/backup-settings.tsx.
func (s *Server) handleBackupSettings(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Runtime == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "runtime not initialized")
		return
	}
	caller, _, ok := s.callerForRequest(r)
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	switch r.Method {
	case http.MethodGet:
		ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
		snap, err := s.cfg.Runtime.BackupSettings(caller, ws)
		if err != nil {
			writeThingsError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"workspace": snap.Workspace,
			"backupId":  snap.BackupID,
			"canManage": snap.CanManage,
			"enabled":   snap.Enabled,
			"target":    snap.Target,
			"server":    snap.Server,
			"counts":    snap.Counts,
			"machines":  snap.Machines,
		})

	case http.MethodPut:
		var req struct {
			Workspace string  `json:"workspace"`
			Enabled   *bool   `json:"enabled,omitempty"`
			Machine   *string `json:"machine,omitempty"`
			Folder    *string `json:"folder,omitempty"`
		}
		if status, msg := decodeLimitedJSON(r, maxPeopleBodyBytes, &req); status != 0 {
			writeJSONError(w, status, msg)
			return
		}
		if req.Enabled == nil && (req.Machine == nil || req.Folder == nil) {
			writeJSONError(w, http.StatusBadRequest, "specify enabled or machine+folder")
			return
		}
		var snap runtime.BackupSettingsSnapshot
		var err error
		if req.Enabled != nil {
			snap, err = s.cfg.Runtime.SetBackupEnabled(ctx, caller, req.Workspace, *req.Enabled)
			if err != nil {
				writeThingsError(w, err)
				return
			}
		}
		if req.Machine != nil && req.Folder != nil {
			snap, err = s.cfg.Runtime.SetBackupTarget(ctx, caller, req.Workspace, *req.Machine, *req.Folder)
			if err != nil {
				writeThingsError(w, err)
				return
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"workspace": snap.Workspace,
			"backupId":  snap.BackupID,
			"canManage": snap.CanManage,
			"enabled":   snap.Enabled,
			"target":    snap.Target,
			"server":    snap.Server,
			"counts":    snap.Counts,
			"machines":  snap.Machines,
		})

	case http.MethodDelete:
		ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
		snap, err := s.cfg.Runtime.SetBackupTarget(ctx, caller, ws, "", "")
		if err != nil {
			writeThingsError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"workspace": snap.Workspace,
			"backupId":  snap.BackupID,
			"canManage": snap.CanManage,
			"enabled":   snap.Enabled,
			"target":    snap.Target,
			"server":    snap.Server,
			"counts":    snap.Counts,
			"machines":  snap.Machines,
		})

	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// handleBackupSessions serves GET /api/backup/sessions?workspace=&state=&after=&limit= (AudienceSignedIn).
func (s *Server) handleBackupSessions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if s.cfg.Runtime == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "runtime not initialized")
		return
	}
	caller, _, ok := s.callerForRequest(r)
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
	state := strings.TrimSpace(r.URL.Query().Get("state"))
	after := strings.TrimSpace(r.URL.Query().Get("after"))
	limit := 0
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	page, err := s.cfg.Runtime.ListBackupSessions(ctx, caller, ws, state, after, limit)
	if err != nil {
		writeThingsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"state":     page.State,
		"rows":      page.Rows,
		"next":      page.Next,
		"moreAfter": page.More,
	})
}
