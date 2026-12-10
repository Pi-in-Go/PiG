// SPDX-License-Identifier: MIT

package ai

// Ports packages/ai/src/auth/oauth/google-ai-ultra.ts.

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// GoogleAIUltraClient is an app's own Google `Desktop app` OAuth client approved by Google
// for the AI Ultra plan. Google approves each app's client separately, so ai ships none.
type GoogleAIUltraClient struct {
	ClientID     string
	ClientSecret string
}

const (
	googleAIUltraAuthorizeURL     = "https://accounts.google.com/o/oauth2/v2/auth"
	googleAIUltraTokenURL         = "https://oauth2.googleapis.com/token"
	googleAIUltraQuotaScope       = "https://www.googleapis.com/auth/generative-language.peruserquota"
	googleAIUltraScopes           = "openid email profile " + googleAIUltraQuotaScope
	googleAIUltraCallbackPath     = "/oauth2callback"
	googleAIUltraCallbackTimeout  = 10 * time.Minute // upstream: packages/ai/src/auth/oauth/google-ai-ultra.ts:loginGoogleAiUltra
	googleAIUltraSignInAgain      = "Your Google AI Ultra plan sign-in is no longer valid. Run /login to sign in again."
	googleAIUltraUnpaidTermsURL   = "https://ai.google.dev/gemini-api/terms#unpaid-services"
	googleAIUltraTokenHTTPTimeout = 30 * time.Second // upstream: packages/ai/src/auth/oauth/google-ai-ultra.ts:exchangeToken
)

// googleAIUltraHTTPClient is overridden in tests to intercept token endpoint calls.
var googleAIUltraHTTPClient = http.DefaultClient

type googleAIUltraDpopKey struct {
	Kty string `json:"kty"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
	D   string `json:"d"`
}

type googleAIUltraPublicJWK struct {
	Kty string `json:"kty"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

type googleAIUltraTokenResponse struct {
	AccessToken      string  `json:"access_token,omitempty"`
	RefreshToken     string  `json:"refresh_token,omitempty"`
	ExpiresIn        float64 `json:"expires_in,omitempty"`
	Scope            string  `json:"scope,omitempty"`
	IDToken          string  `json:"id_token,omitempty"`
	Error            string  `json:"error,omitempty"`
	ErrorDescription string  `json:"error_description,omitempty"`
}

type googleAIUltraTokenResult struct {
	status        int
	body          googleAIUltraTokenResponse
	nonce         string
	hasServerTime bool
	serverTime    int64
}

func googleAIUltraRandomToken(byteLength int) (string, error) {
	b := make([]byte, byteLength)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func createGoogleAIUltraDpopKey() (googleAIUltraDpopKey, error) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return googleAIUltraDpopKey{}, err
	}
	pubBytes, err := priv.PublicKey.Bytes()
	if err != nil || len(pubBytes) != 65 || pubBytes[0] != 0x04 {
		return googleAIUltraDpopKey{}, errors.New("failed to export DPoP public key")
	}
	dBytes, err := priv.Bytes()
	if err != nil {
		return googleAIUltraDpopKey{}, err
	}
	return googleAIUltraDpopKey{
		Kty: "EC",
		Crv: "P-256",
		X:   base64.RawURLEncoding.EncodeToString(pubBytes[1:33]),
		Y:   base64.RawURLEncoding.EncodeToString(pubBytes[33:65]),
		D:   base64.RawURLEncoding.EncodeToString(dBytes),
	}, nil
}

func importGoogleAIUltraDpopKey(key googleAIUltraDpopKey) (*ecdsa.PrivateKey, error) {
	if key.Kty != "EC" || key.Crv != "P-256" {
		return nil, errors.New("unsupported DPoP key")
	}
	dBytes, err := base64.RawURLEncoding.DecodeString(key.D)
	if err != nil {
		return nil, err
	}
	return ecdsa.ParseRawPrivateKey(elliptic.P256(), dBytes)
}

func createGoogleAIUltraDpopProof(key googleAIUltraDpopKey, jti, nonce string, iat *int64) (string, error) {
	headerBytes, err := json.Marshal(struct {
		Typ string                 `json:"typ"`
		Alg string                 `json:"alg"`
		JWK googleAIUltraPublicJWK `json:"jwk"`
	}{
		Typ: "dpop+jwt",
		Alg: "ES256",
		JWK: googleAIUltraPublicJWK{Kty: key.Kty, Crv: key.Crv, X: key.X, Y: key.Y},
	})
	if err != nil {
		return "", err
	}
	issuedAt := time.Now().Unix() //portlint:allow clock RFC 9449 DPoP proof iat claim
	if iat != nil {
		issuedAt = *iat
	}
	payloadBytes, err := json.Marshal(struct {
		JTI   string `json:"jti"`
		Nonce string `json:"nonce,omitempty"`
		HTM   string `json:"htm"`
		HTU   string `json:"htu"`
		IAT   int64  `json:"iat"`
	}{
		JTI:   jti,
		Nonce: nonce,
		HTM:   http.MethodPost,
		HTU:   googleAIUltraTokenURL,
		IAT:   issuedAt,
	})
	if err != nil {
		return "", err
	}
	signingInput := base64.RawURLEncoding.EncodeToString(headerBytes) + "." + base64.RawURLEncoding.EncodeToString(payloadBytes)
	priv, err := importGoogleAIUltraDpopKey(key)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256([]byte(signingInput))
	r, s, err := ecdsa.Sign(rand.Reader, priv, digest[:])
	if err != nil {
		return "", err
	}
	var sig [64]byte
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig[:]), nil
}

func postGoogleAIUltraToken(
	ctx context.Context,
	client GoogleAIUltraClient,
	params map[string]string,
	dpop string,
) (googleAIUltraTokenResult, error) {
	form := url.Values{}
	for k, v := range params {
		form.Set(k, v)
	}
	form.Set("client_id", client.ClientID)
	form.Set("client_secret", client.ClientSecret)

	reqCtx, cancel := context.WithTimeout(ctx, googleAIUltraTokenHTTPTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, googleAIUltraTokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return googleAIUltraTokenResult{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("DPoP", dpop)

	resp, err := googleAIUltraHTTPClient.Do(req)
	if err != nil {
		return googleAIUltraTokenResult{}, err
	}
	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return googleAIUltraTokenResult{}, err
	}
	var body googleAIUltraTokenResponse
	if json.Unmarshal(raw, &body) != nil {
		body = googleAIUltraTokenResponse{
			Error:            fmt.Sprintf("HTTP %d", resp.StatusCode),
			ErrorDescription: string(raw),
		}
	}
	res := googleAIUltraTokenResult{
		status: resp.StatusCode,
		body:   body,
		nonce:  resp.Header.Get("DPoP-Nonce"),
	}
	if dateHeader := resp.Header.Get("Date"); dateHeader != "" {
		if parsed, parseErr := http.ParseTime(dateHeader); parseErr == nil {
			res.hasServerTime = true
			res.serverTime = parsed.Unix()
		}
	}
	return res, nil
}

func describeGoogleAIUltraTokenError(prefix string, status int, body googleAIUltraTokenResponse) error {
	return errors.New(strings.TrimSpace(fmt.Sprintf("%s: %d %s %s", prefix, status, body.Error, body.ErrorDescription)))
}

func checkGoogleAIUltraIDToken(idToken, nonce, clientID string) error {
	if idToken == "" {
		return errors.New("Google sign-in returned no ID token")
	}
	parts := strings.Split(idToken, ".")
	if len(parts) < 2 {
		return errors.New("Google sign-in returned an ID token that failed validation")
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return errors.New("Google sign-in returned an ID token that failed validation")
	}
	var claims struct {
		Iss   string  `json:"iss"`
		Aud   string  `json:"aud"`
		Exp   float64 `json:"exp"`
		Nonce string  `json:"nonce"`
	}
	if err := json.Unmarshal(raw, &claims); err != nil {
		return errors.New("Google sign-in returned an ID token that failed validation")
	}
	issuerOK := claims.Iss == "https://accounts.google.com" || claims.Iss == "accounts.google.com"
	//portlint:allow clock OIDC ID token exp check against current time with 60s skew
	notExpired := claims.Exp*1000 > float64(time.Now().UnixMilli()-60_000)
	if !issuerOK || claims.Aud != clientID || claims.Nonce != nonce || !notExpired {
		return errors.New("Google sign-in returned an ID token that failed validation")
	}
	return nil
}

func googleAIUltraAccessExpiry(body googleAIUltraTokenResponse) int64 {
	expiresIn := body.ExpiresIn
	if expiresIn == 0 {
		expiresIn = 3599
	}
	//portlint:allow clock OAuth access token expiry timestamp
	return time.Now().UnixMilli() + int64(expiresIn*1000) //portlint:allow numbers expiresIn is finite seconds from Google token response
}

func googleAIUltraLogin(ctx context.Context, client GoogleAIUltraClient, interaction AuthInteraction) (Credential, error) {
	pkce, err := GeneratePKCE()
	if err != nil {
		return Credential{}, err
	}
	state, err := googleAIUltraRandomToken(32)
	if err != nil {
		return Credential{}, err
	}
	nonce, err := googleAIUltraRandomToken(32)
	if err != nil {
		return Credential{}, err
	}
	dpopKey, err := createGoogleAIUltraDpopKey()
	if err != nil {
		return Credential{}, err
	}

	var callback *OAuthCallbackServer[Credential]
	finish := func(finishCtx context.Context, code string) (Credential, error) {
		return googleAIUltraFinishSignIn(finishCtx, client, code, pkce.Verifier, nonce, dpopKey, callback.RedirectURI, interaction)
	}

	callback, err = StartOAuthCallbackServer(ctx, OAuthCallbackServerOptions[Credential]{
		ProviderName: "Google AI Ultra plan",
		Host:         "127.0.0.1",
		Port:         0,
		Path:         googleAIUltraCallbackPath,
		State:        &state,
		Complete:     finish,
		Timeout:      googleAIUltraCallbackTimeout,
	})
	if err != nil {
		return Credential{}, err
	}
	defer callback.Close()

	params := url.Values{
		"client_id":             {client.ClientID},
		"redirect_uri":          {callback.RedirectURI},
		"response_type":         {"code"},
		"scope":                 {googleAIUltraScopes},
		"code_challenge":        {pkce.Challenge},
		"code_challenge_method": {"S256"},
		"state":                 {state},
		"nonce":                 {nonce},
	}
	if interaction.Notify != nil {
		interaction.Notify(AuthURLEvent{URL: googleAIUltraAuthorizeURL + "?" + params.Encode()})
		interaction.Notify(AuthInfoEvent{
			Message: "Requests on the Google AI Ultra plan follow Google's Unpaid Services terms: Google may log and review prompts and responses.",
			Links:   []AuthInfoLink{{Label: "Unpaid Services terms", URL: googleAIUltraUnpaidTermsURL}},
		})
	}

	result, err := WaitForCallbackOrManualInput(ctx, interaction, callback, AuthManualCodePrompt{
		Message:     "Continue with Google in your browser. If the browser is on another machine, paste the final URL from its address bar here:",
		Placeholder: callback.RedirectURI,
	})
	if err != nil {
		return Credential{}, err
	}
	if result.Callback {
		return result.Value, nil
	}

	parsed, err := url.Parse(strings.TrimSpace(result.Input))
	if err != nil {
		return Credential{}, err
	}
	query := parsed.Query()
	if query.Get("state") != state {
		return Credential{}, errors.New("Sign-in state mismatch")
	}
	if authErr := query.Get("error"); authErr != "" {
		if authErr == "access_denied" {
			return Credential{}, errors.New("Sign-in was canceled")
		}
		return Credential{}, fmt.Errorf("Google sign-in failed: %s", authErr)
	}
	code := query.Get("code")
	if code == "" {
		return Credential{}, errors.New("Missing authorization code")
	}
	return finish(ctx, code)
}

func googleAIUltraFinishSignIn(
	ctx context.Context,
	client GoogleAIUltraClient,
	code, verifier, nonce string,
	dpopKey googleAIUltraDpopKey,
	redirectURI string,
	interaction AuthInteraction,
) (Credential, error) {
	if interaction.Notify != nil {
		interaction.Notify(AuthProgressEvent{Message: "Finishing sign-in..."})
	}
	codeHash := sha256.Sum256([]byte(code))
	jti := base64.RawURLEncoding.EncodeToString(codeHash[:])
	proof, err := createGoogleAIUltraDpopProof(dpopKey, jti, "", nil)
	if err != nil {
		return Credential{}, err
	}
	res, err := postGoogleAIUltraToken(ctx, client, map[string]string{
		"grant_type":    "authorization_code",
		"code":          code,
		"code_verifier": verifier,
		"redirect_uri":  redirectURI,
	}, proof)
	if err != nil {
		return Credential{}, err
	}
	if res.status != http.StatusOK || res.body.AccessToken == "" || res.body.RefreshToken == "" {
		return Credential{}, describeGoogleAIUltraTokenError("Google sign-in failed", res.status, res.body)
	}
	if !slices.Contains(strings.Split(res.body.Scope, " "), googleAIUltraQuotaScope) {
		return Credential{}, errors.New("Google did not grant access to the Google AI Ultra plan. Try signing in again.")
	}
	if err := checkGoogleAIUltraIDToken(res.body.IDToken, nonce, client.ClientID); err != nil {
		return Credential{}, err
	}
	rawKey, err := json.Marshal(dpopKey)
	if err != nil {
		return Credential{}, err
	}
	return Credential{
		Type:    CredentialOAuth,
		Access:  res.body.AccessToken,
		Refresh: res.body.RefreshToken,
		Expires: googleAIUltraAccessExpiry(res.body),
		Extra:   map[string]json.RawMessage{"dpopKey": rawKey},
	}, nil
}

func readGoogleAIUltraDpopKey(cred Credential) (googleAIUltraDpopKey, error) {
	raw, ok := cred.Extra["dpopKey"]
	if !ok || len(raw) == 0 {
		return googleAIUltraDpopKey{}, errors.New(googleAIUltraSignInAgain)
	}
	var key googleAIUltraDpopKey
	if err := json.Unmarshal(raw, &key); err != nil {
		return googleAIUltraDpopKey{}, errors.New(googleAIUltraSignInAgain)
	}
	if key.Kty == "" || key.Crv == "" || key.X == "" || key.Y == "" || key.D == "" {
		return googleAIUltraDpopKey{}, errors.New(googleAIUltraSignInAgain)
	}
	return key, nil
}

func googleAIUltraPostRefresh(
	ctx context.Context,
	client GoogleAIUltraClient,
	refreshToken string,
	dpopKey googleAIUltraDpopKey,
	nonce string,
	iat *int64,
) (googleAIUltraTokenResult, error) {
	jti, err := googleAIUltraRandomToken(24)
	if err != nil {
		return googleAIUltraTokenResult{}, err
	}
	proof, err := createGoogleAIUltraDpopProof(dpopKey, jti, nonce, iat)
	if err != nil {
		return googleAIUltraTokenResult{}, err
	}
	return postGoogleAIUltraToken(ctx, client, map[string]string{
		"grant_type":    "refresh_token",
		"refresh_token": refreshToken,
	}, proof)
}

func googleAIUltraRefresh(ctx context.Context, client GoogleAIUltraClient, cred Credential) (Credential, error) {
	dpopKey, err := readGoogleAIUltraDpopKey(cred)
	if err != nil {
		return Credential{}, err
	}
	var proofNonce string
	if rawNonce, ok := cred.Extra["dpopNonce"]; ok {
		_ = json.Unmarshal(rawNonce, &proofNonce)
	}
	var proofIAT *int64

	res, err := googleAIUltraPostRefresh(ctx, client, cred.Refresh, dpopKey, proofNonce, proofIAT)
	if err != nil {
		return Credential{}, err
	}
	for range 2 {
		switch {
		case res.body.Error == "use_dpop_nonce" && res.nonce != "" && proofNonce != res.nonce:
			proofNonce = res.nonce
		case res.body.Error == "invalid_dpop_proof" && proofIAT == nil && res.hasServerTime:
			t := res.serverTime
			proofIAT = &t
		default:
			goto doneRetry
		}
		res, err = googleAIUltraPostRefresh(ctx, client, cred.Refresh, dpopKey, proofNonce, proofIAT)
		if err != nil {
			return Credential{}, err
		}
	}
doneRetry:
	if res.status != http.StatusOK || res.body.AccessToken == "" {
		if res.body.Error == "invalid_grant" || res.body.Error == "unauthorized_client" {
			return Credential{}, errors.New(googleAIUltraSignInAgain)
		}
		return Credential{}, describeGoogleAIUltraTokenError("Google token refresh failed", res.status, res.body)
	}
	next := cred
	next.Access = res.body.AccessToken
	next.Expires = googleAIUltraAccessExpiry(res.body)
	next.Extra = cloneRawMessageMap(cred.Extra)
	if next.Extra == nil {
		next.Extra = map[string]json.RawMessage{}
	}
	nextNonce := res.nonce
	if nextNonce == "" {
		nextNonce = proofNonce
	}
	if nextNonce != "" {
		if encodedNonce, marshalErr := json.Marshal(nextNonce); marshalErr == nil {
			next.Extra["dpopNonce"] = encodedNonce
		}
	}
	return next, nil
}

func cloneRawMessageMap(src map[string]json.RawMessage) map[string]json.RawMessage {
	if src == nil {
		return nil
	}
	dst := make(map[string]json.RawMessage, len(src))
	for k, v := range src {
		dst[k] = append(json.RawMessage(nil), v...)
	}
	return dst
}

// CreateGoogleAIUltraOAuth creates the Google AI Ultra plan OAuth flow for an app's own Google client.
func CreateGoogleAIUltraOAuth(client GoogleAIUltraClient) *OAuthAuth {
	return &OAuthAuth{
		Name:           "Google AI Ultra plan",
		IsSubscription: true,
		LoginLabel:     "Sign in with Google (AI Ultra)",
		SignedInLabel:  "Google AI Ultra plan connected",
		Login: func(ctx context.Context, interaction AuthInteraction, _ LoginOptions) (Credential, error) {
			return googleAIUltraLogin(ctx, client, interaction)
		},
		Refresh: func(ctx context.Context, credential Credential) (Credential, error) {
			return googleAIUltraRefresh(ctx, client, credential)
		},
		ToAuth: func(credential Credential) (ModelAuth, error) {
			return ModelAuth{Headers: ProviderHeaders{"Authorization": new("Bearer " + credential.Access)}}, nil
		},
	}
}
