package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/signin"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/transport"
	"github.com/Pi-in-Go/PiG/chord/next/data"
)

const (
	maxPeopleBodyBytes = 64 * 1024
	minInviteExpiresMs = 60 * 1000
	maxInviteExpiresMs = 90 * 24 * 60 * 60 * 1000
	maxInviteNoteLen   = 200
)

// callerForRequest resolves the authenticated *things.World caller for r:
//   - If a valid Bearer sign-in token is present, use that person's principal (and signInID).
//   - A call inside this process is the MachineOwner's.
//   - Any other caller without a valid sign-in is refused by requireAudience before reaching handlers.
func (s *Server) callerForRequest(r *http.Request) (things.Caller, string, bool) {
	if s.cfg.Runtime == nil {
		return things.Caller{}, "", false
	}
	w := s.cfg.Runtime.ThingsWorld()
	if w == nil {
		return things.Caller{}, "", false
	}
	if principal := s.principalOf(r); principal != nil && principal.Kind == "person" {
		return things.PersonCaller(string(principal.Person)), string(principal.SignIn), true
	}
	if trustedCaller(r) {
		if owner := w.MachineOwner(); owner != "" {
			return things.PersonCaller(owner), "", true
		}
	}
	return things.Caller{}, "", false
}

// meForRequest returns who is looking at the page (upstream web `useMe`), nil when nobody is known.
func (s *Server) meForRequest(r *http.Request) *things.MeInfo {
	caller, _, ok := s.callerForRequest(r)
	if !ok {
		return nil
	}
	me, err := s.cfg.Runtime.ThingsWorld().Me(caller)
	if err != nil {
		return nil
	}
	return me
}

func thingsErrorStatus(err error) int {
	if err == nil {
		return http.StatusOK
	}
	if errors.Is(err, runtime.ErrChordStoreUnavailable) {
		return http.StatusServiceUnavailable
	}
	var ce *data.ChordError
	if errors.As(err, &ce) {
		switch ce.Code {
		case data.CodeForbidden:
			return http.StatusForbidden
		case data.CodeInvalid:
			return http.StatusBadRequest
		case data.CodeGone:
			return http.StatusNotFound
		case data.CodeUnavailable, data.CodeNotReady:
			return http.StatusServiceUnavailable
		}
	}
	var te *things.RefusalError
	if errors.As(err, &te) {
		switch te.Code {
		case "forbidden", "denied":
			return http.StatusForbidden
		case "args", "invalid":
			return http.StatusBadRequest
		case "not-found":
			return http.StatusNotFound
		}
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "not available") || strings.Contains(msg, "not given") || strings.Contains(msg, "not present") || strings.Contains(msg, "not allowed") || strings.Contains(msg, "needs ") || strings.Contains(msg, "forbidden") {
		return http.StatusForbidden
	}
	if strings.Contains(msg, "no such") || strings.Contains(msg, "not found") {
		return http.StatusNotFound
	}
	return http.StatusBadRequest
}

func writeThingsError(w http.ResponseWriter, err error) {
	status := thingsErrorStatus(err)
	resp := map[string]any{
		"ok":    false,
		"error": err.Error(),
	}
	var te *things.RefusalError
	if errors.As(err, &te) && te.Message != nil {
		resp["messageKey"] = te.Message.Key
		resp["messageNamespace"] = te.Message.Namespace
	}
	writeJSON(w, status, resp)
}

func decodeLimitedJSON(r *http.Request, limit int64, dst any) (int, string) {
	body, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	if err != nil {
		return http.StatusBadRequest, "failed to read request body"
	}
	if int64(len(body)) > limit {
		return http.StatusRequestEntityTooLarge, "request body too large"
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		return http.StatusBadRequest, "request body is required"
	}
	if err := json.Unmarshal(body, dst); err != nil {
		return http.StatusBadRequest, "invalid json request body"
	}
	return 0, ""
}

// handleMeSignIns serves GET /api/me/sign-ins and DELETE /api/me/sign-ins/<id>
// (upstream apps/p4/plugins/sign-in/contract.ts:46-56, chrome/me-page.tsx:32-113).
// Guarded by wrapAPIHostGuard + guardMutation.
func (s *Server) handleMeSignIns(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Runtime == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "runtime not initialized")
		return
	}
	caller, ownSignIn, ok := s.callerForRequest(r)
	if !ok || caller.Kind != "person" {
		writeJSONError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	// Exact /api/me/sign-ins -> GET list.
	if r.URL.Path == "/api/me/sign-ins" {
		if r.Method != http.MethodGet {
			writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		limit := 50
		if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
			if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 50 {
				limit = n
			}
		}
		after := strings.TrimSpace(r.URL.Query().Get("after"))
		page, err := s.cfg.Runtime.ListMySignIns(ctx, caller.Person, ownSignIn, limit, after)
		if err != nil {
			writeThingsError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, page)
		return
	}

	// /api/me/sign-ins/<id> -> DELETE revoke caller's own sign-in.
	if !strings.HasPrefix(r.URL.Path, "/api/me/sign-ins/") {
		writeJSONError(w, http.StatusNotFound, "not found")
		return
	}
	if r.Method != http.MethodDelete {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	id := strings.TrimSpace(strings.TrimPrefix(r.URL.Path, "/api/me/sign-ins/"))
	if id == "" || strings.Contains(id, "/") {
		writeJSONError(w, http.StatusBadRequest, "invalid sign-in id")
		return
	}
	ended, err := s.cfg.Runtime.RevokeMySignIn(ctx, caller.Person, base.SignInId(id))
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "revoked": ended})
}

// handleThingsWhoMay serves GET/PUT /api/things/who-may
// (upstream apps/p4/plugins/things/who-may.ts:107-117, share-and-ticks.tsx:62-450).
func (s *Server) handleThingsWhoMay(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Runtime == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "runtime not initialized")
		return
	}
	caller, _, ok := s.callerForRequest(r)
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	world := s.cfg.Runtime.ThingsWorld()
	if world == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "things world not initialized")
		return
	}
	switch r.Method {
	case http.MethodGet:
		ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
		th := strings.TrimSpace(r.URL.Query().Get("thing"))
		limit := 50
		if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
			if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 200 {
				limit = n
			}
		}
		snap, err := s.cfg.Runtime.GetWhoMay(caller, ws, th, limit)
		if err != nil {
			writeThingsError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, snap)
	case http.MethodPut:
		var req struct {
			Workspace string       `json:"workspace"`
			Thing     string       `json:"thing"`
			Party     things.Party `json:"party"`
			Tick      string       `json:"tick"`
			Value     string       `json:"value"` // "given" | "withheld" | "none"
		}
		if status, msg := decodeLimitedJSON(r, maxPeopleBodyBytes, &req); status != 0 {
			writeJSONError(w, status, msg)
			return
		}
		ws := strings.TrimSpace(req.Workspace)
		if ws == "" {
			ws = world.Pi()
		}
		th := strings.TrimSpace(req.Thing)
		if th == "" {
			th = ws
		}
		tick := strings.TrimSpace(req.Tick)
		if tick == "" || req.Party.Kind == "" {
			writeJSONError(w, http.StatusBadRequest, "party and tick are required")
			return
		}
		var gives *bool
		switch strings.TrimSpace(req.Value) {
		case "given":
			t := true
			gives = &t
		case "withheld":
			f := false
			gives = &f
		case "none", "":
			gives = nil
		default:
			writeJSONError(w, http.StatusBadRequest, "value must be given, withheld, or none")
			return
		}
		if err := world.SetTick(caller, things.TickInput{
			Workspace: ws,
			Thing:     th,
			Party:     req.Party,
			Tick:      tick,
			Gives:     gives,
		}); err != nil {
			writeThingsError(w, err)
			return
		}
		s.cancelRevokedRuns(r.Context())
		snap, err := s.cfg.Runtime.GetWhoMay(caller, ws, th, 50)
		if err != nil {
			writeThingsError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, snap)
	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// handleThingsPeople serves GET/POST/PATCH/DELETE /api/things/people
// (upstream apps/p4/plugins/things/who-is-here.tsx:57-330).
func (s *Server) handleThingsPeople(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Runtime == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "runtime not initialized")
		return
	}
	caller, _, ok := s.callerForRequest(r)
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	world := s.cfg.Runtime.ThingsWorld()
	if world == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "things world not initialized")
		return
	}
	switch r.Method {
	case http.MethodGet:
		ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
		snap, err := s.cfg.Runtime.GetWorkspacePeople(caller, ws)
		if err != nil {
			writeThingsError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, snap)
	case http.MethodPost:
		var req struct {
			Workspace string       `json:"workspace"`
			Action    string       `json:"action"` // "putIn" | "takeOut" | "putGuestsBack"
			Party     things.Party `json:"party"`
		}
		if status, msg := decodeLimitedJSON(r, maxPeopleBodyBytes, &req); status != 0 {
			writeJSONError(w, status, msg)
			return
		}
		ws := strings.TrimSpace(req.Workspace)
		if ws == "" {
			ws = world.Pi()
		}
		var err error
		switch strings.TrimSpace(req.Action) {
		case "putIn":
			if req.Party.Kind == "" {
				writeJSONError(w, http.StatusBadRequest, "party is required")
				return
			}
			err = world.PutIn(caller, ws, req.Party, things.ManualSource())
		case "takeOut":
			if req.Party.Kind == "" {
				writeJSONError(w, http.StatusBadRequest, "party is required")
				return
			}
			// Capture affected persons before TakeOut (a person party or every member of a group party).
			var affected []string
			if req.Party.Kind == "person" && req.Party.Person != "" {
				affected = []string{req.Party.Person}
			} else if req.Party.Kind == "group" && req.Party.Group != "" {
				affected = world.GroupMemberIDs(req.Party.Group)
			}
			err = world.TakeOut(caller, ws, req.Party)
			if err == nil && len(affected) > 0 {
				s.cancelRevokedRuns(r.Context(), affected...)
				revCtx, revCancel := context.WithTimeout(r.Context(), 5*time.Second)
				defer revCancel()
				for _, pid := range affected {
					if pid != "" && !world.PersonHasAnyPresence(pid) {
						if revErr := s.cfg.Runtime.RevokeAllSignInsOf(revCtx, pid); revErr != nil {
							writeJSONError(w, http.StatusInternalServerError, "removed from workspace, but revoking sign-ins failed: "+revErr.Error())
							return
						}
					}
				}
			}
		case "putGuestsBack":
			err = world.PutGuestsBack(caller, ws)
			if err == nil {
				s.cancelRevokedRuns(r.Context())
			}
		default:
			writeJSONError(w, http.StatusBadRequest, "action must be putIn, takeOut, or putGuestsBack")
			return
		}
		if err != nil {
			writeThingsError(w, err)
			return
		}
		snap, err := s.cfg.Runtime.GetWorkspacePeople(caller, ws)
		if err != nil {
			writeThingsError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, snap)
	case http.MethodPatch:
		var req struct {
			Workspace   string        `json:"workspace"`
			ShowsPeople *bool         `json:"showsPeople,omitempty"`
			HideParty   *things.Party `json:"hideParty,omitempty"`
			Shown       *bool         `json:"shown,omitempty"`
		}
		if status, msg := decodeLimitedJSON(r, maxPeopleBodyBytes, &req); status != 0 {
			writeJSONError(w, status, msg)
			return
		}
		ws := strings.TrimSpace(req.Workspace)
		if ws == "" {
			ws = world.Pi()
		}
		if req.ShowsPeople != nil {
			if err := world.SetShowsPeople(caller, ws, *req.ShowsPeople); err != nil {
				writeThingsError(w, err)
				return
			}
		} else if req.HideParty != nil && req.Shown != nil {
			if err := world.HideParty(caller, ws, *req.HideParty, *req.Shown); err != nil {
				writeThingsError(w, err)
				return
			}
		} else {
			writeJSONError(w, http.StatusBadRequest, "specify showsPeople or hideParty+shown")
			return
		}
		snap, err := s.cfg.Runtime.GetWorkspacePeople(caller, ws)
		if err != nil {
			writeThingsError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, snap)
	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// handleThingsPersonItem serves GET/PATCH /api/things/persons/<id>
// (upstream apps/p4/plugins/things/person.ts:24-44, person-details.tsx:17-68).
func (s *Server) handleThingsPersonItem(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Runtime == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "runtime not initialized")
		return
	}
	caller, _, ok := s.callerForRequest(r)
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	world := s.cfg.Runtime.ThingsWorld()
	if world == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "things world not initialized")
		return
	}
	id := strings.TrimSpace(strings.TrimPrefix(r.URL.Path, "/api/things/persons/"))
	if id == "" || strings.Contains(id, "/") {
		writeJSONError(w, http.StatusBadRequest, "invalid person id")
		return
	}
	switch r.Method {
	case http.MethodGet:
		info, err := world.PersonDetails(caller, id)
		if err != nil {
			writeThingsError(w, err)
			return
		}
		groups, err := world.PersonGroups(caller, id)
		if err != nil {
			writeThingsError(w, err)
			return
		}
		canRename := caller.Kind == "person" && caller.Person == id
		writeJSON(w, http.StatusOK, map[string]any{
			"person":    info,
			"groups":    groups,
			"canRename": canRename,
		})
	case http.MethodPatch:
		var req struct {
			Name string `json:"name"`
		}
		if status, msg := decodeLimitedJSON(r, maxPeopleBodyBytes, &req); status != 0 {
			writeJSONError(w, status, msg)
			return
		}
		name := strings.TrimSpace(req.Name)
		if name == "" || len(name) > runtime.MaxCodingProjectName {
			writeJSONError(w, http.StatusBadRequest, "A name is needed.")
			return
		}
		if err := world.RenamePerson(caller, id, name); err != nil {
			writeThingsError(w, err)
			return
		}
		info, err := world.PersonDetails(caller, id)
		if err != nil {
			writeThingsError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"person": info})
	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// handleThingsGroups serves POST /api/things/groups (MakeGroup)
// and GET/POST/DELETE /api/things/groups/<id>[/members]
// (upstream apps/p4/plugins/things/group.ts:28-56, group-view.tsx:42-240).
func (s *Server) handleThingsGroups(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Runtime == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "runtime not initialized")
		return
	}
	caller, _, ok := s.callerForRequest(r)
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	world := s.cfg.Runtime.ThingsWorld()
	if world == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "things world not initialized")
		return
	}

	if r.URL.Path == "/api/things/groups" {
		if r.Method != http.MethodPost {
			writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var req struct {
			Workspace string `json:"workspace"`
			Name      string `json:"name"`
		}
		if status, msg := decodeLimitedJSON(r, maxPeopleBodyBytes, &req); status != 0 {
			writeJSONError(w, status, msg)
			return
		}
		ws := strings.TrimSpace(req.Workspace)
		if ws == "" {
			ws = world.Pi()
		}
		name := strings.TrimSpace(req.Name)
		if name == "" || len(name) > runtime.MaxCodingProjectName {
			writeJSONError(w, http.StatusBadRequest, "A name is needed.")
			return
		}
		gid, err := world.MakeGroup(caller, ws, name)
		if err != nil {
			writeThingsError(w, err)
			return
		}
		info, err := world.GroupDetails(caller, gid)
		if err != nil {
			writeThingsError(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"group": info})
		return
	}

	rest := strings.TrimPrefix(r.URL.Path, "/api/things/groups/")
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		writeJSONError(w, http.StatusBadRequest, "invalid group path")
		return
	}
	gid := parts[0]

	if len(parts) == 1 {
		if r.Method != http.MethodGet {
			writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		info, err := world.GroupDetails(caller, gid)
		if err != nil {
			writeThingsError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"group": info})
		return
	}

	if len(parts) == 2 && parts[1] == "members" {
		switch r.Method {
		case http.MethodPost:
			var req struct {
				Person string `json:"person"`
			}
			if status, msg := decodeLimitedJSON(r, maxPeopleBodyBytes, &req); status != 0 {
				writeJSONError(w, status, msg)
				return
			}
			pid := strings.TrimSpace(req.Person)
			if pid == "" {
				writeJSONError(w, http.StatusBadRequest, "person is required")
				return
			}
			if err := world.AddGroupMember(caller, gid, pid, things.ManualSource()); err != nil {
				writeThingsError(w, err)
				return
			}
			info, err := world.GroupDetails(caller, gid)
			if err != nil {
				writeThingsError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"group": info})
		case http.MethodDelete:
			pid := strings.TrimSpace(r.URL.Query().Get("person"))
			if pid == "" {
				writeJSONError(w, http.StatusBadRequest, "person query parameter is required")
				return
			}
			if err := world.RemoveGroupMember(caller, gid, pid); err != nil {
				writeThingsError(w, err)
				return
			}
			s.cancelRevokedRuns(r.Context(), pid)
			if !world.PersonHasAnyPresence(pid) {
				revCtx, revCancel := context.WithTimeout(r.Context(), 5*time.Second)
				revErr := s.cfg.Runtime.RevokeAllSignInsOf(revCtx, pid)
				revCancel()
				if revErr != nil {
					writeJSONError(w, http.StatusInternalServerError, "removed from group, but revoking sign-ins failed: "+revErr.Error())
					return
				}
			}
			info, err := world.GroupDetails(caller, gid)
			if err != nil {
				writeThingsError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"group": info})
		default:
			writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		}
		return
	}

	writeJSONError(w, http.StatusNotFound, "not found")
}

// handleThingsInvites serves GET/POST /api/things/invites and DELETE /api/things/invites/<id>
// (upstream apps/p4/plugins/things/invites.ts, invite-dialog.tsx:28-150).
// Creates a cryptographic invite token stored hashed (SHA-256) in p4.things.invites;
// returns the invite URL with the secret in the fragment (/_p4/sign-in/invite/#<id>.<secret>).
// List and revoke are gated on managePeople in the invite's workspace.
func (s *Server) handleThingsInvites(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Runtime == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "runtime not initialized")
		return
	}
	caller, _, ok := s.callerForRequest(r)
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	world := s.cfg.Runtime.ThingsWorld()
	if world == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "things world not initialized")
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/things/invites/") {
		if r.Method != http.MethodDelete {
			writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		inviteID := strings.TrimSpace(strings.TrimPrefix(r.URL.Path, "/api/things/invites/"))
		if inviteID == "" || strings.Contains(inviteID, "/") {
			writeJSONError(w, http.StatusBadRequest, "invalid invite id")
			return
		}
		revoked, err := world.RevokeInvite(caller, inviteID)
		if err != nil {
			writeThingsError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "revoked": revoked})
		return
	}
	switch r.Method {
	case http.MethodGet:
		ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
		if ws == "" {
			ws = world.Pi()
		}
		rows, err := world.ListInvites(caller, ws)
		if err != nil {
			writeThingsError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"workspace": ws, "invites": rows})
	case http.MethodPost:
		var req struct {
			Workspace string `json:"workspace"`
			Role      string `json:"role"`    // "member" | "guest"
			Uses      string `json:"uses"`    // "one" | "several"
			Note      string `json:"note"`    // optional inviter note
			ExpiresMs int64  `json:"expires"` // duration in ms (1 min .. 90 days)
			Group     string `json:"group"`   // optional group id
		}
		if status, msg := decodeLimitedJSON(r, maxPeopleBodyBytes, &req); status != 0 {
			writeJSONError(w, status, msg)
			return
		}
		ws := strings.TrimSpace(req.Workspace)
		if ws == "" {
			ws = world.Pi()
		}
		role := strings.TrimSpace(req.Role)
		if role != "member" && role != "guest" {
			writeJSONError(w, http.StatusBadRequest, "role must be member or guest")
			return
		}
		uses := strings.TrimSpace(req.Uses)
		if uses == "" {
			uses = "one"
		}
		if uses != "one" && uses != "several" {
			writeJSONError(w, http.StatusBadRequest, "uses must be one or several")
			return
		}
		note := strings.TrimSpace(req.Note)
		if len(note) > maxInviteNoteLen {
			writeJSONError(w, http.StatusBadRequest, "invite note too long")
			return
		}
		expiresMs := req.ExpiresMs
		if expiresMs == 0 {
			expiresMs = 7 * 24 * 60 * 60 * 1000
		}
		if expiresMs < minInviteExpiresMs || expiresMs > maxInviteExpiresMs {
			writeJSONError(w, http.StatusBadRequest, "expires must be between 1 minute and 90 days")
			return
		}
		link, err := world.CreateInvite(caller, things.InviteArgs{
			Workspace: ws,
			Role:      role,
			Note:      note,
			Several:   uses == "several",
			ExpiresMs: expiresMs,
			Group:     strings.TrimSpace(req.Group),
		})
		if err != nil {
			writeThingsError(w, err)
			return
		}
		// InvitePath already ends with "/" (/_p4/sign-in/invite/).
		inviteURL, isLoopback := s.resolveInviteURL(r, signin.InvitePath+"#"+link)
		writeJSON(w, http.StatusCreated, map[string]any{
			"ok":       true,
			"url":      inviteURL,
			"note":     note,
			"loopback": isLoopback,
		})
	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func isLoopbackHostname(host string) bool {
	h := strings.TrimSpace(host)
	if h == "" {
		return true
	}
	if strings.Contains(h, ":") && !strings.HasPrefix(h, "[") {
		if split, _, err := net.SplitHostPort(h); err == nil {
			h = split
		}
	}
	h = strings.Trim(h, "[]")
	if strings.EqualFold(h, "localhost") || strings.HasSuffix(strings.ToLower(h), ".localhost") {
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

// parsePublicBaseURL validates a configured public base URL. It accepts only
// http/https URLs with a non-empty host and no userinfo, query, or fragment so
// invite secrets remain solely in the fragment.
func parsePublicBaseURL(raw string) (base string, loopback bool, ok bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false, false
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", false, false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", false, false
	}
	if u.Host == "" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", false, false
	}
	cleanPath := strings.TrimRight(u.Path, "/")
	return u.Scheme + "://" + u.Host + cleanPath, isLoopbackHostname(u.Hostname()), true
}

// resolveInviteURL turns a relative invite path into a reachable URL when a
// validated public base URL is configured (Config.PublicURL or
// PIG_ROAM_PUBLIC_URL), when an online transport backend advertises a public
// origin, or when the server is bound to a wildcard (0.0.0.0 / ::) or
// non-loopback host. Spoofable forwarded headers are intentionally ignored.
func (s *Server) resolveInviteURL(r *http.Request, relative string) (string, bool) {
	configured := ""
	if s != nil {
		configured = strings.TrimSpace(s.cfg.PublicURL)
	}
	if configured == "" {
		configured = strings.TrimSpace(os.Getenv("PIG_ROAM_PUBLIC_URL"))
	}
	if base, loopback, ok := parsePublicBaseURL(configured); ok {
		return base + relative, loopback
	}
	if s != nil {
		port := s.currentListenPort()
		if port <= 0 && r != nil {
			if _, pStr, err := net.SplitHostPort(strings.TrimSpace(r.Host)); err == nil {
				if p, perr := strconv.Atoi(pStr); perr == nil && p > 0 {
					port = p
				}
			}
		}
		if pub := s.collectPublicAddresses(port); len(pub) > 0 {
			if resolved := transport.ResolvePublicAddresses(pub); resolved.Base != "" {
				if base, loopback, ok := parsePublicBaseURL(resolved.Base); ok {
					return base + relative, loopback
				}
			}
		}
		host := strings.TrimSpace(s.cfg.Host)
		if host != "" && !isLoopbackHost(host) {
			if origin, err := transport.ResolveLANOrigin(host, port, "http", s.cfg.DiscoverLANIP); err == nil {
				if base, loopback, ok := parsePublicBaseURL(origin); ok {
					return base + relative, loopback
				}
			}
		}
	}
	return relative, isLoopbackHostname(r.Host)
}

// handleThingsPicker serves GET /api/things/picker?workspace=&purpose=people|inviteGroup|agents&query=
// (upstream apps/p4/plugins/things/picker.ts:78-270, party-picker.tsx:21-130).
func (s *Server) handleThingsPicker(w http.ResponseWriter, r *http.Request) {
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
	world := s.cfg.Runtime.ThingsWorld()
	if world == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "things world not initialized")
		return
	}
	ws := strings.TrimSpace(r.URL.Query().Get("workspace"))
	if ws == "" {
		ws = world.Pi()
	}
	purpose := strings.TrimSpace(r.URL.Query().Get("purpose"))
	if purpose == "" {
		purpose = "people"
	}
	switch purpose {
	case "people", "inviteGroup":
		rows, err := world.PickerList(caller, ws, purpose)
		if err != nil {
			writeThingsError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"rows": rows, "moreAfter": false})
	case "agents":
		query := strings.TrimSpace(r.URL.Query().Get("query"))
		if len(query) > 200 {
			query = query[:200]
		}
		var after *things.PickCursor
		if rawAfter := strings.TrimSpace(r.URL.Query().Get("after")); rawAfter != "" {
			var cur things.PickCursor
			if err := json.Unmarshal([]byte(rawAfter), &cur); err != nil {
				writeJSONError(w, http.StatusBadRequest, "invalid after cursor")
				return
			}
			after = &cur
		}
		limit := 50
		if rawLimit := strings.TrimSpace(r.URL.Query().Get("limit")); rawLimit != "" {
			if n, err := strconv.Atoi(rawLimit); err == nil && n > 0 && n <= 100 {
				limit = n
			}
		}
		page, err := world.AgentsPickerPage(caller, ws, query, after, limit)
		if err != nil {
			writeThingsError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"rows": page.Rows, "moreAfter": page.Next != nil, "next": page.Next})
	default:
		writeJSONError(w, http.StatusBadRequest, "purpose must be people, inviteGroup, or agents")
	}
}
