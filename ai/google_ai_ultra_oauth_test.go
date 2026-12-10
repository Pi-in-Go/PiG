// SPDX-License-Identifier: MIT

package ai

// Ports packages/ai/test/google-ai-ultra-oauth.test.ts.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"
)

func googleAIUltraTestCredential(t *testing.T) Credential {
	t.Helper()
	key, err := createGoogleAIUltraDpopKey()
	if err != nil {
		t.Fatal(err)
	}
	rawKey, err := json.Marshal(key)
	if err != nil {
		t.Fatal(err)
	}
	return Credential{
		Type:    CredentialOAuth,
		Access:  "old",
		Refresh: "refresh-token",
		Expires: 0,
		Extra:   map[string]json.RawMessage{"dpopKey": rawKey},
	}
}

type dpopProofClaims struct {
	JTI   string `json:"jti"`
	Nonce string `json:"nonce,omitempty"`
	IAT   int64  `json:"iat"`
}

func decodeProofClaims(t *testing.T, req *http.Request) dpopProofClaims {
	t.Helper()
	proof := req.Header.Get("DPoP")
	parts := strings.Split(proof, ".")
	if len(parts) != 3 {
		t.Fatalf("invalid DPoP proof %q", proof)
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatalf("decode DPoP payload: %v", err)
	}
	var claims dpopProofClaims
	if err := json.Unmarshal(payload, &claims); err != nil {
		t.Fatalf("unmarshal DPoP claims: %v", err)
	}
	return claims
}

func googleTokenErrorResp(errCode string, headers map[string]string) *http.Response {
	h := make(http.Header, len(headers))
	for k, v := range headers {
		h.Set(k, v)
	}
	body, _ := json.Marshal(map[string]string{"error": errCode})
	return &http.Response{
		StatusCode: 400,
		Header:     h,
		Body:       io.NopCloser(bytes.NewReader(body)),
	}
}

func googleTokenOKResp(headers map[string]string) *http.Response {
	h := make(http.Header, len(headers))
	for k, v := range headers {
		h.Set(k, v)
	}
	return &http.Response{
		StatusCode: 200,
		Header:     h,
		Body:       io.NopCloser(strings.NewReader(`{"access_token":"new","expires_in":3599}`)),
	}
}

func withGoogleAIUltraHTTPClient(t *testing.T, fn func(*http.Request) (*http.Response, error)) {
	t.Helper()
	prev := googleAIUltraHTTPClient
	googleAIUltraHTTPClient = &http.Client{Transport: FetchFunction(fn)}
	t.Cleanup(func() { googleAIUltraHTTPClient = prev })
}

func TestGoogleAIUltraOAuthSignInWithPastedURL(t *testing.T) {
	oauth := CreateGoogleAIUltraOAuth(GoogleAIUltraClient{ClientID: "app-client", ClientSecret: "app-secret"})

	loginWithPastedURL := func(buildURL func(redirectURI, state string) string) (Credential, error) {
		var authURL string
		return oauth.Login(t.Context(), AuthInteraction{
			Notify: func(event AuthEvent) {
				if ev, ok := event.(AuthURLEvent); ok {
					authURL = ev.URL
				}
			},
			Prompt: func(_ context.Context, _ AuthPrompt) (string, error) {
				parsed, err := url.Parse(authURL)
				if err != nil {
					return "", err
				}
				return buildURL(parsed.Query().Get("redirect_uri"), parsed.Query().Get("state")), nil
			},
		}, LoginOptions{})
	}

	t.Run("rejects a URL without the sign-in's state, before exchanging the code", func(t *testing.T) {
		called := false
		withGoogleAIUltraHTTPClient(t, func(_ *http.Request) (*http.Response, error) {
			called = true
			return googleTokenErrorResp("invalid_grant", nil), nil
		})
		if _, err := loginWithPastedURL(func(redirectURI, _ string) string { return redirectURI + "?code=4%2F0Aabc" }); err == nil || !strings.Contains(err.Error(), "Sign-in state mismatch") {
			t.Fatalf("got err=%v, want Sign-in state mismatch", err)
		}
		if _, err := loginWithPastedURL(func(redirectURI, _ string) string { return redirectURI + "?code=4%2F0Aabc&state=someone-else" }); err == nil || !strings.Contains(err.Error(), "Sign-in state mismatch") {
			t.Fatalf("got err=%v, want Sign-in state mismatch", err)
		}
		if called {
			t.Fatal("fetch should not have been called")
		}
	})

	t.Run("exchanges the decoded code from a matching URL with the app's client", func(t *testing.T) {
		var sent url.Values
		withGoogleAIUltraHTTPClient(t, func(req *http.Request) (*http.Response, error) {
			raw, _ := io.ReadAll(req.Body)
			sent, _ = url.ParseQuery(string(raw))
			return googleTokenErrorResp("invalid_grant", nil), nil
		})
		_, err := loginWithPastedURL(func(redirectURI, state string) string { return redirectURI + "?state=" + state + "&code=4%2F0Aabc" })
		if err == nil || !strings.Contains(err.Error(), "Google sign-in failed: 400 invalid_grant") {
			t.Fatalf("got err=%v", err)
		}
		if sent.Get("code") != "4/0Aabc" || sent.Get("client_id") != "app-client" || sent.Get("client_secret") != "app-secret" {
			t.Fatalf("sent = %v", sent)
		}
	})
}

func TestGoogleAIUltraOAuthSignInNotice(t *testing.T) {
	oauth := CreateGoogleAIUltraOAuth(GoogleAIUltraClient{ClientID: "app-client", ClientSecret: "app-secret"})
	var events []string
	var links []AuthInfoLink
	_, err := oauth.Login(t.Context(), AuthInteraction{
		Notify: func(event AuthEvent) {
			events = append(events, event.Type())
			if info, ok := event.(AuthInfoEvent); ok {
				links = info.Links
			}
		},
		Prompt: func(_ context.Context, _ AuthPrompt) (string, error) {
			return "http://127.0.0.1/oauth2callback?state=other", nil
		},
	}, LoginOptions{})
	if err == nil || !strings.Contains(err.Error(), "Sign-in state mismatch") {
		t.Fatalf("got err=%v", err)
	}
	if len(events) < 2 || events[0] != "auth_url" || events[1] != "info" {
		t.Fatalf("events = %v", events)
	}
	wantLinks := []AuthInfoLink{{Label: "Unpaid Services terms", URL: "https://ai.google.dev/gemini-api/terms#unpaid-services"}}
	if !reflect.DeepEqual(links, wantLinks) {
		t.Fatalf("links = %+v, want %+v", links, wantLinks)
	}
}

func TestGoogleAIUltraOAuthTokenRefresh(t *testing.T) {
	oauth := CreateGoogleAIUltraOAuth(GoogleAIUltraClient{ClientID: "app-client", ClientSecret: "app-secret"})
	const serverDate = "Wed, 25 Nov 2026 12:00:00 GMT"
	serverUnix, err := time.Parse(http.TimeFormat, serverDate)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("retries once with Google's time when the local clock is ahead", func(t *testing.T) {
		var proofs []dpopProofClaims
		responses := []func() *http.Response{
			func() *http.Response {
				return googleTokenErrorResp("invalid_dpop_proof", map[string]string{"Date": serverDate})
			},
			func() *http.Response { return googleTokenOKResp(map[string]string{"DPoP-Nonce": "n1"}) },
		}
		withGoogleAIUltraHTTPClient(t, func(req *http.Request) (*http.Response, error) {
			proofs = append(proofs, decodeProofClaims(t, req))
			nextResp := responses[0]
			responses = responses[1:]
			return nextResp(), nil
		})

		next, err := oauth.Refresh(t.Context(), googleAIUltraTestCredential(t))
		if err != nil {
			t.Fatalf("Refresh: %v", err)
		}
		if len(proofs) != 2 {
			t.Fatalf("proofs len = %d, want 2", len(proofs))
		}
		if proofs[1].IAT != serverUnix.Unix() {
			t.Fatalf("proofs[1].iat = %d, want %d", proofs[1].IAT, serverUnix.Unix())
		}
		if proofs[1].JTI == proofs[0].JTI {
			t.Fatal("expected distinct jti on retry")
		}
		if next.Access != "new" {
			t.Fatalf("access = %q", next.Access)
		}
		var nonce string
		_ = json.Unmarshal(next.Extra["dpopNonce"], &nonce)
		if nonce != "n1" {
			t.Fatalf("dpopNonce = %q, want n1", nonce)
		}
	})

	t.Run("handles a nonce rejection and a clock rejection in one refresh", func(t *testing.T) {
		var proofs []dpopProofClaims
		responses := []func() *http.Response{
			func() *http.Response {
				return googleTokenErrorResp("use_dpop_nonce", map[string]string{"DPoP-Nonce": "n1", "Date": serverDate})
			},
			func() *http.Response {
				return googleTokenErrorResp("invalid_dpop_proof", map[string]string{"Date": serverDate})
			},
			func() *http.Response { return googleTokenOKResp(nil) },
		}
		withGoogleAIUltraHTTPClient(t, func(req *http.Request) (*http.Response, error) {
			proofs = append(proofs, decodeProofClaims(t, req))
			nextResp := responses[0]
			responses = responses[1:]
			return nextResp(), nil
		})

		next, err := oauth.Refresh(t.Context(), googleAIUltraTestCredential(t))
		if err != nil {
			t.Fatalf("Refresh: %v", err)
		}
		if len(proofs) != 3 || proofs[0].Nonce != "" || proofs[1].Nonce != "n1" || proofs[2].Nonce != "n1" {
			t.Fatalf("proofs = %+v", proofs)
		}
		if proofs[2].IAT != serverUnix.Unix() {
			t.Fatalf("proofs[2].iat = %d, want %d", proofs[2].IAT, serverUnix.Unix())
		}
		if next.Access != "new" {
			t.Fatalf("access = %q", next.Access)
		}
	})

	t.Run("keeps the nonce that worked when the successful response sends none", func(t *testing.T) {
		responses := []func() *http.Response{
			func() *http.Response {
				return googleTokenErrorResp("use_dpop_nonce", map[string]string{"DPoP-Nonce": "n2"})
			},
			func() *http.Response { return googleTokenOKResp(nil) },
		}
		withGoogleAIUltraHTTPClient(t, func(_ *http.Request) (*http.Response, error) {
			nextResp := responses[0]
			responses = responses[1:]
			return nextResp(), nil
		})
		cred := googleAIUltraTestCredential(t)
		cred.Extra["dpopNonce"] = json.RawMessage(`"n1"`)
		next, err := oauth.Refresh(t.Context(), cred)
		if err != nil {
			t.Fatalf("Refresh: %v", err)
		}
		var nonce string
		_ = json.Unmarshal(next.Extra["dpopNonce"], &nonce)
		if nonce != "n2" {
			t.Fatalf("dpopNonce = %q, want n2", nonce)
		}
	})

	for _, errCode := range []string{"invalid_grant", "unauthorized_client"} {
		t.Run("asks to sign in again on "+errCode, func(t *testing.T) {
			withGoogleAIUltraHTTPClient(t, func(_ *http.Request) (*http.Response, error) {
				return googleTokenErrorResp(errCode, nil), nil
			})
			_, err := oauth.Refresh(t.Context(), googleAIUltraTestCredential(t))
			if err == nil || !strings.Contains(err.Error(), "Run /login to sign in again.") {
				t.Fatalf("got err=%v", err)
			}
		})
	}

	t.Run("gives up after one clock retry", func(t *testing.T) {
		calls := 0
		withGoogleAIUltraHTTPClient(t, func(_ *http.Request) (*http.Response, error) {
			calls++
			return googleTokenErrorResp("invalid_dpop_proof", map[string]string{"Date": serverDate}), nil
		})
		_, err := oauth.Refresh(t.Context(), googleAIUltraTestCredential(t))
		if err == nil || !strings.Contains(err.Error(), "Google token refresh failed: 400 invalid_dpop_proof") {
			t.Fatalf("got err=%v", err)
		}
		if calls != 2 {
			t.Fatalf("calls = %d, want 2", calls)
		}
	})
}
