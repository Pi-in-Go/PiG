package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/backup"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/fleet"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/notes"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/sessions"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/signin"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	chordhost "github.com/Pi-in-Go/PiG/chord/next/host"
)

func TestSlice5DefaultsNotesBackupFollowFolderAndSignInPages(t *testing.T) {
	isolatedRoot := t.TempDir()
	workDir := t.TempDir()
	backupDir := t.TempDir()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	rt, err := runtime.Start(ctx, runtime.Options{
		Name:         "e2e-slice5",
		IsolatedRoot: isolatedRoot,
		CWD:          workDir,
		URL:          "http://127.0.0.1:18835",
	})
	if err != nil {
		t.Fatalf("runtime.Start: %v", err)
	}
	defer func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer closeCancel()
		_ = rt.Close(closeCtx)
	}()

	srv, err := New(Config{
		Host:         "127.0.0.1",
		Port:         0,
		AllowRemote:  true,
		CWD:          workDir,
		IsolatedRoot: isolatedRoot,
		Runtime:      rt,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}

	world := rt.ThingsWorld()
	ownerID := world.MachineOwner()
	piID := world.Pi()
	ownerCaller := things.PersonCaller(ownerID)

	// 1. Audience & Origin guard checks for every new Slice 5 endpoint.
	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/api/sessions/defaults", ""},
		{http.MethodPost, "/api/sessions/defaults", `{"workspace":"","defaults":{"model":null,"location":null,"shared":true}}`},
		{http.MethodPatch, "/api/sessions/defaults", `{"workspace":"","thing":"t","shared":false}`},
		{http.MethodGet, "/api/things/workspaces/follow-folder?workspace=w&to=p", ""},
		{http.MethodPost, "/api/things/workspaces/follow-folder", `{"workspace":"w","to":"p"}`},
		{http.MethodGet, "/api/notes/notebooks", ""},
		{http.MethodPost, "/api/notes/notebooks", `{"name":"N"}`},
		{http.MethodGet, "/api/notes?notebook=n", ""},
		{http.MethodPost, "/api/notes", `{"notebook":"n","text":"hi"}`},
		{http.MethodPatch, "/api/notes", `{"notebook":"n","note":"1","text":"hi"}`},
		{http.MethodDelete, "/api/notes", `{"notebook":"n","note":"1"}`},
		{http.MethodPut, "/api/notes/order", `{"notebook":"n","order":"oldest"}`},
		{http.MethodGet, "/api/backup/settings", ""},
		{http.MethodPut, "/api/backup/settings", `{"enabled":true}`},
		{http.MethodDelete, "/api/backup/settings", ""},
		{http.MethodGet, "/api/backup/sessions?state=synced", ""},
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, "http://10.0.0.5:8080"+tc.path, strings.NewReader(tc.body))
		req.RemoteAddr = "10.0.0.99:54321"
		if tc.body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("non-loopback unauth %s %s = %d, want 401", tc.method, tc.path, rec.Code)
		}

		recOrig := httptest.NewRecorder()
		reqOrig := httptest.NewRequest(tc.method, "http://127.0.0.1:8080"+tc.path, strings.NewReader(tc.body))
		reqOrig.RemoteAddr = "127.0.0.1:54321"
		reqOrig.Header.Set("Origin", "https://evil.example")
		if tc.body != "" {
			reqOrig.Header.Set("Content-Type", "application/json")
		}
		srv.Handler().ServeHTTP(recOrig, reqOrig)
		if recOrig.Code != http.StatusForbidden {
			t.Fatalf("foreign origin %s %s = %d, want 403", tc.method, tc.path, recOrig.Code)
		}
	}

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	doReq := func(method, path, token string, body any) (*http.Response, []byte) {
		t.Helper()
		var rdr io.Reader
		if body != nil {
			raw, _ := json.Marshal(body)
			rdr = bytes.NewReader(raw)
		}
		req, err := http.NewRequest(method, ts.URL+path, rdr)
		if err != nil {
			t.Fatalf("NewRequest %s %s: %v", method, path, err)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("Do %s %s: %v", method, path, err)
		}
		raw, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		return resp, raw
	}

	// 2. SessionDefaults: GET Pi's seeded Defaults, partial PATCH (setFields), override in child workspace.
	resp, raw := doReq(http.MethodGet, "/api/sessions/defaults", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/sessions/defaults = %d: %s", resp.StatusCode, raw)
	}
	var defSnap struct {
		Workspace string                           `json:"workspace"`
		Thing     string                           `json:"thing"`
		Depth     int                              `json:"depth"`
		Here      bool                             `json:"here"`
		First     bool                             `json:"first"`
		CanEdit   bool                             `json:"canEdit"`
		MayMake   bool                             `json:"mayMake"`
		Defaults  sessions.SessionDefaults         `json:"defaults"`
		Machines  []runtime.SessionDefaultsMachine `json:"machines"`
	}
	if err := json.Unmarshal(raw, &defSnap); err != nil {
		t.Fatalf("decode defaults: %v", err)
	}
	if defSnap.Thing == "" || !defSnap.Here || defSnap.First || !defSnap.CanEdit {
		t.Fatalf("unexpected Pi defaults snapshot: %+v", defSnap)
	}
	if len(defSnap.Machines) == 0 {
		t.Fatalf("expected ThisDevice in usable machines, got %+v", defSnap.Machines)
	}
	machineID := defSnap.Machines[0].Thing

	// Relative folder path refused with 400.
	resp, raw = doReq(http.MethodPatch, "/api/sessions/defaults", "", map[string]any{
		"workspace": piID,
		"thing":     defSnap.Thing,
		"location":  map[string]any{"machine": machineID, "folder": "relative/path"},
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("relative defaults location = %d, want 400: %s", resp.StatusCode, raw)
	}

	// Partial PATCH 1: set model & location.
	resp, raw = doReq(http.MethodPatch, "/api/sessions/defaults", "", map[string]any{
		"workspace": piID,
		"thing":     defSnap.Thing,
		"model":     map[string]any{"provider": "anthropic", "model": "claude-sonnet-4", "thinking": "medium"},
		"location":  map[string]any{"machine": machineID, "folder": workDir},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PATCH defaults model+location = %d: %s", resp.StatusCode, raw)
	}
	// Partial PATCH 2: toggle shared ONLY; model & location must remain intact.
	resp, raw = doReq(http.MethodPatch, "/api/sessions/defaults", "", map[string]any{
		"workspace": piID,
		"thing":     defSnap.Thing,
		"shared":    false,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PATCH defaults shared = %d: %s", resp.StatusCode, raw)
	}
	_ = json.Unmarshal(raw, &defSnap)
	if defSnap.Defaults.Shared || defSnap.Defaults.Model == nil || defSnap.Defaults.Model.Model != "claude-sonnet-4" ||
		defSnap.Defaults.Location == nil || string(defSnap.Defaults.Location.Folder) != workDir {
		t.Fatalf("setFields clobbered untouched fields: %+v", defSnap.Defaults)
	}

	// A new session starts with the saved model while it is offered, else with the first one offered.
	offered := []fleet.ModelOption{{ID: "acme/one", Provider: "acme", Model: "one"}, {ID: "anthropic/claude-sonnet-4", Provider: "anthropic", Model: "claude-sonnet-4"}}
	local := httptest.NewRequest(http.MethodGet, "/api/models", nil)
	local.RemoteAddr = "127.0.0.1:54321"
	if got := srv.defaultModelOf(local, offered); got != "anthropic/claude-sonnet-4" {
		t.Fatalf("default model = %q, want the saved one", got)
	}
	if got := srv.defaultModelOf(local, offered[:1]); got != "acme/one" {
		t.Fatalf("default model = %q, want the first offered", got)
	}
	// With no saved model on offer, it is the one pig is set to start with.
	agentDir := srv.agentDir()
	if err := os.MkdirAll(agentDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agentDir, "settings.json"), []byte(`{"defaultProvider":"acme","defaultModel":"two"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	pigs := []fleet.ModelOption{offered[0], {ID: "other/two", Provider: "other", Model: "two"}, {ID: "acme/two", Provider: "acme", Model: "two"}}
	if got := srv.defaultModelOf(local, pigs); got != "acme/two" {
		t.Fatalf("default model = %q, want pig's own", got)
	}
	if got := srv.defaultModelOf(local, append(pigs, offered[1])); got != "anthropic/claude-sonnet-4" {
		t.Fatalf("default model = %q, want the saved one before pig's", got)
	}

	resp, raw = doReq(http.MethodGet, "/api/p4/chrome/state", "", nil)
	if resp.StatusCode != http.StatusOK || !bytes.Contains(raw, []byte(`"me":{"kind":"person"`)) {
		t.Fatalf("chrome state = %d, want the person: %s", resp.StatusCode, raw)
	}

	// Create child workspace inheriting Pi's defaults, then override with POST.
	childWS, err := world.MakeWorkspace(ownerCaller, piID, things.WorkspaceKindPlain, "ChildWS", nil, things.Without{})
	if err != nil {
		t.Fatalf("MakeWorkspace ChildWS: %v", err)
	}
	resp, raw = doReq(http.MethodGet, "/api/sessions/defaults?workspace="+childWS, "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET child defaults = %d: %s", resp.StatusCode, raw)
	}
	_ = json.Unmarshal(raw, &defSnap)
	if defSnap.Here || defSnap.Depth != 1 || !defSnap.MayMake {
		t.Fatalf("expected inherited defaults on childWS, got %+v", defSnap)
	}

	resp, raw = doReq(http.MethodPost, "/api/sessions/defaults", "", map[string]any{
		"workspace": childWS,
		"name":      "Child defaults",
		"defaults": map[string]any{
			"model":    nil,
			"location": map[string]any{"machine": machineID, "folder": workDir},
			"shared":   true,
		},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST child defaults = %d: %s", resp.StatusCode, raw)
	}
	_ = json.Unmarshal(raw, &defSnap)
	if !defSnap.Here || defSnap.MayMake || !defSnap.Defaults.Shared {
		t.Fatalf("expected local child defaults after POST, got %+v", defSnap)
	}
	childDefThing := defSnap.Thing

	// 3. FollowFolder check & apply on SessionWorkspace move.
	sessWS, err := world.MakeWorkspace(ownerCaller, piID, sessions.SessionWorkspace.Name, "Sess1", nil, things.Without{})
	if err != nil {
		t.Fatalf("MakeWorkspace Session: %v", err)
	}
	if _, err := world.MakeThing(things.ServerCaller(), sessWS, sessions.AgentKind.Name, "Agent", nil, things.Without{}, true); err != nil {
		t.Fatalf("MakeThing Agent: %v", err)
	}
	resp, raw = doReq(http.MethodGet, "/api/things/workspaces/follow-folder?workspace="+sessWS+"&to="+childWS, "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET follow-folder = %d: %s", resp.StatusCode, raw)
	}
	var ffResp struct {
		Offer runtime.FollowFolderOffer `json:"offer"`
	}
	_ = json.Unmarshal(raw, &ffResp)
	if !ffResp.Offer.Offered || ffResp.Offer.Folder != workDir {
		t.Fatalf("expected followFolder offer for %s, got %+v", workDir, ffResp.Offer)
	}
	resp, raw = doReq(http.MethodPost, "/api/things/workspaces/follow-folder", "", map[string]any{
		"workspace": sessWS,
		"to":        childWS,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST follow-folder = %d: %s", resp.StatusCode, raw)
	}
	// Now location matches childWS defaults, so follow-folder should no longer offer.
	resp, raw = doReq(http.MethodGet, "/api/things/workspaces/follow-folder?workspace="+sessWS+"&to="+childWS, "", nil)
	_ = json.Unmarshal(raw, &ffResp)
	if ffResp.Offer.Offered {
		t.Fatalf("expected followFolder offered=false after apply, got %+v", ffResp.Offer)
	}

	// 4. Notes: create notebook, add/edit/order/delete notes, plus read-only non-owner gating.
	resp, raw = doReq(http.MethodPost, "/api/notes/notebooks", "", map[string]any{
		"workspace": childWS,
		"name":      "Sprint Notes",
		"text":      "First item",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /api/notes/notebooks = %d: %s", resp.StatusCode, raw)
	}
	var nbCreate struct {
		Notebook runtime.NotebookRow `json:"notebook"`
	}
	_ = json.Unmarshal(raw, &nbCreate)
	nbID := nbCreate.Notebook.Thing
	if nbID == "" || !nbCreate.Notebook.CanWrite {
		t.Fatalf("unexpected created notebook: %+v", nbCreate.Notebook)
	}

	resp, raw = doReq(http.MethodPost, "/api/notes", "", map[string]any{
		"workspace": childWS,
		"notebook":  nbID,
		"text":      "Second item",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /api/notes = %d: %s", resp.StatusCode, raw)
	}
	var addNoteResp struct {
		Note string `json:"note"`
	}
	_ = json.Unmarshal(raw, &addNoteResp)

	resp, raw = doReq(http.MethodPatch, "/api/notes", "", map[string]any{
		"workspace": childWS,
		"notebook":  nbID,
		"note":      addNoteResp.Note,
		"text":      "Second item edited",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PATCH /api/notes = %d: %s", resp.StatusCode, raw)
	}

	resp, raw = doReq(http.MethodPut, "/api/notes/order", "", map[string]any{
		"workspace": childWS,
		"notebook":  nbID,
		"order":     "oldest",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT /api/notes/order = %d: %s", resp.StatusCode, raw)
	}

	resp, raw = doReq(http.MethodGet, "/api/notes?workspace="+childWS+"&notebook="+nbID, "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/notes = %d: %s", resp.StatusCode, raw)
	}
	var notesPage struct {
		Order    string       `json:"order"`
		Rows     []notes.Note `json:"rows"`
		CanWrite bool         `json:"canWrite"`
	}
	_ = json.Unmarshal(raw, &notesPage)
	if notesPage.Order != "oldest" || len(notesPage.Rows) != 2 ||
		notesPage.Rows[0].Text != "First item" || notesPage.Rows[1].Text != "Second item edited" ||
		notesPage.Rows[1].Author.Kind != "person" {
		t.Fatalf("unexpected notes page: %+v", notesPage)
	}

	// Invite a read-only member to childWS (withhold write tick on notebook & withhold edit on child defaults).
	inviteLink, err := world.CreateInvite(ownerCaller, things.InviteArgs{
		Workspace: childWS,
		Role:      "guest",
		Note:      "Reader",
		ExpiresMs: 3600_000,
	})
	if err != nil {
		t.Fatalf("CreateInvite: %v", err)
	}
	// Test GET/POST /_p4/sign-in/invite/ HTTP flow end-to-end!
	resp, raw = doReq(http.MethodGet, signin.InvitePath, "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), "replaceState") {
		t.Fatalf("GET %s = %d: %s", signin.InvitePath, resp.StatusCode, raw)
	}
	resp, raw = doReq(http.MethodGet, signin.InvitePath+"link.css", "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(resp.Header.Get("Content-Type"), "text/css") {
		t.Fatalf("GET %slink.css = %d (%s)", signin.InvitePath, resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	resp, raw = doReq(http.MethodPost, signin.InvitePath, "", map[string]any{"token": inviteLink, "name": "Reader User"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST %s = %d: %s", signin.InvitePath, resp.StatusCode, raw)
	}
	var inviteAns struct {
		Open  string `json:"open"`
		Token string `json:"token"`
	}
	_ = json.Unmarshal(raw, &inviteAns)
	if inviteAns.Token == "" || !strings.HasPrefix(inviteAns.Open, "/w/") || !strings.Contains(inviteAns.Open, childWS) {
		t.Fatalf("unexpected invite answer: %s", raw)
	}
	// Verify owner link page GET + link.css too.
	resp, raw = doReq(http.MethodGet, signin.OwnerPath, "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), "p4.sign-in") {
		t.Fatalf("GET %s = %d", signin.OwnerPath, resp.StatusCode)
	}
	resp, _ = doReq(http.MethodGet, signin.OwnerPath+"link.css", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %slink.css = %d", signin.OwnerPath, resp.StatusCode)
	}

	// Authenticate as the invited guest via non-loopback X-Real/RemoteAddr simulation is not needed
	// because callerForRequest checks Bearer token FIRST before loopback fallback!
	// Wait: let's confirm guest lacks Write on notebook (Guests DefaultTicks on NotesKind only has TickRead!).
	resp, raw = doReq(http.MethodGet, "/api/notes?workspace="+childWS+"&notebook="+nbID, inviteAns.Token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("guest GET /api/notes = %d: %s", resp.StatusCode, raw)
	}
	_ = json.Unmarshal(raw, &notesPage)
	if notesPage.CanWrite {
		t.Fatalf("expected guest canWrite=false, got true")
	}
	resp, raw = doReq(http.MethodPost, "/api/notes", inviteAns.Token, map[string]any{
		"workspace": childWS,
		"notebook":  nbID,
		"text":      "Guest should fail",
	})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("guest POST /api/notes = %d, want 403: %s", resp.StatusCode, raw)
	}

	// Guest lacks Edit on child defaults -> canEdit=false on GET, 403 on PATCH, and owner models omitted.
	resp, raw = doReq(http.MethodGet, "/api/sessions/defaults?workspace="+childWS, inviteAns.Token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("guest GET /api/sessions/defaults = %d: %s", resp.StatusCode, raw)
	}
	var guestDef struct {
		Thing   string `json:"thing"`
		CanEdit bool   `json:"canEdit"`
	}
	_ = json.Unmarshal(raw, &guestDef)
	if guestDef.CanEdit {
		t.Fatalf("expected guest canEdit=false on child defaults, got %+v", guestDef)
	}
	var guestRawMap map[string]any
	if err := json.Unmarshal(raw, &guestRawMap); err != nil {
		t.Fatalf("decode guest defaults map: %v", err)
	}
	if _, leakedModels := guestRawMap["models"]; leakedModels {
		t.Fatalf("expected owner models omitted for read-only guest, got %v", guestRawMap["models"])
	}
	resp, _ = doReq(http.MethodPatch, "/api/sessions/defaults", inviteAns.Token, map[string]any{
		"workspace": childWS,
		"thing":     childDefThing,
		"shared":    false,
	})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("guest PATCH /api/sessions/defaults = %d, want 403", resp.StatusCode)
	}

	// Delete note as owner.
	resp, raw = doReq(http.MethodDelete, "/api/notes", "", map[string]any{
		"workspace": childWS,
		"notebook":  nbID,
		"note":      addNoteResp.Note,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("DELETE /api/notes = %d: %s", resp.StatusCode, raw)
	}

	// 5. Backup settings: enable toggle, target validation/save/clear, non-owner refusal, and state folds.
	resp, raw = doReq(http.MethodGet, "/api/backup/settings", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/backup/settings = %d: %s", resp.StatusCode, raw)
	}
	var bkSnap struct {
		CanManage bool                 `json:"canManage"`
		Enabled   bool                 `json:"enabled"`
		Target    *backup.ChosenTarget `json:"target"`
		Counts    backup.Counts        `json:"counts"`
	}
	_ = json.Unmarshal(raw, &bkSnap)
	if !bkSnap.CanManage || bkSnap.Enabled {
		t.Fatalf("unexpected initial backup snap: %+v", bkSnap)
	}

	// Relative backup folder refused (400).
	resp, _ = doReq(http.MethodPut, "/api/backup/settings", "", map[string]any{
		"machine": machineID,
		"folder":  "relative/backup",
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("relative backup folder = %d, want 400", resp.StatusCode)
	}

	// A saved folder is not a running backup. Never acknowledge an upload that cannot happen.
	resp, raw = doReq(http.MethodPut, "/api/backup/settings", "", map[string]any{"enabled": true})
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(raw), "not available") {
		t.Fatalf("unavailable backup: %d %s", resp.StatusCode, raw)
	}
	resp, raw = doReq(http.MethodPut, "/api/backup/settings", "", map[string]any{
		"machine": machineID,
		"folder":  backupDir,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT /api/backup/settings = %d: %s", resp.StatusCode, raw)
	}
	_ = json.Unmarshal(raw, &bkSnap)
	if bkSnap.Enabled || bkSnap.Target == nil || bkSnap.Target.Type != "folder" {
		t.Fatalf("expected saved folder target without uploads, got %+v", bkSnap)
	}

	// Report one retrying session into BackupStore and verify counts + /api/backup/sessions fold.
	chordApp := rt.ChordApp()
	storeRef, err := chordApp.Host.Get(ctx, backup.BackupStore, delta.NewJsonObject(0), chordhost.GetOptions{})
	if err != nil {
		t.Fatalf("Get BackupStore: %v", err)
	}
	defer storeRef.Release()
	sc := backup.NewStoreClient(storeRef)
	if err := sc.Report(ctx, sessWS, backup.BackupStatus{
		State:      backup.BackupStatusState{Kind: string(backup.StateRetrying), Error: "network timeout"},
		ReportedAt: time.Now().UnixMilli(),
	}); err != nil {
		t.Fatalf("BackupStore.Report: %v", err)
	}
	resp, raw = doReq(http.MethodGet, "/api/backup/sessions?state=retrying", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/backup/sessions = %d: %s", resp.StatusCode, raw)
	}
	var bkPage struct {
		Rows []runtime.BackupSessionItem `json:"rows"`
	}
	_ = json.Unmarshal(raw, &bkPage)
	if len(bkPage.Rows) != 1 || bkPage.Rows[0].Session != sessWS || bkPage.Rows[0].State.Error != "network timeout" {
		t.Fatalf("unexpected backup sessions page: %+v", bkPage.Rows)
	}

	// Non-owner guest cannot manage backup (403 on PUT/GET sessions).
	resp, _ = doReq(http.MethodPut, "/api/backup/settings", inviteAns.Token, map[string]any{"enabled": false})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("guest PUT /api/backup/settings = %d, want 403", resp.StatusCode)
	}
	resp, _ = doReq(http.MethodGet, "/api/backup/sessions?state=retrying", inviteAns.Token, nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("guest GET /api/backup/sessions = %d, want 403", resp.StatusCode)
	}

	// Clear backup target.
	resp, raw = doReq(http.MethodDelete, "/api/backup/settings", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("DELETE /api/backup/settings = %d: %s", resp.StatusCode, raw)
	}
	_ = json.Unmarshal(raw, &bkSnap)
	if bkSnap.Target != nil {
		t.Fatalf("expected target cleared, got %+v", bkSnap.Target)
	}
}
