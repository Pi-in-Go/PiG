// SPDX-License-Identifier: MIT

package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	goruntime "runtime"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/signin"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/transport"
)

var trustedInProduction = trustedCaller

// Most tests are about what lies behind the sign-in, and call over a loopback address without one. The tests of the
// sign-in itself put the real rule back.
func init() {
	trustedCaller = func(r *http.Request) bool {
		if _, ok := transport.IdentityFromContext(r.Context()); ok {
			return false
		}
		return r.RemoteAddr == "" || isLoopbackRemoteAddr(r.RemoteAddr)
	}
}

func requireSignIn(t *testing.T) {
	t.Helper()
	loose := trustedCaller
	trustedCaller = trustedInProduction
	t.Cleanup(func() { trustedCaller = loose })
}

// call asks a real server over a loopback connection, as another program on this computer would.
func call(t *testing.T, ts *httptest.Server, method, path, token, body string) (int, map[string]any) {
	t.Helper()
	req, err := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", ts.URL)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := ts.Client().Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return res.StatusCode, out
}

func TestEveryRouteWantsASignInOnThisComputer(t *testing.T) {
	ts, srv, _, _ := setupSkinExtrasTestServer(t, false)
	requireSignIn(t)
	asked := 0
	for _, route := range srv.RegisteredRoutes() {
		if route.Audience == AudiencePublic {
			continue
		}
		path := strings.NewReplacer("{", "", "}", "").Replace(route.Pattern)
		if strings.HasSuffix(path, "/") {
			path += "x"
		}
		for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
			for _, token := range []string{"", "made-up.token"} {
				if code, body := call(t, ts, method, path, token, "{}"); code != http.StatusUnauthorized && code != http.StatusForbidden {
					t.Errorf("%s %s with sign-in %q: %d %v", method, path, token, code, body)
				}
				asked++
			}
		}
	}
	if asked < 500 {
		t.Fatalf("only %d requests asked", asked)
	}
	if code, body := call(t, ts, http.MethodGet, "/api/fleet", "", ""); code != http.StatusUnauthorized || !strings.Contains(body["error"].(string), "owner-link") {
		t.Fatalf("the refusal says how to sign in: %d %v", code, body)
	}
	if _, body := call(t, ts, http.MethodGet, "/api/health", "", ""); len(body) != 1 || body["ok"] != true {
		t.Fatalf("anyone may learn that PiG Roam is there, and no more: %v", body)
	}
	if _, body := call(t, ts, http.MethodGet, "/api/signin?reveal=1", "", ""); body["signedIn"] != false || body["hasOwnerLink"] != false || body["ownerLink"] != nil {
		t.Fatalf("a caller that is not signed in: %v", body)
	}
}

func TestTheOwnerLinkSignsInOnceOnThisComputer(t *testing.T) {
	ts, srv, _, _ := setupSkinExtrasTestServer(t, false)
	requireSignIn(t)
	rt := srv.cfg.Runtime
	if err := rt.SetListening(ts.Listener.Addr().(*net.TCPAddr), ts.URL); err != nil {
		t.Fatal(err)
	}
	redeem := func(link string) (int, string) {
		page, token, ok := strings.Cut(link, "#")
		if !ok || page != ts.URL+"/_pig-roam/sign-in/owner/" {
			t.Fatalf("the link leads to %q, not to the page's own server %s", page, ts.URL)
		}
		code, body := call(t, ts, http.MethodPost, "/_pig-roam/sign-in/owner/", "", `{"token":"`+token+`"}`)
		signIn, _ := body["token"].(string)
		return code, signIn
	}
	link, err := rt.NewOwnerLink()
	if err != nil {
		t.Fatal(err)
	}
	code, token := redeem(link)
	if code != http.StatusOK || token == "" {
		t.Fatalf("the link: %d %q", code, token)
	}
	if code, _ := redeem(link); code != http.StatusForbidden {
		t.Fatalf("the link a second time: %d", code)
	}
	for _, path := range []string{"/api/runtime", "/api/things/workspaces", "/_p4/signed-in"} {
		if code, body := call(t, ts, http.MethodGet, path, token, ""); code != http.StatusOK {
			t.Fatalf("%s signed in: %d %v", path, code, body)
		}
	}
	if _, body := call(t, ts, http.MethodGet, "/api/health", token, ""); body["service"] != "pig-roam" {
		t.Fatalf("the owner's health: %v", body)
	}
	_, body := call(t, ts, http.MethodGet, "/api/signin?reveal=1", token, "")
	another, _ := body["ownerLink"].(string)
	if code, other := redeem(another); code != http.StatusOK || other == token {
		t.Fatalf("a link made on the page: %d", code)
	}
	if code, _ := call(t, ts, http.MethodPost, "/_p4/sign-out", token, "{}"); code >= 300 {
		t.Fatalf("sign out: %d", code)
	}
	if code, _ := call(t, ts, http.MethodGet, "/api/runtime", token, ""); code != http.StatusUnauthorized {
		t.Fatalf("after signing out: %d", code)
	}
}

// The sign-in page is shown before anything else, so each file it links has to be served to anyone, as what it is.
func TestTheSignInPagesFilesAreServed(t *testing.T) {
	page := signin.LinkPage(signin.OwnerPath, "nonce")
	links := regexp.MustCompile(`<link rel="(?:stylesheet|icon)"[^>]* href="([^"]+)"`).FindAllStringSubmatch(page, -1)
	if len(links) != 4 {
		t.Fatalf("the page links %d files, want its icon, typeface, theme and own styles", len(links))
	}
	ts, _, _, _ := setupSkinExtrasTestServer(t, false)
	requireSignIn(t)
	for _, link := range links {
		if !strings.HasPrefix(link[1], "/") {
			continue // link.css, beside the page: the plugin host's, tested with the provider
		}
		res, err := ts.Client().Get(ts.URL + link[1])
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		want := "text/css; charset=utf-8"
		if strings.HasSuffix(link[1], ".png") {
			want = "image/png"
		}
		if got := res.Header.Get("Content-Type"); res.StatusCode != http.StatusOK || got != want || len(body) == 0 {
			t.Errorf("GET %s = %d %s, want 200 %s", link[1], res.StatusCode, got, want)
		}
	}
}

func TestTheAppSignsItselfIn(t *testing.T) {
	ts, srv, _, _ := setupSkinExtrasTestServer(t, false)
	requireSignIn(t)
	goruntime.LockOSThread() // as the app's main thread is, for its windows
	defer goruntime.UnlockOSThread()
	browser := signInAsOwner(t, ts, srv.cfg.Runtime)
	before := ""
	for range 3 {
		token, err := srv.cfg.Runtime.SignInApp(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if code, body := call(t, ts, http.MethodGet, "/api/runtime", token, ""); code != http.StatusOK {
			t.Fatalf("the app: %d %v", code, body)
		}
		if before != "" {
			if code, _ := call(t, ts, http.MethodGet, "/api/runtime", before, ""); code != http.StatusUnauthorized {
				t.Fatalf("the app's sign-in of the run before still works: %d", code)
			}
		}
		before = token
	}
	if code, _ := call(t, ts, http.MethodGet, "/api/runtime", browser, ""); code != http.StatusOK {
		t.Fatalf("the app ended the browser's sign-in: %d", code)
	}
}

func signInAsOwner(t *testing.T, ts *httptest.Server, rt *runtime.Runtime) string {
	t.Helper()
	if err := rt.SetListening(ts.Listener.Addr().(*net.TCPAddr), ts.URL); err != nil {
		t.Fatal(err)
	}
	link, err := rt.NewOwnerLink()
	if err != nil {
		t.Fatal(err)
	}
	_, secret, _ := strings.Cut(link, "#")
	_, body := call(t, ts, http.MethodPost, "/_p4/sign-in/owner/", "", `{"token":"`+secret+`"}`)
	token, _ := body["token"].(string)
	return token
}

// Without its plugin host PiG Roam knows no sign-in. It then lets nobody in, and the sign-in page says so.
func TestNobodyGetsInWhenSigningInIsNotPossible(t *testing.T) {
	srv, err := New(Config{Host: "127.0.0.1", CWD: t.TempDir(), IsolatedRoot: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	requireSignIn(t)
	if code, body := call(t, ts, http.MethodGet, "/api/fleet", "", ""); code != http.StatusUnauthorized || !strings.Contains(body["error"].(string), "not possible") {
		t.Fatalf("%d %v", code, body)
	}
	res, err := ts.Client().Get(ts.URL + "/_p4/sign-in/owner/")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if page, _ := io.ReadAll(res.Body); res.StatusCode != http.StatusServiceUnavailable || !bytes.Contains(page, []byte("signing in is not possible")) {
		t.Fatalf("%d %s", res.StatusCode, page)
	}
}
