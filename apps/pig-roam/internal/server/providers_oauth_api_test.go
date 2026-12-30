package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/providers"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/signin"
	"github.com/Pi-in-Go/PiG/chord/delta"
)

func pollOAuthAttemptUntil(t *testing.T, h http.Handler, initial oauthAttemptSnapshot, cond func(oauthAttemptSnapshot) bool) oauthAttemptSnapshot {
	t.Helper()
	if cond(initial) {
		return initial
	}
	deadline := time.Now().Add(3 * time.Second)
	cur := initial
	for time.Now().Before(deadline) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/providers/oauth/attempts/"+cur.Attempt, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /attempts/%s = %d body=%s", cur.Attempt, rec.Code, rec.Body.String())
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &cur); err != nil {
			t.Fatalf("unmarshal attempt poll: %v", err)
		}
		if cond(cur) {
			return cur
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for attempt %s condition; last snapshot: %+v", cur.Attempt, cur)
	return cur
}

func setupProviderOAuthTestServer(t *testing.T) (*Server, *runtime.Runtime) {
	t.Helper()
	isolatedRoot := t.TempDir()
	workDir := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)

	rt, err := runtime.Start(ctx, runtime.Options{
		Name:         "test-provider-oauth",
		IsolatedRoot: isolatedRoot,
		CWD:          workDir,
		URL:          "http://127.0.0.1:18829",
	})
	if err != nil {
		t.Fatalf("runtime.Start: %v", err)
	}
	t.Cleanup(func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer closeCancel()
		_ = rt.Close(closeCtx)
	})

	srv, err := New(Config{
		Host:         "127.0.0.1",
		Port:         0,
		AllowRemote:  true,
		CWD:          workDir,
		HomeDir:      isolatedRoot,
		IsolatedRoot: isolatedRoot,
		Runtime:      rt,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	return srv, rt
}

func TestProviderOAuthCopilotDeviceCodeFlowAndVaultPersistence(t *testing.T) {
	const (
		canaryAccessToken  = "ghu_canary_copilot_access_token_77112"
		canaryRefreshToken = "ghr_canary_copilot_refresh_token_88223"
		canaryUserCode     = "WDJB-MJHT"
		canaryVerifyURI    = "https://github.com/login/device"
		canaryAnthropicKey = "sk-ant-canary-vault-key-55443"
		canaryEnvOpenAIKey = "sk-openai-env-canary-66331"
	)

	// Clear env vars we test, and plant one env-sourced key to verify source="env" detection.
	t.Setenv("COPILOT_GITHUB_TOKEN", "")
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("OPENAI_API_KEY", canaryEnvOpenAIKey)

	srv, rt := setupProviderOAuthTestServer(t)

	var seenEnterpriseDomain string
	var seenDomainMu sync.Mutex

	srv.setProviderOAuthFlowFactoryForTest(func(spec providers.BuiltInProvider) providers.CredentialFlow {
		return providers.CredentialFlow{
			Flow: providers.FlowName(spec.ProviderType),
			Run: func(ctx context.Context, interaction providers.CredentialInteraction, method string) (delta.JsonValue, error) {
				switch spec.ProviderType {
				case "github-copilot":
					if method != string(providers.SignInMethodOAuth) {
						return nil, errors.New("unexpected method")
					}
					interaction.Notify(ai.AuthDeviceCodeEvent{
						UserCode:        canaryUserCode,
						VerificationURI: canaryVerifyURI,
					})
					domain, err := interaction.Prompt(ctx, ai.AuthTextPrompt{
						Message:     "GitHub Enterprise URL/domain (blank for github.com)",
						Placeholder: "company.ghe.com",
					})
					if err != nil {
						return nil, err
					}
					seenDomainMu.Lock()
					seenEnterpriseDomain = domain
					seenDomainMu.Unlock()

					interaction.Notify(ai.AuthProgressEvent{Message: "Enabling models..."})
					return delta.JsonObjectOf(
						"type", "oauth",
						"refresh", canaryRefreshToken,
						"access", canaryAccessToken,
						"expires", float64(4102444800000),
					), nil

				case "anthropic":
					if method != string(providers.SignInMethodAPIKey) {
						return nil, errors.New("unexpected method")
					}
					key, err := interaction.Prompt(ctx, ai.AuthSecretPrompt{
						Message:     "Enter Anthropic API key",
						Placeholder: "sk-ant-...",
					})
					if err != nil {
						return nil, err
					}
					return delta.JsonObjectOf(
						"type", "api_key",
						"key", key,
					), nil
				default:
					return nil, errors.New("not mocked")
				}
			},
		}
	})

	h := srv.Handler()
	baseURL := "http://127.0.0.1:8080"

	// Capture logger output to confirm tokens are never logged.
	var logBuf bytes.Buffer
	prevLog := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(prevLog)

	checkNoTokens := func(where, body string) {
		t.Helper()
		for _, secret := range []string{
			canaryAccessToken, canaryRefreshToken, canaryAnthropicKey, canaryEnvOpenAIKey,
			"77112", "88223", "55443", "66331",
		} {
			if strings.Contains(body, secret) {
				t.Fatalf("%s leaked secret %q: %s", where, secret, body)
			}
			if strings.Contains(logBuf.String(), secret) {
				t.Fatalf("%s logged secret %q: %s", where, secret, logBuf.String())
			}
		}
	}

	// 1. Initial GET /api/providers/oauth/flows lists all built-in providers.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/providers/oauth/flows", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/providers/oauth/flows = %d body=%s", rec.Code, rec.Body.String())
	}
	checkNoTokens("initial GET /flows", rec.Body.String())

	var flowsResp struct {
		Providers []oauthProviderFlowView `json:"providers"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &flowsResp); err != nil {
		t.Fatalf("unmarshal flows: %v", err)
	}
	if len(flowsResp.Providers) != len(providers.BuiltInProviders) {
		t.Fatalf("expected %d providers, got %d", len(providers.BuiltInProviders), len(flowsResp.Providers))
	}
	byID := make(map[string]oauthProviderFlowView, len(flowsResp.Providers))
	for _, p := range flowsResp.Providers {
		byID[p.ID] = p
	}
	if copilot := byID["github-copilot"]; copilot.Name != "GitHub Copilot" || copilot.SignedIn || copilot.Source != "none" || len(copilot.Methods) != 2 {
		t.Fatalf("unexpected initial github-copilot flow: %+v", copilot)
	}
	if oai := byID["openai"]; !oai.SignedIn || oai.Source != "env" {
		t.Fatalf("expected openai signedIn=true source=env, got %+v", oai)
	}

	// 2. POST /api/providers/oauth/start for github-copilot -> device_code notice + GHE domain prompt.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, postLoopbackJSON(baseURL, "/api/providers/oauth/start", map[string]any{
		"provider": "github-copilot",
		"method":   "oauth",
	}, baseURL))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/providers/oauth/start = %d body=%s", rec.Code, rec.Body.String())
	}
	checkNoTokens("POST /start", rec.Body.String())

	var snap oauthAttemptSnapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
		t.Fatalf("unmarshal start snapshot: %v", err)
	}
	snap = pollOAuthAttemptUntil(t, h, snap, func(s oauthAttemptSnapshot) bool {
		return s.Prompt != nil && len(s.Notices) > 0
	})
	if snap.Attempt == "" || snap.Flow != "github-copilot" || snap.Method != "oauth" || snap.Status != "working" {
		t.Fatalf("unexpected start snapshot: %+v", snap)
	}
	if len(snap.Notices) != 1 || snap.Notices[0].Type != "device_code" ||
		snap.Notices[0].UserCode != canaryUserCode || snap.Notices[0].VerificationURI != canaryVerifyURI {
		t.Fatalf("expected device_code notice in start snapshot, got %+v", snap.Notices)
	}
	if snap.Prompt == nil || snap.Prompt.Type != "text" || !strings.Contains(snap.Prompt.Message, "GitHub Enterprise") {
		t.Fatalf("expected translated GHE domain text prompt, got %+v", snap.Prompt)
	}

	// 3. GET /api/providers/oauth/attempts/{id} returns matching snapshot.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/providers/oauth/attempts/"+snap.Attempt, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /attempts/{id} = %d body=%s", rec.Code, rec.Body.String())
	}
	checkNoTokens("GET /attempts/{id}", rec.Body.String())

	// 4. POST /api/providers/oauth/attempts/{id}/answer submits blank domain -> done + vault persisted.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, postLoopbackJSON(baseURL, "/api/providers/oauth/attempts/"+snap.Attempt+"/answer", map[string]any{
		"prompt": snap.Prompt.Prompt,
		"value":  "",
	}, baseURL))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /answer = %d body=%s", rec.Code, rec.Body.String())
	}
	checkNoTokens("POST /answer", rec.Body.String())

	var doneSnap oauthAttemptSnapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &doneSnap); err != nil {
		t.Fatalf("unmarshal done snapshot: %v", err)
	}
	doneSnap = pollOAuthAttemptUntil(t, h, doneSnap, func(s oauthAttemptSnapshot) bool {
		return s.Status != "working"
	})
	if doneSnap.Status != "done" || doneSnap.Prompt != nil {
		t.Fatalf("expected status=done and nil prompt, got %+v", doneSnap)
	}

	seenDomainMu.Lock()
	gotDomain := seenEnterpriseDomain
	seenDomainMu.Unlock()
	if gotDomain != "" {
		t.Fatalf("expected blank GHE domain, got %q", gotDomain)
	}

	// Verify encrypted vault holds OAUTH_CRED_GITHUB_COPILOT JSON.
	storedRaw, ok, err := rt.ResolveSecret("OAUTH_CRED_GITHUB_COPILOT")
	if err != nil || !ok {
		t.Fatalf("ResolveSecret(OAUTH_CRED_GITHUB_COPILOT) = (%q, %v, %v)", storedRaw, ok, err)
	}
	var storedCred ai.Credential
	if err := json.Unmarshal([]byte(storedRaw), &storedCred); err != nil {
		t.Fatalf("unmarshal stored credential: %v", err)
	}
	if storedCred.Access != canaryAccessToken || storedCred.Refresh != canaryRefreshToken {
		t.Fatalf("unexpected stored credential tokens: %+v", storedCred)
	}

	// 5. GET /api/providers/oauth/flows now reflects github-copilot signedIn=true, source="vault".
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/providers/oauth/flows", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /flows after done = %d body=%s", rec.Code, rec.Body.String())
	}
	checkNoTokens("GET /flows after done", rec.Body.String())

	if err := json.Unmarshal(rec.Body.Bytes(), &flowsResp); err != nil {
		t.Fatalf("unmarshal flows after done: %v", err)
	}
	byID = make(map[string]oauthProviderFlowView, len(flowsResp.Providers))
	for _, p := range flowsResp.Providers {
		byID[p.ID] = p
	}
	if copilot := byID["github-copilot"]; !copilot.SignedIn || copilot.Source != "vault" {
		t.Fatalf("expected github-copilot signedIn=true source=vault, got %+v", copilot)
	}

	// 6. Test API key flow (anthropic method="apiKey") persists to ANTHROPIC_API_KEY in vault without leaking.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, postLoopbackJSON(baseURL, "/api/providers/oauth/start", map[string]any{
		"provider": "anthropic",
		"method":   "apiKey",
	}, baseURL))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /start anthropic = %d body=%s", rec.Code, rec.Body.String())
	}
	checkNoTokens("POST /start anthropic", rec.Body.String())

	var antSnap oauthAttemptSnapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &antSnap); err != nil {
		t.Fatalf("unmarshal anthropic start: %v", err)
	}
	antSnap = pollOAuthAttemptUntil(t, h, antSnap, func(s oauthAttemptSnapshot) bool {
		return s.Prompt != nil
	})
	if antSnap.Prompt == nil || antSnap.Prompt.Type != "secret" {
		t.Fatalf("expected secret prompt for anthropic apiKey, got %+v", antSnap.Prompt)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, postLoopbackJSON(baseURL, "/api/providers/oauth/attempts/"+antSnap.Attempt+"/answer", map[string]any{
		"prompt": antSnap.Prompt.Prompt,
		"value":  canaryAnthropicKey,
	}, baseURL))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /answer anthropic = %d body=%s", rec.Code, rec.Body.String())
	}
	checkNoTokens("POST /answer anthropic", rec.Body.String())

	var antDone oauthAttemptSnapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &antDone); err != nil {
		t.Fatalf("unmarshal anthropic done: %v", err)
	}
	antDone = pollOAuthAttemptUntil(t, h, antDone, func(s oauthAttemptSnapshot) bool {
		return s.Status != "working"
	})
	if antDone.Status != "done" {
		t.Fatalf("expected anthropic status=done, got %+v", antDone)
	}

	if gotAnt, ok, err := rt.ResolveSecret("ANTHROPIC_API_KEY"); err != nil || !ok || gotAnt != canaryAnthropicKey {
		t.Fatalf("ResolveSecret(ANTHROPIC_API_KEY) = (%q, %v, %v)", gotAnt, ok, err)
	}
}

// TestProviderOAuthSubscriptionSyncsToAuthJSONAndAgentKeys preserves the historical regression
// test name referenced by changelog.d/roam-win-shell-chrome-oauth-8039044f21.md while verifying
// the vault-only in-process model discovery contract.
func TestProviderOAuthSubscriptionSyncsToAuthJSONAndAgentKeys(t *testing.T) {
	TestProviderOAuthVaultOnlyPersistenceAndModelDiscovery(t)
}

func TestProviderOAuthVaultOnlyPersistenceAndModelDiscovery(t *testing.T) {
	for _, envVar := range []string{"ANTHROPIC_API_KEY", "ANTHROPIC_OAUTH_TOKEN", "OPENAI_API_KEY"} {
		t.Setenv(envVar, "")
	}
	srv, rt := setupProviderOAuthTestServer(t)

	// (a) Anthropic OAuth credential persists ONLY to the encrypted vault (never auth.json).
	anthropicCred := delta.JsonObjectOf(
		"type", "oauth",
		"access", "ant-oauth-access",
		"refresh", "ant-oauth-refresh",
		"expires", float64(4102444800000),
	)
	if err := srv.persistProviderCredential("anthropic", anthropicCred); err != nil {
		t.Fatalf("persistProviderCredential(anthropic): %v", err)
	}

	// (b) OpenAI Codex OAuth credential persists ONLY to the encrypted vault.
	codexCred := delta.JsonObjectOf(
		"type", "oauth",
		"access", "codex-oauth-access",
		"refresh", "codex-oauth-refresh",
		"expires", float64(4102444800000),
	)
	if err := srv.persistProviderCredential("openai-codex", codexCred); err != nil {
		t.Fatalf("persistProviderCredential(openai-codex): %v", err)
	}

	// (c) OpenAI ChatGPT OAuth credential stored directly in the vault is discovered immediately.
	openaiRaw := `{"type":"oauth","access":"openai-oauth-access","refresh":"openai-oauth-refresh","expires":4102444800000}`
	if _, err := rt.SetSecret("OAUTH_CRED_OPENAI", openaiRaw); err != nil {
		t.Fatalf("SetSecret(OAUTH_CRED_OPENAI): %v", err)
	}

	env := srv.agentKeys()
	wantDir := srv.agentDir()
	hasPigDir, hasPiDir := false, false
	for _, kv := range env {
		if kv == "PIG_CODING_AGENT_DIR="+wantDir {
			hasPigDir = true
		}
		if kv == "PI_CODING_AGENT_DIR="+wantDir {
			hasPiDir = true
		}
	}
	if !hasPigDir || !hasPiDir {
		t.Fatalf("agentKeys() missing PIG/PI_CODING_AGENT_DIR=%q: %v", wantDir, env)
	}

	// No auth.json file may be written on disk.
	authPath := filepath.Join(wantDir, "auth.json")
	if _, err := os.Stat(authPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected no auth.json written at %q, stat err=%v", authPath, err)
	}

	// Verify vault holds each OAuth credential.
	for _, tc := range []struct {
		vaultKey string
		access   string
		refresh  string
	}{
		{"OAUTH_CRED_ANTHROPIC", "ant-oauth-access", "ant-oauth-refresh"},
		{"OAUTH_CRED_OPENAI_CODEX", "codex-oauth-access", "codex-oauth-refresh"},
		{"OAUTH_CRED_OPENAI", "openai-oauth-access", "openai-oauth-refresh"},
	} {
		raw, ok, err := rt.ResolveSecret(tc.vaultKey)
		if err != nil || !ok {
			t.Fatalf("ResolveSecret(%s) = (%q, %v, %v)", tc.vaultKey, raw, ok, err)
		}
		var got ai.Credential
		if err := json.Unmarshal([]byte(raw), &got); err != nil {
			t.Fatalf("unmarshal %s: %v", tc.vaultKey, err)
		}
		if got.Type != ai.CredentialOAuth || got.Access != tc.access || got.Refresh != tc.refresh {
			t.Fatalf("vault[%q] = %+v, want oauth access=%q refresh=%q", tc.vaultKey, got, tc.access, tc.refresh)
		}
	}

	// discoverModels() immediately returns models for all vault-authenticated providers.
	counts := map[string]int{}
	for _, m := range srv.discoverModels() {
		counts[m.Provider]++
	}
	for _, providerID := range []string{"anthropic", "openai-codex", "openai"} {
		if counts[providerID] == 0 {
			t.Fatalf("discoverModels() missing models for %q after vault OAuth login: counts=%v", providerID, counts)
		}
	}

	// Disconnect removes vault secret and removes provider models without touching auth.json.
	if err := srv.disconnectProvider(srv.providerSetup(), "openai-codex"); err != nil {
		t.Fatalf("disconnectProvider(openai-codex): %v", err)
	}
	if _, ok, _ := rt.ResolveSecret("OAUTH_CRED_OPENAI_CODEX"); ok {
		t.Fatalf("expected OAUTH_CRED_OPENAI_CODEX deleted from vault")
	}
	if _, err := os.Stat(authPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected no auth.json after disconnect at %q, stat err=%v", authPath, err)
	}
	afterCounts := map[string]int{}
	for _, m := range srv.discoverModels() {
		afterCounts[m.Provider]++
	}
	if afterCounts["openai-codex"] != 0 {
		t.Fatalf("expected 0 openai-codex models after disconnect, got %d", afterCounts["openai-codex"])
	}
	if afterCounts["anthropic"] == 0 || afterCounts["openai"] == 0 {
		t.Fatalf("expected anthropic and openai models to remain, got %v", afterCounts)
	}
}

func TestProviderOAuthModelsDiscoveredInProcessWithoutPigBinary(t *testing.T) {
	// Simulate a fresh machine with NO pig binary anywhere on PATH or BinDirs.
	emptyBinDir := t.TempDir()
	t.Setenv("PATH", emptyBinDir)
	for _, envVar := range []string{
		"ANTHROPIC_API_KEY",
		"ANTHROPIC_OAUTH_TOKEN",
		"OPENAI_API_KEY",
	} {
		t.Setenv(envVar, "")
	}

	root := t.TempDir()
	home := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)

	rt, err := runtime.Start(ctx, runtime.Options{
		Name:         "oauth-inprocess-models-test",
		IsolatedRoot: root,
		CWD:          root,
		URL:          "http://127.0.0.1:18794",
	})
	if err != nil {
		t.Fatalf("runtime.Start: %v", err)
	}
	t.Cleanup(func() {
		_ = rt.Close(context.Background())
	})

	srv, err := New(Config{
		Host:         "127.0.0.1",
		CWD:          root,
		HomeDir:      home,
		IsolatedRoot: root,
		BinDirs:      []string{emptyBinDir},
		Runtime:      rt,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	t.Cleanup(func() {
		_ = srv.Shutdown(context.Background())
	})

	getModels := func() ([]map[string]any, string) {
		t.Helper()
		req := newLoopbackRequest(http.MethodGet, "/api/models", nil)
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/models status=%d body=%s", rec.Code, rec.Body.String())
		}
		var payload struct {
			Models       []map[string]any `json:"models"`
			Count        int              `json:"count"`
			DefaultModel string           `json:"defaultModel"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatalf("decode /api/models: %v", err)
		}
		if payload.Count != len(payload.Models) {
			t.Fatalf("count=%d != len(models)=%d", payload.Count, len(payload.Models))
		}
		return payload.Models, payload.DefaultModel
	}

	// Before any subscription sign-in, no Anthropic/OpenAI models are offered.
	initial, _ := getModels()
	for _, m := range initial {
		p, _ := m["provider"].(string)
		if p == "anthropic" || p == "openai" || p == "openai-codex" {
			t.Fatalf("unexpected model before sign-in: %+v", m)
		}
	}

	// Sign in with Anthropic, OpenAI (ChatGPT), and OpenAI Codex OAuth subscriptions.
	for _, providerID := range []string{"anthropic", "openai", "openai-codex"} {
		cred := delta.JsonObjectOf(
			"type", "oauth",
			"access", providerID+"-oauth-access",
			"refresh", providerID+"-oauth-refresh",
			"expires", float64(4102444800000),
		)
		if err := srv.persistProviderCredential(providerID, cred); err != nil {
			t.Fatalf("persistProviderCredential(%s): %v", providerID, err)
		}
	}
	if _, err := os.Stat(filepath.Join(srv.agentDir(), "auth.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected no auth.json written after OAuth sign-in, stat err=%v", err)
	}

	models, defaultModel := getModels()
	if defaultModel == "" {
		t.Fatalf("expected non-empty defaultModel after OAuth sign-in, got empty")
	}
	counts := map[string]int{}
	for _, m := range models {
		p, _ := m["provider"].(string)
		id, _ := m["id"].(string)
		modelID, _ := m["model"].(string)
		if p == "" || id != p+"/"+modelID {
			t.Fatalf("malformed model option: %+v", m)
		}
		counts[p]++
	}
	for _, wantProvider := range []string{"anthropic", "openai", "openai-codex"} {
		if counts[wantProvider] == 0 {
			t.Fatalf("expected non-empty models for %q without pig binary on PATH; got counts=%v", wantProvider, counts)
		}
	}

	// GET /api/providers/setup should also report non-empty offered models for each signed-in OAuth provider.
	setupReq := newLoopbackRequest(http.MethodGet, "/api/providers/setup", nil)
	setupRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(setupRec, setupReq)
	if setupRec.Code != http.StatusOK {
		t.Fatalf("GET /api/providers/setup status=%d body=%s", setupRec.Code, setupRec.Body.String())
	}
	var setupPayload struct {
		Providers []struct {
			ID      string `json:"id"`
			Status  string `json:"status"`
			Method  string `json:"method"`
			Offered []any  `json:"offered"`
		} `json:"providers"`
	}
	if err := json.Unmarshal(setupRec.Body.Bytes(), &setupPayload); err != nil {
		t.Fatalf("decode /api/providers/setup: %v", err)
	}
	setupByID := map[string]struct {
		status  string
		method  string
		offered int
	}{}
	for _, p := range setupPayload.Providers {
		setupByID[p.ID] = struct {
			status  string
			method  string
			offered int
		}{p.Status, p.Method, len(p.Offered)}
	}
	for _, wantProvider := range []string{"anthropic", "openai", "openai-codex"} {
		got, ok := setupByID[wantProvider]
		if !ok || got.status != "signedIn" || got.method != "oauth" || got.offered == 0 {
			t.Fatalf("setup[%q] = %+v (present=%v), want signedIn/oauth with offered>0", wantProvider, got, ok)
		}
	}

	// Disconnecting openai-codex removes its models while keeping anthropic and openai.
	if err := srv.disconnectProvider(srv.providerSetup(), "openai-codex"); err != nil {
		t.Fatalf("disconnectProvider(openai-codex): %v", err)
	}
	afterModels, _ := getModels()
	afterCounts := map[string]int{}
	for _, m := range afterModels {
		p, _ := m["provider"].(string)
		afterCounts[p]++
	}
	if afterCounts["openai-codex"] != 0 {
		t.Fatalf("expected 0 openai-codex models after disconnect, got %d", afterCounts["openai-codex"])
	}
	if afterCounts["anthropic"] == 0 || afterCounts["openai"] == 0 {
		t.Fatalf("expected anthropic and openai models to remain, got %v", afterCounts)
	}
}

func TestProviderOAuthWindowsStyleAgentDir(t *testing.T) {
	winAgentDir := `C:\Users\alice\.pig\agent`
	t.Setenv("PIG_CODING_AGENT_DIR", winAgentDir)
	t.Setenv("PI_CODING_AGENT_DIR", "")
	s := &Server{cfg: Config{}}
	if got := s.agentDir(); got != winAgentDir {
		t.Fatalf("agentDir() = %q, want %q", got, winAgentDir)
	}
}

func TestProviderOAuthCancelErrorScrubbingAndAuthRefusals(t *testing.T) {
	rawSecretErrToken := "redacted-" + "canary-" + "sentinel"

	srv, rt := setupProviderOAuthTestServer(t)

	cancelledCh := make(chan struct{}, 1)
	var failMode sync.Mutex
	shouldFail := false

	srv.setProviderOAuthFlowFactoryForTest(func(spec providers.BuiltInProvider) providers.CredentialFlow {
		return providers.CredentialFlow{
			Flow: providers.FlowName(spec.ProviderType),
			Run: func(ctx context.Context, interaction providers.CredentialInteraction, _ string) (delta.JsonValue, error) {
				failMode.Lock()
				failNow := shouldFail
				failMode.Unlock()
				if failNow {
					return nil, errors.New(`401 Unauthorized: {"error":"bad_token","access_token":"` + rawSecretErrToken + `"}`)
				}
				interaction.Notify(ai.AuthDeviceCodeEvent{
					UserCode:        "CANC-1234",
					VerificationURI: "https://github.com/login/device",
				})
				<-ctx.Done()
				select {
				case cancelledCh <- struct{}{}:
				default:
				}
				return nil, ctx.Err()
			},
		}
	})

	h := srv.Handler()
	baseURL := "http://127.0.0.1:8080"

	// 1. Start attempt and DELETE to verify context cancellation and cleanup.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, postLoopbackJSON(baseURL, "/api/providers/oauth/start", map[string]any{
		"provider": "github-copilot",
		"method":   "oauth",
	}, baseURL))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /start = %d body=%s", rec.Code, rec.Body.String())
	}
	var snap oauthAttemptSnapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
		t.Fatalf("unmarshal start: %v", err)
	}

	delReq := httptest.NewRequest(http.MethodDelete, baseURL+"/api/providers/oauth/attempts/"+snap.Attempt, nil)
	delReq.RemoteAddr = "127.0.0.1:54321"
	delReq.Header.Set("Origin", baseURL)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, delReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE /attempts/{id} = %d body=%s", rec.Code, rec.Body.String())
	}
	select {
	case <-cancelledCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for flow context cancellation after DELETE")
	}

	// Subsequent GET after DELETE returns 404 (cleaned up) and nothing persisted in vault.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/providers/oauth/attempts/"+snap.Attempt, nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET after DELETE = %d, want 404", rec.Code)
	}
	if _, ok, _ := rt.ResolveSecret("OAUTH_CRED_GITHUB_COPILOT"); ok {
		t.Fatal("cancelled flow must not persist credential to vault")
	}

	// 2. Upstream error scrubbing: raw JSON/token must never reach HTTP response.
	failMode.Lock()
	shouldFail = true
	failMode.Unlock()

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, postLoopbackJSON(baseURL, "/api/providers/oauth/start", map[string]any{
		"provider": "github-copilot",
		"method":   "oauth",
	}, baseURL))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /start error case = %d body=%s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), rawSecretErrToken) || strings.Contains(rec.Body.String(), "bad_token") {
		t.Fatalf("response leaked raw upstream error payload: %s", rec.Body.String())
	}
	var errSnap oauthAttemptSnapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &errSnap); err != nil {
		t.Fatalf("unmarshal errSnap: %v", err)
	}
	if errSnap.Status != "ended" || errSnap.Message == "" {
		t.Fatalf("expected status=ended with scrubbed message, got %+v", errSnap)
	}

	// 3. Auth-refusal & guardMutation matrix across all OAuth routes.
	routes := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/api/providers/oauth/flows", ""},
		{http.MethodPost, "/api/providers/oauth/start", `{"provider":"github-copilot","method":"oauth"}`},
		{http.MethodGet, "/api/providers/oauth/attempts/some-id", ""},
		{http.MethodPost, "/api/providers/oauth/attempts/some-id/answer", `{"prompt":"p1","value":"x"}`},
		{http.MethodDelete, "/api/providers/oauth/attempts/some-id", ""},
	}
	for _, rtCase := range routes {
		// Remote unauthenticated -> 401.
		recRem := httptest.NewRecorder()
		remReq := httptest.NewRequest(rtCase.method, baseURL+rtCase.path, strings.NewReader(rtCase.body))
		remReq.RemoteAddr = "198.51.100.10:50000"
		if rtCase.body != "" {
			remReq.Header.Set("Content-Type", "application/json")
		}
		h.ServeHTTP(recRem, remReq)
		if recRem.Code != http.StatusUnauthorized {
			t.Fatalf("remote unauth %s %s = %d, want 401", rtCase.method, rtCase.path, recRem.Code)
		}

		// Foreign Origin -> 403.
		recOrig := httptest.NewRecorder()
		origReq := httptest.NewRequest(rtCase.method, baseURL+rtCase.path, strings.NewReader(rtCase.body))
		origReq.RemoteAddr = "127.0.0.1:54321"
		origReq.Header.Set("Origin", "https://evil.example")
		if rtCase.body != "" {
			origReq.Header.Set("Content-Type", "application/json")
		}
		h.ServeHTTP(recOrig, origReq)
		if recOrig.Code != http.StatusForbidden {
			t.Fatalf("foreign Origin %s %s = %d, want 403", rtCase.method, rtCase.path, recOrig.Code)
		}
	}

	// Non-owner signed-in member must be refused with 403 Forbidden across all OAuth routes.
	world := rt.ThingsWorld()
	if world == nil {
		t.Fatal("expected ThingsWorld for non-owner 403 test")
	}
	invRec := httptest.NewRecorder()
	h.ServeHTTP(invRec, postLoopbackJSON(baseURL, "/api/things/invites", map[string]any{
		"workspace": world.Pi(),
		"role":      "member",
		"uses":      "one",
		"note":      "guest",
		"expires":   3600000,
	}, baseURL))
	if invRec.Code != http.StatusCreated {
		t.Fatalf("POST /api/things/invites = %d body=%s", invRec.Code, invRec.Body.String())
	}
	var invRes struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(invRec.Body.Bytes(), &invRes); err != nil {
		t.Fatalf("unmarshal invite: %v", err)
	}
	rawToken := strings.TrimPrefix(invRes.URL, signin.InvitePath+"#")
	redeemRec := httptest.NewRecorder()
	h.ServeHTTP(redeemRec, postLoopbackJSON(baseURL, signin.InvitePath, map[string]any{
		"token": rawToken,
		"name":  "NonOwnerMember",
	}, baseURL))
	if redeemRec.Code != http.StatusOK {
		t.Fatalf("POST %s = %d body=%s", signin.InvitePath, redeemRec.Code, redeemRec.Body.String())
	}
	var redeemAns struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(redeemRec.Body.Bytes(), &redeemAns); err != nil || redeemAns.Token == "" {
		t.Fatalf("unmarshal redeem token: err=%v body=%s", err, redeemRec.Body.String())
	}
	for _, rtCase := range routes {
		recNonOwner := httptest.NewRecorder()
		nonOwnerReq := httptest.NewRequest(rtCase.method, baseURL+rtCase.path, strings.NewReader(rtCase.body))
		nonOwnerReq.RemoteAddr = "198.51.100.10:50000"
		nonOwnerReq.Header.Set("Authorization", "Bearer "+redeemAns.Token)
		if rtCase.body != "" {
			nonOwnerReq.Header.Set("Content-Type", "application/json")
		}
		h.ServeHTTP(recNonOwner, nonOwnerReq)
		if recNonOwner.Code != http.StatusForbidden {
			t.Fatalf("non-owner %s %s = %d, want 403", rtCase.method, rtCase.path, recNonOwner.Code)
		}
	}

	// Non-JSON Content-Type on POST -> 415.
	recCT := httptest.NewRecorder()
	ctReq := httptest.NewRequest(http.MethodPost, baseURL+"/api/providers/oauth/start", strings.NewReader(`provider=github-copilot`))
	ctReq.RemoteAddr = "127.0.0.1:54321"
	ctReq.Header.Set("Origin", baseURL)
	ctReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	h.ServeHTTP(recCT, ctReq)
	if recCT.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("non-JSON POST /start = %d, want 415", recCT.Code)
	}

	// Unknown provider / invalid method -> 400.
	recBad := httptest.NewRecorder()
	h.ServeHTTP(recBad, postLoopbackJSON(baseURL, "/api/providers/oauth/start", map[string]any{
		"provider": "nonexistent-provider",
		"method":   "oauth",
	}, baseURL))
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("unknown provider POST /start = %d, want 400", recBad.Code)
	}

	// Starting another attempt and shutting down the server cancels in-flight attempt & cleans manager map.
	failMode.Lock()
	shouldFail = false
	failMode.Unlock()
	recStart2 := httptest.NewRecorder()
	h.ServeHTTP(recStart2, postLoopbackJSON(baseURL, "/api/providers/oauth/start", map[string]any{
		"provider": "github-copilot",
		"method":   "oauth",
	}, baseURL))
	if recStart2.Code != http.StatusOK {
		t.Fatalf("second POST /start = %d body=%s", recStart2.Code, recStart2.Body.String())
	}
	if err := srv.Shutdown(context.Background()); err != nil {
		t.Fatalf("Server.Shutdown: %v", err)
	}
	select {
	case <-cancelledCh:
	case <-time.After(2 * time.Second):
		t.Fatal("expected Server.Shutdown to cancel in-flight OAuth attempt")
	}
	providerOAuthManagersMu.Lock()
	_, stillPresent := providerOAuthManagers[srv]
	providerOAuthManagersMu.Unlock()
	if stillPresent {
		t.Fatal("expected Server.Shutdown to remove srv from providerOAuthManagers")
	}
}

func TestDisconnectProviderDeletesVaultAuthAndRefusesEnvSource(t *testing.T) {
	emptyBinDir := t.TempDir()
	t.Setenv("PATH", emptyBinDir)
	for _, envVar := range []string{
		"ANTHROPIC_API_KEY",
		"ANTHROPIC_OAUTH_TOKEN",
		"OPENAI_API_KEY",
		"GITHUB_TOKEN",
		"GH_TOKEN",
		"COPILOT_GITHUB_TOKEN",
	} {
		t.Setenv(envVar, "")
	}

	root := t.TempDir()
	home := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)

	rt, err := runtime.Start(ctx, runtime.Options{
		Name:         "provider-disconnect-vault-env",
		IsolatedRoot: root,
		CWD:          root,
		URL:          "http://127.0.0.1:18839",
	})
	if err != nil {
		t.Fatalf("runtime.Start: %v", err)
	}
	t.Cleanup(func() { _ = rt.Close(context.Background()) })

	srv, err := New(Config{
		Host:         "127.0.0.1",
		Port:         18839,
		CWD:          root,
		HomeDir:      home,
		IsolatedRoot: root,
		BinDirs:      []string{emptyBinDir},
		Runtime:      rt,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	h := srv.Handler()
	baseURL := "http://127.0.0.1:18839"

	// 1. OAuth credential in vault + auth.json -> disconnect removes both and provider does not come back on refresh.
	oauthCred := delta.NewJsonObject(4)
	oauthCred.Set("type", "oauth")
	oauthCred.Set("access", "ghu_disconnect_test")
	oauthCred.Set("refresh", "ghr_disconnect_test")
	oauthCred.Set("expires", float64(4102444800000))
	if err := srv.persistProviderCredential("github-copilot", oauthCred); err != nil {
		t.Fatalf("persistProviderCredential(github-copilot): %v", err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, postLoopbackJSON(baseURL, "/api/providers/setup/disconnect", map[string]any{
		"provider": "github-copilot",
	}, baseURL))
	if rec.Code != http.StatusOK {
		t.Fatalf("disconnect github-copilot = %d body=%s", rec.Code, rec.Body.String())
	}
	if _, ok, _ := rt.ResolveSecret("OAUTH_CRED_GITHUB_COPILOT"); ok {
		t.Fatal("OAUTH_CRED_GITHUB_COPILOT still present in vault after disconnect")
	}
	if srv.hasProviderInAuthFile("github-copilot") {
		t.Fatal("github-copilot still present in auth.json after disconnect")
	}
	// Refresh GET /api/providers/oauth/flows -> github-copilot must not be signedIn.
	recFlows := httptest.NewRecorder()
	h.ServeHTTP(recFlows, newLoopbackRequest(http.MethodGet, "/api/providers/oauth/flows", nil))
	if recFlows.Code != http.StatusOK {
		t.Fatalf("GET /api/providers/oauth/flows = %d body=%s", recFlows.Code, recFlows.Body.String())
	}
	var flowsResp struct {
		Providers []oauthProviderFlowView `json:"providers"`
	}
	if err := json.Unmarshal(recFlows.Body.Bytes(), &flowsResp); err != nil {
		t.Fatalf("unmarshal flows: %v", err)
	}
	for _, p := range flowsResp.Providers {
		if p.ID == "github-copilot" && p.SignedIn {
			t.Fatalf("github-copilot still signedIn after disconnect: %+v", p)
		}
	}

	// 2. API key stored in vault -> disconnect deletes <PROVIDER>_API_KEY from vault and does not come back.
	if _, err := rt.SetSecret("OPENAI_API_KEY", "sk-openai-disconnect-test"); err != nil {
		t.Fatalf("SetSecret(OPENAI_API_KEY): %v", err)
	}
	recAPI := httptest.NewRecorder()
	h.ServeHTTP(recAPI, postLoopbackJSON(baseURL, "/api/providers/setup/disconnect", map[string]any{
		"provider": "openai",
	}, baseURL))
	if recAPI.Code != http.StatusOK {
		t.Fatalf("disconnect openai = %d body=%s", recAPI.Code, recAPI.Body.String())
	}
	if _, ok, _ := rt.ResolveSecret("OPENAI_API_KEY"); ok {
		t.Fatal("OPENAI_API_KEY still present in vault after disconnect")
	}

	// 3. Provider configured only via environment (source == "env") -> disconnect refuses with clear message naming env var.
	t.Setenv("ANTHROPIC_API_KEY", "sk-ant-env-only-test")
	recEnv := httptest.NewRecorder()
	h.ServeHTTP(recEnv, postLoopbackJSON(baseURL, "/api/providers/setup/disconnect", map[string]any{
		"provider": "anthropic",
	}, baseURL))
	if recEnv.Code != http.StatusBadRequest {
		t.Fatalf("disconnect env-only anthropic = %d want 400 body=%s", recEnv.Code, recEnv.Body.String())
	}
	if !strings.Contains(recEnv.Body.String(), "ANTHROPIC_API_KEY") || !strings.Contains(strings.ToLower(recEnv.Body.String()), "environment") {
		t.Fatalf("expected clear env-source message naming ANTHROPIC_API_KEY, got: %s", recEnv.Body.String())
	}
}
