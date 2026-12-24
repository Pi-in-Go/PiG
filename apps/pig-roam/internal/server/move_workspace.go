package server

import (
	"net/http"
	"slices"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

// handleThingsWorkspaces serves:
//   - GET  /api/things/workspaces?workspace=<id>  -> { info, children, link, rename, makes, kinds, workspaceKinds, interfaces }
//     (upstream apps/p4/plugins/things/move-dialog.tsx:121-129, settings-view.tsx:67-97, add-thing.tsx:60-163, workspace.ts:125,134)
//   - POST /api/things/workspaces                 -> { ok: true, workspace } (MakeWorkspace with optional without)
//     (upstream apps/p4/plugins/things/add-thing.tsx:371)
//   - PATCH /api/things/workspaces                -> { ok: true, info } (RenameWorkspace / SetWorkspaceView)
//     (upstream apps/p4/plugins/things/settings-view.tsx:290-297)
//   - POST /api/things/workspaces/archive         -> { ok: true, changed } (ArchiveWorkspace)
//     (upstream apps/p4/plugins/things/settings-view.tsx:363)
//   - GET  /api/things/workspaces/linkable        -> { ok: true, rows } (LinkableList)
//     (upstream apps/p4/plugins/things/add-thing.tsx:293)
//   - POST /api/things/workspaces/make-thing      -> { ok: true, thing } (MakeThing with optional without)
//     (upstream apps/p4/plugins/things/add-thing.tsx:372)
//   - POST /api/things/workspaces/link-thing      -> { ok: true } (LinkThing with optional without)
//     (upstream apps/p4/plugins/things/add-thing.tsx:417)
//   - POST /api/things/workspaces/unlink-thing    -> { ok: true, outcome } (UnlinkThing with expect)
//     (upstream apps/p4/plugins/things/settings-view.tsx:409)
//   - PATCH /api/things/workspaces/thing          -> { ok: true } (RenameThing / SetView / HideThing)
//     (upstream apps/p4/plugins/things/settings-view.tsx:158,293,297)
//   - POST /api/things/workspaces/move-report     -> { report: *things.MoveReport }
//     (upstream apps/p4/plugins/things/workspace.ts:178, move-report.ts:31)
//   - POST /api/things/workspaces/move            -> { ok: true, uses: things.MovedUses }
//     (upstream apps/p4/plugins/things/workspace.ts:173, move-read.ts:43)
//
// Audience: AudienceSignedIn (each handler enforces per-principal *things.World checks).
func (s *Server) handleThingsWorkspaces(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Runtime == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "runtime not initialized")
		return
	}
	world := s.cfg.Runtime.ThingsWorld()
	if world == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "things world not initialized")
		return
	}
	caller, _, ok := s.callerForRequest(r)
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	sub := strings.TrimPrefix(r.URL.Path, "/api/things/workspaces")
	switch sub {
	case "", "/":
		if r.Method == http.MethodPost {
			var req struct {
				Parent  string            `json:"parent"`
				Kind    string            `json:"kind"`
				Name    string            `json:"name"`
				Private bool              `json:"private,omitempty"`
				Input   any               `json:"input,omitempty"`
				Without map[string]string `json:"without,omitempty"`
			}
			if status, msg := decodeLimitedJSON(r, maxPeopleBodyBytes, &req); status != 0 {
				writeJSONError(w, status, msg)
				return
			}
			req.Parent = strings.TrimSpace(req.Parent)
			if req.Parent == "" {
				req.Parent = world.Pi()
			}
			req.Kind = strings.TrimSpace(req.Kind)
			if req.Kind == "" {
				req.Kind = things.WorkspaceKindPlain
			}
			req.Name = strings.TrimSpace(req.Name)
			if req.Name == "" {
				writeJSONError(w, http.StatusBadRequest, "name is required")
				return
			}
			kv := world.KindsView()
			without := resolveWithoutDefaults(req.Without, kv.WorkspaceKinds[req.Kind].DefaultTicks)
			without.InheritedPeople = req.Private
			wsID, err := world.MakeWorkspace(caller, req.Parent, req.Kind, req.Name, req.Input, without)
			if err != nil {
				writeThingsError(w, err)
				return
			}
			writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "workspace": wsID})
			return
		}
		if r.Method == http.MethodPatch {
			var req struct {
				Parent    string  `json:"parent"`
				Workspace string  `json:"workspace"`
				Name      *string `json:"name,omitempty"`
				View      *string `json:"view,omitempty"`
			}
			if status, msg := decodeLimitedJSON(r, maxPeopleBodyBytes, &req); status != 0 {
				writeJSONError(w, status, msg)
				return
			}
			req.Workspace = strings.TrimSpace(req.Workspace)
			req.Parent = strings.TrimSpace(req.Parent)
			if req.Workspace == "" || req.Parent == "" {
				writeJSONError(w, http.StatusBadRequest, "parent and workspace are required")
				return
			}
			if req.Name == nil && req.View == nil {
				writeJSONError(w, http.StatusBadRequest, "name or view is required")
				return
			}
			if req.Name != nil {
				if err := world.RenameWorkspace(caller, req.Parent, req.Workspace, strings.TrimSpace(*req.Name)); err != nil {
					writeThingsError(w, err)
					return
				}
			}
			if req.View != nil {
				if err := world.SetWorkspaceView(caller, req.Parent, req.Workspace, strings.TrimSpace(*req.View)); err != nil {
					writeThingsError(w, err)
					return
				}
			}
			info, err := world.WorkspaceInfo(caller, req.Workspace)
			if err != nil {
				writeThingsError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "info": info})
			return
		}
		if r.Method != http.MethodGet {
			writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		wsID := strings.TrimSpace(r.URL.Query().Get("workspace"))
		if wsID == "" {
			wsID = world.Pi()
		}
		info, err := world.WorkspaceInfo(caller, wsID)
		if err != nil {
			writeThingsError(w, err)
			return
		}
		children, err := world.WorkspaceChildren(caller, wsID)
		if err != nil {
			writeThingsError(w, err)
			return
		}
		hasLink := false
		hasRename := false
		hasHide := false
		var makes []string
		if ans := world.Answers(wsID, caller); ans != nil {
			if selfAns := ans[wsID]; selfAns != nil {
				hasLink = slices.Contains(selfAns.Ticks, things.TickLink)
				hasRename = slices.Contains(selfAns.Ticks, things.TickRename)
				hasHide = slices.Contains(selfAns.Ticks, things.TickHide)
				makes = append([]string(nil), selfAns.Makes...)
			}
		}
		if makes == nil {
			makes = []string{}
		}
		parentRename := false
		parentLink := false
		if info.Parent != "" {
			if pAns := world.Answers(info.Parent, caller); pAns != nil {
				if pSelf := pAns[info.Parent]; pSelf != nil {
					parentRename = slices.Contains(pSelf.Ticks, things.TickRename)
					parentLink = slices.Contains(pSelf.Ticks, things.TickLink)
				}
			}
		}
		type childWithLink struct {
			Workspace string `json:"workspace"`
			Kind      string `json:"kind"`
			Name      string `json:"name"`
			Present   bool   `json:"present"`
			Link      bool   `json:"link"`
		}
		outChildren := make([]childWithLink, 0, len(children))
		for _, ch := range children {
			chLink := false
			if ans := world.Answers(ch.Workspace, caller); ans != nil {
				if selfAns := ans[ch.Workspace]; selfAns != nil {
					for _, t := range selfAns.Ticks {
						if t == things.TickLink {
							chLink = true
							break
						}
					}
				}
			}
			outChildren = append(outChildren, childWithLink{
				Workspace: ch.Workspace,
				Kind:      ch.Kind,
				Name:      ch.Name,
				Present:   ch.Present,
				Link:      chLink,
			})
		}
		kv := world.KindsView()
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":             true,
			"info":           info,
			"children":       outChildren,
			"link":           hasLink,
			"rename":         hasRename,
			"hide":           hasHide,
			"parentRename":   parentRename,
			"parentLink":     parentLink,
			"makes":          makes,
			"kinds":          kv.Kinds,
			"workspaceKinds": kv.WorkspaceKinds,
			"interfaces":     kv.Interfaces,
		})

	case "/archive":
		if r.Method != http.MethodPost {
			writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var req struct {
			Parent    string `json:"parent"`
			Workspace string `json:"workspace"`
			Archived  *bool  `json:"archived"`
		}
		if status, msg := decodeLimitedJSON(r, maxPeopleBodyBytes, &req); status != 0 {
			writeJSONError(w, status, msg)
			return
		}
		req.Parent = strings.TrimSpace(req.Parent)
		req.Workspace = strings.TrimSpace(req.Workspace)
		if req.Parent == "" || req.Workspace == "" {
			writeJSONError(w, http.StatusBadRequest, "parent and workspace are required")
			return
		}
		archived := true
		if req.Archived != nil {
			archived = *req.Archived
		}
		changed, err := world.ArchiveWorkspace(caller, req.Parent, req.Workspace, archived)
		if err != nil {
			writeThingsError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "changed": changed})

	case "/linkable":
		if r.Method != http.MethodGet {
			writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		wsID := strings.TrimSpace(r.URL.Query().Get("workspace"))
		if wsID == "" {
			wsID = world.Pi()
		}
		of := strings.TrimSpace(r.URL.Query().Get("of"))
		rows, err := world.LinkableList(caller, wsID, of)
		if err != nil {
			writeThingsError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "rows": rows})

	case "/make-thing":
		if r.Method != http.MethodPost {
			writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var req struct {
			Workspace string            `json:"workspace"`
			Kind      string            `json:"kind"`
			Name      string            `json:"name"`
			Input     any               `json:"input,omitempty"`
			Without   map[string]string `json:"without,omitempty"`
		}
		if status, msg := decodeLimitedJSON(r, maxPeopleBodyBytes, &req); status != 0 {
			writeJSONError(w, status, msg)
			return
		}
		req.Workspace = strings.TrimSpace(req.Workspace)
		if req.Workspace == "" {
			req.Workspace = world.Pi()
		}
		req.Kind = strings.TrimSpace(req.Kind)
		req.Name = strings.TrimSpace(req.Name)
		if req.Kind == "" || req.Name == "" {
			writeJSONError(w, http.StatusBadRequest, "kind and name are required")
			return
		}
		kv := world.KindsView()
		without := resolveWithoutDefaults(req.Without, kv.Kinds[req.Kind].DefaultTicks)
		thingID, err := world.MakeThing(caller, req.Workspace, req.Kind, req.Name, req.Input, without, false)
		if err != nil {
			writeThingsError(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "thing": thingID})

	case "/link-thing":
		if r.Method != http.MethodPost {
			writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var req struct {
			Workspace string            `json:"workspace"`
			Thing     string            `json:"thing"`
			Without   map[string]string `json:"without,omitempty"`
		}
		if status, msg := decodeLimitedJSON(r, maxPeopleBodyBytes, &req); status != 0 {
			writeJSONError(w, status, msg)
			return
		}
		req.Workspace = strings.TrimSpace(req.Workspace)
		if req.Workspace == "" {
			req.Workspace = world.Pi()
		}
		req.Thing = strings.TrimSpace(req.Thing)
		if req.Thing == "" {
			writeJSONError(w, http.StatusBadRequest, "thing is required")
			return
		}
		var defaults things.DefaultTicks
		if loc := world.Locate(caller, req.Workspace, req.Thing, "", "", ""); loc.Kind == "ready" && loc.ThingRow != nil {
			defaults = world.KindsView().Kinds[loc.ThingRow.Kind].DefaultTicks
		}
		without := resolveWithoutDefaults(req.Without, defaults)
		if err := world.LinkThing(caller, req.Workspace, req.Thing, without); err != nil {
			writeThingsError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})

	case "/unlink-thing":
		if r.Method != http.MethodPost {
			writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var req struct {
			Workspace string `json:"workspace"`
			Thing     string `json:"thing"`
			Expect    string `json:"expect"`
		}
		if status, msg := decodeLimitedJSON(r, maxPeopleBodyBytes, &req); status != 0 {
			writeJSONError(w, status, msg)
			return
		}
		req.Workspace = strings.TrimSpace(req.Workspace)
		if req.Workspace == "" {
			req.Workspace = world.Pi()
		}
		req.Thing = strings.TrimSpace(req.Thing)
		if req.Thing == "" {
			writeJSONError(w, http.StatusBadRequest, "thing is required")
			return
		}
		outcome, err := world.UnlinkThing(caller, req.Workspace, req.Thing, strings.TrimSpace(req.Expect))
		if err != nil {
			writeThingsError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "outcome": outcome})

	case "/thing":
		if r.Method != http.MethodPatch {
			writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var req struct {
			Workspace string  `json:"workspace"`
			Thing     string  `json:"thing"`
			Name      *string `json:"name,omitempty"`
			View      *string `json:"view,omitempty"`
			Shown     *bool   `json:"shown,omitempty"`
		}
		if status, msg := decodeLimitedJSON(r, maxPeopleBodyBytes, &req); status != 0 {
			writeJSONError(w, status, msg)
			return
		}
		req.Workspace = strings.TrimSpace(req.Workspace)
		if req.Workspace == "" {
			req.Workspace = world.Pi()
		}
		req.Thing = strings.TrimSpace(req.Thing)
		if req.Thing == "" {
			writeJSONError(w, http.StatusBadRequest, "thing is required")
			return
		}
		if req.Name == nil && req.View == nil && req.Shown == nil {
			writeJSONError(w, http.StatusBadRequest, "name, view, or shown is required")
			return
		}
		if req.Name != nil {
			if err := world.RenameThing(caller, req.Workspace, req.Thing, strings.TrimSpace(*req.Name)); err != nil {
				writeThingsError(w, err)
				return
			}
		}
		if req.View != nil {
			if err := world.SetView(caller, req.Workspace, req.Thing, strings.TrimSpace(*req.View)); err != nil {
				writeThingsError(w, err)
				return
			}
		}
		if req.Shown != nil {
			if err := world.HideThing(caller, req.Workspace, req.Thing, *req.Shown); err != nil {
				writeThingsError(w, err)
				return
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})

	case "/move-report":
		if r.Method != http.MethodPost {
			writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var req struct {
			Parent    string `json:"parent"`
			Workspace string `json:"workspace"`
			To        string `json:"to"`
		}
		if status, msg := decodeLimitedJSON(r, maxPeopleBodyBytes, &req); status != 0 {
			writeJSONError(w, status, msg)
			return
		}
		req.Parent = strings.TrimSpace(req.Parent)
		req.Workspace = strings.TrimSpace(req.Workspace)
		req.To = strings.TrimSpace(req.To)
		if req.Parent == "" || req.Workspace == "" || req.To == "" {
			writeJSONError(w, http.StatusBadRequest, "parent, workspace, and to are required")
			return
		}
		report, err := world.MoveReport(caller, req.Parent, req.Workspace, req.To)
		if err != nil {
			writeThingsError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"report": report,
		})

	case "/move":
		if r.Method != http.MethodPost {
			writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var req struct {
			Parent    string `json:"parent"`
			Workspace string `json:"workspace"`
			To        string `json:"to"`
		}
		if status, msg := decodeLimitedJSON(r, maxPeopleBodyBytes, &req); status != 0 {
			writeJSONError(w, status, msg)
			return
		}
		req.Parent = strings.TrimSpace(req.Parent)
		req.Workspace = strings.TrimSpace(req.Workspace)
		req.To = strings.TrimSpace(req.To)
		if req.Parent == "" || req.Workspace == "" || req.To == "" {
			writeJSONError(w, http.StatusBadRequest, "parent, workspace, and to are required")
			return
		}
		uses, err := world.MoveWorkspace(caller, req.Parent, req.Workspace, req.To)
		if err != nil {
			writeThingsError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":   true,
			"uses": uses,
		})

	default:
		writeJSONError(w, http.StatusNotFound, "not found")
	}
}

// resolveWithoutDefaults converts upstream AddThing's `without: { everyone?: "all", agents?: "all" }`
// map into a things.Without listing the omitted default ticks for those parties
// (upstream apps/p4/plugins/things/add-thing.tsx:368,417,463).
func resolveWithoutDefaults(raw map[string]string, defaults things.DefaultTicks) things.Without {
	var out things.Without
	if len(raw) == 0 {
		return out
	}
	if raw["everyone"] == "all" {
		out.Everyone = append([]string(nil), defaults.Everyone...)
	}
	if raw["agents"] == "all" {
		out.Agents = append([]string(nil), defaults.Agents...)
	}
	return out
}
