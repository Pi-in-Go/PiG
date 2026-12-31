// SPDX-License-Identifier: MIT

package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/loginimport"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/providers"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/secrets"
	"github.com/Pi-in-Go/PiG/chord/delta"
)

func TestDiscoverHarnessesAlwaysIncludesBuiltInPiG(t *testing.T) {
	emptyBinDir := t.TempDir()
	t.Setenv("PATH", emptyBinDir)

	root := t.TempDir()
	srv, err := New(Config{
		Host:         "127.0.0.1",
		CWD:          root,
		HomeDir:      t.TempDir(),
		IsolatedRoot: root,
		BinDirs:      []string{emptyBinDir},
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	t.Cleanup(func() {
		_ = srv.Shutdown(context.Background())
	})

	harnesses := srv.discoverHarnesses()
	if len(harnesses) == 0 {
		t.Fatal("discoverHarnesses() returned empty list; expected built-in pig harness")
	}
	got, ok := srv.resolveHarness("pig")
	if !ok {
		t.Fatalf("resolveHarness(\"pig\") = false; harnesses=%+v", harnesses)
	}
	if got.ID != "pig" || got.Name != "PiG (built-in)" || got.BinaryPath != "" {
		t.Fatalf("unexpected built-in pig harness: %+v", got)
	}
	wantLevels := []string{"off", "minimal", "low", "medium", "high", "xhigh"}
	if !slices.Equal(got.ThinkingLevels, wantLevels) {
		t.Fatalf("ThinkingLevels = %v, want %v", got.ThinkingLevels, wantLevels)
	}
}

func TestDiscoverModelsIgnoresAuthJSONAndUsesVaultOnly(t *testing.T) {
	emptyBinDir := t.TempDir()
	t.Setenv("PATH", emptyBinDir)
	for _, envVar := range []string{"ANTHROPIC_API_KEY", "ANTHROPIC_OAUTH_TOKEN"} {
		t.Setenv(envVar, "")
	}

	root := t.TempDir()
	home := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)

	rt, err := runtime.Start(ctx, runtime.Options{
		Name:         "vault-only-models-test",
		IsolatedRoot: root,
		CWD:          root,
		URL:          "http://127.0.0.1:18795",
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

	// Plant a stray auth.json on disk: discoverModels() must ignore it and use only the vault.
	agentDir := srv.agentDir()
	if err := os.MkdirAll(agentDir, 0o700); err != nil {
		t.Fatalf("MkdirAll(%s): %v", agentDir, err)
	}
	authPath := filepath.Join(agentDir, "auth.json")
	strayAuth := `{"anthropic":{"type":"oauth","access":"stray-access","refresh":"stray-refresh","expires":4102444800000}}`
	if err := os.WriteFile(authPath, []byte(strayAuth), 0o600); err != nil {
		t.Fatalf("WriteFile(%s): %v", authPath, err)
	}

	for _, m := range srv.discoverModels() {
		if m.Provider == "anthropic" {
			t.Fatalf("discoverModels() read stray auth.json instead of vault: %+v", m)
		}
	}

	// Persist Anthropic OAuth credential to the encrypted vault -> models appear immediately.
	cred := delta.JsonObjectOf(
		"type", "oauth",
		"access", "vault-access",
		"refresh", "vault-refresh",
		"expires", float64(4102444800000),
	)
	if err := srv.persistProviderCredential("anthropic", cred); err != nil {
		t.Fatalf("persistProviderCredential(anthropic): %v", err)
	}

	foundAnthropic := false
	for _, m := range srv.discoverModels() {
		if m.Provider == "anthropic" {
			foundAnthropic = true
			break
		}
	}
	if !foundAnthropic {
		t.Fatal("expected anthropic models from discoverModels() after vault OAuth login")
	}

	// Verify stray auth.json was untouched (never written to or modified by persistProviderCredential).
	afterRaw, err := os.ReadFile(authPath)
	if err != nil {
		t.Fatalf("ReadFile(%s): %v", authPath, err)
	}
	if string(afterRaw) != strayAuth {
		t.Fatalf("auth.json was unexpectedly modified: got %s", string(afterRaw))
	}
}

func TestP4ProvidersOffersRealCatalogSetupLifecycleAndRedaction(t *testing.T) {
	emptyBinDir := t.TempDir()
	t.Setenv("PATH", emptyBinDir)
	for _, bp := range providers.BuiltInProviders {
		for _, envKey := range loginimport.APIKeyVariables(bp.ProviderType) {
			t.Setenv(envKey, "")
		}
	}

	root := t.TempDir()
	home := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)

	rt, err := runtime.Start(ctx, runtime.Options{
		Name:         "providers-offers-lifecycle-test",
		IsolatedRoot: root,
		CWD:          root,
		DisableChord: true,
	})
	if err != nil {
		t.Fatalf("runtime.Start: %v", err)
	}
	t.Cleanup(func() {
		_ = rt.Close(context.Background())
	})

	srv, err := New(Config{
		Host:         "127.0.0.1",
		Port:         0,
		AllowRemote:  true,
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

	h := srv.Handler()
	baseURL := "http://127.0.0.1:8080"

	const (
		canaryAPIKey = "sk-synthetic-setup-canary-55821"
		canaryHeader = "Bearer synthetic-header-canary-88341"
		syntheticURL = "http://127.0.0.1:19999/v1"
	)

	type offersPayload struct {
		Plugin             string `json:"plugin"`
		BuiltInCount       int    `json:"builtInCount"`
		FilteredRowCount   int    `json:"filteredRowCount"`
		FilteredModelCount int    `json:"filteredModelCount"`
		SecretsIncluded    bool   `json:"secretsIncluded"`
	}

	getOffers := func(t *testing.T, query url.Values) offersPayload {
		t.Helper()
		target := "/api/p4/providers/offers"
		if len(query) > 0 {
			target += "?" + query.Encode()
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, target, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d body=%s", target, rec.Code, rec.Body.String())
		}
		body := rec.Body.String()
		for _, forbidden := range []string{canaryAPIKey, "55821", canaryHeader, "88341", syntheticURL, "19999", "alpha-one", "beta-two", "gamma-three", "Hermetic Local"} {
			if strings.Contains(body, forbidden) {
				t.Fatalf("GET %s leaked forbidden token %q: %s", target, forbidden, body)
			}
		}
		var raw map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
			t.Fatalf("unmarshal %s raw: %v", target, err)
		}
		for _, forbiddenKey := range []string{"sampleOffersMatch", "offersMatch", "offers"} {
			if _, exists := raw[forbiddenKey]; exists {
				t.Fatalf("GET %s must not emit %q: %s", target, forbiddenKey, body)
			}
		}
		var out offersPayload
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("unmarshal %s: %v", target, err)
		}
		if out.Plugin != "pi.providers" || out.BuiltInCount != 43 || out.SecretsIncluded {
			t.Fatalf("unexpected static metadata for %s: %+v", target, out)
		}
		return out
	}

	type setupChangeResp struct {
		OK       bool `json:"ok"`
		Provider *struct {
			ID       string `json:"id"`
			Revision string `json:"revision"`
		} `json:"provider"`
	}

	postSetup := func(t *testing.T, change string, payload map[string]any) setupChangeResp {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, postLoopbackJSON(baseURL, "/api/providers/setup/"+change, payload, baseURL))
		if rec.Code != http.StatusOK {
			t.Fatalf("POST /api/providers/setup/%s = %d body=%s", change, rec.Code, rec.Body.String())
		}
		var out setupChangeResp
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("unmarshal setup/%s: %v", change, err)
		}
		return out
	}

	keyPath := secrets.FileVaultKeyPath(rt.DataDir(), secrets.DefaultVaultThingID)
	sqlitePath := filepath.Join(rt.DataDir(), "secrets.sqlite")

	// 1. Empty catalog: no providers configured, no env keys, no external command fallback, no vault provisioning.
	empty := getOffers(t, nil)
	if empty.FilteredRowCount != 0 || empty.FilteredModelCount != 0 {
		t.Fatalf("expected empty catalog, got %+v", empty)
	}
	emptyQuery := getOffers(t, url.Values{"q": {"claude"}})
	if emptyQuery.FilteredRowCount != 0 || emptyQuery.FilteredModelCount != 0 {
		t.Fatalf("expected empty filtered result, got %+v", emptyQuery)
	}
	if _, err := os.Stat(keyPath); !os.IsNotExist(err) {
		t.Fatalf("offers request opportunistically provisioned key file %s (stat err=%v)", keyPath, err)
	}
	if _, err := os.Stat(sqlitePath); !os.IsNotExist(err) {
		t.Fatalf("offers request opportunistically created %s (stat err=%v)", sqlitePath, err)
	}

	// 2. Create custom compatible provider, add secret header, and add an initial model.
	made := postSetup(t, "make", map[string]any{
		"name":    "Hermetic Local",
		"address": syntheticURL,
		"api":     "openai-completions",
		"key":     canaryAPIKey,
	})
	if made.Provider == nil || made.Provider.ID == "" {
		t.Fatalf("make returned nil provider: %+v", made)
	}
	provID := made.Provider.ID
	rev := made.Provider.Revision

	hdrVal := canaryHeader
	withHdr := postSetup(t, "header", map[string]any{
		"provider": provID,
		"revision": rev,
		"name":     "X-Synthetic-Auth",
		"value":    hdrVal,
	})
	rev = withHdr.Provider.Revision

	withModel := postSetup(t, "model", map[string]any{
		"provider": provID,
		"model":    "alpha-one",
		"definition": map[string]any{
			"id":            "alpha-one",
			"name":          "Alpha One",
			"reasoning":     true,
			"contextWindow": 64000,
			"maxTokens":     8192,
		},
	})
	rev = withModel.Provider.Revision

	all := getOffers(t, nil)
	if all.FilteredRowCount != 1 || all.FilteredModelCount != 1 {
		t.Fatalf("unexpected offers after model add: %+v", all)
	}
	matchedFilter := getOffers(t, url.Values{"q": {"alpha"}})
	if matchedFilter.FilteredRowCount != 1 || matchedFilter.FilteredModelCount != 1 {
		t.Fatalf("expected q=alpha to match 1 model, got %+v", matchedFilter)
	}
	missedFilter := getOffers(t, url.Values{"q": {"nomatch-token"}})
	if missedFilter.FilteredRowCount != 0 || missedFilter.FilteredModelCount != 0 {
		t.Fatalf("expected q=nomatch-token to return 0 rows, got %+v", missedFilter)
	}

	// 3. Replace setup models -> old model disappears, replacement models appear and filter cleanly via counts.
	postSetup(t, "replace", map[string]any{
		"provider": provID,
		"revision": rev,
		"config": map[string]any{
			"baseUrl": syntheticURL,
			"api":     "openai-completions",
			"models": []map[string]any{
				{"id": "beta-two", "name": "Beta Two", "reasoning": true, "contextWindow": 128000, "maxTokens": 16384},
				{"id": "gamma-three", "name": "Gamma Three", "reasoning": false, "contextWindow": 32000, "maxTokens": 4096},
			},
		},
	})

	afterReplace := getOffers(t, nil)
	if afterReplace.FilteredRowCount != 1 || afterReplace.FilteredModelCount != 2 {
		t.Fatalf("unexpected offers after replace: %+v", afterReplace)
	}
	if oldGone := getOffers(t, url.Values{"q": {"alpha"}}); oldGone.FilteredRowCount != 0 || oldGone.FilteredModelCount != 0 {
		t.Fatalf("expected replaced model alpha-one to be absent, got %+v", oldGone)
	}
	if filteredBeta := getOffers(t, url.Values{"q": {"beta"}}); filteredBeta.FilteredRowCount != 1 || filteredBeta.FilteredModelCount != 1 {
		t.Fatalf("expected q=beta to match 1 model, got %+v", filteredBeta)
	}
	if filteredGamma := getOffers(t, url.Values{"q": {"gamma"}}); filteredGamma.FilteredRowCount != 1 || filteredGamma.FilteredModelCount != 1 {
		t.Fatalf("expected q=gamma to match 1 model, got %+v", filteredGamma)
	}

	// 4. Disconnect setup -> provider and models removed cleanly.
	postSetup(t, "disconnect", map[string]any{"provider": provID})

	afterRemove := getOffers(t, nil)
	if afterRemove.FilteredRowCount != 0 || afterRemove.FilteredModelCount != 0 {
		t.Fatalf("expected empty offers after disconnect, got %+v", afterRemove)
	}
	if removedBeta := getOffers(t, url.Values{"q": {"beta"}}); removedBeta.FilteredRowCount != 0 || removedBeta.FilteredModelCount != 0 {
		t.Fatalf("expected q=beta to be empty after disconnect, got %+v", removedBeta)
	}

	// 5. Failed vault lookup on an open vault reports generic unavailable error instead of fake zeros.
	canceledCtx, cancelReq := context.WithCancel(context.Background())
	cancelReq()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/p4/providers/offers", nil).WithContext(canceledCtx))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("GET /api/p4/providers/offers (vault error) = %d body=%s, want 503", rec.Code, rec.Body.String())
	}
	vaultErrBody := rec.Body.String()
	if !strings.Contains(vaultErrBody, "provider offers unavailable") {
		t.Fatalf("expected generic unavailable error on vault failure, got %s", vaultErrBody)
	}
	for _, forbidden := range []string{canaryAPIKey, "55821", canaryHeader, "88341", keyPath, sqlitePath, "filteredRowCount"} {
		if strings.Contains(vaultErrBody, forbidden) {
			t.Fatalf("vault failure response leaked %q: %s", forbidden, vaultErrBody)
		}
	}

	// 6. Corrupt provider setup file reports generic unavailable error instead of fake zeros.
	const corruptCanary = "sk-corrupt-models-canary-99102"
	modelsPath := filepath.Join(srv.agentDir(), "models.json")
	if err := os.WriteFile(modelsPath, []byte(`{"providers":{"broken":"`+corruptCanary), 0o600); err != nil {
		t.Fatalf("WriteFile(%s): %v", modelsPath, err)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/p4/providers/offers", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("GET /api/p4/providers/offers (corrupt setup) = %d body=%s, want 503", rec.Code, rec.Body.String())
	}
	setupErrBody := rec.Body.String()
	if !strings.Contains(setupErrBody, "provider offers unavailable") {
		t.Fatalf("expected generic unavailable error on setup failure, got %s", setupErrBody)
	}
	for _, forbidden := range []string{corruptCanary, "99102", modelsPath, srv.agentDir(), "filteredRowCount"} {
		if strings.Contains(setupErrBody, forbidden) {
			t.Fatalf("setup failure response leaked %q: %s", forbidden, setupErrBody)
		}
	}

	// 7. Owner-only protection preserved for remote unauthenticated requests.
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, baseURL+"/api/p4/providers/offers", nil)
	req.RemoteAddr = "198.51.100.10:50000"
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("remote unauth GET /api/p4/providers/offers = %d, want 401", rec.Code)
	}
}
