package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
)

// handleThingsManaged serves GET/PATCH /api/things/managed
// (upstream apps/p4/plugins/things/what-is-here.tsx:37-160, lists.ts).
// Guarded by wrapAPIHostGuard + guardMutation.
func (s *Server) handleThingsManaged(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Runtime == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "runtime not initialized")
		return
	}
	caller, _, ok := s.callerForRequest(r)
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	switch r.Method {
	case http.MethodGet:
		wsID := strings.TrimSpace(r.URL.Query().Get("workspace"))
		snap, err := s.cfg.Runtime.ListManagedThings(caller, wsID)
		if err != nil {
			if errors.Is(err, runtime.ErrCodingProjectNotFound) {
				writeJSONError(w, http.StatusNotFound, "Not available")
				return
			}
			writeThingsError(w, err)
			return
		}
		limit := 0
		if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
			if n, convErr := strconv.Atoi(raw); convErr == nil && n > 0 && n <= 200 {
				limit = n
			}
		}
		if limit == 0 {
			writeJSON(w, http.StatusOK, snap)
			return
		}
		hereOffset, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("hereOffset")))
		if hereOffset < 0 {
			hereOffset = 0
		}
		aboveOffset, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("aboveOffset")))
		if aboveOffset < 0 {
			aboveOffset = 0
		}
		sliceRows := func(rows []runtime.ManagedThingRow, off int) ([]runtime.ManagedThingRow, bool, int) {
			if off >= len(rows) {
				return []runtime.ManagedThingRow{}, false, len(rows)
			}
			end := off + limit
			moreAfter := end < len(rows)
			if end > len(rows) {
				end = len(rows)
			}
			return rows[off:end], moreAfter, end
		}
		herePage, hereMore, hereNext := sliceRows(snap.Here, hereOffset)
		abovePage, aboveMore, aboveNext := sliceRows(snap.Above, aboveOffset)
		writeJSON(w, http.StatusOK, map[string]any{
			"workspace":       snap.Workspace,
			"name":            snap.Name,
			"showsThings":     snap.ShowsThings,
			"canHide":         snap.CanHide,
			"canManage":       snap.CanManage,
			"canAdd":          snap.CanAdd,
			"here":            herePage,
			"above":           abovePage,
			"hereMoreAfter":   hereMore,
			"hereNextOffset":  hereNext,
			"aboveMoreAfter":  aboveMore,
			"aboveNextOffset": aboveNext,
		})
	case http.MethodPatch:
		var req struct {
			Workspace   string `json:"workspace"`
			ShowsThings *bool  `json:"showsThings"`
			ThingID     string `json:"thingId"`
			Shown       *bool  `json:"shown"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 64*1024)).Decode(&req); err != nil {
			writeJSONError(w, http.StatusBadRequest, "invalid json request body")
			return
		}
		if req.ShowsThings != nil {
			if err := s.cfg.Runtime.SetWorkspaceShowsThings(caller, req.Workspace, *req.ShowsThings); err != nil {
				writeThingsError(w, err)
				return
			}
		} else if req.ThingID != "" && req.Shown != nil {
			if err := s.cfg.Runtime.SetThingHidden(caller, req.Workspace, req.ThingID, *req.Shown); err != nil {
				writeThingsError(w, err)
				return
			}
		} else {
			writeJSONError(w, http.StatusBadRequest, "showsThings or (thingId, shown) required")
			return
		}
		snap, err := s.cfg.Runtime.ListManagedThings(caller, req.Workspace)
		if err != nil {
			writeThingsError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, snap)
	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// handleControlPlugins serves GET /api/control/plugins
// (upstream apps/p4/plugins/control/contract.ts:116-145, admin/plugins-tab.tsx:26).
func (s *Server) handleControlPlugins(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if s.cfg.Runtime == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "runtime not initialized")
		return
	}
	writeJSON(w, http.StatusOK, s.cfg.Runtime.ControlPluginsSnapshot())
}

// handleCodingActiveSessions serves GET /api/coding/active-sessions and POST /api/coding/read-at
// (upstream apps/p4/plugins/coding/views.ts:16-21, rail-active.tsx:24, mark-read.ts:13).
func (s *Server) handleCodingActiveSessions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if s.cfg.Runtime == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "runtime not initialized")
		return
	}
	limit := 20
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 100 {
			limit = n
		}
	}
	offset := 0
	if raw := strings.TrimSpace(r.URL.Query().Get("offset")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 0 {
			offset = n
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	rows, moreAfter, err := s.cfg.Runtime.ListActiveSessions(ctx, limit, offset)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"rows":      rows,
		"moreAfter": moreAfter,
	})
}
func (s *Server) handleCodingReadAt(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if s.cfg.Runtime == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "runtime not initialized")
		return
	}
	var req struct {
		ConversationID string `json:"conversationId"`
		AnsweredAt     int64  `json:"answeredAt"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid json request body")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	if err := s.cfg.Runtime.MarkSessionRead(ctx, req.ConversationID, req.AnsweredAt); err != nil {
		if errors.Is(err, runtime.ErrCodingProjectNotFound) {
			writeJSONError(w, http.StatusNotFound, "Not available")
			return
		}
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleThingsLocate serves GET /api/things/locate?workspace=&thing=&person=&group=&under=
// (upstream apps/p4/plugins/things/locate.ts, located.ts:42-83, lists-page.ts:209).
// Guarded by wrapAPIHostGuard (Host DNS-rebinding, same-origin, remote sign-in).
func (s *Server) handleThingsLocate(w http.ResponseWriter, r *http.Request) {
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
	q := r.URL.Query()
	ws := strings.TrimSpace(q.Get("workspace"))
	thingID := strings.TrimSpace(q.Get("thing"))
	personID := strings.TrimSpace(q.Get("person"))
	groupID := strings.TrimSpace(q.Get("group"))
	under := strings.TrimSpace(q.Get("under"))
	// Reject combining more than one target selector (thing/person/group).
	targets := 0
	if thingID != "" {
		targets++
	}
	if personID != "" {
		targets++
	}
	if groupID != "" {
		targets++
	}
	if targets > 1 {
		writeJSONError(w, http.StatusBadRequest, "specify at most one of thing, person, or group")
		return
	}
	ans := s.cfg.Runtime.LocateTarget(caller, ws, thingID, personID, groupID, under)
	writeJSON(w, http.StatusOK, ans)
}
