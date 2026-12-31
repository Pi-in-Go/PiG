//go:build darwin || linux

package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/coding"
	codingagent "github.com/Pi-in-Go/PiG/internal/codingagent"
	"github.com/Pi-in-Go/PiG/internal/testbudget"
)

const interactiveLoginChildEnv = "PIG_TEST_INTERACTIVE_SESSION_LOGIN_CHILD"

// Verifies #148 via the real production interactive path (interactive-mode.ts:6192-6265,6433,6746;
// model-runtime.ts): /login invokes a composed-only OAuth provider registered on coding.CreateModelRuntime,
// forwards the settings device ID callback, and saves credentials only to the selected CredentialStore.
func TestInteractiveSessionLoginViaModelRuntime(t *testing.T) {
	if os.Getenv(interactiveLoginChildEnv) == "1" {
		runInteractiveSessionLoginChild(t)
		return
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	master, slave := openModePTY(t)
	defer func() { _ = master.Close() }()
	ctx, cancel := context.WithTimeout(t.Context(), testbudget.Wait(t))
	defer cancel()

	cmd := exec.CommandContext(ctx, exe, "-test.v", "-test.run=^TestInteractiveSessionLoginViaModelRuntime$")
	cmd.Env = append(os.Environ(), interactiveLoginChildEnv+"=1", "TERM=xterm-256color")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	if err := cmd.Start(); err != nil {
		_ = slave.Close()
		t.Fatalf("start interactive login child: %v", err)
	}
	_ = slave.Close()

	var output bytes.Buffer
	drained := make(chan struct{})
	go func() { defer close(drained); _, _ = io.Copy(&output, master) }()
	waitErr := cmd.Wait()
	<-drained
	if waitErr != nil {
		t.Fatalf("interactive login child failed: %v\n%s", waitErr, output.String())
	}
}

func runInteractiveSessionLoginChild(t *testing.T) {
	t.Helper()
	home, cwd := t.TempDir(), t.TempDir()
	agentDir := filepath.Join(home, "agent")
	if err := os.MkdirAll(agentDir, 0o700); err != nil {
		t.Fatalf("mkdir agent dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(agentDir, "settings.json"), []byte(`{"theme":"dark","radiusIntroShown":true,"checkForUpdates":false}`), 0o600); err != nil {
		t.Fatalf("write settings.json: %v", err)
	}
	for _, kv := range [][2]string{
		{"HOME", home}, {"PIG_HOME", home}, {"PI_HOME", home},
		{"PIG_CODING_AGENT_DIR", agentDir}, {"PI_CODING_AGENT_DIR", agentDir},
		{"PIG_OFFLINE", "1"}, {"PI_OFFLINE", "1"},
	} {
		t.Setenv(kv[0], kv[1])
	}

	store := ai.NewInMemoryCredentialStore()
	var noModelsPath *string
	modelRuntime, err := coding.CreateModelRuntime(t.Context(), coding.CreateModelRuntimeOptions{
		Credentials: store, ModelsPath: &noModelsPath, ModelsStore: ai.NewInMemoryModelsStore(), RefreshOnCreate: new(false),
	})
	if err != nil {
		t.Fatalf("CreateModelRuntime: %v", err)
	}
	t.Cleanup(modelRuntime.Close)

	const providerID, accessToken, refreshToken = "composed-oauth-login-test", "synthetic-oauth-access", "synthetic-oauth-refresh"
	if _, global := ai.GetOAuthProvider(providerID); global {
		t.Fatalf("provider %q must not be globally registered", providerID)
	}
	var invoked, deviceIDCallback atomic.Bool
	var gotDeviceID atomic.Value
	provider := &ai.ModelsProvider{
		ID: providerID, Name: "Composed OAuth Test",
		GetModels: func() ([]*ai.Model, error) {
			return []*ai.Model{{
				ID: "composed-model-1", DisplayName: "Composed Model 1", Input: []string{"text"},
				ProviderMeta: ai.ProviderMetadata{ProviderID: providerID, API: ai.APIOpenAICompletions, BaseURL: "https://composed.invalid/v1"},
				Capabilities: ai.ModelCapabilities{ContextWindow: 100000, MaxOutputTokens: 4096},
			}}, nil
		},
		Auth: ai.ProviderAuth{OAuth: &ai.OAuthAuth{
			Name: "Composed OAuth Test account",
			Login: func(_ context.Context, _ ai.AuthInteraction, options ai.LoginOptions) (ai.Credential, error) {
				invoked.Store(true)
				if options.GetDeviceID != nil {
					deviceIDCallback.Store(true)
					gotDeviceID.Store(options.GetDeviceID())
				}
				return ai.Credential{Type: ai.CredentialOAuth, Access: accessToken, Refresh: refreshToken, Expires: time.Now().Add(time.Hour).UnixMilli()}, nil
			},
			Refresh: func(_ context.Context, c ai.Credential) (ai.Credential, error) { return c, nil },
			ToAuth:  func(c ai.Credential) (ai.ModelAuth, error) { return ai.ModelAuth{APIKey: c.Access}, nil },
		}},
	}
	if err := modelRuntime.RegisterNativeProvider(provider); err != nil {
		t.Fatalf("RegisterNativeProvider: %v", err)
	}

	sessionManager, err := coding.NewInMemorySessionManager(cwd)
	if err != nil {
		t.Fatalf("NewInMemorySessionManager: %v", err)
	}
	rt, err := coding.CreateAgentSessionRuntime(t.Context(), func(_ context.Context, o coding.CreateAgentSessionRuntimeOptions) (coding.CreateAgentSessionRuntimeResult, error) {
		svcs, err := coding.CreateAgentSessionServices(coding.CreateAgentSessionServicesOptions{CWD: o.CWD, AgentDir: o.AgentDir, ModelRuntime: modelRuntime})
		if err != nil {
			return coding.CreateAgentSessionRuntimeResult{}, err
		}
		created, err := coding.CreateAgentSessionFromServices(coding.CreateAgentSessionFromServicesOptions{Services: svcs, SessionManager: o.SessionManager})
		if err != nil {
			svcs.Close()
			return coding.CreateAgentSessionRuntimeResult{}, err
		}
		return coding.CreateAgentSessionRuntimeResult{Session: created.Session, Services: svcs, ExtensionsResult: created.ExtensionsResult, Dispose: func(string) { svcs.Close() }}, nil
	}, coding.CreateAgentSessionRuntimeOptions{CWD: cwd, AgentDir: agentDir, SessionManager: sessionManager})
	if err != nil {
		t.Fatalf("CreateAgentSessionRuntime: %v", err)
	}
	t.Cleanup(func() { _ = rt.Close() })

	services, session := rt.Services(), rt.Session()
	runCtx, cancelRun := context.WithTimeout(t.Context(), testbudget.Wait(t))
	defer cancelRun()

	mode := codingagent.NewInteractiveMode(interactiveRuntime{rt}, codingagent.InteractiveModeOptions{
		CWD: cwd, AgentDir: agentDir, Settings: services.Settings(), SettingsManager: services.SettingsManager(),
		SessionHandle: session, ModelRegistry: services.Registry().ModelRegistry,
		ModelBinder: session.ModelRuntime().BindModelObject, ModelLookup: session.ModelRuntime().GetModel, ModelCatalog: session.ModelRuntime().GetModels,
		InitialMessage: "/login " + providerID, OfflineMode: true, NoThemes: true, NoSkills: true, NoPromptTemplates: true,
		StartupMark: func(label string) {
			if label == "interactive-ready" {
				cancelRun()
			}
		},
	})
	if err := mode.Run(runCtx); err != nil {
		t.Fatalf("InteractiveMode.Run: %v", err)
	}

	if !invoked.Load() {
		t.Fatalf("composed OAuth provider Login was not invoked by /login %s", providerID)
	}
	if !deviceIDCallback.Load() {
		t.Fatalf("LoginOptions.GetDeviceID callback was nil")
	}
	if got, _ := gotDeviceID.Load().(string); got == "" || got != services.SettingsManager().GetOrCreateDeviceID() {
		t.Fatalf("LoginOptions.GetDeviceID() = %q, want %q", got, services.SettingsManager().GetOrCreateDeviceID())
	}
	saved, err := store.Read(t.Context(), providerID)
	if err != nil || saved == nil || saved.Type != ai.CredentialOAuth || saved.Access != accessToken || saved.Refresh != refreshToken {
		t.Fatalf("store.Read(%q) = (%+v, %v), want synthetic OAuth credential", providerID, saved, err)
	}
	if _, err := os.Stat(filepath.Join(agentDir, "auth.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected no auth.json on disk for injected CredentialStore, stat err = %v", err)
	}
}
