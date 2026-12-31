// SPDX-License-Identifier: MIT

package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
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

func isolateProviderTestEnv(t *testing.T) (isolatedRoot, homeDir, binDir string) {
	t.Helper()
	root := t.TempDir()
	isolatedRoot = filepath.Join(root, "isolated")
	homeDir = filepath.Join(root, "home")
	binDir = filepath.Join(root, "bin")
	for _, dir := range []string{isolatedRoot, homeDir, binDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatalf("MkdirAll(%s): %v", dir, err)
		}
	}
	agentDir := filepath.Join(homeDir, ".pig", "agent")
	t.Setenv("HOME", homeDir)
	t.Setenv("PIG_HOME", filepath.Join(homeDir, ".pig"))
	t.Setenv("PI_HOME", filepath.Join(homeDir, ".pi"))
	t.Setenv("PIG_CODING_AGENT_DIR", agentDir)
	t.Setenv("PI_CODING_AGENT_DIR", agentDir)
	t.Setenv("PATH", binDir)
	for _, envVar := range []string{
		"ANTHROPIC_API_KEY",
		"ANTHROPIC_OAUTH_TOKEN",
		"OPENAI_API_KEY",
		"GEMINI_API_KEY",
		"GITHUB_TOKEN",
		"GH_TOKEN",
		"COPILOT_GITHUB_TOKEN",
	} {
		t.Setenv(envVar, "")
	}
	return isolatedRoot, homeDir, binDir
}

func startIsolatedProviderServer(t *testing.T, isolatedRoot, homeDir, binDir string) (*Server, *runtime.Runtime) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)

	rt, err := runtime.Start(ctx, runtime.Options{
		Name:         "provider-disconnect-test",
		IsolatedRoot: isolatedRoot,
		CWD:          isolatedRoot,
		URL:          "http://127.0.0.1:18847",
	})
	if err != nil {
		t.Fatalf("runtime.Start: %v", err)
	}
	srv, err := New(Config{
		Host:         "127.0.0.1",
		Port:         18847,
		CWD:          isolatedRoot,
		HomeDir:      homeDir,
		IsolatedRoot: isolatedRoot,
		BinDirs:      []string{binDir},
		Runtime:      rt,
	})
	if err != nil {
		_ = rt.Close(context.Background())
		t.Fatalf("server.New: %v", err)
	}
	return srv, rt
}

func shutdownIsolatedProviderServer(srv *Server, rt *runtime.Runtime) {
	if srv != nil {
		_ = srv.Shutdown(context.Background())
	}
	if rt != nil {
		_ = rt.Close(context.Background())
	}
}

func postDisconnect(t *testing.T, srv *Server, providerID string) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"provider": providerID})
	if err != nil {
		t.Fatalf("marshal disconnect payload: %v", err)
	}
	req := newLoopbackRequest(http.MethodPost, "/api/providers/setup/disconnect", strings.NewReader(string(raw)))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	return rec
}

func fetchProviderSetupViews(t *testing.T, srv *Server) []providerView {
	t.Helper()
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/providers/setup", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/providers/setup = %d body=%s", rec.Code, rec.Body.String())
	}
	var payload struct {
		Providers []providerView `json:"providers"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("unmarshal provider setup: %v (body=%s)", err, rec.Body.String())
	}
	return payload.Providers
}

func findProviderView(views []providerView, id string) (providerView, bool) {
	for _, v := range views {
		if v.ID == id {
			return v, true
		}
	}
	return providerView{}, false
}

func assertNoSecretsInResponseOrLogs(t *testing.T, srv *Server, respBody string, secrets ...string) {
	t.Helper()
	logsRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(logsRec, newLoopbackRequest(http.MethodGet, "/api/logs", nil))
	if logsRec.Code != http.StatusOK {
		t.Fatalf("GET /api/logs = %d body=%s", logsRec.Code, logsRec.Body.String())
	}
	logsBody := logsRec.Body.String()
	for _, secret := range secrets {
		if secret == "" {
			continue
		}
		if strings.Contains(respBody, secret) {
			t.Fatalf("HTTP response leaked secret %q: %s", secret, respBody)
		}
		if strings.Contains(logsBody, secret) {
			t.Fatalf("GET /api/logs leaked secret %q: %s", secret, logsBody)
		}
	}
}

// blockAuthJSONUpdate creates a stale non-empty auth.json.lock directory so
// AuthStorage.Delete fails portably on real filesystems without chmod or root checks.
func blockAuthJSONUpdate(t *testing.T, authPath string) string {
	t.Helper()
	lockDir := authPath + ".lock"
	if err := os.MkdirAll(filepath.Join(lockDir, "blocker"), 0o700); err != nil {
		t.Fatalf("MkdirAll(%s): %v", lockDir, err)
	}
	stale := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(lockDir, stale, stale); err != nil {
		t.Fatalf("Chtimes(%s): %v", lockDir, err)
	}
	return lockDir
}

func TestDisconnectReportsAuthJSONUpdateFailureAndSucceedsOnRetryAcrossShapes(t *testing.T) {
	type shapeCase struct {
		name          string
		providerID    string
		setup         func(t *testing.T, srv *Server, rt *runtime.Runtime, authPath string) []string
		expectSibling string
		expectRemoved func(t *testing.T, srv *Server, rt *runtime.Runtime)
	}

	cases := []shapeCase{
		{
			name:       "builtin_api_key_in_auth_json_preserves_sibling",
			providerID: "anthropic",
			setup: func(t *testing.T, _ *Server, _ *runtime.Runtime, authPath string) []string {
				antSecret := "sk-ant-synthetic-canary-918273"
				oaiSecret := "sk-openai-synthetic-canary-667788"
				raw := `{"anthropic":{"type":"api_key","key":"` + antSecret + `"},"openai":{"type":"api_key","key":"` + oaiSecret + `"}}`
				if err := os.WriteFile(authPath, []byte(raw), 0o600); err != nil {
					t.Fatalf("WriteFile(%s): %v", authPath, err)
				}
				return []string{antSecret, oaiSecret}
			},
			expectSibling: "openai",
		},
		{
			name:       "builtin_oauth_in_auth_json_and_vault",
			providerID: "github-copilot",
			setup: func(t *testing.T, srv *Server, _ *runtime.Runtime, authPath string) []string {
				accessSecret := "ghu_synthetic_oauth_canary_445566"
				refreshSecret := "ghr_synthetic_refresh_canary_778899"
				cred := delta.JsonObjectOf(
					"type", "oauth",
					"access", accessSecret,
					"refresh", refreshSecret,
					"expires", float64(4102444800000),
				)
				if err := srv.persistProviderCredential("github-copilot", cred); err != nil {
					t.Fatalf("persistProviderCredential(github-copilot): %v", err)
				}
				raw := `{"github-copilot":{"type":"oauth","access":"` + accessSecret + `","refresh":"` + refreshSecret + `","expires":4102444800000}}`
				if err := os.WriteFile(authPath, []byte(raw), 0o600); err != nil {
					t.Fatalf("WriteFile(%s): %v", authPath, err)
				}
				return []string{accessSecret, refreshSecret}
			},
			expectRemoved: func(t *testing.T, _ *Server, rt *runtime.Runtime) {
				if _, ok, _ := rt.ResolveSecret("OAUTH_CRED_GITHUB_COPILOT"); ok {
					t.Fatal("OAUTH_CRED_GITHUB_COPILOT still present in vault after retry")
				}
			},
		},
		{
			name:       "compatible_endpoint_with_models_vault_and_auth_json",
			providerID: "localbox",
			setup: func(t *testing.T, srv *Server, _ *runtime.Runtime, authPath string) []string {
				boxSecret := "sk-box-synthetic-canary-334455"
				makeRaw, err := json.Marshal(map[string]any{
					"address": "http://127.0.0.1:9/v1",
					"api":     "openai-completions",
					"name":    "LocalBox",
					"key":     boxSecret,
				})
				if err != nil {
					t.Fatalf("marshal make: %v", err)
				}
				req := newLoopbackRequest(http.MethodPost, "/api/providers/setup/make", strings.NewReader(string(makeRaw)))
				req.Header.Set("Content-Type", "application/json")
				rec := httptest.NewRecorder()
				srv.Handler().ServeHTTP(rec, req)
				if rec.Code != http.StatusOK {
					t.Fatalf("POST /api/providers/setup/make = %d body=%s", rec.Code, rec.Body.String())
				}
				raw := `{"localbox":{"type":"api_key","key":"` + boxSecret + `"}}`
				if err := os.WriteFile(authPath, []byte(raw), 0o600); err != nil {
					t.Fatalf("WriteFile(%s): %v", authPath, err)
				}
				return []string{boxSecret}
			},
			expectRemoved: func(t *testing.T, _ *Server, rt *runtime.Runtime) {
				if _, ok, _ := rt.ResolveSecret("PIG_ROAM_KEY_LOCALBOX"); ok {
					t.Fatal("PIG_ROAM_KEY_LOCALBOX still present in vault after retry")
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			isolatedRoot, homeDir, binDir := isolateProviderTestEnv(t)
			srv, rt := startIsolatedProviderServer(t, isolatedRoot, homeDir, binDir)

			authPath := srv.providerAuthJSONPath()
			if err := os.MkdirAll(filepath.Dir(authPath), 0o700); err != nil {
				t.Fatalf("MkdirAll: %v", err)
			}
			secrets := tc.setup(t, srv, rt, authPath)

			// Confirm provider is initially signedIn (and warms AuthStorage read state so
			// checkProviderInAuthFile sees the entry while Delete hits the filesystem lock failure).
			if view, ok := findProviderView(fetchProviderSetupViews(t, srv), tc.providerID); !ok || view.Status != "signedIn" {
				t.Fatalf("expected %s signedIn before disconnect, got found=%v view=%+v", tc.providerID, ok, view)
			}

			// Block auth.json update via real filesystem (no chmod, no root skip).
			lockDir := blockAuthJSONUpdate(t, authPath)

			recFail := postDisconnect(t, srv, tc.providerID)
			if recFail.Code != http.StatusInternalServerError {
				t.Fatalf("disconnect with blocked auth.json = %d, want 500; body=%s", recFail.Code, recFail.Body.String())
			}
			if strings.Contains(recFail.Body.String(), `"ok":true`) {
				t.Fatalf("disconnect falsely returned ok=true on auth.json failure: %s", recFail.Body.String())
			}
			assertNoSecretsInResponseOrLogs(t, srv, recFail.Body.String(), secrets...)

			// Restart before retry: credential remains on disk, consistent with the 500 error.
			shutdownIsolatedProviderServer(srv, rt)
			srv2, rt2 := startIsolatedProviderServer(t, isolatedRoot, homeDir, binDir)
			if err := os.RemoveAll(lockDir); err != nil {
				t.Fatalf("RemoveAll(%s): %v", lockDir, err)
			}
			if !srv2.hasProviderInAuthFile(tc.providerID) {
				t.Fatalf("expected %s to remain in auth.json after failed disconnect", tc.providerID)
			}

			// Retry disconnect now that persistent storage is writable -> succeeds cleanly.
			recRetry := postDisconnect(t, srv2, tc.providerID)
			if recRetry.Code != http.StatusOK {
				t.Fatalf("retry disconnect = %d, want 200; body=%s", recRetry.Code, recRetry.Body.String())
			}
			assertNoSecretsInResponseOrLogs(t, srv2, recRetry.Body.String(), secrets...)

			// Restart after successful retry with ordinary configuration -> provider stays removed.
			shutdownIsolatedProviderServer(srv2, rt2)
			srv3, rt3 := startIsolatedProviderServer(t, isolatedRoot, homeDir, binDir)
			t.Cleanup(func() { shutdownIsolatedProviderServer(srv3, rt3) })

			views := fetchProviderSetupViews(t, srv3)
			if view, ok := findProviderView(views, tc.providerID); ok && view.Status == "signedIn" {
				t.Fatalf("%s unexpectedly reappeared as signedIn after restart: %+v", tc.providerID, view)
			}
			if srv3.hasProviderInAuthFile(tc.providerID) {
				t.Fatalf("%s still present in auth.json after successful retry and restart", tc.providerID)
			}
			if tc.expectSibling != "" {
				if view, ok := findProviderView(views, tc.expectSibling); !ok || view.Status != "signedIn" {
					t.Fatalf("sibling provider %s should remain signedIn after restart, got found=%v view=%+v", tc.expectSibling, ok, view)
				}
			}
			if tc.expectRemoved != nil {
				tc.expectRemoved(t, srv3, rt3)
			}
		})
	}
}

func TestDisconnectReportsUnreadableAuthJSONWithoutLoggingSecrets(t *testing.T) {
	t.Run("auth_json_is_directory", func(t *testing.T) {
		isolatedRoot, homeDir, binDir := isolateProviderTestEnv(t)
		srv, rt := startIsolatedProviderServer(t, isolatedRoot, homeDir, binDir)
		t.Cleanup(func() { shutdownIsolatedProviderServer(srv, rt) })

		authPath := srv.providerAuthJSONPath()
		if err := os.MkdirAll(authPath, 0o700); err != nil {
			t.Fatalf("MkdirAll(%s): %v", authPath, err)
		}

		rec := postDisconnect(t, srv, "anthropic")
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("disconnect with directory auth.json = %d, want 500; body=%s", rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), `"ok":true`) {
			t.Fatalf("disconnect falsely returned ok=true when auth.json is a directory: %s", rec.Body.String())
		}
	})

	t.Run("malformed_auth_json_does_not_leak_secret_to_response_or_logs", func(t *testing.T) {
		isolatedRoot, homeDir, binDir := isolateProviderTestEnv(t)
		srv, rt := startIsolatedProviderServer(t, isolatedRoot, homeDir, binDir)
		t.Cleanup(func() { shutdownIsolatedProviderServer(srv, rt) })

		const secret = "sk-ant-malformed-secret-canary-998877"
		authPath := srv.providerAuthJSONPath()
		if err := os.MkdirAll(filepath.Dir(authPath), 0o700); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		// Unquoted secret triggers JSON.parse SyntaxError whose raw message quotes the token.
		if err := os.WriteFile(authPath, []byte(`{"anthropic": `+secret+`}`), 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}

		rec := postDisconnect(t, srv, "anthropic")
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("disconnect with malformed auth.json = %d, want 500; body=%s", rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), `"ok":true`) {
			t.Fatalf("disconnect falsely returned ok=true on malformed auth.json: %s", rec.Body.String())
		}
		assertNoSecretsInResponseOrLogs(t, srv, rec.Body.String(), secret)
	})
}

func TestDisconnectHandlesOtherCredentialSources(t *testing.T) {
	t.Run("env_only_provider_refused_without_logging_secret", func(t *testing.T) {
		isolatedRoot, homeDir, binDir := isolateProviderTestEnv(t)
		const envSecret = "sk-openai-env-canary-112233"
		t.Setenv("OPENAI_API_KEY", envSecret)

		srv, rt := startIsolatedProviderServer(t, isolatedRoot, homeDir, binDir)
		t.Cleanup(func() { shutdownIsolatedProviderServer(srv, rt) })

		rec := postDisconnect(t, srv, "openai")
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("disconnect env-only openai = %d, want 400; body=%s", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "OPENAI_API_KEY") {
			t.Fatalf("expected error naming OPENAI_API_KEY, got: %s", rec.Body.String())
		}
		assertNoSecretsInResponseOrLogs(t, srv, rec.Body.String(), envSecret)
	})

	t.Run("vault_only_provider_disconnects_and_stays_removed_after_restart", func(t *testing.T) {
		isolatedRoot, homeDir, binDir := isolateProviderTestEnv(t)
		const vaultSecret = "sk-openai-vault-canary-556677"

		srv, rt := startIsolatedProviderServer(t, isolatedRoot, homeDir, binDir)
		if _, err := rt.SetSecret("OPENAI_API_KEY", vaultSecret); err != nil {
			t.Fatalf("SetSecret: %v", err)
		}

		rec := postDisconnect(t, srv, "openai")
		if rec.Code != http.StatusOK {
			t.Fatalf("disconnect vault-only openai = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		assertNoSecretsInResponseOrLogs(t, srv, rec.Body.String(), vaultSecret)

		shutdownIsolatedProviderServer(srv, rt)
		srv2, rt2 := startIsolatedProviderServer(t, isolatedRoot, homeDir, binDir)
		t.Cleanup(func() { shutdownIsolatedProviderServer(srv2, rt2) })

		if _, ok, _ := rt2.ResolveSecret("OPENAI_API_KEY"); ok {
			t.Fatal("OPENAI_API_KEY still present in vault after restart")
		}
		if view, ok := findProviderView(fetchProviderSetupViews(t, srv2), "openai"); ok && view.Status == "signedIn" {
			t.Fatalf("openai unexpectedly still signedIn after restart: %+v", view)
		}
	})

	t.Run("kept_models_file_without_vault_or_auth_json_refused", func(t *testing.T) {
		isolatedRoot, homeDir, binDir := isolateProviderTestEnv(t)
		const fileSecret = "sk-kept-file-canary-889900"

		srv, rt := startIsolatedProviderServer(t, isolatedRoot, homeDir, binDir)
		t.Cleanup(func() { shutdownIsolatedProviderServer(srv, rt) })

		modelsPath := filepath.Join(srv.agentDir(), "models.json")
		if err := os.MkdirAll(filepath.Dir(modelsPath), 0o700); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		raw := `{"providers":{"keptbox":{"baseUrl":"http://127.0.0.1:9/v1","api":"openai-completions","apiKey":"` + fileSecret + `","models":[{"id":"m1"}]}}}`
		if err := os.WriteFile(modelsPath, []byte(raw), 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}

		rec := postDisconnect(t, srv, "keptbox")
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("disconnect kept models.json provider = %d, want 400; body=%s", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "edit the file") {
			t.Fatalf("expected edit-the-file refusal, got: %s", rec.Body.String())
		}
		assertNoSecretsInResponseOrLogs(t, srv, rec.Body.String(), fileSecret)
	})
}
