package signin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/store"
	chordhttp "github.com/Pi-in-Go/PiG/chord/nextnode/http"
	chordsqlitenode "github.com/Pi-in-Go/PiG/chord/sqlite/node"
)

type testSignInEnv struct {
	world     *things.World
	signIns   *SignInsClient
	flow      *FlowClient
	ctrl      *SignInsController
	providers *ProviderRegistry
	ownerLink *OwnerLink
	mine      *MySignInsService
	closed    []base.SignInId
	closedMu  sync.Mutex
	clock     *atomic.Int64
	cleanup   func()
}

func openTestSignInEnv(t *testing.T, startNow int64) *testSignInEnv {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()

	var clock atomic.Int64
	if startNow == 0 {
		startNow = 1_700_000_000_000
	}
	clock.Store(startNow)
	nowFn := func() int64 { return clock.Load() }

	world, err := things.OpenWorld(filepath.Join(dir, "things.sqlite"), things.StoreConfig{Now: nowFn})
	if err != nil {
		t.Fatalf("OpenWorld: %v", err)
	}

	db, err := chordsqlitenode.OpenNodeSqliteDatabase(filepath.Join(dir, "signin.sqlite"), chordsqlitenode.NodeSqliteDatabaseOptions{})
	if err != nil {
		_ = world.Close()
		t.Fatalf("OpenNodeSqliteDatabase: %v", err)
	}
	cs, err := store.OpenStore(store.SqliteBackend(db), ctx, store.StoreOptions{})
	if err != nil {
		_ = world.Close()
		t.Fatalf("OpenStore: %v", err)
	}
	srvAddr := contracts.Address{Kind: "server"}
	h, err := host.CreateHost(host.HostOptions{
		Address:   &srvAddr,
		Principal: data.Principal(delta.JsonObjectOf("kind", "server")),
		Store:     cs,
		OnError:   func(e host.HostError) { t.Errorf("host error: %s %v", e.Kind, e.Failure) },
	})
	if err != nil {
		_ = cs.Close(ctx)
		_ = world.Close()
		t.Fatalf("CreateHost: %v", err)
	}

	env := &testSignInEnv{
		world:     world,
		providers: NewProviderRegistry(),
		ownerLink: NewOwnerLink(nowFn),
		clock:     &clock,
	}

	var ctrl *SignInsController
	facet := host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
		var err error
		ctrl, err = ServeSignIns(fh, SignInsOptions{
			Now:             nowFn,
			DisableIdleLoop: true,
			CloseLinks: func(id base.SignInId) {
				env.closedMu.Lock()
				env.closed = append(env.closed, id)
				env.closedMu.Unlock()
			},
		})
		if err != nil {
			return err
		}
		if err := ServeFlow(fh, WorldFlowStore{World: world}); err != nil {
			return err
		}
		return ServeProvidersRegistry(fh)
	})

	report, err := h.Load([]host.HostFacet{{Name: PluginName, Facet: facet}}, ctx)
	if err != nil || len(report.Failed) > 0 {
		_ = h.Close(ctx)
		_ = cs.Close(ctx)
		_ = world.Close()
		t.Fatalf("Load: err=%v failed=%v", err, report.Failed)
	}

	signInsRef, err := h.Get(ctx, SignIns, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		_ = h.Close(ctx)
		_ = cs.Close(ctx)
		_ = world.Close()
		t.Fatalf("Get SignIns: %v", err)
	}
	flowRef, err := h.Get(ctx, SignInFlow, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		signInsRef.Release()
		_ = h.Close(ctx)
		_ = cs.Close(ctx)
		_ = world.Close()
		t.Fatalf("Get SignInFlow: %v", err)
	}

	env.signIns = NewSignInsClient(signInsRef)
	env.flow = NewFlowClient(flowRef)
	env.ctrl = ctrl
	env.mine = NewMySignInsService(env.signIns, env.providers)

	// Wire World SignOut callback -> SignIns.RevokeOf (upstream SignOuts contribution).
	world.RegisterSignOut(func(personID string) error {
		return env.signIns.RevokeOf(context.Background(), []string{personID})
	})

	auth := func(ctx context.Context, req chordhttp.HttpRequest) (*base.P4Principal, error) {
		tok := ExtractRequestToken(req.Headers())
		if tok == "" {
			return nil, nil
		}
		return env.signIns.Verify(ctx, tok)
	}
	// Register built-in owner and invite providers.
	env.providers.Register(PluginName, NewOwnerProvider(
		env.ownerLink,
		func(_ context.Context) (string, string, error) {
			id := world.MachineOwner()
			info, err := world.Me(things.PersonCaller(id))
			if err != nil || info == nil {
				return "", "", err
			}
			return info.Person, info.Name, nil
		},
		env.flow,
		WorldSignedInName(world, auth),
	))
	env.providers.Register(PluginName, NewInviteProvider(
		WorldInviteAdapter{World: world},
		env.flow,
		env.signIns,
		auth,
		WorldSignedInName(world, auth),
	))

	env.cleanup = func() {
		env.flow.Release()
		env.signIns.Release()
		_ = h.Close(ctx)
		_ = cs.Close(ctx)
		_ = world.Close()
	}
	return env
}

// Ports apps/p4/plugins/sign-in/test/browser-label.test.ts.
func TestBrowserLabel(t *testing.T) {
	cases := [][2]string{
		{"Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Mobile Safari/537.36", "Chrome · Android"},
		{"Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Mobile/15E148 Safari/604.1", "Safari · iPhone"},
		{"Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) CriOS/131.0 Mobile/15E148 Safari/604.1", "Chrome · iPhone"},
		{"Mozilla/5.0 (Macintosh; Intel Mac OS X 14.6; rv:132.0) Gecko/20100101 Firefox/132.0", "Firefox · Mac"},
		{"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36 Edg/131.0.0.0", "Edge · Windows"},
		{"Mozilla/5.0 (X11; CrOS x86_64 14541.0.0) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36", "Chrome · ChromeOS"},
		{"Mozilla/5.0 (Linux; Android 14) AppleWebKit/537.36 (KHTML, like Gecko) SamsungBrowser/26.0 Chrome/122.0.0.0 Mobile Safari/537.36", "Samsung Internet · Android"},
		{"Mozilla/5.0 (X11; Linux x86_64; rv:132.0) Gecko/20100101 Firefox/132.0", "Firefox · Linux"},
		{"SomeBot (Windows)", "Windows"},
		{"curl/8.5.0", ""},
		{"", ""},
	}
	for _, tc := range cases {
		if got := BrowserLabel(tc[0]); got != tc[1] {
			t.Fatalf("BrowserLabel(%q) = %q, want %q", tc[0], got, tc[1])
		}
	}
}

// Ports apps/p4/plugins/sign-in/test/sign-ins.test.ts.
func TestSignInsLifecycleAndAuth(t *testing.T) {
	ctx := context.Background()
	env := openTestSignInEnv(t, 1_700_000_000_000)
	defer env.cleanup()

	adaID, err := env.world.CreatePerson("Ada", things.ThingsPluginSource(), false)
	if err != nil {
		t.Fatalf("CreatePerson Ada: %v", err)
	}
	kimID, err := env.world.CreatePerson("Kim", things.ThingsPluginSource(), false)
	if err != nil {
		t.Fatalf("CreatePerson Kim: %v", err)
	}

	adaIssued, err := env.signIns.Issue(ctx, adaID, "Ada", "test", adaID, "Chrome · Mac", KindBrowser)
	if err != nil {
		t.Fatalf("Issue Ada: %v", err)
	}
	kimIssued, err := env.signIns.Issue(ctx, kimID, "Kim", "test", kimID, "Firefox · Linux", KindBrowser)
	if err != nil {
		t.Fatalf("Issue Kim: %v", err)
	}

	// Authenticate via Bearer header, WS subprotocol, and verify; never via cookie.
	reqBearer := httptest.NewRequest(http.MethodGet, "/_p4/signed-in", nil)
	reqBearer.Header.Set("Authorization", "Bearer "+adaIssued.Token)
	marked, p, err := env.ctrl.AuthenticateHTTP(ctx, reqBearer)
	if err != nil || p == nil || string(p.Person) != adaID || !IssuedHere(marked) {
		t.Fatalf("Bearer auth = (%v, %v, %v), want Ada issuedHere", marked, p, err)
	}

	reqWS := httptest.NewRequest(http.MethodGet, "/chord", nil)
	reqWS.Header.Set("Sec-WebSocket-Protocol", "p4.chord, "+base.TokenProtocol+adaIssued.Token)
	_, pWS, err := env.ctrl.AuthenticateHTTP(ctx, reqWS)
	if err != nil || pWS == nil || pWS.SignIn != adaIssued.SignIn {
		t.Fatalf("WS subprotocol auth = (%v, %v), want Ada", pWS, err)
	}

	reqCookie := httptest.NewRequest(http.MethodGet, "/_p4/signed-in", nil)
	reqCookie.Header.Set("Cookie", "p4-sign-in="+adaIssued.Token)
	_, pCookie, _ := env.ctrl.AuthenticateHTTP(ctx, reqCookie)
	if pCookie != nil {
		t.Fatalf("cookie must never authenticate, got %+v", pCookie)
	}

	// Wrong secret or malformed token rejected.
	if bad, err := env.signIns.Verify(ctx, string(adaIssued.SignIn)+".wrong"); err != nil || bad != nil {
		t.Fatalf("wrong secret = (%v, %v), want nil", bad, err)
	}
	if bad, err := env.signIns.Verify(ctx, "no-dot-token"); err != nil || bad != nil {
		t.Fatalf("malformed token = (%v, %v), want nil", bad, err)
	}

	// Single-use URL token: works once for exact path, expires after 60s.
	urlPath, err := env.signIns.URLToken(ctx, adaIssued.SignIn, "/download/file.txt")
	if err != nil || !strings.HasPrefix(urlPath, "/download/file.txt?p4-token=") {
		t.Fatalf("URLToken = (%q, %v)", urlPath, err)
	}
	// Wrong path rejected (and does not consume token).
	wrongPathReq := httptest.NewRequest(http.MethodGet, strings.Replace(urlPath, "/download/file.txt", "/other", 1), nil)
	if _, pWrong, _ := env.ctrl.AuthenticateHTTP(ctx, wrongPathReq); pWrong != nil {
		t.Fatalf("URL token worked on wrong path")
	}
	// Right path succeeds once.
	rightReq := httptest.NewRequest(http.MethodGet, urlPath, nil)
	if _, pURL, _ := env.ctrl.AuthenticateHTTP(ctx, rightReq); pURL == nil || pURL.SignIn != adaIssued.SignIn {
		t.Fatalf("URL token failed on matching path")
	}
	// Second use fails.
	rightReq2 := httptest.NewRequest(http.MethodGet, urlPath, nil)
	if _, pURL2, _ := env.ctrl.AuthenticateHTTP(ctx, rightReq2); pURL2 != nil {
		t.Fatalf("URL token worked twice")
	}

	// Touch throttling: advancing > 60s updates lastUsedAt; within 60s does not.
	t1 := env.clock.Load() + TouchMS + 1
	env.clock.Store(t1)
	if _, err := env.signIns.Verify(ctx, adaIssued.Token); err != nil {
		t.Fatalf("Verify at t1: %v", err)
	}
	rows, _, err := env.signIns.RowsOfPersonByLastUse(ctx, adaID, 10, "")
	if err != nil || len(rows) != 1 || rows[0].LastUsedAt != t1 {
		t.Fatalf("lastUsedAt after touch = %+v, want %d", rows, t1)
	}
	env.clock.Store(t1 + 30_000)
	if _, err := env.signIns.Verify(ctx, adaIssued.Token); err != nil {
		t.Fatalf("Verify within 60s: %v", err)
	}
	rows, _, _ = env.signIns.RowsOfPersonByLastUse(ctx, adaID, 10, "")
	if rows[0].LastUsedAt != t1 {
		t.Fatalf("lastUsedAt updated within 60s: got %d, want %d", rows[0].LastUsedAt, t1)
	}

	// Revoke refuses another person's sign-in; revoking own closes links.
	if ok, err := env.signIns.Revoke(ctx, kimID, adaIssued.SignIn); err != nil || ok {
		t.Fatalf("cross-person revoke = (%v, %v), want false", ok, err)
	}
	if ok, err := env.signIns.Revoke(ctx, adaID, adaIssued.SignIn); err != nil || !ok {
		t.Fatalf("own revoke = (%v, %v), want true", ok, err)
	}
	if pAfter, _ := env.signIns.Verify(ctx, adaIssued.Token); pAfter != nil {
		t.Fatalf("revoked token still verified")
	}

	// OnLinkOpened closes a link whose sign-in was revoked.
	var closedRevoked bool
	env.ctrl.OnLinkOpened(ctx, reqWS, func() { closedRevoked = true })
	if !closedRevoked {
		t.Fatalf("OnLinkOpened did not close revoked link")
	}

	// 400-day idle retirement deletes stale sign-ins and closes their links.
	env.clock.Store(env.clock.Load() + SignInIdleMS + 10_000)
	retired, err := env.ctrl.RetireIdleOnce(ctx)
	if err != nil || len(retired) != 1 || retired[0] != kimIssued.SignIn {
		t.Fatalf("RetireIdleOnce = (%v, %v), want [%s]", retired, err, kimIssued.SignIn)
	}
}

// Ports apps/p4/plugins/sign-in/test/flow.test.ts.
func TestSignInFlow(t *testing.T) {
	ctx := context.Background()
	env := openTestSignInEnv(t, 1_700_000_000_000)
	defer env.cleanup()

	// New subject with makes:"none" refused as "unknown".
	refused, err := env.flow.Complete(ctx, CompleteArgs{
		Provider: "idp", Subject: "leo@idp", Name: "Leo", Makes: "none", Label: "browser", Kind: KindBrowser,
	})
	if err != nil || refused.Kind != "refused" || refused.Reason != "unknown" {
		t.Fatalf("makes:none = (%+v, %v), want refused/unknown", refused, err)
	}

	// Concurrent first sign-ins of one subject create only one person.
	var wg sync.WaitGroup
	results := make([]Completed, 2)
	for i := range 2 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			res, err := env.flow.Complete(ctx, CompleteArgs{
				Provider: "idp", Subject: "ada@idp", Name: "Ada", Makes: "person",
				Groups: []string{"Staff", "Admins"}, HasGroups: true, Label: "Chrome · Mac", Kind: KindBrowser,
			})
			if err != nil {
				t.Errorf("concurrent complete %d: %v", idx, err)
				return
			}
			results[idx] = res
		}(i)
	}
	wg.Wait()
	if results[0].Kind != "signed-in" || results[1].Kind != "signed-in" || results[0].Person != results[1].Person {
		t.Fatalf("concurrent completes = %+v, want same person", results)
	}
	if results[0].Issued.SignIn == results[1].Issued.SignIn {
		t.Fatalf("expected distinct signIn IDs for two completions")
	}

	// RevokeIdentity ends all sign-ins of that identity.
	if err := env.flow.RevokeIdentity(ctx, "idp", "ada@idp"); err != nil {
		t.Fatalf("RevokeIdentity: %v", err)
	}
	for _, r := range results {
		if p, _ := env.signIns.Verify(ctx, r.Issued.Token); p != nil {
			t.Fatalf("token %s still valid after RevokeIdentity", r.Issued.SignIn)
		}
	}
}

// Ports apps/p4/plugins/sign-in/test/owner.test.ts, invite.test.ts, sign-out.test.ts, mine.test.ts.
func TestOwnerInviteSignOutAndMySignIns(t *testing.T) {
	ctx := context.Background()
	env := openTestSignInEnv(t, 1_700_000_000_000)
	defer env.cleanup()

	// owner-link command refuses when server is not listening yet.
	cmdNotListening := OwnerServerCommand(env.ownerLink, func() (int, bool) { return 0, false })
	if _, err := cmdNotListening.Run(ctx); err == nil || !strings.Contains(err.Error(), "does not listen yet") {
		t.Fatalf("owner-link before listen err = %v", err)
	}

	// owner-link command mints fresh 10-minute link; redeeming signs in owner once.
	cmd := OwnerServerCommand(env.ownerLink, func() (int, bool) { return 4242, true })
	rawURL, err := cmd.Run(ctx)
	if err != nil {
		t.Fatalf("owner-link: %v", err)
	}
	linkURL := rawURL.(string)
	if OwnerPath != "/_pig-roam/sign-in/owner/" {
		t.Fatalf("OwnerPath = %q, want /_pig-roam/sign-in/owner/", OwnerPath)
	}
	if InvitePath != "/_pig-roam/invite/" {
		t.Fatalf("InvitePath = %q, want /_pig-roam/invite/", InvitePath)
	}
	if SignOutPath != "/_pig-roam/sign-out" || SignedInPath != "/_pig-roam/signed-in" {
		t.Fatalf("SignOutPath=%q SignedInPath=%q", SignOutPath, SignedInPath)
	}
	if !strings.HasPrefix(linkURL, "http://127.0.0.1:4242/_pig-roam/sign-in/owner/#") {
		t.Fatalf("owner-link = %q, want canonical /_pig-roam/sign-in/owner/#...", linkURL)
	}
	tok := linkURL[strings.IndexByte(linkURL, '#')+1:]

	// GET /_p4/sign-in/owner/ renders link page.
	recPage := httptest.NewRecorder()
	env.providers.ServeHTTP(recPage, httptest.NewRequest(http.MethodGet, OwnerPath, nil))
	if recPage.Code != http.StatusOK || !strings.Contains(recPage.Body.String(), "location.hash") {
		t.Fatalf("owner page = %d", recPage.Code)
	}

	// POST /_p4/sign-in/owner/ redeems token once.
	postOwner := func(token string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]string{"token": token})
		req := httptest.NewRequest(http.MethodPost, OwnerPath, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 14.6) AppleWebKit/537.36 Chrome/131.0.0.0 Safari/537.36")
		rec := httptest.NewRecorder()
		env.providers.ServeHTTP(rec, req)
		return rec
	}
	rec1 := postOwner(tok)
	if rec1.Code != http.StatusOK {
		t.Fatalf("owner POST 1 = %d %s", rec1.Code, rec1.Body.String())
	}
	var ans struct {
		Open  string `json:"open"`
		Token string `json:"token"`
	}
	if err := json.Unmarshal(rec1.Body.Bytes(), &ans); err != nil || ans.Open != "/" || ans.Token == "" {
		t.Fatalf("owner POST answer = %+v, err=%v", ans, err)
	}
	// Replay is rejected with 403, and names nobody to a browser that isn't signed in.
	if rec2 := postOwner(tok); rec2.Code != http.StatusForbidden || strings.TrimSpace(rec2.Body.String()) != "{}" {
		t.Fatalf("owner replay = %d %s, want 403 {}", rec2.Code, rec2.Body.String())
	}
	// A browser still signed in learns as whom, so nobody asks for a link they don't need; a made-up sign-in learns nothing.
	for kept, want := range map[string]string{ans.Token: `"signedIn":"`, ans.Token + "x": "{}"} {
		req := httptest.NewRequest(http.MethodPost, OwnerPath, strings.NewReader(`{"token":""}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+kept)
		rec := httptest.NewRecorder()
		env.providers.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("a used-up link in a signed-in browser = %d %s, want 403 with %s", rec.Code, rec.Body.String(), want)
		}
	}

	// MySignIns lists the owner's sign-in with live "Owner link" via title; refuses non-person.
	if _, err := env.mine.Open(base.ServerPrincipal()); err == nil {
		t.Fatalf("expected MySignIns to refuse server principal")
	}
	ownerP, err := env.signIns.Verify(ctx, ans.Token)
	if err != nil || ownerP == nil {
		t.Fatalf("Verify owner token: %v", err)
	}
	mySess, err := env.mine.Open(*ownerP)
	if err != nil {
		t.Fatalf("MySignIns.Open: %v", err)
	}
	myList, err := mySess.List(ctx)
	if err != nil || len(myList.Rows) != 1 || myList.Rows[0].Via == nil || myList.Rows[0].Via.Key != MsgOwner || myList.Rows[0].Label != "Chrome · Mac" {
		t.Fatalf("MySignIns.List = %+v, err=%v", myList, err)
	}

	// Invite provider: create invite -> anonymous POST asks name -> POST with name creates newcomer & signs in -> replay 403.
	ownerCaller := things.PersonCaller(env.world.MachineOwner())
	inviteSecret, err := env.world.CreateInvite(ownerCaller, things.InviteArgs{
		Workspace: env.world.Pi(),
		Role:      "member",
		Note:      "for Leo",
	})
	if err != nil {
		t.Fatalf("CreateInvite: %v", err)
	}
	postInvite := func(payload map[string]any) *httptest.ResponseRecorder {
		body, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, InvitePath, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		env.providers.ServeHTTP(rec, req)
		return rec
	}
	askRec := postInvite(map[string]any{"token": inviteSecret})
	if askRec.Code != http.StatusOK || !strings.Contains(askRec.Body.String(), `"for Leo"`) {
		t.Fatalf("invite ask = %d %s", askRec.Code, askRec.Body.String())
	}
	joinRec := postInvite(map[string]any{"token": inviteSecret, "name": "  Leo  "})
	if joinRec.Code != http.StatusOK || !strings.Contains(joinRec.Body.String(), `"/w/`) {
		t.Fatalf("invite join = %d %s", joinRec.Code, joinRec.Body.String())
	}
	var joinAns struct {
		Open  string `json:"open"`
		Token string `json:"token"`
	}
	_ = json.Unmarshal(joinRec.Body.Bytes(), &joinAns)
	if joinAns.Token == "" {
		t.Fatalf("invite join returned no token")
	}
	// One-use invite spent: replay refused 403.
	replayRec := postInvite(map[string]any{"token": inviteSecret, "name": "Other"})
	if replayRec.Code != http.StatusForbidden {
		t.Fatalf("invite replay = %d, want 403", replayRec.Code)
	}

	// POST /_p4/sign-out: 401 without token, 403 for foreign principal, 204 for issuedHere token.
	signOutHandler := SignOutHTTPHandler(env.ctrl, env.signIns)
	soUnauth := httptest.NewRecorder()
	signOutHandler(soUnauth, httptest.NewRequest(http.MethodPost, base.SignOutPath, nil))
	if soUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("sign-out unauth = %d, want 401", soUnauth.Code)
	}
	if status, _ := HandleSignOut(ctx, *ownerP, ownerP, env.signIns); status != http.StatusForbidden {
		t.Fatalf("sign-out foreign principal = %d, want 403", status)
	}
	soReq := httptest.NewRequest(http.MethodPost, base.SignOutPath, nil)
	soReq.Header.Set("Authorization", "Bearer "+ans.Token)
	soRec := httptest.NewRecorder()
	signOutHandler(soRec, soReq)
	if soRec.Code != http.StatusNoContent {
		t.Fatalf("sign-out = %d, want 204", soRec.Code)
	}
	if pAfter, _ := env.signIns.Verify(ctx, ans.Token); pAfter != nil {
		t.Fatalf("token still valid after sign-out")
	}
}

func TestSignInBodyCapAndOwnerRateLimit(t *testing.T) {
	env := openTestSignInEnv(t, 1_700_000_000_000)
	defer env.cleanup()

	// Oversized bodies on both owner and invite sign-in POSTs return 413.
	huge := `{"token":"` + strings.Repeat("x", maxSignInBodyBytes+128) + `"}`
	for _, p := range []string{OwnerPath, InvitePath} {
		req := httptest.NewRequest(http.MethodPost, p, strings.NewReader(huge))
		req.RemoteAddr = "198.51.100.5:4321"
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		env.providers.ServeHTTP(rec, req)
		if rec.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("oversized POST %s = %d, want 413", p, rec.Code)
		}
	}

	// Owner sign-in POST enforces per-IP attempt limit (429) while another IP still passes.
	for i := range ownerSignInMaxAttempts {
		req := httptest.NewRequest(http.MethodPost, OwnerPath, strings.NewReader(`{"token":"bad"}`))
		req.RemoteAddr = "198.51.100.6:4000"
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		env.providers.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("attempt %d = %d, want 403", i, rec.Code)
		}
	}
	blocked := httptest.NewRecorder()
	blockedReq := httptest.NewRequest(http.MethodPost, OwnerPath, strings.NewReader(`{"token":"bad"}`))
	blockedReq.RemoteAddr = "198.51.100.6:4001"
	blockedReq.Header.Set("Content-Type", "application/json")
	env.providers.ServeHTTP(blocked, blockedReq)
	if blocked.Code != http.StatusTooManyRequests {
		t.Fatalf("rate-limited POST = %d, want 429", blocked.Code)
	}

	// Different IP can still redeem a valid owner link.
	link, err := env.ownerLink.Renew("http://127.0.0.1:8799")
	if err != nil {
		t.Fatalf("Renew: %v", err)
	}
	tok := link[strings.IndexByte(link, '#')+1:]
	goodBody, _ := json.Marshal(map[string]string{"token": tok})
	goodRec := httptest.NewRecorder()
	goodReq := httptest.NewRequest(http.MethodPost, OwnerPath, bytes.NewReader(goodBody))
	goodReq.RemoteAddr = "198.51.100.7:4002"
	goodReq.Header.Set("Content-Type", "application/json")
	env.providers.ServeHTTP(goodRec, goodReq)
	if goodRec.Code != http.StatusOK {
		t.Fatalf("legitimate redeem from another IP = %d (%s), want 200", goodRec.Code, goodRec.Body.String())
	}
}

func TestSignInPageSecurityHeaders(t *testing.T) {
	env := openTestSignInEnv(t, 1_700_000_000_000)
	defer env.cleanup()

	for _, p := range []string{OwnerPath, InvitePath} {
		rec := httptest.NewRecorder()
		env.providers.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", p, rec.Code)
		}
		csp := rec.Header().Get("Content-Security-Policy")
		for _, want := range []string{"script-src 'nonce-", "frame-ancestors 'none'", "base-uri 'none'", "form-action 'self'"} {
			if !strings.Contains(csp, want) {
				t.Fatalf("GET %s CSP %q missing %q", p, csp, want)
			}
		}
		if rec.Header().Get("X-Frame-Options") != "DENY" {
			t.Fatalf("GET %s X-Frame-Options = %q, want DENY", p, rec.Header().Get("X-Frame-Options"))
		}
		if rec.Header().Get("Referrer-Policy") != "no-referrer" {
			t.Fatalf("GET %s Referrer-Policy = %q, want no-referrer", p, rec.Header().Get("Referrer-Policy"))
		}
		if rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("GET %s Cache-Control = %q, want no-store", p, rec.Header().Get("Cache-Control"))
		}
		body := rec.Body.String()
		for _, want := range []string{"pi-host", "signedOut", "signIn", "piHost"} {
			if !strings.Contains(body, want) {
				t.Fatalf("GET %s body missing host-bridge signed-out handshake token %q", p, want)
			}
		}
	}
}

func TestCanonicalAndAliasSignInRoutesWorkIdentically(t *testing.T) {
	env := openTestSignInEnv(t, 1_700_000_000_000)
	defer env.cleanup()

	ownerPaths := []string{
		"/_pig-roam/sign-in/owner/",
		"/_pi-roam/sign-in/owner/",
		"/_p4/sign-in/owner/",
	}
	for i, ownerPath := range ownerPaths {
		t.Run("owner_"+ownerPath, func(t *testing.T) {
			// GET link page renders and posts back to the requested prefix.
			recPage := httptest.NewRecorder()
			env.providers.ServeHTTP(recPage, httptest.NewRequest(http.MethodGet, ownerPath, nil))
			if recPage.Code != http.StatusOK {
				t.Fatalf("GET %s = %d, want 200", ownerPath, recPage.Code)
			}
			html := recPage.Body.String()
			if !strings.Contains(html, `fetch("`+ownerPath+`"`) {
				t.Fatalf("GET %s page did not target %q in fetch", ownerPath, ownerPath)
			}

			// GET link.css works under every prefix.
			recCSS := httptest.NewRecorder()
			env.providers.ServeHTTP(recCSS, httptest.NewRequest(http.MethodGet, ownerPath+"link.css", nil))
			if recCSS.Code != http.StatusOK || !strings.Contains(recCSS.Header().Get("Content-Type"), "text/css") {
				t.Fatalf("GET %slink.css = %d (%q)", ownerPath, recCSS.Code, recCSS.Header().Get("Content-Type"))
			}

			// POST token redemption works under every prefix (ownerLink always emits canonical /_pig-roam/).
			link, err := env.ownerLink.Renew("http://127.0.0.1:8799")
			if err != nil {
				t.Fatalf("Renew: %v", err)
			}
			if !strings.HasPrefix(link, "http://127.0.0.1:8799/_pig-roam/sign-in/owner/#") {
				t.Fatalf("Renew emitted %q, want canonical /_pig-roam/sign-in/owner/#", link)
			}
			tok := link[strings.IndexByte(link, '#')+1:]
			body, _ := json.Marshal(map[string]string{"token": tok})
			postReq := httptest.NewRequest(http.MethodPost, ownerPath, bytes.NewReader(body))
			postReq.RemoteAddr = fmt.Sprintf("198.51.100.%d:5000", 20+i)
			postReq.Header.Set("Content-Type", "application/json")
			recPost := httptest.NewRecorder()
			env.providers.ServeHTTP(recPost, postReq)
			if recPost.Code != http.StatusOK || !strings.Contains(recPost.Body.String(), `"token":"`) {
				t.Fatalf("POST %s = %d %s", ownerPath, recPost.Code, recPost.Body.String())
			}

			// 413 body cap enforced under every prefix.
			huge := `{"token":"` + strings.Repeat("a", maxSignInBodyBytes+64) + `"}`
			hugeReq := httptest.NewRequest(http.MethodPost, ownerPath, strings.NewReader(huge))
			hugeReq.RemoteAddr = fmt.Sprintf("198.51.100.%d:5001", 30+i)
			hugeReq.Header.Set("Content-Type", "application/json")
			recHuge := httptest.NewRecorder()
			env.providers.ServeHTTP(recHuge, hugeReq)
			if recHuge.Code != http.StatusRequestEntityTooLarge {
				t.Fatalf("oversized POST %s = %d, want 413", ownerPath, recHuge.Code)
			}

			// 429 rate limit enforced under every prefix.
			rateIP := fmt.Sprintf("198.51.100.%d", 40+i)
			for attempt := range ownerSignInMaxAttempts {
				r := httptest.NewRequest(http.MethodPost, ownerPath, strings.NewReader(`{"token":"bad"}`))
				r.RemoteAddr = rateIP + ":6000"
				r.Header.Set("Content-Type", "application/json")
				rec := httptest.NewRecorder()
				env.providers.ServeHTTP(rec, r)
				if rec.Code != http.StatusForbidden {
					t.Fatalf("POST %s attempt %d = %d, want 403", ownerPath, attempt, rec.Code)
				}
			}
			overReq := httptest.NewRequest(http.MethodPost, ownerPath, strings.NewReader(`{"token":"bad"}`))
			overReq.RemoteAddr = rateIP + ":6001"
			overReq.Header.Set("Content-Type", "application/json")
			recOver := httptest.NewRecorder()
			env.providers.ServeHTTP(recOver, overReq)
			if recOver.Code != http.StatusTooManyRequests {
				t.Fatalf("rate-limited POST %s = %d, want 429", ownerPath, recOver.Code)
			}
		})
	}

	invitePaths := []string{
		"/_pig-roam/invite/",
		"/_pi-roam/invite/",
		"/_p4/invite/",
		"/_pig-roam/sign-in/invite/",
		"/_pi-roam/sign-in/invite/",
		"/_p4/sign-in/invite/",
	}
	ownerCaller := things.PersonCaller(env.world.MachineOwner())
	for i, invitePath := range invitePaths {
		t.Run("invite_"+invitePath, func(t *testing.T) {
			recPage := httptest.NewRecorder()
			env.providers.ServeHTTP(recPage, httptest.NewRequest(http.MethodGet, invitePath, nil))
			if recPage.Code != http.StatusOK || !strings.Contains(recPage.Body.String(), `fetch("`+invitePath+`"`) {
				t.Fatalf("GET %s = %d (missing fetch target %q)", invitePath, recPage.Code, invitePath)
			}
			recCSS := httptest.NewRecorder()
			env.providers.ServeHTTP(recCSS, httptest.NewRequest(http.MethodGet, invitePath+"link.css", nil))
			if recCSS.Code != http.StatusOK || !strings.Contains(recCSS.Header().Get("Content-Type"), "text/css") {
				t.Fatalf("GET %slink.css = %d", invitePath, recCSS.Code)
			}
			invSecret, err := env.world.CreateInvite(ownerCaller, things.InviteArgs{
				Workspace: env.world.Pi(),
				Role:      "member",
				Note:      "guest",
			})
			if err != nil {
				t.Fatalf("CreateInvite: %v", err)
			}
			body, _ := json.Marshal(map[string]any{"token": invSecret, "name": fmt.Sprintf("Guest %d", i)})
			req := httptest.NewRequest(http.MethodPost, invitePath, bytes.NewReader(body))
			req.RemoteAddr = fmt.Sprintf("198.51.100.%d:7000", 60+i)
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			env.providers.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"token":"`) {
				t.Fatalf("POST %s = %d %s", invitePath, rec.Code, rec.Body.String())
			}
		})
	}
}

func TestSignInUIBrandingUsesPiGRoam(t *testing.T) {
	ownerHTML := LinkPage(OwnerPath, "nonce-1")
	inviteHTML := InviteLinkPage(InvitePath, "nonce-2")

	for name, html := range map[string]string{"owner": ownerHTML, "invite": inviteHTML} {
		if !strings.Contains(html, "<title>PiG Roam</title>") {
			t.Fatalf("%s link page missing <title>PiG Roam</title>", name)
		}
		if !strings.Contains(html, "Continue to PiG Roam") {
			t.Fatalf("%s link page missing PiG Roam continue CTA", name)
		}
		if strings.Contains(html, "Pi Roam") || strings.Contains(html, "Continue to Pi<") || strings.Contains(html, "open Pi at") {
			t.Fatalf("%s link page contains unbranded Pi / Pi Roam copy", name)
		}
	}
	for k, msg := range EnglishMessages {
		if strings.Contains(msg, "Pi Roam") || strings.Contains(msg, "to Pi.") || strings.HasSuffix(msg, "to Pi") || strings.Contains(msg, "open Pi ") || strings.Contains(msg, "use Pi ") {
			t.Fatalf("EnglishMessages[%q] = %q contains unbranded Pi copy; want PiG Roam", k, msg)
		}
	}
}
