package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/signin"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/transport"
	"github.com/gorilla/websocket"
)

func TestWhoMayPeopleGroupsInvitesAndSecurityGuards(t *testing.T) {
	isolatedRoot := t.TempDir()
	workDir := t.TempDir()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	rt, err := runtime.Start(ctx, runtime.Options{
		Name:         "e2e-whomay-people",
		IsolatedRoot: isolatedRoot,
		CWD:          workDir,
		URL:          "http://127.0.0.1:18821",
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
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	reqJSON := func(method, path string, body any, headers map[string]string) (int, map[string]any) {
		t.Helper()
		var r io.Reader
		if body != nil {
			b, err := json.Marshal(body)
			if err != nil {
				t.Fatalf("marshal %s: %v", path, err)
			}
			r = bytes.NewReader(b)
		}
		req, err := http.NewRequest(method, ts.URL+path, r)
		if err != nil {
			t.Fatalf("new req %s %s: %v", method, path, err)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer func() { _ = resp.Body.Close() }()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}

	world := rt.ThingsWorld()
	ownerID := world.MachineOwner()
	piID := world.Pi()

	// 1. Security guards on every new endpoint:
	//    - DNS rebinding Host rule (loopback peer with evil Host -> 403)
	//    - Cross-site Origin refusal -> 403
	//    - Remote unauthenticated refusal -> 401
	//    - Method refusal -> 405
	//    - Non-JSON Content-Type on mutation -> 415
	//    - Oversized body (> 64 KiB) -> 413
	newEndpoints := []struct {
		method string
		path   string
		badM   string
	}{
		{http.MethodGet, "/api/me/sign-ins", http.MethodPost},
		{http.MethodDelete, "/api/me/sign-ins/nonexistent", http.MethodPost},
		{http.MethodGet, "/api/things/who-may", http.MethodDelete},
		{http.MethodGet, "/api/things/people", http.MethodPut},
		{http.MethodGet, "/api/things/persons/" + ownerID, http.MethodDelete},
		{http.MethodPost, "/api/things/groups", http.MethodGet},
		{http.MethodPost, "/api/things/invites", http.MethodPut},
		{http.MethodGet, "/api/things/picker", http.MethodPost},
	}
	for _, ep := range newEndpoints {
		// Host rule: loopback peer with non-loopback Host -> 403.
		recHost := httptest.NewRecorder()
		hReq := httptest.NewRequest(ep.method, "http://evil.example:8080"+ep.path, nil)
		hReq.RemoteAddr = "127.0.0.1:54321"
		srv.Handler().ServeHTTP(recHost, hReq)
		if recHost.Code != http.StatusForbidden {
			t.Fatalf("Host guard %s %s = %d, want 403", ep.method, ep.path, recHost.Code)
		}
		// Cross-site Origin -> 403.
		recOrig := httptest.NewRecorder()
		oReq := httptest.NewRequest(ep.method, "http://127.0.0.1:8080"+ep.path, nil)
		oReq.RemoteAddr = "127.0.0.1:54321"
		oReq.Header.Set("Origin", "http://evil.example")
		srv.Handler().ServeHTTP(recOrig, oReq)
		if recOrig.Code != http.StatusForbidden {
			t.Fatalf("Origin guard %s %s = %d, want 403", ep.method, ep.path, recOrig.Code)
		}
		// Remote unauthenticated -> 401.
		recRem := httptest.NewRecorder()
		rReq := httptest.NewRequest(ep.method, "http://10.0.0.2:8080"+ep.path, nil)
		rReq.RemoteAddr = "10.0.0.99:54321"
		srv.Handler().ServeHTTP(recRem, rReq)
		if recRem.Code != http.StatusUnauthorized {
			t.Fatalf("Remote auth guard %s %s = %d, want 401", ep.method, ep.path, recRem.Code)
		}
		// Method check -> 405.
		code, _ := reqJSON(ep.badM, ep.path, nil, nil)
		if code != http.StatusMethodNotAllowed {
			t.Fatalf("Method check %s %s = %d, want 405", ep.badM, ep.path, code)
		}
	}

	// Content-Type check (415) and body cap (413) on mutations.
	for _, mut := range []struct {
		method string
		path   string
	}{
		{http.MethodPut, "/api/things/who-may"},
		{http.MethodPost, "/api/things/people"},
		{http.MethodPatch, "/api/things/persons/" + ownerID},
		{http.MethodPost, "/api/things/groups"},
		{http.MethodPost, "/api/things/invites"},
	} {
		// text/plain -> 415.
		ctReq, _ := http.NewRequest(mut.method, ts.URL+mut.path, strings.NewReader(`{"x":1}`))
		ctReq.Header.Set("Content-Type", "text/plain")
		ctResp, err := http.DefaultClient.Do(ctReq)
		if err != nil {
			t.Fatalf("CT %s %s: %v", mut.method, mut.path, err)
		}
		_ = ctResp.Body.Close()
		if ctResp.StatusCode != http.StatusUnsupportedMediaType {
			t.Fatalf("Content-Type %s %s = %d, want 415", mut.method, mut.path, ctResp.StatusCode)
		}
		// Oversized body (> 64 KiB) -> 413.
		big := `{"name":"` + strings.Repeat("x", 70*1024) + `"}`
		bigReq, _ := http.NewRequest(mut.method, ts.URL+mut.path, strings.NewReader(big))
		bigReq.Header.Set("Content-Type", "application/json")
		bigResp, err := http.DefaultClient.Do(bigReq)
		if err != nil {
			t.Fatalf("Body cap %s %s: %v", mut.method, mut.path, err)
		}
		_ = bigResp.Body.Close()
		if bigResp.StatusCode != http.StatusRequestEntityTooLarge {
			t.Fatalf("Body cap %s %s = %d, want 413", mut.method, mut.path, bigResp.StatusCode)
		}
	}

	// 2. WhoMay GET + PUT (SetTick) + existence/validation refusals.
	code, wm := reqJSON(http.MethodGet, "/api/things/who-may", nil, nil)
	if code != http.StatusOK || wm["canManage"] != true {
		t.Fatalf("GET /api/things/who-may = %d %v", code, wm)
	}
	code, wmBad := reqJSON(http.MethodPut, "/api/things/who-may", map[string]any{
		"workspace": piID,
		"thing":     piID,
		"party":     map[string]any{"kind": "everyone"},
		"tick":      "rename",
		"value":     "bogus",
	}, nil)
	if code != http.StatusBadRequest || wmBad["error"] == nil {
		t.Fatalf("invalid WhoMay value = %d %v, want 400", code, wmBad)
	}
	code, wmSet := reqJSON(http.MethodPut, "/api/things/who-may", map[string]any{
		"workspace": piID,
		"thing":     piID,
		"party":     map[string]any{"kind": "everyone"},
		"tick":      "rename",
		"value":     "given",
	}, nil)
	if code != http.StatusOK || wmSet["columns"] == nil {
		t.Fatalf("PUT /api/things/who-may = %d %v", code, wmSet)
	}

	// 3. People, Persons, Groups: create group, add/remove member, rename self, refuse missing target.
	code, ppl := reqJSON(http.MethodGet, "/api/things/people", nil, nil)
	if code != http.StatusOK || ppl["canManage"] != true {
		t.Fatalf("GET /api/things/people = %d %v", code, ppl)
	}
	code, grpRes := reqJSON(http.MethodPost, "/api/things/groups", map[string]any{"workspace": piID, "name": "Reviewers"}, nil)
	if code != http.StatusCreated {
		t.Fatalf("POST /api/things/groups = %d %v", code, grpRes)
	}
	grpObj, _ := grpRes["group"].(map[string]any)
	grpID, _ := grpObj["group"].(string)
	if grpID == "" {
		t.Fatalf("expected group id in %v", grpRes)
	}
	code, addMem := reqJSON(http.MethodPost, "/api/things/groups/"+grpID+"/members", map[string]any{"person": ownerID}, nil)
	if code != http.StatusOK {
		t.Fatalf("POST group member = %d %v", code, addMem)
	}
	code, gotPerson := reqJSON(http.MethodGet, "/api/things/persons/"+ownerID, nil, nil)
	if code != http.StatusOK || gotPerson["canRename"] != true {
		t.Fatalf("GET /api/things/persons/%s = %d %v", ownerID, code, gotPerson)
	}
	code, renPerson := reqJSON(http.MethodPatch, "/api/things/persons/"+ownerID, map[string]any{"name": "Owner Renamed"}, nil)
	if code != http.StatusOK || renPerson["person"].(map[string]any)["name"] != "Owner Renamed" {
		t.Fatalf("PATCH person rename = %d %v", code, renPerson)
	}
	code, missingPerson := reqJSON(http.MethodGet, "/api/things/persons/no-such-person", nil, nil)
	if code != http.StatusForbidden {
		t.Fatalf("GET missing person = %d %v, want 403", code, missingPerson)
	}
	code, remMem := reqJSON(http.MethodDelete, "/api/things/groups/"+grpID+"/members?person="+ownerID, nil, nil)
	if code != http.StatusOK {
		t.Fatalf("DELETE group member = %d %v", code, remMem)
	}

	// 4. Invites: create single-use invite, verify stored hashed (SHA-256) in SQLite,
	//    redeem as newcomer via POST /_p4/sign-in/invite/, verify second redemption refused (single-use),
	//    verify non-owner newcomer is refused owner/manage-people actions (creating invite, WhoMay PUT, renaming owner).
	code, badInv := reqJSON(http.MethodPost, "/api/things/invites", map[string]any{"role": "owner"}, nil)
	if code != http.StatusBadRequest {
		t.Fatalf("invalid invite role = %d %v, want 400", code, badInv)
	}
	code, invRes := reqJSON(http.MethodPost, "/api/things/invites", map[string]any{
		"workspace": piID,
		"role":      "member",
		"uses":      "one",
		"note":      "for Guest",
		"expires":   24 * 60 * 60 * 1000,
	}, nil)
	if code != http.StatusCreated {
		t.Fatalf("POST /api/things/invites = %d %v", code, invRes)
	}
	invURL, _ := invRes["url"].(string)
	if !strings.HasPrefix(invURL, signin.InvitePath+"#") || strings.Contains(invURL, "//#") {
		t.Fatalf("unexpected invite url: %q (want %q + #)", invURL, signin.InvitePath)
	}
	rawLink := strings.TrimPrefix(invURL, signin.InvitePath+"#")
	invID, rawSecret, hasDot := strings.Cut(rawLink, ".")
	if !hasDot || invID == "" || rawSecret == "" {
		t.Fatalf("malformed invite link %q", rawLink)
	}
	// Verify stored hash matches SHA-256(secret) and never stores plaintext secret.
	row, err := world.DB().Get(`SELECT "hash" FROM "p4.things.invites" WHERE "invite" = ?`, invID)
	if err != nil || row == nil {
		t.Fatalf("query invite row: err=%v row=%v", err, row)
	}
	wantHashBytes := sha256.Sum256([]byte(rawSecret))
	wantHash := hex.EncodeToString(wantHashBytes[:])
	gotHash, _ := row["hash"].(string)
	if gotHash != wantHash || gotHash == rawSecret {
		t.Fatalf("invite hash = %q, want sha256 %q (not plaintext)", gotHash, wantHash)
	}

	// Redeem single-use invite as newcomer via POST /_p4/sign-in/invite/.
	redeemBody, _ := json.Marshal(map[string]any{"token": rawLink, "name": "Newcomer"})
	rReq, _ := http.NewRequest(http.MethodPost, ts.URL+signin.InvitePath, bytes.NewReader(redeemBody))
	rReq.Header.Set("Content-Type", "application/json")
	rResp, err := http.DefaultClient.Do(rReq)
	if err != nil {
		t.Fatalf("POST invite redeem: %v", err)
	}
	var redeemAns struct {
		OK    bool   `json:"ok"`
		Token string `json:"token"`
	}
	_ = json.NewDecoder(rResp.Body).Decode(&redeemAns)
	_ = rResp.Body.Close()
	if rResp.StatusCode != http.StatusOK || redeemAns.Token == "" {
		t.Fatalf("invite redeem status=%d token=%q", rResp.StatusCode, redeemAns.Token)
	}

	// Second redemption of the same single-use token must be refused.
	rReq2, _ := http.NewRequest(http.MethodPost, ts.URL+signin.InvitePath, bytes.NewReader(redeemBody))
	rReq2.Header.Set("Content-Type", "application/json")
	rResp2, err := http.DefaultClient.Do(rReq2)
	if err != nil {
		t.Fatalf("POST second invite redeem: %v", err)
	}
	_ = rResp2.Body.Close()
	if rResp2.StatusCode == http.StatusOK {
		t.Fatalf("expected single-use invite second redemption to be refused, got 200")
	}

	// Non-owner newcomer (without managePeople/manageTicks) must be refused:
	// - creating another invite (403)
	// - mutating WhoMay ticks (403)
	// - renaming the owner (403)
	newcomerHeaders := map[string]string{"Authorization": "Bearer " + redeemAns.Token}
	code, _ = reqJSON(http.MethodPost, "/api/things/invites", map[string]any{"workspace": piID, "role": "member", "uses": "one"}, newcomerHeaders)
	if code != http.StatusForbidden {
		t.Fatalf("non-manager POST /api/things/invites = %d, want 403", code)
	}
	code, _ = reqJSON(http.MethodPut, "/api/things/who-may", map[string]any{
		"workspace": piID,
		"thing":     piID,
		"party":     map[string]any{"kind": "everyone"},
		"tick":      "rename",
		"value":     "withheld",
	}, newcomerHeaders)
	if code != http.StatusForbidden {
		t.Fatalf("non-manager PUT /api/things/who-may = %d, want 403", code)
	}
	code, _ = reqJSON(http.MethodPatch, "/api/things/persons/"+ownerID, map[string]any{"name": "Hijack"}, newcomerHeaders)
	if code != http.StatusForbidden {
		t.Fatalf("non-self PATCH /api/things/persons/<owner> = %d, want 403", code)
	}

	// Picker endpoint returns rows for owner and refuses non-manager.
	code, pick := reqJSON(http.MethodGet, "/api/things/picker?purpose=people", nil, nil)
	if code != http.StatusOK || pick["rows"] == nil {
		t.Fatalf("GET /api/things/picker = %d %v", code, pick)
	}
	code, _ = reqJSON(http.MethodGet, "/api/things/picker?purpose=people", nil, newcomerHeaders)
	if code != http.StatusForbidden {
		t.Fatalf("non-manager GET /api/things/picker = %d, want 403", code)
	}
}

func TestMySignInsListAndRevokeClosesTerminalsTicketsAndRuns(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("POSIX PTY/bash sign-in revocation test")
	}
	isolatedRoot := t.TempDir()
	workDir := t.TempDir()
	binDir := t.TempDir()

	// Fake pig harness that holds until killed.
	script := "#!/usr/bin/env bash\n" +
		"if [[ \"$*\" == *\"--version\"* ]]; then echo \"pig 0.1.0-fake\"; exit 0; fi\n" +
		"if [[ \"$*\" == *\"--list-models\"* ]]; then echo \"fake/model\"; exit 0; fi\n" +
		"echo '{\"type\":\"text_delta\",\"delta\":\"START\"}'\n" +
		"sleep 30\n"
	if err := os.WriteFile(filepath.Join(binDir, "pig"), []byte(script), 0o755); err != nil {
		t.Fatalf("write fake pig: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	rt, err := runtime.Start(ctx, runtime.Options{
		Name:         "e2e-my-sign-ins-revoke",
		IsolatedRoot: isolatedRoot,
		CWD:          workDir,
		URL:          "http://127.0.0.1:18822",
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
		Host:                "127.0.0.1",
		Port:                0,
		AllowRemote:         true,
		AllowRemoteTerminal: true,
		CWD:                 workDir,
		IsolatedRoot:        isolatedRoot,
		BinDirs:             []string{binDir},
		Runtime:             rt,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	// Wrap with remote peer address so remote auth + SignInId binding are exercised.
	remoteTS := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.RemoteAddr = "10.9.8.7:54321"
		srv.Handler().ServeHTTP(w, r)
	}))
	defer remoteTS.Close()
	remoteHost := strings.TrimPrefix(remoteTS.URL, "http://")

	redeemOwner := func() string {
		t.Helper()
		fullLink, err := rt.SignInOwnerLink().Renew(remoteTS.URL)
		if err != nil {
			t.Fatalf("OwnerLink.Renew: %v", err)
		}
		_, rawTok, _ := strings.Cut(fullLink, "#")
		body, _ := json.Marshal(map[string]string{"token": rawTok})
		req, _ := http.NewRequest(http.MethodPost, remoteTS.URL+signin.OwnerPath, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://"+remoteHost)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("redeem owner: %v", err)
		}
		var ans struct {
			Token string `json:"token"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&ans)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK || ans.Token == "" {
			t.Fatalf("redeem owner status=%d token=%q", resp.StatusCode, ans.Token)
		}
		return ans.Token
	}

	// Issue two separate sign-ins for the same owner: tokenA (the browser managing /me) and tokenB (target to revoke).
	tokenA := redeemOwner()
	tokenB := redeemOwner()
	signInB := string(signin.SignInOf(tokenB))
	if signInB == "" {
		t.Fatalf("expected non-empty signInId for tokenB")
	}

	// 1. GET /api/me/sign-ins as tokenA lists both sign-ins and identifies ownSignIn == tokenA's id.
	listReq, _ := http.NewRequest(http.MethodGet, remoteTS.URL+"/api/me/sign-ins", nil)
	listReq.Header.Set("Authorization", "Bearer "+tokenA)
	listResp, err := http.DefaultClient.Do(listReq)
	if err != nil {
		t.Fatalf("GET /api/me/sign-ins: %v", err)
	}
	var page struct {
		OwnSignIn string `json:"ownSignIn"`
		Rows      []struct {
			ID string `json:"id"`
		} `json:"rows"`
	}
	_ = json.NewDecoder(listResp.Body).Decode(&page)
	_ = listResp.Body.Close()
	if listResp.StatusCode != http.StatusOK || page.OwnSignIn != string(signin.SignInOf(tokenA)) || len(page.Rows) < 2 {
		t.Fatalf("GET /api/me/sign-ins = %d own=%q rows=%d", listResp.StatusCode, page.OwnSignIn, len(page.Rows))
	}

	// 2. Under tokenB: open a terminal WS, mint a second terminal ticket, and start an in-progress run.
	openTerm := func(tok string) string {
		req, _ := http.NewRequest(http.MethodPost, remoteTS.URL+"/api/terminals", strings.NewReader(`{"cols":80,"rows":24}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://"+remoteHost)
		req.Header.Set("Authorization", "Bearer "+tok)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("POST /api/terminals: %v", err)
		}
		var out struct {
			WSURL string `json:"wsUrl"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&out)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusCreated || out.WSURL == "" {
			t.Fatalf("POST /api/terminals = %d", resp.StatusCode)
		}
		return out.WSURL
	}
	wsPath1 := openTerm(tokenB)
	wsPath2 := openTerm(tokenB)
	wsHeaders := http.Header{"Origin": []string{"http://" + remoteHost}}
	conn1, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(remoteTS.URL, "http")+wsPath1, wsHeaders)
	if err != nil {
		t.Fatalf("dial term1 WS: %v", err)
	}
	defer func() { _ = conn1.Close() }()

	runStarted := make(chan struct{}, 1)
	runDone := make(chan error, 1)
	go func() {
		req, _ := http.NewRequest(http.MethodPost, remoteTS.URL+"/api/chat/stream", strings.NewReader(`{"harness":"pig","prompt":"hold"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://"+remoteHost)
		req.Header.Set("Authorization", "Bearer "+tokenB)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			runDone <- err
			return
		}
		defer func() { _ = resp.Body.Close() }()
		buf := make([]byte, 4096)
		signaled := false
		for {
			n, rerr := resp.Body.Read(buf)
			if n > 0 && !signaled && strings.Contains(string(buf[:n]), "START") {
				signaled = true
				runStarted <- struct{}{}
			}
			if rerr != nil {
				break
			}
		}
		runDone <- nil
	}()
	select {
	case <-runStarted:
	case err := <-runDone:
		t.Fatalf("tokenB run exited early: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for tokenB run START")
	}

	// 3. Revoke tokenB from tokenA via DELETE /api/me/sign-ins/<signInB>.
	delReq, _ := http.NewRequest(http.MethodDelete, remoteTS.URL+"/api/me/sign-ins/"+signInB, nil)
	delReq.Header.Set("Origin", "http://"+remoteHost)
	delReq.Header.Set("Authorization", "Bearer "+tokenA)
	delResp, err := http.DefaultClient.Do(delReq)
	if err != nil {
		t.Fatalf("DELETE /api/me/sign-ins/%s: %v", signInB, err)
	}
	var delAns struct {
		Revoked bool `json:"revoked"`
	}
	_ = json.NewDecoder(delResp.Body).Decode(&delAns)
	_ = delResp.Body.Close()
	if delResp.StatusCode != http.StatusOK || !delAns.Revoked {
		t.Fatalf("DELETE /api/me/sign-ins/%s = %d revoked=%v", signInB, delResp.StatusCode, delAns.Revoked)
	}

	// 4. Verify tokenB's terminal WS closed, ticket invalidated, and run cancelled, while tokenA still works.
	_ = conn1.SetReadDeadline(time.Now().Add(2 * time.Second))
	var readErr error
	for {
		_, _, readErr = conn1.ReadMessage()
		if readErr != nil {
			break
		}
	}
	if readErr == nil {
		t.Fatalf("expected tokenB terminal WS to close on revoke")
	}
	if c2, r2, derr := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(remoteTS.URL, "http")+wsPath2, wsHeaders); derr == nil {
		_ = c2.Close()
		t.Fatalf("expected tokenB pre-minted ticket to be refused after revoke")
	} else if r2 != nil && r2.StatusCode != http.StatusUnauthorized {
		t.Fatalf("tokenB ticket status = %d, want 401", r2.StatusCode)
	}
	// Allow headroom past harness's 4s SIGTERM->SIGKILL grace under -race load (script sleeps 30s).
	select {
	case <-runDone:
	case <-time.After(10 * time.Second):
		t.Fatalf("tokenB agent run did not cancel after DELETE /api/me/sign-ins/<id>")
	}
	// tokenA must still be valid.
	probeA, _ := http.NewRequest(http.MethodGet, remoteTS.URL+"/api/me/sign-ins", nil)
	probeA.Header.Set("Authorization", "Bearer "+tokenA)
	probeResp, err := http.DefaultClient.Do(probeA)
	if err != nil {
		t.Fatalf("probe tokenA: %v", err)
	}
	_ = probeResp.Body.Close()
	if probeResp.StatusCode != http.StatusOK {
		t.Fatalf("expected tokenA to remain valid after revoking tokenB, got %d", probeResp.StatusCode)
	}
	// tokenB must now be rejected (401).
	probeB, _ := http.NewRequest(http.MethodGet, remoteTS.URL+"/api/me/sign-ins", nil)
	probeB.Header.Set("Authorization", "Bearer "+tokenB)
	probeBResp, err := http.DefaultClient.Do(probeB)
	if err != nil {
		t.Fatalf("probe tokenB: %v", err)
	}
	_ = probeBResp.Body.Close()
	if probeBResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected revoked tokenB to get 401, got %d", probeBResp.StatusCode)
	}
}

func TestGuestDefaultDenyEveryRegisteredRouteAndEndToEndRefusals(t *testing.T) {
	isolatedRoot := t.TempDir()
	workDir := t.TempDir()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	rt, err := runtime.Start(ctx, runtime.Options{
		Name:         "e2e-guest-default-deny",
		IsolatedRoot: isolatedRoot,
		CWD:          workDir,
		URL:          "http://127.0.0.1:18825",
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
		Host:                "127.0.0.1",
		Port:                0,
		AllowRemote:         true,
		AllowRemoteTerminal: true,
		CWD:                 workDir,
		IsolatedRoot:        isolatedRoot,
		Runtime:             rt,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	remoteTS := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.RemoteAddr = "10.9.8.7:54321"
		srv.Handler().ServeHTTP(w, r)
	}))
	defer remoteTS.Close()
	remoteHost := strings.TrimPrefix(remoteTS.URL, "http://")

	loopTS := httptest.NewServer(srv.Handler())
	defer loopTS.Close()
	piID := rt.ThingsWorld().Pi()

	createInvite := func(role, uses, note string) (string, string) {
		t.Helper()
		b, _ := json.Marshal(map[string]any{"workspace": piID, "role": role, "uses": uses, "note": note})
		req, _ := http.NewRequest(http.MethodPost, loopTS.URL+"/api/things/invites", bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("create invite: %v", err)
		}
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("create invite = %d %v", resp.StatusCode, out)
		}
		u, _ := out["url"].(string)
		if !strings.HasPrefix(u, signin.InvitePath+"#") || strings.Contains(u, "//#") {
			t.Fatalf("bad invite URL %q", u)
		}
		link := strings.TrimPrefix(u, signin.InvitePath+"#")
		id, _, _ := strings.Cut(link, ".")
		return id, link
	}

	redeemGuest := func(link, name string) string {
		t.Helper()
		b, _ := json.Marshal(map[string]any{"token": link, "name": name})
		req, _ := http.NewRequest(http.MethodPost, remoteTS.URL+signin.InvitePath, bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://"+remoteHost)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("redeem guest: %v", err)
		}
		var ans struct {
			Token string `json:"token"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&ans)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK || ans.Token == "" {
			t.Fatalf("redeem guest = %d token=%q", resp.StatusCode, ans.Token)
		}
		return ans.Token
	}

	_, link1 := createInvite("guest", "one", "Guest One")
	_, link2 := createInvite("guest", "one", "Guest Two")
	guestToken := redeemGuest(link1, "Guest One")
	_ = redeemGuest(link2, "Guest Two")

	// 1. Walk EVERY route registered in registerRoutes() with guestToken and assert:
	//    - AudienceOwner routes return 403 for GET and mutating methods.
	//    - For EVERY registered route (all audiences), encoded-slash (%2f/%2F), encoded-dot (%2e/%2E),
	//      double-encoded (%252f), and sibling-prefix variants return 403 or 404 (never 2xx).
	routes := srv.RegisteredRoutes()
	if len(routes) < 40 {
		t.Fatalf("expected full registered route list, got %d", len(routes))
	}
	for _, rr := range routes {
		pattern := rr.Pattern
		testPath := pattern
		if strings.HasSuffix(testPath, "/") && testPath != "/" {
			testPath = testPath + "probe"
		}
		if rr.Audience == AudienceOwner {
			for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
				var body io.Reader
				if method != http.MethodGet && method != http.MethodDelete {
					body = strings.NewReader(`{}`)
				}
				req := httptest.NewRequest(method, "http://"+remoteHost+testPath, body)
				req.RemoteAddr = "10.9.8.7:54321"
				req.Header.Set("Authorization", "Bearer "+guestToken)
				req.Header.Set("Origin", "http://"+remoteHost)
				if body != nil {
					req.Header.Set("Content-Type", "application/json")
				}
				if testPath == "/chord" {
					req.Header.Set("Upgrade", "websocket")
				}
				rec := httptest.NewRecorder()
				srv.Handler().ServeHTTP(rec, req)
				if rec.Code != http.StatusForbidden {
					t.Fatalf("non-owner %s %s (pattern %q) = %d, want 403 (body=%s)", method, testPath, pattern, rec.Code, rec.Body.String())
				}
			}
		}
		// Encoded-slash, encoded-dot, double-encoded, and sibling-prefix probes on every route.
		baseTrim := strings.TrimSuffix(pattern, "/")
		if baseTrim == "" {
			baseTrim = "/probe"
		}
		variants := []string{
			baseTrim + "%2Fx",
			baseTrim + "/%2e%2e/pair",
			baseTrim + "/%252f/x",
			baseTrim + "-sibling",
		}
		for _, rawPath := range variants {
			for _, method := range []string{http.MethodGet, http.MethodPost} {
				var body io.Reader
				if method == http.MethodPost {
					body = strings.NewReader(`{}`)
				}
				req := httptest.NewRequest(method, "http://"+remoteHost+rawPath, body)
				req.RemoteAddr = "10.9.8.7:54321"
				req.Header.Set("Authorization", "Bearer "+guestToken)
				req.Header.Set("Origin", "http://"+remoteHost)
				if body != nil {
					req.Header.Set("Content-Type", "application/json")
				}
				rec := httptest.NewRecorder()
				srv.Handler().ServeHTTP(rec, req)
				if rec.Code >= 200 && rec.Code < 300 {
					t.Fatalf("encoded/sibling variant %s %s (pattern %q) returned %d (never 2xx)", method, rawPath, pattern, rec.Code)
				}
				if rawPath != baseTrim+"-sibling" && rawPath != baseTrim+"/%252f/x" && rec.Code != http.StatusForbidden && rec.Code != http.StatusNotFound {
					t.Fatalf("encoded variant %s %s = %d, want 403 or 404", method, rawPath, rec.Code)
				}
			}
		}
	}

	// Named bypass regression cases from security review.
	for _, nc := range []struct {
		name   string
		method string
		raw    string
	}{
		{"encoded persons slash", http.MethodGet, "/api/things/persons%2Fx"},
		{"encoded groups slash", http.MethodPost, "/api/things/groups%2Fx"},
		{"encoded chord web traversal", http.MethodPost, "/_chord/web/%2e%2e/pair"},
	} {
		var body io.Reader
		if nc.method == http.MethodPost {
			body = strings.NewReader(`{"name":"bypass"}`)
		}
		req := httptest.NewRequest(nc.method, "http://"+remoteHost+nc.raw, body)
		req.RemoteAddr = "10.9.8.7:54321"
		req.Header.Set("Authorization", "Bearer "+guestToken)
		req.Header.Set("Origin", "http://"+remoteHost)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden && rec.Code != http.StatusNotFound {
			t.Fatalf("named bypass %s (%s %s) = %d, want 403/404", nc.name, nc.method, nc.raw, rec.Code)
		}
	}

	// 1b. GET /api/things/locate runs as the request's caller (not machine owner):
	//     guest gets identical non-oracle {"kind":"denied"} for an existing owner-only thing and a missing thing.
	{
		projBody, _ := json.Marshal(map[string]any{"name": "SecretProj", "folder": workDir})
		pReq, _ := http.NewRequest(http.MethodPost, loopTS.URL+"/api/coding/projects", bytes.NewReader(projBody))
		pReq.Header.Set("Content-Type", "application/json")
		pResp, err := http.DefaultClient.Do(pReq)
		if err != nil {
			t.Fatalf("create secret project: %v", err)
		}
		var pOut struct {
			Project struct {
				ID string `json:"id"`
			} `json:"project"`
		}
		_ = json.NewDecoder(pResp.Body).Decode(&pOut)
		_ = pResp.Body.Close()
		secretProjID := pOut.Project.ID
		if secretProjID == "" {
			t.Fatalf("expected secret project id")
		}
		// Hide people from above on SecretProj so the Pi guest is not present there.
		hideBody, _ := json.Marshal(map[string]any{"workspace": secretProjID, "showsPeople": false})
		hReq, _ := http.NewRequest(http.MethodPatch, loopTS.URL+"/api/things/people", bytes.NewReader(hideBody))
		hReq.Header.Set("Content-Type", "application/json")
		hResp, err := http.DefaultClient.Do(hReq)
		if err != nil || hResp.StatusCode != http.StatusOK {
			t.Fatalf("hide people on secret project: err=%v status=%v", err, hResp)
		}
		_ = hResp.Body.Close()
		locAs := func(tok, qs string) map[string]any {
			req, _ := http.NewRequest(http.MethodGet, remoteTS.URL+"/api/things/locate?"+qs, nil)
			req.Header.Set("Authorization", "Bearer "+tok)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("locate %s: %v", qs, err)
			}
			var out map[string]any
			_ = json.NewDecoder(resp.Body).Decode(&out)
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("locate %s status = %d", qs, resp.StatusCode)
			}
			return out
		}
		locSecret := locAs(guestToken, "workspace="+secretProjID)
		locMissing := locAs(guestToken, "workspace=does-not-exist-xyz")
		if locSecret["kind"] != "denied" || locMissing["kind"] != "denied" {
			t.Fatalf("expected non-oracle denied for guest locate: secret=%v missing=%v", locSecret, locMissing)
		}
		if len(locSecret) != len(locMissing) {
			t.Fatalf("guest locate oracle leak: secret=%v missing=%v", locSecret, locMissing)
		}
	}

	// 2. End-to-end guest refusals: start a run, read a file, export a backup, apply plugins, open a terminal.
	doGuest := func(method, path string, body any) int {
		t.Helper()
		var r io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			r = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, remoteTS.URL+path, r)
		req.Header.Set("Authorization", "Bearer "+guestToken)
		req.Header.Set("Origin", "http://"+remoteHost)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("guest %s %s: %v", method, path, err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	for _, tc := range []struct {
		name   string
		method string
		path   string
		body   any
	}{
		{"start run", http.MethodPost, "/api/chat/stream", map[string]any{"prompt": "hi"}},
		{"read file", http.MethodGet, "/api/workspace/file?path=README.md", nil},
		{"export backup", http.MethodGet, "/api/backup/export", nil},
		{"apply plugins", http.MethodPost, "/api/plugins/apply", map[string]any{}},
		{"open terminal", http.MethodPost, "/api/terminals", map[string]any{"cols": 80, "rows": 24}},
	} {
		if got := doGuest(tc.method, tc.path, tc.body); got != http.StatusForbidden {
			t.Fatalf("guest %s (%s %s) = %d, want 403", tc.name, tc.method, tc.path, got)
		}
	}

	// 3. Guest visibility isolation: Guest One fetches /api/things/persons/<self>,
	//    finds Guests group ID, fetches /api/things/groups/<id>, and must NOT see Guest Two.
	meReq, _ := http.NewRequest(http.MethodGet, remoteTS.URL+"/api/me/sign-ins", nil)
	meReq.Header.Set("Authorization", "Bearer "+guestToken)
	meResp, err := http.DefaultClient.Do(meReq)
	if err != nil {
		t.Fatalf("guest GET /api/me/sign-ins: %v", err)
	}
	var mePage struct {
		Me struct {
			Person string `json:"person"`
		} `json:"me"`
	}
	_ = json.NewDecoder(meResp.Body).Decode(&mePage)
	_ = meResp.Body.Close()
	guest1ID := mePage.Me.Person
	if guest1ID == "" {
		t.Fatalf("expected guest1 person id")
	}
	pReq, _ := http.NewRequest(http.MethodGet, remoteTS.URL+"/api/things/persons/"+guest1ID, nil)
	pReq.Header.Set("Authorization", "Bearer "+guestToken)
	pResp, err := http.DefaultClient.Do(pReq)
	if err != nil {
		t.Fatalf("guest GET person: %v", err)
	}
	var pOut struct {
		Groups []struct {
			Group string `json:"group"`
		} `json:"groups"`
	}
	_ = json.NewDecoder(pResp.Body).Decode(&pOut)
	_ = pResp.Body.Close()
	if len(pOut.Groups) == 0 {
		t.Fatalf("expected guest1 to belong to Guests group")
	}
	guestsGroupID := pOut.Groups[0].Group
	gReq, _ := http.NewRequest(http.MethodGet, remoteTS.URL+"/api/things/groups/"+guestsGroupID, nil)
	gReq.Header.Set("Authorization", "Bearer "+guestToken)
	gResp, err := http.DefaultClient.Do(gReq)
	if err != nil {
		t.Fatalf("guest GET Guests group: %v", err)
	}
	var gOut struct {
		Group struct {
			Members []struct {
				Person string `json:"person"`
				Name   string `json:"name"`
			} `json:"members"`
		} `json:"group"`
	}
	_ = json.NewDecoder(gResp.Body).Decode(&gOut)
	_ = gResp.Body.Close()
	for _, m := range gOut.Group.Members {
		if m.Name == "Guest Two" || (m.Person != guest1ID && !rt.ThingsWorld().IsOwner(m.Person)) {
			t.Fatalf("guest1 saw another guest in Guests group: %+v", m)
		}
	}

	// 4. Invite list & revoke (managePeople gated): owner lists & revokes an outstanding invite;
	//    guest is refused GET/DELETE; revoked invite cannot be redeemed.
	invID, revLink := createInvite("member", "several", "Revocable")
	if got := doGuest(http.MethodGet, "/api/things/invites?workspace="+piID, nil); got != http.StatusForbidden {
		t.Fatalf("guest GET /api/things/invites = %d, want 403", got)
	}
	if got := doGuest(http.MethodDelete, "/api/things/invites/"+invID, nil); got != http.StatusForbidden {
		t.Fatalf("guest DELETE /api/things/invites/%s = %d, want 403", invID, got)
	}
	listResp, err := http.Get(loopTS.URL + "/api/things/invites?workspace=" + piID)
	if err != nil {
		t.Fatalf("owner GET /api/things/invites: %v", err)
	}
	var listOut struct {
		Invites []struct {
			Invite string `json:"invite"`
		} `json:"invites"`
	}
	_ = json.NewDecoder(listResp.Body).Decode(&listOut)
	_ = listResp.Body.Close()
	foundInv := false
	for _, row := range listOut.Invites {
		if row.Invite == invID {
			foundInv = true
		}
	}
	if !foundInv {
		t.Fatalf("expected invite %s in GET /api/things/invites, got %+v", invID, listOut.Invites)
	}
	delReq, _ := http.NewRequest(http.MethodDelete, loopTS.URL+"/api/things/invites/"+invID, nil)
	delResp, err := http.DefaultClient.Do(delReq)
	if err != nil {
		t.Fatalf("owner DELETE /api/things/invites/%s: %v", invID, err)
	}
	_ = delResp.Body.Close()
	if delResp.StatusCode != http.StatusOK {
		t.Fatalf("owner DELETE invite = %d, want 200", delResp.StatusCode)
	}
	rb, _ := json.Marshal(map[string]any{"token": revLink, "name": "Latecomer"})
	rr, _ := http.NewRequest(http.MethodPost, remoteTS.URL+signin.InvitePath, bytes.NewReader(rb))
	rr.Header.Set("Content-Type", "application/json")
	rr.Header.Set("Origin", "http://"+remoteHost)
	rresp, err := http.DefaultClient.Do(rr)
	if err != nil {
		t.Fatalf("redeem revoked invite: %v", err)
	}
	_ = rresp.Body.Close()
	if rresp.StatusCode == http.StatusOK {
		t.Fatalf("expected revoked invite redemption to fail, got 200")
	}

	// 5. Taking a member out of their last workspace revokes all their sign-ins immediately.
	_, memLink := createInvite("member", "one", "Temp Member")
	memToken := redeemGuest(memLink, "Temp Member")
	mMeReq, _ := http.NewRequest(http.MethodGet, remoteTS.URL+"/api/me/sign-ins", nil)
	mMeReq.Header.Set("Authorization", "Bearer "+memToken)
	mMeResp, _ := http.DefaultClient.Do(mMeReq)
	var mMe struct {
		Me struct {
			Person string `json:"person"`
		} `json:"me"`
	}
	_ = json.NewDecoder(mMeResp.Body).Decode(&mMe)
	_ = mMeResp.Body.Close()
	memPersonID := mMe.Me.Person
	if memPersonID == "" {
		t.Fatalf("expected member person id")
	}
	toBody, _ := json.Marshal(map[string]any{
		"workspace": piID,
		"action":    "takeOut",
		"party":     map[string]any{"kind": "person", "person": memPersonID},
	})
	toReq, _ := http.NewRequest(http.MethodPost, loopTS.URL+"/api/things/people", bytes.NewReader(toBody))
	toReq.Header.Set("Content-Type", "application/json")
	toResp, err := http.DefaultClient.Do(toReq)
	if err != nil {
		t.Fatalf("takeOut member: %v", err)
	}
	_ = toResp.Body.Close()
	if toResp.StatusCode != http.StatusOK {
		t.Fatalf("takeOut member = %d, want 200", toResp.StatusCode)
	}
	afterReq, _ := http.NewRequest(http.MethodGet, remoteTS.URL+"/api/me/sign-ins", nil)
	afterReq.Header.Set("Authorization", "Bearer "+memToken)
	afterResp, err := http.DefaultClient.Do(afterReq)
	if err != nil {
		t.Fatalf("probe member after takeOut: %v", err)
	}
	_ = afterResp.Body.Close()
	if afterResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected member sign-in revoked (401) after takeOut from last workspace, got %d", afterResp.StatusCode)
	}

	// 6. Rate limiting on POST /_p4/sign-in/invite/ -> 429 after exceeding window attempts.
	got429 := false
	for i := range 35 {
		badB, _ := json.Marshal(map[string]any{"token": "bad.tok", "name": "Brute"})
		req, _ := http.NewRequest(http.MethodPost, remoteTS.URL+signin.InvitePath, bytes.NewReader(badB))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://"+remoteHost)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("invite rate limit probe %d: %v", i, err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusTooManyRequests {
			got429 = true
			break
		}
	}
	if !got429 {
		t.Fatalf("expected 429 Too Many Requests on repeated POST %s", signin.InvitePath)
	}
}

func TestGuestRemovalByGroupTakeOutAndMemberDeleteRevokesSignInsAndOrdinaryGroupIsolation(t *testing.T) {
	isolatedRoot := t.TempDir()
	workDir := t.TempDir()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	rt, err := runtime.Start(ctx, runtime.Options{
		Name:         "e2e-guest-revoke-group",
		IsolatedRoot: isolatedRoot,
		CWD:          workDir,
		URL:          "http://127.0.0.1:18826",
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
		Host:                "127.0.0.1",
		Port:                0,
		AllowRemote:         true,
		AllowRemoteTerminal: true,
		CWD:                 workDir,
		IsolatedRoot:        isolatedRoot,
		Runtime:             rt,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	remoteTS := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.RemoteAddr = "10.9.8.7:54321"
		srv.Handler().ServeHTTP(w, r)
	}))
	defer remoteTS.Close()
	remoteHost := strings.TrimPrefix(remoteTS.URL, "http://")
	loopTS := httptest.NewServer(srv.Handler())
	defer loopTS.Close()
	piID := rt.ThingsWorld().Pi()

	// Create an ordinary (non-outside) group and two guests in Pi.
	mkGroup := func(name string) string {
		b, _ := json.Marshal(map[string]any{"workspace": piID, "name": name})
		req, _ := http.NewRequest(http.MethodPost, loopTS.URL+"/api/things/groups", bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("make group: %v", err)
		}
		var out struct {
			Group struct {
				Group string `json:"group"`
			} `json:"group"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&out)
		_ = resp.Body.Close()
		return out.Group.Group
	}
	ordGroupID := mkGroup("OrdinaryTeam")

	makeAndRedeemGuest := func(name string) (string, string, string) {
		b, _ := json.Marshal(map[string]any{"workspace": piID, "role": "guest", "uses": "one", "note": name})
		req, _ := http.NewRequest(http.MethodPost, loopTS.URL+"/api/things/invites", bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("create invite: %v", err)
		}
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		_ = resp.Body.Close()
		link := strings.TrimPrefix(out["url"].(string), signin.InvitePath+"#")
		rb, _ := json.Marshal(map[string]any{"token": link, "name": name})
		rReq, _ := http.NewRequest(http.MethodPost, remoteTS.URL+signin.InvitePath, bytes.NewReader(rb))
		rReq.Header.Set("Content-Type", "application/json")
		rReq.Header.Set("Origin", "http://"+remoteHost)
		rResp, err := http.DefaultClient.Do(rReq)
		if err != nil {
			t.Fatalf("redeem: %v", err)
		}
		var ans struct {
			Token string `json:"token"`
		}
		_ = json.NewDecoder(rResp.Body).Decode(&ans)
		_ = rResp.Body.Close()
		meReq, _ := http.NewRequest(http.MethodGet, remoteTS.URL+"/api/me/sign-ins", nil)
		meReq.Header.Set("Authorization", "Bearer "+ans.Token)
		meResp, _ := http.DefaultClient.Do(meReq)
		var me struct {
			Me struct {
				Person string `json:"person"`
			} `json:"me"`
		}
		_ = json.NewDecoder(meResp.Body).Decode(&me)
		_ = meResp.Body.Close()
		pReq, _ := http.NewRequest(http.MethodGet, remoteTS.URL+"/api/things/persons/"+me.Me.Person, nil)
		pReq.Header.Set("Authorization", "Bearer "+ans.Token)
		pResp, _ := http.DefaultClient.Do(pReq)
		var po struct {
			Groups []struct {
				Group string `json:"group"`
			} `json:"groups"`
		}
		_ = json.NewDecoder(pResp.Body).Decode(&po)
		_ = pResp.Body.Close()
		return ans.Token, me.Me.Person, po.Groups[0].Group
	}

	g1Tok, g1ID, guestsGroupID := makeAndRedeemGuest("GuestAlpha")
	g2Tok, g2ID, _ := makeAndRedeemGuest("GuestBeta")

	// Place both guests in the ordinary group too; verify g1 STILL cannot see g2 in GroupDetails (access-rules.ts:340-374).
	for _, pid := range []string{g1ID, g2ID} {
		mb, _ := json.Marshal(map[string]any{"person": pid})
		mReq, _ := http.NewRequest(http.MethodPost, loopTS.URL+"/api/things/groups/"+ordGroupID+"/members", bytes.NewReader(mb))
		mReq.Header.Set("Content-Type", "application/json")
		mResp, err := http.DefaultClient.Do(mReq)
		if err != nil || mResp.StatusCode != http.StatusOK {
			t.Fatalf("add %s to ordinary group: err=%v status=%v", pid, err, mResp)
		}
		_ = mResp.Body.Close()
	}
	toOrdB, _ := json.Marshal(map[string]any{"workspace": piID, "action": "takeOut", "party": map[string]any{"kind": "group", "group": ordGroupID}})
	toOrdReq, _ := http.NewRequest(http.MethodPost, loopTS.URL+"/api/things/people", bytes.NewReader(toOrdB))
	toOrdReq.Header.Set("Content-Type", "application/json")
	toOrdResp, _ := http.DefaultClient.Do(toOrdReq)
	_ = toOrdResp.Body.Close()

	ogReq, _ := http.NewRequest(http.MethodGet, remoteTS.URL+"/api/things/groups/"+ordGroupID, nil)
	ogReq.Header.Set("Authorization", "Bearer "+g1Tok)
	ogResp, err := http.DefaultClient.Do(ogReq)
	if err != nil {
		t.Fatalf("guest1 GET ordinary group: %v", err)
	}
	var ogOut struct {
		Group struct {
			Members []struct {
				Person string `json:"person"`
			} `json:"members"`
		} `json:"group"`
	}
	_ = json.NewDecoder(ogResp.Body).Decode(&ogOut)
	_ = ogResp.Body.Close()
	for _, m := range ogOut.Group.Members {
		if m.Person == g2ID {
			t.Fatalf("guest1 saw guest2 in ordinary group %s: %+v", ordGroupID, ogOut.Group.Members)
		}
	}

	// 1. Remove g1 from Guests group via DELETE /api/things/groups/<guests>/members?person=<g1ID>
	//    -> g1 has no remaining presence -> g1's sign-in is immediately revoked (next request 401).
	delReq, _ := http.NewRequest(http.MethodDelete, loopTS.URL+"/api/things/groups/"+guestsGroupID+"/members?person="+g1ID, nil)
	delResp, err := http.DefaultClient.Do(delReq)
	if err != nil || delResp.StatusCode != http.StatusOK {
		t.Fatalf("DELETE guest1 from Guests group: err=%v status=%v", err, delResp)
	}
	_ = delResp.Body.Close()
	probe1, _ := http.NewRequest(http.MethodGet, remoteTS.URL+"/api/me/sign-ins", nil)
	probe1.Header.Set("Authorization", "Bearer "+g1Tok)
	p1Resp, err := http.DefaultClient.Do(probe1)
	if err != nil {
		t.Fatalf("probe g1 after member delete: %v", err)
	}
	_ = p1Resp.Body.Close()
	if p1Resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected g1 revoked (401) after DELETE group member, got %d", p1Resp.StatusCode)
	}

	// 2. Take out the Guests GROUP party from Pi -> g2 loses last presence -> g2's sign-in is revoked (401).
	toGuestsB, _ := json.Marshal(map[string]any{"workspace": piID, "action": "takeOut", "party": map[string]any{"kind": "group", "group": guestsGroupID}})
	toGuestsReq, _ := http.NewRequest(http.MethodPost, loopTS.URL+"/api/things/people", bytes.NewReader(toGuestsB))
	toGuestsReq.Header.Set("Content-Type", "application/json")
	toGuestsResp, err := http.DefaultClient.Do(toGuestsReq)
	if err != nil || toGuestsResp.StatusCode != http.StatusOK {
		t.Fatalf("takeOut Guests group: err=%v status=%v", err, toGuestsResp)
	}
	_ = toGuestsResp.Body.Close()
	probe2, _ := http.NewRequest(http.MethodGet, remoteTS.URL+"/api/me/sign-ins", nil)
	probe2.Header.Set("Authorization", "Bearer "+g2Tok)
	p2Resp, err := http.DefaultClient.Do(probe2)
	if err != nil {
		t.Fatalf("probe g2 after Guests group takeOut: %v", err)
	}
	_ = p2Resp.Body.Close()
	if p2Resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected g2 revoked (401) after Guests group takeOut, got %d", p2Resp.StatusCode)
	}
}

func TestResolveInviteURL(t *testing.T) {
	rel := "/_p4/sign-in/invite/#abc.def"

	t.Run("loopback default returns relative and loopback=true", func(t *testing.T) {
		t.Setenv("PIG_ROAM_PUBLIC_URL", "")
		var s *Server
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:58546/api/things/invites", nil)
		u, loop := s.resolveInviteURL(req, rel)
		if u != rel || !loop {
			t.Fatalf("got (%q, %v), want (%q, true)", u, loop, rel)
		}
	})

	t.Run("Config.PublicURL takes precedence over env and keeps secret in fragment", func(t *testing.T) {
		t.Setenv("PIG_ROAM_PUBLIC_URL", "https://env.example.com")
		s := &Server{cfg: Config{PublicURL: "https://cfg.tail1234.ts.net/roam/"}}
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:58546/api/things/invites", nil)
		u, loop := s.resolveInviteURL(req, rel)
		want := "https://cfg.tail1234.ts.net/roam" + rel
		if u != want || loop {
			t.Fatalf("got (%q, %v), want (%q, false)", u, loop, want)
		}
	})

	t.Run("PIG_ROAM_PUBLIC_URL overrides origin", func(t *testing.T) {
		t.Setenv("PIG_ROAM_PUBLIC_URL", "https://my-mac.tail1234.ts.net/")
		var s *Server
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:58546/api/things/invites", nil)
		u, loop := s.resolveInviteURL(req, rel)
		want := "https://my-mac.tail1234.ts.net" + rel
		if u != want || loop {
			t.Fatalf("got (%q, %v), want (%q, false)", u, loop, want)
		}
	})

	t.Run("spoofable forwarded headers are ignored", func(t *testing.T) {
		t.Setenv("PIG_ROAM_PUBLIC_URL", "")
		var s *Server
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:58546/api/things/invites", nil)
		req.Header.Set("X-Forwarded-Host", "evil.example.com")
		req.Header.Set("X-Forwarded-Proto", "https")
		req.Header.Set("Forwarded", "proto=https;host=evil.example.com")
		u, loop := s.resolveInviteURL(req, rel)
		if u != rel || !loop {
			t.Fatalf("forwarded headers must be ignored: got (%q, %v), want (%q, true)", u, loop, rel)
		}
	})

	t.Run("invalid public URLs are rejected safely", func(t *testing.T) {
		bad := []string{
			"javascript:alert(1)",
			"file:///etc/passwd",
			"https://user:pass@roam.example.com",
			"https://roam.example.com?token=leak",
			"https://roam.example.com#frag",
			"not-a-url",
		}
		var s *Server
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:58546/api/things/invites", nil)
		for _, raw := range bad {
			t.Setenv("PIG_ROAM_PUBLIC_URL", raw)
			u, loop := s.resolveInviteURL(req, rel)
			if u != rel || !loop {
				t.Fatalf("bad URL %q: got (%q, %v), want (%q, true)", raw, u, loop, rel)
			}
		}
	})

	t.Run("loopback public URL still reports loopback=true", func(t *testing.T) {
		t.Setenv("PIG_ROAM_PUBLIC_URL", "http://localhost:8080")
		var s *Server
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:58546/api/things/invites", nil)
		u, loop := s.resolveInviteURL(req, rel)
		want := "http://localhost:8080" + rel
		if u != want || !loop {
			t.Fatalf("got (%q, %v), want (%q, true)", u, loop, want)
		}
	})

	t.Run("configured PublicURL skips fresh discovery and overrides online transport", func(t *testing.T) {
		t.Setenv("PIG_ROAM_PUBLIC_URL", "")
		discoverCalls := 0
		s := &Server{
			cfg: Config{
				Host:      "0.0.0.0",
				Port:      8799,
				PublicURL: "https://configured.example.com/",
				DiscoverLANIP: func() (net.IP, error) {
					discoverCalls++
					return net.ParseIP("100.64.1.10"), nil
				},
			},
			transportBackends: []transport.Backend{
				&stubTransportBackend{
					kind: transport.BackendTSNet,
					status: transport.Status{
						Kind:      transport.StatusOnline,
						PublicURL: "https://ts.tailnet.ts.net",
						RelayKind: transport.PublicAddressKindRelay,
					},
				},
			},
		}
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8799/api/things/invites", nil)
		u, loop := s.resolveInviteURL(req, rel)
		if u != "https://configured.example.com"+rel || loop {
			t.Fatalf("resolveInviteURL = (%q, %v), want (%q, false)", u, loop, "https://configured.example.com"+rel)
		}
		if got := s.resolveExternalOrigin(8799); got != "https://configured.example.com" {
			t.Fatalf("resolveExternalOrigin = %q, want https://configured.example.com", got)
		}
		if discoverCalls != 0 {
			t.Fatalf("DiscoverLANIP called %d times when PublicURL is configured, want 0", discoverCalls)
		}
	})

	t.Run("online transport beats LAN and skips fresh LAN discovery", func(t *testing.T) {
		t.Setenv("PIG_ROAM_PUBLIC_URL", "")
		discoverCalls := 0
		s := &Server{
			cfg: Config{
				Host: "0.0.0.0",
				Port: 8799,
				DiscoverLANIP: func() (net.IP, error) {
					discoverCalls++
					return net.ParseIP("100.64.1.10"), nil
				},
			},
			transportBackends: []transport.Backend{
				&stubTransportBackend{
					kind: transport.BackendLAN,
					status: transport.Status{
						Kind:      transport.StatusOnline,
						PublicURL: "http://192.168.1.20:8799/",
						RelayKind: transport.PublicAddressKindHost,
					},
				},
				&stubTransportBackend{
					kind: transport.BackendTSNet,
					status: transport.Status{
						Kind:      transport.StatusOnline,
						PublicURL: "https://relay.tailnet.ts.net/",
						RelayKind: transport.PublicAddressKindRelay,
					},
				},
			},
		}
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8799/api/things/invites", nil)
		u, loop := s.resolveInviteURL(req, rel)
		if u != "https://relay.tailnet.ts.net"+rel || loop {
			t.Fatalf("resolveInviteURL = (%q, %v), want (%q, false)", u, loop, "https://relay.tailnet.ts.net"+rel)
		}
		if got := s.resolveExternalOrigin(8799); got != "https://relay.tailnet.ts.net" {
			t.Fatalf("resolveExternalOrigin = %q, want https://relay.tailnet.ts.net", got)
		}
		if discoverCalls != 0 {
			t.Fatalf("DiscoverLANIP called %d times when online transport is active, want 0", discoverCalls)
		}
	})

	t.Run("IPv6 loopback vs non-loopback and explicitly configured IPv6 loopback", func(t *testing.T) {
		t.Setenv("PIG_ROAM_PUBLIC_URL", "")

		// Default IPv6 loopback bind preserves relative invite and reports loopback=true.
		sLoop := &Server{cfg: Config{Host: "::1", Port: 8799}}
		reqV6Loop := httptest.NewRequest(http.MethodPost, "http://[::1]:8799/api/things/invites", nil)
		if u, loop := sLoop.resolveInviteURL(reqV6Loop, rel); u != rel || !loop {
			t.Fatalf("IPv6 default loopback resolveInviteURL = (%q, %v), want (%q, true)", u, loop, rel)
		}
		if got := sLoop.resolveExternalOrigin(8799); got != "http://[::1]:8799" {
			t.Fatalf("IPv6 default loopback resolveExternalOrigin = %q, want http://[::1]:8799", got)
		}
		if got := sLoop.resolveExternalOrigin(0); got != "http://[::1]" {
			t.Fatalf("IPv6 default loopback unknown-port resolveExternalOrigin = %q, want http://[::1]", got)
		}

		// Explicitly configured IPv6 loopback PublicURL returns absolute URL with loopback=true.
		sCfgLoop := &Server{cfg: Config{Host: "::1", Port: 8799, PublicURL: "http://[::1]:9000/"}}
		if u, loop := sCfgLoop.resolveInviteURL(reqV6Loop, rel); u != "http://[::1]:9000"+rel || !loop {
			t.Fatalf("explicit IPv6 loopback PublicURL = (%q, %v), want (%q, true)", u, loop, "http://[::1]:9000"+rel)
		}
		if got := sCfgLoop.resolveExternalOrigin(8799); got != "http://[::1]:9000" {
			t.Fatalf("explicit IPv6 loopback resolveExternalOrigin = %q, want http://[::1]:9000", got)
		}

		// Non-loopback IPv6 bind resolves bracketed IPv6 origin with and without port.
		sV6 := &Server{cfg: Config{Host: "2001:db8::1", Port: 8799}}
		reqV6 := httptest.NewRequest(http.MethodPost, "http://[2001:db8::1]:8799/api/things/invites", nil)
		if u, loop := sV6.resolveInviteURL(reqV6, rel); u != "http://[2001:db8::1]:8799"+rel || loop {
			t.Fatalf("IPv6 non-loopback resolveInviteURL = (%q, %v), want (%q, false)", u, loop, "http://[2001:db8::1]:8799"+rel)
		}
		if got := sV6.resolveExternalOrigin(0); got != "http://[2001:db8::1]" {
			t.Fatalf("IPv6 non-loopback unknown-port resolveExternalOrigin = %q, want http://[2001:db8::1]", got)
		}

		// Bracketed wildcard [::] falls back to 127.0.0.1 when LAN discovery fails.
		sWild := &Server{
			cfg: Config{
				Host: "[::]",
				DiscoverLANIP: func() (net.IP, error) {
					return nil, errors.New("no lan")
				},
			},
		}
		if got := sWild.resolveExternalOrigin(8799); got != "http://127.0.0.1:8799" {
			t.Fatalf("wildcard [::] fallback resolveExternalOrigin = %q, want http://127.0.0.1:8799", got)
		}
		if got := sWild.resolveExternalOrigin(0); got != "http://127.0.0.1" {
			t.Fatalf("wildcard [::] unknown-port fallback = %q, want http://127.0.0.1", got)
		}
	})

	t.Run("nil request and unknown port handling", func(t *testing.T) {
		t.Setenv("PIG_ROAM_PUBLIC_URL", "")

		var nilSrv *Server
		if u, loop := nilSrv.resolveInviteURL(nil, rel); u != rel || !loop {
			t.Fatalf("nil server + nil req resolveInviteURL = (%q, %v), want (%q, true)", u, loop, rel)
		}
		if got := nilSrv.resolveExternalOrigin(0); got != "http://127.0.0.1" {
			t.Fatalf("nil server unknown-port resolveExternalOrigin = %q, want http://127.0.0.1", got)
		}
		if got := nilSrv.resolveExternalOrigin(8799); got != "http://127.0.0.1:8799" {
			t.Fatalf("nil server resolveExternalOrigin = %q, want http://127.0.0.1:8799", got)
		}

		sLoop := &Server{cfg: Config{Host: "127.0.0.1"}}
		if u, loop := sLoop.resolveInviteURL(nil, rel); u != rel || !loop {
			t.Fatalf("loopback + nil req resolveInviteURL = (%q, %v), want (%q, true)", u, loop, rel)
		}

		// Unknown server port extracts port from request Host (including IPv6) for LAN origin.
		sLAN := &Server{cfg: Config{Host: "192.168.10.25"}}
		reqWithPort := httptest.NewRequest(http.MethodPost, "http://[::1]:9090/api/things/invites", nil)
		if u, loop := sLAN.resolveInviteURL(reqWithPort, rel); u != "http://192.168.10.25:9090"+rel || loop {
			t.Fatalf("LAN with request port = (%q, %v), want (%q, false)", u, loop, "http://192.168.10.25:9090"+rel)
		}
		// Unknown port everywhere omits :0.
		if u, loop := sLAN.resolveInviteURL(nil, rel); u != "http://192.168.10.25"+rel || loop {
			t.Fatalf("LAN with nil req and unknown port = (%q, %v), want (%q, false)", u, loop, "http://192.168.10.25"+rel)
		}
		if got := sLAN.resolveExternalOrigin(0); got != "http://192.168.10.25" {
			t.Fatalf("LAN unknown-port resolveExternalOrigin = %q, want http://192.168.10.25", got)
		}
	})
}
