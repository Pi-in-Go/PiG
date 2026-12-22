package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
)

const maxRequestPayloadBytes = 64 * 1024

// sessionSettingsParitySpec returns the Wave 19C Session Settings face parity contract (upstream 992d4b2ea, 8c9aa787a).
func sessionSettingsParitySpec() map[string]any {
	return map[string]any{
		"host":              "pane",
		"order":             "name",
		"desktopMenus":      true,
		"showWayUp":         false,
		"showInheritThings": true,
		"showDisabledHere":  true,
		"inlineShare":       true,
		"inlineManage":      true,
		"detailKinds":       []string{"thing"},
		"omitKinds": []string{
			"p4.backup.backup",
			"p4.radius.account",
			"p4.secrets.vault-settings",
		},
		"kindGroups": []map[string]any{
			{"id": "tools", "label": "Tools", "order": 1},
			{"id": "environments", "label": "Environments", "order": 2},
			{"id": "connectors", "label": "MCP & Connectors", "order": 3},
			{"id": "notes", "label": "Notes", "order": 4},
		},
	}
}

func (s *Server) requestStore() (*runtime.RequestStore, error) {
	if s.cfg.Runtime != nil {
		return s.cfg.Runtime.Requests()
	}
	s.fallbackReqMu.Lock()
	defer s.fallbackReqMu.Unlock()
	if s.fallbackReq == nil {
		st, err := runtime.OpenRequestStore("")
		if err != nil {
			return nil, err
		}
		s.fallbackReq = st
	}
	return s.fallbackReq, nil
}

// handleP4CodingSessionSettings serves GET /api/p4/coding/session-settings (AudienceOwner).
func (s *Server) handleP4CodingSessionSettings(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, sessionSettingsParitySpec())
}

// handleP4RequestsOutcome serves GET /api/p4/requests/outcome?request=<id> (AudienceOwner).
func (s *Server) handleP4RequestsOutcome(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	reqID := strings.TrimSpace(r.URL.Query().Get("request"))
	if reqID == "" {
		writeJSONError(w, http.StatusBadRequest, "request query parameter is required")
		return
	}
	st, err := s.requestStore()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "request store unavailable")
		return
	}
	outcome, settlement := st.OutcomeOf(reqID)
	resp := map[string]any{
		"request": reqID,
		"outcome": outcome,
	}
	if settlement != nil {
		resp["settlement"] = settlement
	}
	writeJSON(w, http.StatusOK, resp)
}

// handleP4RequestsInboxRevision serves GET /api/p4/requests/inbox-revision (AudienceOwner).
func (s *Server) handleP4RequestsInboxRevision(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	st, err := s.requestStore()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "request store unavailable")
		return
	}
	writeJSON(w, http.StatusOK, st.InboxRevision())
}

// handleP4RequestsRaise serves POST /api/p4/requests/raise (AudienceOwner, guardMutation).
func (s *Server) handleP4RequestsRaise(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var body struct {
		ID        string `json:"id"`
		Key       string `json:"key"`
		Type      string `json:"type"`
		PlaceID   string `json:"placeId"`
		SessionID string `json:"sessionId"`
		TaskID    *int64 `json:"taskId"`
		Notice    *bool  `json:"notice"`
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, maxRequestPayloadBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	st, err := s.requestStore()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	rec, err := st.Raise(runtime.RaiseRequestInput{
		ID:        body.ID,
		Key:       body.Key,
		Type:      body.Type,
		PlaceID:   body.PlaceID,
		SessionID: body.SessionID,
		TaskID:    body.TaskID,
		Notice:    body.Notice,
	})
	if err != nil {
		if errors.Is(err, runtime.ErrInvalidRequest) {
			writeJSONError(w, http.StatusBadRequest, "invalid request payload")
			return
		}
		writeJSONError(w, http.StatusInternalServerError, "failed to persist request state")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"request":  rec,
		"revision": st.InboxRevision(),
	})
}

// handleP4RequestsSettle serves POST /api/p4/requests/settle (AudienceOwner, guardMutation).
func (s *Server) handleP4RequestsSettle(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var body struct {
		Request string                     `json:"request"`
		Kind    runtime.RequestOutcomeKind `json:"kind"`
		Result  json.RawMessage            `json:"result"`
		Answers []runtime.RequestAnswer    `json:"answers"`
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, maxRequestPayloadBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	st, err := s.requestStore()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	rec, wake, err := st.Settle(body.Request, runtime.RequestOutcome{
		Kind:    body.Kind,
		Result:  body.Result,
		Answers: body.Answers,
	})
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeJSONError(w, http.StatusNotFound, "request not found")
			return
		}
		if errors.Is(err, runtime.ErrInvalidRequest) {
			writeJSONError(w, http.StatusBadRequest, "invalid request payload")
			return
		}
		writeJSONError(w, http.StatusInternalServerError, "failed to persist request state")
		return
	}
	resp := map[string]any{
		"request":  rec,
		"revision": st.InboxRevision(),
	}
	if wake != nil {
		resp["wake"] = wake
	}
	writeJSON(w, http.StatusOK, resp)
}

// handleP4RequestsWakes serves GET /api/p4/requests/wakes (AudienceOwner).
func (s *Server) handleP4RequestsWakes(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	st, err := s.requestStore()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "request store unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"wakes": st.PendingWakes(),
	})
}

// handleP4RequestsWakeAck serves POST /api/p4/requests/wakes/ack (AudienceOwner, guardMutation).
func (s *Server) handleP4RequestsWakeAck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var body struct {
		ID     string `json:"id"`
		Failed bool   `json:"failed"`
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, maxRequestPayloadBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	st, err := s.requestStore()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "request store unavailable")
		return
	}
	wake, err := st.AcknowledgeWake(body.ID, body.Failed)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeJSONError(w, http.StatusNotFound, "wake not found")
			return
		}
		writeJSONError(w, http.StatusInternalServerError, "failed to persist request state")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"wake": wake,
	})
}
