package codingagent

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/tui"
)

// interactive-mode.ts:getLogoutProviderOptions and showLogoutProviderSelector use the same runtime's list and logout, even for a key that exists only in the runtime overlay.
func TestInteractiveLogoutUsesSessionCredentials(t *testing.T) {
	const id = "account-only"
	for _, fail := range []bool{false, true} {
		store := ai.NewInMemoryCredentialStore()
		reg := NewModelRegistry(t.TempDir())
		t.Cleanup(reg.CloseModelTasks)
		reg.SetCredentialStore(interactiveDeleteStore{store, fail})
		provider := credentialTestProvider(id)
		provider.Name = "Session Account"
		if err := reg.RegisterNativeModelsProvider(provider); err != nil {
			t.Fatal(err)
		}
		if _, err := store.Modify(t.Context(), id, func(*ai.Credential) (*ai.Credential, error) {
			return &ai.Credential{Type: ai.CredentialOAuth, Access: "stored"}, nil
		}); err != nil {
			t.Fatal(err)
		}
		reg.SetRuntimeAPIKey(id, "override")
		reg.SetRuntimeAPIKey("overlay-only", "unrelated")
		dir := t.TempDir()
		m := NewInteractiveMode(nil, InteractiveModeOptions{AgentDir: dir, ModelRegistry: reg})
		m.chatContainer = tui.NewContainer()
		m.tuiInst = tui.NewWithOutput(io.Discard, 200, 40)
		sc := m.buildSlashContext(t.Context())
		sc.SelectAuthProvider = func(mode string, providers []tui.OAuthProvider, _ string) (tui.OAuthProvider, bool) {
			entry, ok := findOAuthProvider(providers, id)
			if !ok || mode != "logout" || entry.AuthType != "api_key" || entry.Name != provider.Name {
				t.Fatalf("session provider missing or stale: %+v", providers)
			}
			if _, ok := findOAuthProvider(providers, "overlay-only"); !ok {
				t.Fatal("missing runtime-only key")
			}
			return entry, true
		}
		err := handleLogoutCommand(sc)
		if fail && (err == nil || !strings.Contains(err.Error(), "Logout failed")) || !fail && err != nil {
			t.Fatalf("failed deletion=%t: logout error %v", fail, err)
		}
		stored, readErr := store.Read(t.Context(), id)
		key, overridden := reg.RuntimeAPIKey(id)
		if readErr != nil || (stored != nil) != fail || overridden != fail || fail && (key != "override" || stored.Access != "stored") {
			t.Fatalf("failed deletion=%t: stored=%v overridden=%t err=%v", fail, stored != nil, overridden, readErr)
		}
		if other, ok := reg.RuntimeAPIKey("overlay-only"); !ok || other != "unrelated" {
			t.Fatal("logout changed an unrelated provider")
		}
		if _, err := os.Stat(filepath.Join(dir, "auth.json")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("listing or deleting materialized an unrelated file: %v", err)
		}
	}
}

type interactiveDeleteStore struct {
	ai.CredentialStore
	fail bool
}

func (s interactiveDeleteStore) Delete(ctx context.Context, id string) error {
	if s.fail {
		return errors.New("declined by store")
	}
	return s.CredentialStore.Delete(ctx, id)
}

// interactive-mode.ts:loginProvider awaits modelRuntime.login, which reports a committed credential separately from a rejected authentication.
func TestInteractiveComposedOAuthSettlement(t *testing.T) {
	for _, outcome := range []string{"success", "login failure", "synchronization failure"} {
		t.Run(outcome, func(t *testing.T) {
			m := newPostLoginTestMode(t)
			m.runCtx = t.Context()
			m.layout = tui.NewContainer(m.chatContainer, m.editorContainer)
			m.opts.Model = &ai.Model{ID: "current", ProviderMeta: ai.ProviderMetadata{ProviderID: "other"}}
			store := ai.NewInMemoryCredentialStore()
			reg := NewModelRegistry(t.TempDir())
			reg.SetCredentialStore(store)
			t.Cleanup(reg.CloseModelTasks)
			m.opts.ModelRegistry = reg
			m.opts.AgentDir = t.TempDir()
			provider := credentialTestProvider("session-account")
			provider.Name = "Session Account"
			provider.Auth = ai.ProviderAuth{OAuth: &ai.OAuthAuth{Name: "Session sign-in", Login: func(_ context.Context, _ ai.AuthInteraction, options ai.LoginOptions) (ai.Credential, error) {
				if options.GetDeviceID == nil || options.GetDeviceID() == "" {
					return ai.Credential{}, errors.New("missing installation ID")
				}
				if outcome == "login failure" {
					return ai.Credential{}, errors.New("declined by provider")
				}
				return ai.Credential{Type: ai.CredentialOAuth, Access: "synthetic", Refresh: "synthetic-refresh", Expires: time.Now().Add(time.Hour).UnixMilli()}, nil
			}, Refresh: func(_ context.Context, c ai.Credential) (ai.Credential, error) { return c, nil }, ToAuth: func(c ai.Credential) (ai.ModelAuth, error) { return ai.ModelAuth{APIKey: c.Access}, nil }}}
			if outcome == "synchronization failure" {
				provider.RefreshModels = func(ai.RefreshModelsContext) error { return errors.New("local refresh rejected") }
			}
			if err := reg.RegisterNativeModelsProvider(provider); err != nil {
				t.Fatal(err)
			}
			if err := NewSlashRegistry().Dispatch(m.buildSlashContext(t.Context()), "/login session-account", nil); err != nil {
				t.Fatal(err)
			}
			m.backgroundTasks.Wait()
			stored, err := store.Read(t.Context(), provider.ID)
			if err != nil || (stored != nil) != (outcome != "login failure") || stored != nil && stored.Access != "synthetic" {
				t.Fatalf("unexpected store state: present=%v err=%v", stored != nil, err)
			}
			text := plainRender(m.chatContainer)
			want := map[string]string{"success": "Logged in to Session Account.", "login failure": "Failed to login to Session Account: declined by provider", "synchronization failure": "Logged in to Session Account, but local model state could not be synchronized:"}[outcome]
			if !strings.Contains(text, want) || strings.Contains(text, "auth.json") || outcome != "success" && strings.Contains(text, "Logged in to Session Account.") {
				t.Fatalf("authentication result: %q, want %q", text, want)
			}
			if _, err := os.Stat(filepath.Join(m.opts.AgentDir, "auth.json")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("sign-in opened an unrelated file: %v", err)
			}
		})
	}
}
