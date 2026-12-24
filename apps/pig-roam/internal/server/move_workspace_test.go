package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/signin"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

func TestWorkspaceMoveReportAndMoveRoutesAndAudience(t *testing.T) {
	isolatedRoot := t.TempDir()
	workDir := t.TempDir()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	rt, err := runtime.Start(ctx, runtime.Options{
		Name:         "e2e-move-report",
		IsolatedRoot: isolatedRoot,
		CWD:          workDir,
		URL:          "http://127.0.0.1:18829",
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

	// 1. Non-loopback peer audience checks (unauthenticated -> 401; foreign Origin -> 403).
	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/api/things/workspaces", ""},
		{http.MethodPatch, "/api/things/workspaces", `{"parent":"a","workspace":"b","name":"X"}`},
		{http.MethodPost, "/api/things/workspaces/archive", `{"parent":"a","workspace":"b","archived":true}`},
		{http.MethodGet, "/api/things/workspaces/linkable", ""},
		{http.MethodPost, "/api/things/workspaces/make-thing", `{"workspace":"a","kind":"k","name":"n"}`},
		{http.MethodPost, "/api/things/workspaces/link-thing", `{"workspace":"a","thing":"t"}`},
		{http.MethodPost, "/api/things/workspaces/unlink-thing", `{"workspace":"a","thing":"t","expect":"delete"}`},
		{http.MethodPatch, "/api/things/workspaces/thing", `{"workspace":"a","thing":"t","name":"n"}`},
		{http.MethodPost, "/api/things/workspaces/move-report", `{"parent":"a","workspace":"b","to":"c"}`},
		{http.MethodPost, "/api/things/workspaces/move", `{"parent":"a","workspace":"b","to":"c"}`},
		{http.MethodGet, "/api/things/managed", ""},
		{http.MethodPatch, "/api/things/managed", `{"workspace":"","showsThings":true}`},
	} {
		// Unauthenticated non-loopback peer -> 401.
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

		// Foreign Origin -> 403.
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

	// 2. Seed two plain child workspaces under Pi, and a movable child workspace under wsA.
	wsA, err := world.MakeWorkspace(ownerCaller, piID, things.WorkspaceKindPlain, "Alpha", nil, things.Without{})
	if err != nil {
		t.Fatalf("MakeWorkspace Alpha: %v", err)
	}
	wsB, err := world.MakeWorkspace(ownerCaller, piID, things.WorkspaceKindPlain, "Beta", nil, things.Without{})
	if err != nil {
		t.Fatalf("MakeWorkspace Beta: %v", err)
	}
	wsChild, err := world.MakeWorkspace(ownerCaller, wsA, things.WorkspaceKindPlain, "Child", nil, things.Without{})
	if err != nil {
		t.Fatalf("MakeWorkspace Child: %v", err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	doJSON := func(method, path string, body any) (int, map[string]any) {
		t.Helper()
		var r io.Reader
		if body != nil {
			b, err := json.Marshal(body)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			r = bytes.NewReader(b)
		}
		req, err := http.NewRequest(method, ts.URL+path, r)
		if err != nil {
			t.Fatalf("new req: %v", err)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("do %s %s: %v", method, path, err)
		}
		defer func() { _ = resp.Body.Close() }()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}

	// 3. GET /api/things/workspaces returns root info, children, link, and workspaceKinds.
	code, snap := doJSON(http.MethodGet, "/api/things/workspaces?workspace="+piID, nil)
	if code != http.StatusOK || snap["ok"] != true {
		t.Fatalf("GET /api/things/workspaces = %d %v", code, snap)
	}
	if snap["link"] != true {
		t.Fatalf("expected owner link=true on Pi, got %v", snap["link"])
	}

	// 4. POST /api/things/workspaces/move-report previews moving Child from Alpha to Beta.
	code, rep := doJSON(http.MethodPost, "/api/things/workspaces/move-report", map[string]string{
		"parent":    wsA,
		"workspace": wsChild,
		"to":        wsB,
	})
	if code != http.StatusOK || rep["ok"] != true {
		t.Fatalf("POST move-report = %d %v", code, rep)
	}
	if rep["report"] == nil {
		t.Fatalf("expected non-nil report, got %v", rep)
	}

	// 5. Self-move refused with 400.
	code, _ = doJSON(http.MethodPost, "/api/things/workspaces/move-report", map[string]string{
		"parent":    wsA,
		"workspace": wsChild,
		"to":        wsChild,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("self move-report = %d, want 400", code)
	}

	// 6. POST /api/things/workspaces/move commits the move and updates parent to Beta.
	code, mv := doJSON(http.MethodPost, "/api/things/workspaces/move", map[string]string{
		"parent":    wsA,
		"workspace": wsChild,
		"to":        wsB,
	})
	if code != http.StatusOK || mv["ok"] != true {
		t.Fatalf("POST move = %d %v", code, mv)
	}
	info, err := world.WorkspaceInfo(ownerCaller, wsChild)
	if err != nil {
		t.Fatalf("WorkspaceInfo after move: %v", err)
	}
	if info.Parent != wsB {
		t.Fatalf("Child parent after move = %q, want %q", info.Parent, wsB)
	}
}

func TestWorkspaceSettingsAddThingAndUnlinkRoutes(t *testing.T) {
	isolatedRoot := t.TempDir()
	workDir := t.TempDir()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	rt, err := runtime.Start(ctx, runtime.Options{
		Name:         "e2e-settings-add-thing",
		IsolatedRoot: isolatedRoot,
		CWD:          workDir,
		URL:          "http://127.0.0.1:18830",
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
	piID := world.Pi()
	noteKind, err := things.DefineThing("test.note", things.ThingDeclaration{
		Version: 1,
		Makers:  things.MakersAnyone,
		Ticks: map[string]things.TickDeclaration{
			"read": {Label: &contracts.MessageData{Namespace: "test", Key: "read", Params: []any{}}},
		},
		DefaultTicks: things.DefaultTicks{
			Everyone: []string{"read"},
		},
	})
	if err != nil {
		t.Fatalf("DefineThing: %v", err)
	}
	world.RegisterKind(noteKind)

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	doJSON := func(method, path string, body any) (int, map[string]any) {
		t.Helper()
		var r io.Reader
		if body != nil {
			b, err := json.Marshal(body)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			r = bytes.NewReader(b)
		}
		req, err := http.NewRequest(method, ts.URL+path, r)
		if err != nil {
			t.Fatalf("new req: %v", err)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("do %s %s: %v", method, path, err)
		}
		defer func() { _ = resp.Body.Close() }()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}

	// 1. Create a child workspace with AddThing POST /api/things/workspaces.
	code, wsResp := doJSON(http.MethodPost, "/api/things/workspaces", map[string]any{
		"parent": piID,
		"kind":   things.WorkspaceKindPlain,
		"name":   "SubSpace",
	})
	if code != http.StatusCreated || wsResp["workspace"] == nil {
		t.Fatalf("POST /api/things/workspaces = %d %v", code, wsResp)
	}
	subID := wsResp["workspace"].(string)

	// 2. Rename & set Opens with on SubSpace via PATCH /api/things/workspaces.
	code, patchResp := doJSON(http.MethodPatch, "/api/things/workspaces", map[string]any{
		"parent":    piID,
		"workspace": subID,
		"name":      "SubSpace Renamed",
		"view":      "coding",
	})
	if code != http.StatusOK || patchResp["ok"] != true {
		t.Fatalf("PATCH /api/things/workspaces = %d %v", code, patchResp)
	}
	infoMap := patchResp["info"].(map[string]any)
	if infoMap["name"] != "SubSpace Renamed" || infoMap["view"] != "coding" {
		t.Fatalf("unexpected updated workspace info: %v", infoMap)
	}

	// 3. Make a thing in Pi with default ticks omitted (without: {everyone: "all"}).
	code, mkResp := doJSON(http.MethodPost, "/api/things/workspaces/make-thing", map[string]any{
		"workspace": piID,
		"kind":      "test.note",
		"name":      "Runbook",
		"without":   map[string]string{"everyone": "all"},
	})
	if code != http.StatusCreated || mkResp["thing"] == nil {
		t.Fatalf("POST /api/things/workspaces/make-thing = %d %v", code, mkResp)
	}
	thingID := mkResp["thing"].(string)

	// 4. Linkable list from SubSpace includes Runbook from Pi.
	code, lnkList := doJSON(http.MethodGet, "/api/things/workspaces/linkable?workspace="+subID, nil)
	if code != http.StatusOK || lnkList["ok"] != true {
		t.Fatalf("GET /api/things/workspaces/linkable = %d %v", code, lnkList)
	}
	rows, _ := lnkList["rows"].([]any)
	found := false
	for _, raw := range rows {
		if m, ok := raw.(map[string]any); ok && m["thing"] == thingID {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected thing %s in linkable rows, got %v", thingID, rows)
	}

	// 5. Link Runbook into SubSpace, then remove from SubSpace, then test lastLink escalation on Pi.
	code, _ = doJSON(http.MethodPost, "/api/things/workspaces/link-thing", map[string]any{
		"workspace": subID,
		"thing":     thingID,
	})
	if code != http.StatusOK {
		t.Fatalf("POST /api/things/workspaces/link-thing = %d", code)
	}
	code, unlSub := doJSON(http.MethodPost, "/api/things/workspaces/unlink-thing", map[string]any{
		"workspace": subID,
		"thing":     thingID,
		"expect":    "remove",
	})
	if code != http.StatusOK || unlSub["outcome"] != "removed" {
		t.Fatalf("POST unlink-thing (remove) = %d %v", code, unlSub)
	}
	// Last link on Pi with expect="remove" returns 400 + messageKey="lastLink".
	code, unlLast := doJSON(http.MethodPost, "/api/things/workspaces/unlink-thing", map[string]any{
		"workspace": piID,
		"thing":     thingID,
		"expect":    "remove",
	})
	if code != http.StatusBadRequest || unlLast["messageKey"] != "lastLink" {
		t.Fatalf("lastLink refusal = %d %v, want 400 messageKey=lastLink", code, unlLast)
	}
	// Confirming delete succeeds.
	code, unlDel := doJSON(http.MethodPost, "/api/things/workspaces/unlink-thing", map[string]any{
		"workspace": piID,
		"thing":     thingID,
		"expect":    "delete",
	})
	if code != http.StatusOK || unlDel["outcome"] != "deleted" {
		t.Fatalf("POST unlink-thing (delete) = %d %v", code, unlDel)
	}

	// 6. Archive SubSpace via POST /api/things/workspaces/archive.
	code, archResp := doJSON(http.MethodPost, "/api/things/workspaces/archive", map[string]any{
		"parent":    piID,
		"workspace": subID,
		"archived":  true,
	})
	if code != http.StatusOK || archResp["ok"] != true {
		t.Fatalf("POST /api/things/workspaces/archive = %d %v", code, archResp)
	}

	// 7. Verify GET /api/things/who-may exposes @make:* and kind make columns for MakeCell popover.
	code, wmResp := doJSON(http.MethodGet, "/api/things/who-may?workspace="+piID+"&thing="+piID, nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/things/who-may = %d %v", code, wmResp)
	}
	cols, _ := wmResp["columns"].([]any)
	foundMakeAny := false
	for _, raw := range cols {
		if m, ok := raw.(map[string]any); ok && m["kind"] == "make" && m["tick"] == "@make:*" {
			foundMakeAny = true
			break
		}
	}
	if !foundMakeAny {
		t.Fatalf("expected @make:* column in /api/things/who-may, got %v", cols)
	}

	// 8. Verify GET /api/things/managed returns canHide/canManage/canAdd flags.
	code, mgResp := doJSON(http.MethodGet, "/api/things/managed?workspace="+piID, nil)
	if code != http.StatusOK || mgResp["canHide"] != true || mgResp["canManage"] != true {
		t.Fatalf("GET /api/things/managed = %d %v", code, mgResp)
	}
}

// TestThingsManagedNonOwnerRemoteAuthorization verifies /api/things/managed for a signed-in
// non-owner person from a non-loopback peer:
//   - (a) with no tick on a workspace: GET matches non-existent workspace (non-oracle 404),
//     both PATCH forms are refused and change nothing;
//   - (b) with hide tick only: hiding an inherited thing succeeds and showsThings succeeds (both
//     are gated on TickHide per workspace.ts:224), while non-hide caller is refused on both;
//   - (c) canHide / canManage / canAdd match the caller's actual workspace ticks.
func TestThingsManagedNonOwnerRemoteAuthorization(t *testing.T) {
	isolatedRoot := t.TempDir()
	workDir := t.TempDir()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	rt, err := runtime.Start(ctx, runtime.Options{
		Name:         "e2e-managed-nonowner",
		IsolatedRoot: isolatedRoot,
		CWD:          workDir,
		URL:          "http://127.0.0.1:18831",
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

	// Register a test thing kind and create an inherited thing on Pi + two child workspaces.
	itemKind, err := things.DefineThing("test.managed.item", things.ThingDeclaration{
		Version: 1,
		Makers:  things.MakersAnyone,
		Ticks: map[string]things.TickDeclaration{
			"read": {Label: &contracts.MessageData{Namespace: "test", Key: "read", Params: []any{}}},
		},
		DefaultTicks: things.DefaultTicks{
			Everyone: []string{"read"},
		},
	})
	if err != nil {
		t.Fatalf("DefineThing: %v", err)
	}
	world.RegisterKind(itemKind)
	inheritedThingID, err := world.MakeThing(ownerCaller, piID, "test.managed.item", "InheritedItem", nil, things.Without{}, false)
	if err != nil {
		t.Fatalf("MakeThing: %v", err)
	}
	wsPrivate, err := world.MakeWorkspace(ownerCaller, piID, things.WorkspaceKindPlain, "PrivateWS", nil, things.Without{})
	if err != nil {
		t.Fatalf("MakeWorkspace PrivateWS: %v", err)
	}
	// Disable inheriting people from Pi into wsPrivate so the non-owner has no presence or ticks there.
	if err := world.SetShowsPeople(ownerCaller, wsPrivate, false); err != nil {
		t.Fatalf("SetShowsPeople wsPrivate: %v", err)
	}
	wsHideOnly, err := world.MakeWorkspace(ownerCaller, piID, things.WorkspaceKindPlain, "HideOnlyWS", nil, things.Without{})
	if err != nil {
		t.Fatalf("MakeWorkspace HideOnlyWS: %v", err)
	}
	if err := world.SetShowsPeople(ownerCaller, wsHideOnly, false); err != nil {
		t.Fatalf("SetShowsPeople wsHideOnly: %v", err)
	}

	// Create and redeem a member invite on Pi so we get a signed-in non-owner Bearer token.
	doRemote := func(method, path, token string, body any) (int, map[string]any, string) {
		t.Helper()
		var r io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			r = bytes.NewReader(b)
		}
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, "http://10.0.0.5:8080"+path, r)
		req.RemoteAddr = "10.0.0.99:54321"
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		srv.Handler().ServeHTTP(rec, req)
		raw := rec.Body.String()
		var out map[string]any
		_ = json.Unmarshal([]byte(raw), &out)
		return rec.Code, out, raw
	}

	// Issue invite on loopback as owner.
	invRec := httptest.NewRecorder()
	invReqBody, _ := json.Marshal(map[string]any{
		"workspace": piID,
		"role":      "member",
		"uses":      "one",
		"note":      "for Alice",
		"expires":   24 * 60 * 60 * 1000,
	})
	invReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/api/things/invites", bytes.NewReader(invReqBody))
	invReq.RemoteAddr = "127.0.0.1:54321"
	invReq.Header.Set("Content-Type", "application/json")
	srv.Handler().ServeHTTP(invRec, invReq)
	if invRec.Code != http.StatusCreated {
		t.Fatalf("POST /api/things/invites = %d %s", invRec.Code, invRec.Body.String())
	}
	var invResp map[string]any
	_ = json.Unmarshal(invRec.Body.Bytes(), &invResp)
	rawLink := strings.TrimPrefix(invResp["url"].(string), signin.InvitePath+"#")

	// Redeem invite to obtain non-owner token + person ID.
	redCode, redResp, redRaw := doRemote(http.MethodPost, signin.InvitePath, "", map[string]any{"token": rawLink, "name": "Alice"})
	if redCode != http.StatusOK || redResp["token"] == nil {
		t.Fatalf("redeem invite = %d %s", redCode, redRaw)
	}
	aliceToken := redResp["token"].(string)
	// Locate Alice's person ID from Pi's people list.
	people, err := world.PeopleList(ownerCaller, piID)
	if err != nil {
		t.Fatalf("PeopleList: %v", err)
	}
	aliceID := ""
	for _, p := range people {
		if p.Party.Kind == "person" && p.Name == "Alice" {
			aliceID = p.Party.Person
			break
		}
	}
	if aliceID == "" {
		t.Fatalf("Alice not found in PeopleList")
	}

	// (a) No tick / not present on wsPrivate: GET matches non-existent workspace (identical 404 + body),
	// and both PATCH forms are refused and change nothing.
	codeMissing, _, rawMissing := doRemote(http.MethodGet, "/api/things/managed?workspace=does-not-exist", aliceToken, nil)
	codePriv, _, rawPriv := doRemote(http.MethodGet, "/api/things/managed?workspace="+wsPrivate, aliceToken, nil)
	if codeMissing != http.StatusNotFound || codePriv != http.StatusNotFound || rawPriv != rawMissing {
		t.Fatalf("non-oracle GET mismatch: missing=(%d %q) private=(%d %q)", codeMissing, rawMissing, codePriv, rawPriv)
	}
	codePatchShows, _, _ := doRemote(http.MethodPatch, "/api/things/managed", aliceToken, map[string]any{
		"workspace":   wsPrivate,
		"showsThings": false,
	})
	if codePatchShows != http.StatusForbidden {
		t.Fatalf("PATCH showsThings without tick = %d, want 403", codePatchShows)
	}
	codePatchHide, _, _ := doRemote(http.MethodPatch, "/api/things/managed", aliceToken, map[string]any{
		"workspace": wsPrivate,
		"thingId":   inheritedThingID,
		"shown":     false,
	})
	if codePatchHide != http.StatusForbidden {
		t.Fatalf("PATCH hide without tick = %d, want 403", codePatchHide)
	}
	// Verify wsPrivate showsThings is still true.
	if info, err := world.WorkspaceInfo(ownerCaller, wsPrivate); err != nil || !info.ShowsThings {
		t.Fatalf("wsPrivate showsThings mutated on refused PATCH: info=%+v err=%v", info, err)
	}

	// (b) Put Alice into wsHideOnly with TickHide only (no link, no manageTicks, no make).
	if err := world.PutIn(ownerCaller, wsHideOnly, things.PersonParty(aliceID), things.ManualSource()); err != nil {
		t.Fatalf("PutIn Alice wsHideOnly: %v", err)
	}
	// Withhold default Everyone ticks that could grant link/make/manageTicks if any, and grant only TickHide to Alice.
	givesTrue := true
	if err := world.SetTick(ownerCaller, things.TickInput{
		Workspace: wsHideOnly,
		Thing:     wsHideOnly,
		Party:     things.PersonParty(aliceID),
		Tick:      things.TickHide,
		Gives:     &givesTrue,
	}); err != nil {
		t.Fatalf("SetTick TickHide: %v", err)
	}
	// (c) Verify canHide=true, canManage=false, canAdd=false on wsHideOnly.
	codeGetHide, hideSnap, hideRaw := doRemote(http.MethodGet, "/api/things/managed?workspace="+wsHideOnly, aliceToken, nil)
	if codeGetHide != http.StatusOK {
		t.Fatalf("GET /api/things/managed wsHideOnly = %d %s", codeGetHide, hideRaw)
	}
	if hideSnap["canHide"] != true || hideSnap["canManage"] != false || hideSnap["canAdd"] != false {
		t.Fatalf("wsHideOnly flags = canHide:%v canManage:%v canAdd:%v, want true/false/false", hideSnap["canHide"], hideSnap["canManage"], hideSnap["canAdd"])
	}
	// Hiding inheritedThingID works with TickHide.
	codeHideOk, _, hideOkRaw := doRemote(http.MethodPatch, "/api/things/managed", aliceToken, map[string]any{
		"workspace": wsHideOnly,
		"thingId":   inheritedThingID,
		"shown":     false,
	})
	if codeHideOk != http.StatusOK {
		t.Fatalf("PATCH hide with TickHide = %d %s", codeHideOk, hideOkRaw)
	}
	// SetShowsThings also requires TickHide (workspace.ts:224) and succeeds for TickHide holder.
	codeShowsOk, showsResp, showsRaw := doRemote(http.MethodPatch, "/api/things/managed", aliceToken, map[string]any{
		"workspace":   wsHideOnly,
		"showsThings": false,
	})
	if codeShowsOk != http.StatusOK || showsResp["showsThings"] != false {
		t.Fatalf("PATCH showsThings with TickHide = %d %s", codeShowsOk, showsRaw)
	}

	// Withholding the kind's default ticks is independent of inheritance.
	// A private child must keep its non-owner maker, not every parent member.
	other, err := world.CreatePerson("Other member", things.ThingsPluginSource(), false)
	if err != nil {
		t.Fatal(err)
	}
	if err := world.PutIn(ownerCaller, wsHideOnly, things.PersonParty(other), things.ManualSource()); err != nil {
		t.Fatal(err)
	}
	makeBody := map[string]any{
		"parent": wsHideOnly, "kind": things.WorkspaceKindPlain, "name": "Private child",
		"private": true, "without": map[string]string{"everyone": "all", "agents": "all"},
	}
	if code, _, _ := doRemote(http.MethodPost, "/api/things/workspaces", aliceToken, makeBody); code != http.StatusForbidden {
		t.Fatalf("private creation without make permission = %d, want 403", code)
	}
	if err := world.SetTick(ownerCaller, things.TickInput{
		Workspace: wsHideOnly, Thing: wsHideOnly, Party: things.PersonParty(aliceID),
		Tick: things.MakeTick(things.WorkspaceKindPlain), Gives: &givesTrue,
	}); err != nil {
		t.Fatal(err)
	}
	for _, private := range []bool{true, false} {
		makeBody["private"] = private
		makeBody["name"] = "Child private=" + strconv.FormatBool(private)
		code, created, raw := doRemote(http.MethodPost, "/api/things/workspaces", aliceToken, makeBody)
		if code != http.StatusCreated {
			t.Fatalf("create private=%t: %d %s", private, code, raw)
		}
		child := created["workspace"].(string)
		code, snapshot, raw := doRemote(http.MethodGet, "/api/things/people?workspace="+child, aliceToken, nil)
		if code != http.StatusOK || snapshot["canManage"] != true || snapshot["showsPeople"] != !private {
			t.Fatalf("maker access after create private=%t: %d %s", private, code, raw)
		}
		if info, err := world.WorkspaceInfo(things.PersonCaller(other), child); (err == nil && info.Present) == private {
			t.Fatalf("other member access after create private=%t: info=%v err=%v", private, info, err)
		}
	}

	// Verify empty caller is refused directly on Runtime methods (no machine-owner fallback).
	if _, err := rt.ListManagedThings(things.Caller{}, piID); err == nil {
		t.Fatalf("ListManagedThings with empty caller succeeded, want error")
	}
	if err := rt.SetWorkspaceShowsThings(things.Caller{}, piID, false); err == nil {
		t.Fatalf("SetWorkspaceShowsThings with empty caller succeeded, want error")
	}
	if err := rt.SetThingHidden(things.Caller{}, wsHideOnly, inheritedThingID, true); err == nil {
		t.Fatalf("SetThingHidden with empty caller succeeded, want error")
	}
}

func TestThingsManagedPaginationAndWorkspacePageRoute(t *testing.T) {
	isolatedRoot := t.TempDir()
	workDir := t.TempDir()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	rt, err := runtime.Start(ctx, runtime.Options{
		Name:         "e2e-managed-page",
		IsolatedRoot: isolatedRoot,
		CWD:          workDir,
		URL:          "http://127.0.0.1:18831",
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

	itemKind, err := things.DefineThing("test.paged.item", things.ThingDeclaration{
		Version: 1,
		Makers:  things.MakersAnyone,
	})
	if err != nil {
		t.Fatalf("DefineThing: %v", err)
	}
	world.RegisterKind(itemKind)
	for _, name := range []string{"ItemOne", "ItemTwo", "ItemThree"} {
		if _, err := world.MakeThing(ownerCaller, piID, "test.paged.item", name, nil, things.Without{}, false); err != nil {
			t.Fatalf("MakeThing %s: %v", name, err)
		}
	}

	getJSON := func(path string) (int, map[string]any) {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080"+path, nil)
		req.RemoteAddr = "127.0.0.1:54321"
		srv.Handler().ServeHTTP(rec, req)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}

	codeFull, pFull := getJSON("/api/things/managed?workspace=" + piID)
	if codeFull != http.StatusOK {
		t.Fatalf("full managed status = %d", codeFull)
	}
	fullHere, _ := pFull["here"].([]any)
	if len(fullHere) < 3 {
		t.Fatalf("expected at least 3 here items, got %d", len(fullHere))
	}

	code1, p1 := getJSON("/api/things/managed?workspace=" + piID + "&limit=2&hereOffset=0")
	if code1 != http.StatusOK {
		t.Fatalf("page1 status = %d", code1)
	}
	here1, _ := p1["here"].([]any)
	if len(here1) != 2 || p1["hereMoreAfter"] != true || p1["hereNextOffset"] != float64(2) {
		t.Fatalf("unexpected page1 response: len=%d hereMoreAfter=%v hereNextOffset=%v", len(here1), p1["hereMoreAfter"], p1["hereNextOffset"])
	}

	lastOff := len(fullHere) - 1
	codeLast, pLast := getJSON("/api/things/managed?workspace=" + piID + "&limit=2&hereOffset=" + strconv.Itoa(lastOff))
	if codeLast != http.StatusOK {
		t.Fatalf("last page status = %d", codeLast)
	}
	hereLast, _ := pLast["here"].([]any)
	if len(hereLast) != 1 || pLast["hereMoreAfter"] != false {
		t.Fatalf("unexpected last page response: len=%d hereMoreAfter=%v", len(hereLast), pLast["hereMoreAfter"])
	}

	// Verify /w/... workspace PageView route serves strict-CSP SPA HTML on loopback.
	recW := httptest.NewRecorder()
	reqW := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/w/"+piID+"/view/things.what", nil)
	reqW.RemoteAddr = "127.0.0.1:54321"
	srv.Handler().ServeHTTP(recW, reqW)
	if recW.Code != http.StatusOK {
		t.Fatalf("GET /w/... status = %d, want 200", recW.Code)
	}
	csp := recW.Header().Get("Content-Security-Policy")
	if csp == "" || strings.Contains(csp, wasmEval) {
		t.Fatalf("unexpected CSP on /w/...: %q", csp)
	}
	if !strings.Contains(recW.Body.String(), "/_chord/web/base.") {
		t.Fatalf("expected SPA shell /_chord/web/base. bundle on /w/..., got body=%q", recW.Body.String())
	}
}
