package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamauth"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/secrets"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/store"
	chordhttp "github.com/Pi-in-Go/PiG/chord/nextnode/http"
	chordsqlitenode "github.com/Pi-in-Go/PiG/chord/sqlite/node"
	"github.com/Pi-in-Go/PiG/mcp/oauth"
)

func attemptAuthURLAndPrompt(ref *host.Reference) (status, attemptID, authURL, promptID string) {
	v, err := ref.Member("attempt").Value()
	if err != nil {
		return "", "", "", ""
	}
	obj, _ := v.(*delta.JsonObject)
	if obj == nil {
		return "", "", "", ""
	}
	status = jsonStringValue(obj, "status")
	attemptID = jsonStringValue(obj, "attempt")
	if pObj, _ := obj.Value("prompt").(*delta.JsonObject); pObj != nil {
		promptID = jsonStringValue(pObj, "prompt")
	}
	if notices, ok := obj.Value("notices").([]any); ok {
		for _, item := range notices {
			if nObj, _ := item.(*delta.JsonObject); nObj != nil {
				if jsonStringValue(nObj, "type") == "auth_url" {
					authURL = jsonStringValue(nObj, "url")
				}
			}
		}
	}
	return status, attemptID, authURL, promptID
}

// Covers credential.go (`SecretOAuthStore`, `EncodeCredential`, `PiDocuments`) over real Secrets vault.
func TestSecretOAuthStoreVaultRoundTripAndRefreshLock(t *testing.T) {
	ctx := context.Background()
	env := newMcpFullTestEnv(t, ServerFacetOptions{})

	if !PiDocuments.ListsRedirectURL("http://127.0.0.1:41234/callback") ||
		!PiDocuments.ListsRedirectURL("http://localhost:8080/callback") ||
		PiDocuments.ListsRedirectURL("http://example.com/callback") ||
		PiDocuments.ListsRedirectURL("https://127.0.0.1/callback") {
		t.Fatalf("unexpected PiDocuments.ListsRedirectURL checks")
	}

	secretsRef, err := env.host.Get(ctx, secrets.Secrets, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		t.Fatalf("Get Secrets: %v", err)
	}
	defer secretsRef.Release()
	sc := secrets.NewSecretsClient(secretsRef)

	initBytes, err := EncodeCredential(oauth.McpOAuthState{})
	if err != nil {
		t.Fatal(err)
	}
	tok1, _, err := sc.Put(ctx, "srv-cred", initBytes)
	if err != nil {
		t.Fatalf("Put initial cred: %v", err)
	}

	store1 := NewSecretOAuthStore(ctx, sc, "srv-cred", tok1)
	loaded0, err := store1.Load(ctx)
	if err != nil {
		t.Fatalf("Load initial: %v", err)
	}
	if loaded0.Tokens != nil || loaded0.ClientInformation != nil {
		t.Fatalf("expected empty initial state, got %+v", loaded0)
	}

	wantState := oauth.McpOAuthState{
		ClientInformation: &oauth.OAuthClientInformationFull{
			ClientID:     "client-xyz",
			RedirectURIs: []string{"http://127.0.0.1/callback"},
		},
		Tokens: &oauth.OAuthTokens{
			AccessToken:  "acc-secret-1",
			RefreshToken: "ref-secret-1",
			TokenType:    "Bearer",
		},
	}
	if err := store1.Save(ctx, wantState); err != nil {
		t.Fatalf("Save state: %v", err)
	}

	store2 := NewSecretOAuthStore(ctx, sc, "srv-cred", tok1)
	loaded1, err := store2.Load(ctx)
	if err != nil {
		t.Fatalf("Load saved state: %v", err)
	}
	if loaded1.Tokens == nil || loaded1.Tokens.AccessToken != "acc-secret-1" ||
		loaded1.Tokens.RefreshToken != "ref-secret-1" ||
		loaded1.ClientInformation == nil || loaded1.ClientInformation.ClientID != "client-xyz" {
		t.Fatalf("loaded state mismatch: %+v", loaded1)
	}

	// Verify WithRefreshLock serializes concurrent callers without overlap.
	locked := make(chan struct{})
	release := make(chan struct{})
	secondEntered := make(chan struct{})
	doneFirst := make(chan error, 1)
	doneSecond := make(chan error, 1)
	go func() {
		doneFirst <- store1.WithRefreshLock(ctx, func(context.Context) error {
			close(locked)
			<-release
			return nil
		})
	}()
	<-locked
	go func() {
		doneSecond <- store1.WithRefreshLock(ctx, func(context.Context) error {
			close(secondEntered)
			return nil
		})
	}()
	select {
	case <-secondEntered:
		close(release)
		t.Fatalf("second WithRefreshLock entered concurrently while first held lock")
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	if err := <-doneFirst; err != nil {
		t.Fatalf("first WithRefreshLock failed: %v", err)
	}
	if err := <-doneSecond; err != nil {
		t.Fatalf("second WithRefreshLock failed: %v", err)
	}
}

// Ports apps/p4/plugins/mcp/test/sign-in.test.ts:
// full OAuth 401 -> loopback/paste sign-in -> Secrets vault -> refresh rotation ->
// refused refresh -> signIn refusal guards -> signOut & startup secret sweep.
func TestSignInFullOAuthLifecycleErrorsAndSweep(t *testing.T) {
	ctx := context.Background()
	router := newFakeFetchRouter()

	mcpSrv := newFakeHTTPMCPServer(t, fakeHTTPMCPOpts{
		Router:        router,
		ExpectedToken: "access-2",
	})
	oauthSrv := newFakeOAuthServer(t, router, mcpSrv.URL())
	mcpSrv.SetWWWAuth(fmt.Sprintf(`Bearer resource_metadata="%s", scope="mcp:tools"`, oauthSrv.ResourceMetadataURL()))

	otherMCP := newFakeHTTPMCPServer(t, fakeHTTPMCPOpts{Router: router})

	env := newMcpFullTestEnv(t, ServerFacetOptions{
		ConnectionOptions: ConnectionOptions{HTTPFetch: router},
		SignInFlowOptions: SignInFlowOptions{Fetch: router},
	})
	ownerP := env.ownerPrincipal()
	shortTimeout := 3 * time.Second

	httpID := env.makeMCPServerAsOwner(t, "oauth-srv", map[string]any{"kind": "http", "url": mcpSrv.URL()})
	otherID := env.makeMCPServerAsOwner(t, "other-srv", map[string]any{"kind": "http", "url": otherMCP.URL()})

	// Hold an unrelated flow attempt in AuthCredentialSignIns to test `otherFlow` refusal.
	authAdminRef, err := env.host.Get(ctx, roamauth.CredentialSignIns, delta.JsonObjectOf("person", env.ownerID), host.GetOptions{})
	if err != nil {
		t.Fatalf("Get CredentialSignIns: %v", err)
	}
	defer authAdminRef.Release()
	otherFlowAttemptRaw, err := authAdminRef.Call("hold", delta.JsonObjectOf(
		"flow", "other.flow",
		"credential", delta.JsonObjectOf("token", "x"),
	), ctx)
	if err != nil {
		t.Fatalf("hold other.flow: %v", err)
	}
	otherFlowAttempt, _ := otherFlowAttemptRaw.(string)

	// 1. Server gets 401 -> status "signIn" -> challenge recorded on McpConnection.
	if _, err := env.host.Root(func(rc host.Ctx) (any, error) {
		srvRef, err := rc.Get(McpServerKind.Contract, env.mcpRefParams(httpID), host.GetOptions{ReadyTimeout: &shortTimeout})
		if err != nil {
			return nil, fmt.Errorf("Get httpID: %w", err)
		}
		defer srvRef.Release()

		if err := waitUntilErr(5*time.Second, func() bool {
			return readMemberStatusKind(srvRef) == "signIn"
		}, "expected 401 server to enter signIn status"); err != nil {
			return nil, fmt.Errorf("%w: %s", err, readMemberStatusDebug(srvRef))
		}

		// Calling signIn with another flow's attempt is refused (`otherFlow`).
		if _, err := srvRef.Call("signIn", delta.JsonObjectOf("attempt", otherFlowAttempt), ctx); err == nil {
			return nil, errors.New("expected signIn with other.flow attempt to be refused")
		}

		// Start MCP OAuth loopback+paste flow via CredentialSignIn.
		signInRef, err := rc.Get(roamauth.CredentialSignIn, delta.NewJsonObject(0), host.GetOptions{ReadyTimeout: &shortTimeout})
		if err != nil {
			return nil, fmt.Errorf("Get CredentialSignIn: %w", err)
		}
		defer signInRef.Release()

		attRaw, err := srvRef.Call("startSignIn", delta.JsonObjectOf(
			"method", MethodOAuthLoopback,
		), ctx)
		if err != nil {
			return nil, fmt.Errorf("srvRef.startSignIn: %w", err)
		}
		attID, _ := attRaw.(string)

		var authURL, promptID string
		if err := waitUntilErr(5*time.Second, func() bool {
			_, id, u, p := attemptAuthURLAndPrompt(signInRef)
			if id == attID && u != "" && p != "" {
				authURL, promptID = u, p
				return true
			}
			return false
		}, "expected auth_url notice and paste prompt"); err != nil {
			return nil, err
		}

		callbackURL, err := oauthSrv.IssueRedirectFromAuthorizeURL(authURL)
		if err != nil {
			return nil, fmt.Errorf("IssueRedirectFromAuthorizeURL: %w", err)
		}
		if _, err := signInRef.Call("answer", delta.JsonObjectOf("prompt", promptID, "value", callbackURL), ctx); err != nil {
			return nil, fmt.Errorf("CredentialSignIn.answer: %w", err)
		}
		if err := waitUntilErr(5*time.Second, func() bool {
			st, id, _, _ := attemptAuthURLAndPrompt(signInRef)
			return id == attID && st == "done"
		}, "expected sign-in attempt to finish (status=done)"); err != nil {
			return nil, err
		}

		// Wrong server cannot adopt attempt started for httpID!
		otherRef, err := rc.Get(McpServerKind.Contract, env.mcpRefParams(otherID), host.GetOptions{ReadyTimeout: &shortTimeout})
		if err != nil {
			return nil, err
		}
		defer otherRef.Release()
		if _, err := otherRef.Call("signIn", delta.JsonObjectOf("attempt", attID), ctx); err == nil {
			return nil, errors.New("expected wrong server signIn(attID) to be refused")
		}

		// Correct server adopts attempt via McpServer.signIn -> connected with Bearer access-2!
		if _, err := srvRef.Call("signIn", delta.JsonObjectOf("attempt", attID), ctx); err != nil {
			return nil, fmt.Errorf("srvRef.signIn: %w", err)
		}
		if err := waitUntilErr(5*time.Second, func() bool {
			si, _ := srvRef.Member("signedIn").Value()
			return si == true && readMemberStatusKind(srvRef) == "connected"
		}, "expected signedIn=true and connected status"); err != nil {
			return nil, fmt.Errorf("%w: %s", err, readMemberStatusDebug(srvRef))
		}
		if !slices.Contains(mcpSrv.AuthHeaders(), "Bearer access-2") {
			return nil, fmt.Errorf("expected Bearer access-2, got %v", mcpSrv.AuthHeaders())
		}

		// 2. Token refresh + refresh-token rotation:
		// Server rejects access-2 with 401 on reconnect -> RefreshStoredTokens rotates to access-3 + refresh-3!
		mcpSrv.SetExpectedToken("access-3")
		if _, err := srvRef.Call("reconnect", nil, ctx); err != nil {
			return nil, fmt.Errorf("reconnect for refresh rotation: %w", err)
		}
		if err := waitUntilErr(5*time.Second, func() bool {
			return slices.Contains(mcpSrv.AuthHeaders(), "Bearer access-3") &&
				readMemberStatusKind(srvRef) == "connected"
		}, "expected automatic 401 refresh rotation to Bearer access-3"); err != nil {
			return nil, fmt.Errorf("%w: headers=%v status=%s", err, mcpSrv.AuthHeaders(), readMemberStatusDebug(srvRef))
		}

		// 3. Refused refresh puts status back in signIn!
		oauthSrv.SetRefuseRefresh(true)
		mcpSrv.SetExpectedToken("access-never")
		if _, err := srvRef.Call("reconnect", nil, ctx); err != nil {
			return nil, fmt.Errorf("reconnect for refused refresh: %w", err)
		}
		if err := waitUntilErr(5*time.Second, func() bool {
			return readMemberStatusKind(srvRef) == "signIn"
		}, "expected refused refresh to enter signIn status"); err != nil {
			return nil, fmt.Errorf("%w: %s", err, readMemberStatusDebug(srvRef))
		}

		// 4. Starting an attempt and then moving transport URL causes signIn refusal (`addressChanged`),
		// and `signOut` clears stored token cleanly.
		oauthSrv.SetRefuseRefresh(false)
		mcpSrv2 := newFakeHTTPMCPServer(t, fakeHTTPMCPOpts{
			Router:        router,
			ExpectedToken: "access-2",
		})
		mcpSrv2.SetWWWAuth(fmt.Sprintf(`Bearer resource_metadata="%s"`, oauthSrv.ResourceMetadataURL()))

		att2Raw, err := srvRef.Call("startSignIn", delta.JsonObjectOf(
			"method", MethodOAuthLoopback,
		), ctx)
		if err != nil {
			return nil, err
		}
		att2, _ := att2Raw.(string)
		var authURL2, promptID2 string
		if err := waitUntilErr(5*time.Second, func() bool {
			_, id, u, p := attemptAuthURLAndPrompt(signInRef)
			if id == att2 && u != "" && p != "" {
				authURL2, promptID2 = u, p
				return true
			}
			return false
		}, "expected second auth_url + prompt"); err != nil {
			return nil, err
		}
		cb2, err := oauthSrv.IssueRedirectFromAuthorizeURL(authURL2)
		if err != nil {
			return nil, err
		}
		if _, err := signInRef.Call("answer", delta.JsonObjectOf("prompt", promptID2, "value", cb2), ctx); err != nil {
			return nil, err
		}
		if err := waitUntilErr(5*time.Second, func() bool {
			st, id, _, _ := attemptAuthURLAndPrompt(signInRef)
			return id == att2 && st == "done"
		}, "expected second attempt done"); err != nil {
			return nil, err
		}

		// Move transport to mcpSrv2 while att2 was signed at mcpSrv's URL!
		if _, err := srvRef.Call("setTransport", delta.JsonObjectOf(
			"transport", delta.JsonObjectOf("kind", "http", "url", mcpSrv2.URL()),
		), ctx); err != nil {
			return nil, err
		}
		if _, err := srvRef.Call("signIn", delta.JsonObjectOf("attempt", att2), ctx); err == nil {
			return nil, errors.New("expected signIn with stale URL attempt (addressChanged) to be refused")
		}
		if si, _ := srvRef.Member("signedIn").Value(); si != false {
			return nil, fmt.Errorf("expected signedIn=false after setTransport, got %v", si)
		}
		return nil, nil
	}, ctx, host.RootOptions{Principal: ownerP}); err != nil {
		t.Fatal(err)
	}

	// 5. Startup secret sweep (`sweepServerSecrets`):
	// Deposit a valid secret token and an orphaned secret token on otherID, then reload host.
	secretsRef, err := env.host.Get(ctx, secrets.Secrets, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	sc := secrets.NewSecretsClient(secretsRef)
	validBytes, _ := EncodeCredential(oauth.McpOAuthState{Tokens: &oauth.OAuthTokens{AccessToken: "kept"}})
	keepTok, _, err := sc.Put(ctx, otherID, validBytes)
	if err != nil {
		secretsRef.Release()
		t.Fatal(err)
	}
	orphanTok, _, err := sc.Put(ctx, otherID, []byte(`{"stale":true}`))
	if err != nil {
		secretsRef.Release()
		t.Fatal(err)
	}
	secretsRef.Release()

	storeRef, err := env.host.Get(ctx, McpStore, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	okSet, err := storeRef.Call("setToken", delta.JsonObjectOf("server", otherID, "token", keepTok, "url", otherMCP.URL()), ctx)
	storeRef.Release()
	if err != nil || okSet != true {
		t.Fatalf("setToken keepTok = (%v, %v)", okSet, err)
	}

	env.reload(t)

	// After reload, orphanTok is swept from Vault while keepTok remains readable!
	secretsRef2, err := env.host.Get(ctx, secrets.Secrets, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer secretsRef2.Release()
	sc2 := secrets.NewSecretsClient(secretsRef2)
	if _, _, err := sc2.Get(ctx, otherID, keepTok); err != nil {
		t.Fatalf("expected kept token %q to survive startup sweep: %v", keepTok, err)
	}
	if _, _, err := sc2.Get(ctx, otherID, orphanTok); err == nil {
		t.Fatalf("expected orphaned token %q to be removed by startup sweep", orphanTok)
	}
}

// Ports apps/p4/plugins/mcp/test/https-sign-in.test.ts:
// verifies ServeMcpOAuth route admissions, cross-site callback CSP/headers, replay safety,
// and the HTTPS return-to-Pi OAuth completion flow.
func TestMcpOAuthHTTPEndpointsAndHttpsReturnFlow(t *testing.T) {
	ctx := context.Background()
	router := newFakeFetchRouter()

	mcpSrv := newFakeHTTPMCPServer(t, fakeHTTPMCPOpts{
		Router:        router,
		ExpectedToken: "access-2",
	})
	oauthSrv := newFakeOAuthServer(t, router, mcpSrv.URL())
	mcpSrv.SetWWWAuth(fmt.Sprintf(`Bearer resource_metadata="%s"`, oauthSrv.ResourceMetadataURL()))

	env2, comp2, setPrincipalMap := newOAuthHTTPTestHarness(t, router)
	ownerP := env2.ownerPrincipal()
	guestID, err := env2.world.CreatePerson("Guest", things.ManualSource(), false)
	if err != nil {
		t.Fatal(err)
	}
	if err := env2.world.PutIn(things.PersonCaller(env2.ownerID), env2.piWS, things.PersonParty(guestID), things.ManualSource()); err != nil {
		t.Fatal(err)
	}
	guestP := base.PersonPrincipal(base.PersonId(guestID), "Guest", "signin-guest")
	setPrincipalMap(map[string]data.Principal{
		"owner": ownerP,
		"guest": guestP,
	})

	httpID := env2.makeMCPServerAsOwner(t, "https-oauth-srv", map[string]any{"kind": "http", "url": mcpSrv.URL()})
	// Grant guest `read` only on httpID (no `edit`).
	if err := env2.world.SetTick(things.PersonCaller(env2.ownerID), things.TickInput{
		Workspace: env2.piWS,
		Thing:     httpID,
		Party:     things.PersonParty(guestID),
		Tick:      "read",
		Gives:     boolPtr(true),
	}); err != nil {
		t.Fatal(err)
	}

	// Hold McpServer open until startURLHttps runs (just as the UI settings page holds the server)
	// so McpConnection remains live with its captured 401 WWW-Authenticate challenge.
	shortTimeout := 3 * time.Second
	keepRef, err := env2.host.Get(ctx, McpServerKind.Contract, env2.mcpRefParams(httpID), host.GetOptions{ReadyTimeout: &shortTimeout})
	if err != nil {
		t.Fatal(err)
	}
	defer keepRef.Release()
	waitUntil(t, 5*time.Second, func() bool {
		return readMemberStatusKind(keepRef) == "signIn"
	}, "expected signIn status before HTTP start")

	doFetch := func(method, rawURL, hdrPerson string) *http.Response {
		req, reqErr := http.NewRequest(method, rawURL, nil)
		if reqErr != nil {
			t.Fatal(reqErr)
		}
		u, _ := url.Parse(rawURL)
		req.Host = u.Host
		if hdrPerson != "" {
			req.Header.Set("X-Test-Person", hdrPerson)
		}
		// Satisfy Chord HTTP origin check for same-origin POSTs.
		if method == http.MethodPost {
			req.Header.Set("Origin", u.Scheme+"://"+u.Host)
		}
		return comp2.Fetch(req, chordhttp.Connection{
			LocalAddress:  "127.0.0.1",
			LocalPort:     443,
			RemoteAddress: "127.0.0.1",
		})
	}

	startURLHttps := fmt.Sprintf("https://app.example.test%s/%s/%s", OAuthStartPath, env2.piWS, httpID)
	startURLCleartext := fmt.Sprintf("http://127.0.0.1%s/%s/%s", OAuthStartPath, env2.piWS, httpID)

	// 1. Cleartext HTTP start -> 403 Forbidden.
	respClear := doFetch(http.MethodPost, startURLCleartext, "owner")
	_ = respClear.Body.Close()
	if respClear.StatusCode != http.StatusForbidden {
		t.Fatalf("cleartext start status = %d, want 403", respClear.StatusCode)
	}

	// 2. Unauthenticated start -> 401/403.
	respAnon := doFetch(http.MethodPost, startURLHttps, "")
	_ = respAnon.Body.Close()
	if respAnon.StatusCode != http.StatusUnauthorized && respAnon.StatusCode != http.StatusForbidden {
		t.Fatalf("anonymous start status = %d, want 401/403", respAnon.StatusCode)
	}

	// 3. Guest with only `read` (no `edit`) -> 403 Forbidden.
	respGuest := doFetch(http.MethodPost, startURLHttps, "guest")
	_ = respGuest.Body.Close()
	if respGuest.StatusCode != http.StatusForbidden {
		t.Fatalf("guest start status = %d, want 403", respGuest.StatusCode)
	}

	// 4. Unknown thing -> 403 Forbidden.
	respUnknown := doFetch(http.MethodPost, fmt.Sprintf("https://app.example.test%s/%s/no-such-thing", OAuthStartPath, env2.piWS), "owner")
	_ = respUnknown.Body.Close()
	if respUnknown.StatusCode != http.StatusForbidden && respUnknown.StatusCode != http.StatusBadRequest {
		t.Fatalf("unknown thing status = %d, want 403/400", respUnknown.StatusCode)
	}

	// 5. Authenticated owner over HTTPS -> 200 JSON {"attempt": "..."}.
	respStart := doFetch(http.MethodPost, startURLHttps, "owner")
	bodyBytes, _ := io.ReadAll(respStart.Body)
	_ = respStart.Body.Close()
	if respStart.StatusCode != http.StatusOK {
		t.Fatalf("HTTPS owner start status = %d body=%s, want 200", respStart.StatusCode, string(bodyBytes))
	}
	var startedAttempt string
	_ = json.Unmarshal(bodyBytes, &startedAttempt)
	if startedAttempt == "" {
		t.Fatalf("expected non-empty attempt id in JSON body %q", string(bodyBytes))
	}

	// 6. Wait for open_url notice (carrying HTTPS callback URL), simulate OAuth server callback,
	// send cross-site GET callback (no X-Test-Person!), verify CSP + headers + completion!
	var authURL string
	if _, err := env2.host.Root(func(rc host.Ctx) (any, error) {
		signInRef, err := rc.Get(roamauth.CredentialSignIn, delta.NewJsonObject(0), host.GetOptions{ReadyTimeout: &shortTimeout})
		if err != nil {
			return nil, err
		}
		defer signInRef.Release()
		if err := waitUntilErr(5*time.Second, func() bool {
			_, id, u, _ := attemptAuthURLAndPrompt(signInRef)
			if id == startedAttempt && u != "" {
				authURL = u
				return true
			}
			return false
		}, "expected HTTPS attempt auth_url notice"); err != nil {
			v, vErr := signInRef.Member("attempt").Value()
			return nil, fmt.Errorf("%w: attempt=%s err=%v", err, mustMarshalJSON(v), vErr)
		}
		return nil, nil
	}, ctx, host.RootOptions{Principal: ownerP}); err != nil {
		t.Fatal(err)
	}

	redirCallbackURL, err := oauthSrv.IssueRedirectFromAuthorizeURL(authURL)
	if err != nil {
		t.Fatalf("IssueRedirectFromAuthorizeURL: %v", err)
	}
	if !strings.HasPrefix(redirCallbackURL, "https://app.example.test"+OAuthCallbackPath) {
		t.Fatalf("unexpected HTTPS redirect URL %q", redirCallbackURL)
	}

	respCB := doFetch(http.MethodGet, redirCallbackURL, "")
	cbBodyBytes, _ := io.ReadAll(respCB.Body)
	_ = respCB.Body.Close()
	if respCB.StatusCode != http.StatusOK || !strings.Contains(string(cbBodyBytes), "has the server's answer") {
		t.Fatalf("callback response status=%d body=%s", respCB.StatusCode, string(cbBodyBytes))
	}
	if respCB.Header.Get("Cache-Control") != "no-store" ||
		respCB.Header.Get("Referrer-Policy") != "no-referrer" ||
		respCB.Header.Get("Content-Security-Policy") != "default-src 'none'; frame-ancestors 'none'; sandbox" {
		t.Fatalf("unexpected callback security headers: %+v", respCB.Header)
	}

	// Replaying the same callback code/state does NOT match an active return.
	respReplay := doFetch(http.MethodGet, redirCallbackURL, "")
	replayBytes, _ := io.ReadAll(respReplay.Body)
	_ = respReplay.Body.Close()
	if !strings.Contains(string(replayBytes), "couldn't finish signing in") {
		t.Fatalf("expected replay callback message, got %q", string(replayBytes))
	}

	// Missing query returns 400.
	respBadCB := doFetch(http.MethodGet, "https://app.example.test"+OAuthCallbackPath, "")
	_ = respBadCB.Body.Close()
	if respBadCB.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad callback status = %d, want 400", respBadCB.StatusCode)
	}

	// Wait for CredentialSignIn attempt to complete, then adopt via McpServer.signIn -> connected!
	if _, err := env2.host.Root(func(rc host.Ctx) (any, error) {
		signInRef, err := rc.Get(roamauth.CredentialSignIn, delta.NewJsonObject(0), host.GetOptions{ReadyTimeout: &shortTimeout})
		if err != nil {
			return nil, err
		}
		defer signInRef.Release()
		if err := waitUntilErr(5*time.Second, func() bool {
			st, id, _, _ := attemptAuthURLAndPrompt(signInRef)
			return id == startedAttempt && st == "done"
		}, "expected HTTPS callback attempt to complete"); err != nil {
			return nil, err
		}

		srvRef, err := rc.Get(McpServerKind.Contract, env2.mcpRefParams(httpID), host.GetOptions{ReadyTimeout: &shortTimeout})
		if err != nil {
			return nil, err
		}
		defer srvRef.Release()
		if _, err := srvRef.Call("signIn", delta.JsonObjectOf("attempt", startedAttempt), ctx); err != nil {
			return nil, fmt.Errorf("HTTPS signIn adopt: %w", err)
		}
		if err := waitUntilErr(5*time.Second, func() bool {
			return readMemberStatusKind(srvRef) == "connected"
		}, "expected HTTPS-signed-in server to connect"); err != nil {
			return nil, fmt.Errorf("%w: %s", err, readMemberStatusDebug(srvRef))
		}
		return nil, nil
	}, ctx, host.RootOptions{Principal: ownerP}); err != nil {
		t.Fatal(err)
	}
}

func newOAuthHTTPTestHarness(t *testing.T, router *fakeFetchRouter) (*mcpFullTestEnv, *chordhttp.HttpComponent, func(map[string]data.Principal)) {
	t.Helper()
	ctx := context.Background()
	var (
		pMapMu syncMapPrincipals
		comp   *chordhttp.HttpComponent
	)

	// We build the HttpComponent lazily inside a setup wrapper using the same pattern as mcpFullTestEnv.
	dir := t.TempDir()
	dataDir := filepath.Join(dir, "data")
	dbPath := filepath.Join(dir, "chord.sqlite")
	worldPath := filepath.Join(dir, "things.sqlite")
	vaultID := secrets.ThingID("vault-http-1")

	w, err := things.OpenWorld(worldPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := secrets.ProvisionFileVaultKey(dataDir, vaultID); err != nil {
		_ = w.Close()
		t.Fatal(err)
	}

	env := &mcpFullTestEnv{
		t:         t,
		dir:       dir,
		dataDir:   dataDir,
		dbPath:    dbPath,
		worldPath: worldPath,
		vaultID:   vaultID,
		world:     w,
		ownerID:   w.MachineOwner(),
		piWS:      w.Pi(),
		mcpOpts: ServerFacetOptions{
			ConnectionOptions:   ConnectionOptions{HTTPFetch: router},
			SignInFlowOptions:   SignInFlowOptions{Fetch: router},
			RegisterOAuthRoutes: true,
		},
	}

	// Open DB & host directly so chordhttp.CreateHttp receives `h`.
	db, err := chordsqlitenode.OpenNodeSqliteDatabase(dbPath, chordsqlitenode.NodeSqliteDatabaseOptions{})
	if err != nil {
		_ = w.Close()
		t.Fatal(err)
	}
	cs, err := store.OpenStore(store.SqliteBackend(db), ctx, store.StoreOptions{})
	if err != nil {
		_ = w.Close()
		t.Fatal(err)
	}
	srvAddr := base.ServerAddress()
	h, err := host.CreateHost(host.HostOptions{
		Address:      &srvAddr,
		Principal:    base.ServerPrincipalValue,
		PrincipalKey: base.PrincipalKeyFunc,
		Store:        cs,
		OnError: func(he host.HostError) {
			t.Logf("http host error: %s %+v", he.Kind, he)
		},
	})
	if err != nil {
		_ = cs.Close(ctx)
		_ = w.Close()
		t.Fatal(err)
	}
	comp = chordhttp.CreateHttp(h, chordhttp.HttpOptions{
		OnError: func(he chordhttp.HttpError) {
			t.Logf("chordhttp error: %+v", he)
		},
	}, ctx)

	rt := &base.ServerRuntime{Host: h, DataDir: dataDir}
	httpAuthFacet := host.DefineFacet(func(_ host.FacetHost, self host.FacetSelf) error {
		if err := self.Contribute(base.EraseRegistry(chordhttp.Http), chordhttp.HttpContribution{
			Hosts: []string{"app.example.test"},
		}); err != nil {
			return err
		}
		return self.Contribute(
			base.EraseRegistry(chordhttp.Authenticators),
			chordhttp.Authenticator(func(_ context.Context, r chordhttp.HttpRequest) (data.Principal, error) {
				if hdr, ok := chordhttp.HeaderGet(r.Headers(), "X-Test-Person"); ok && hdr != "" {
					return pMapMu.get(hdr), nil
				}
				return nil, nil
			}),
		)
	})
	infraFacet := host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
		return secrets.ServeLocalSecretRecords(fh, secrets.LocalSecretRecordsOptions{})
	})
	secretsFacet := host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
		return secrets.ServeServerFacet(fh, secrets.ServerFacetOptions{
			DataDir:     func() string { return dataDir },
			FileVaultID: func() secrets.ThingID { return vaultID },
		})
	})
	authFacet := host.DefineFacet(func(fh host.FacetHost, self host.FacetSelf) error {
		return roamauth.ServeServerFacet(fh, self)
	})
	mcpOpts := env.mcpOpts
	mcpOpts.World = w
	mcpOpts.GetHost = func() host.Host { return h }
	mcpFacet := host.DefineFacet(func(fh host.FacetHost, self host.FacetSelf) error {
		return ServeServerFacet(fh, self, mcpOpts)
	})

	report, err := h.Load([]host.HostFacet{
		{Name: "p4.server", Facet: base.ServerCoreFacet(rt, nil)},
		{Name: "chord.http", Facet: comp.Facet()},
		{Name: "test.http-auth", Facet: httpAuthFacet},
		{Name: "test.infra", Facet: infraFacet},
		{Name: secrets.PluginName, Facet: secretsFacet},
		{Name: roamauth.PluginName, Facet: authFacet},
		{Name: PluginName, Facet: mcpFacet},
	}, ctx)
	if err != nil || len(report.Failed) > 0 {
		comp.Close(ctx)
		_ = h.Close(ctx)
		_ = cs.Close(ctx)
		_ = w.Close()
		t.Fatalf("Load http harness: err=%v failed=%+v", err, report.Failed)
	}
	env.host = h
	env.store = cs
	t.Cleanup(func() {
		comp.Close(ctx)
		_ = h.Close(ctx)
		_ = cs.Close(ctx)
		_ = w.Close()
	})
	return env, comp, pMapMu.set
}

type syncMapPrincipals struct {
	mu sync.RWMutex
	m  map[string]data.Principal
}

func (s *syncMapPrincipals) set(m map[string]data.Principal) {
	s.mu.Lock()
	s.m = m
	s.mu.Unlock()
}

func (s *syncMapPrincipals) get(k string) data.Principal {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.m == nil {
		return nil
	}
	return s.m[k]
}
