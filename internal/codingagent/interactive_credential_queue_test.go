package codingagent

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/tui"
)

func newInteractiveCredentialQueueFixture(t *testing.T, providers ...*ai.ModelsProvider) (*InteractiveMode, *ModelRegistry, *ai.InMemoryAuthStorage) {
	t.Helper()
	m := newPostLoginTestMode(t)
	m.runCtx = t.Context()
	m.layout = tui.NewContainer(m.chatContainer, m.editorContainer)
	m.opts.Model = &ai.Model{ID: "faux-1", ProviderMeta: ai.ProviderMetadata{ProviderID: "faux"}}
	store := ai.NewInMemoryAuthStorage(nil)
	registry := m.opts.ModelRegistry
	registry.SetCredentialStore(store)
	registry.SetModelsStore(ai.NewInMemoryModelsStore())
	t.Cleanup(registry.CloseModelTasks)
	ids := make([]string, len(providers))
	for i, provider := range providers {
		if err := registry.RegisterNativeModelsProvider(provider); err != nil {
			t.Fatal(err)
		}
		ids[i] = provider.ID
	}
	registry.YieldToRegistrationRefresh(t.Context())
	if result := registry.RefreshNativeProviders(t.Context(), ai.ModelsRefreshOptions{AllowNetwork: new(false), Providers: ids}); result.Aborted || len(result.Errors) != 0 {
		t.Fatalf("initial refresh = %+v", result)
	}
	return m, registry, store
}

func startBlockedNativeAndInteractiveLogin(t *testing.T, m *InteractiveMode, registry *ModelRegistry, nativeID string, interactive tui.OAuthProvider, started, releaseCh chan struct{}) (<-chan error, <-chan error, func()) {
	t.Helper()
	var callers sync.WaitGroup
	release := sync.OnceFunc(func() { close(releaseCh) })
	t.Cleanup(func() { release(); callers.Wait() })
	nativeDone, interactiveDone := make(chan error, 1), make(chan error, 1)
	callers.Go(func() {
		_, err := registry.LoginNativeProvider(t.Context(), nativeID, ai.CredentialAPIKey, ai.AuthInteraction{})
		nativeDone <- err
	})
	<-started
	callers.Go(func() { interactiveDone <- m.runAPIKeyLogin(interactive) })
	synctest.Wait()
	return nativeDone, interactiveDone, release
}

func requireResolvedAPIKey(t *testing.T, registry *ModelRegistry, providerID, wantKey string) {
	t.Helper()
	resolved, err := registry.GetProviderAuth(t.Context(), providerID)
	if err != nil {
		t.Fatalf("GetProviderAuth(%q) = %v", providerID, err)
	}
	if wantKey == "" {
		if resolved != nil {
			t.Fatalf("GetProviderAuth(%q) = %+v, want nil", providerID, resolved)
		}
		return
	}
	if resolved == nil || resolved.Auth.APIKey != wantKey {
		t.Fatalf("GetProviderAuth(%q) = %+v, want key %q", providerID, resolved, wantKey)
	}
}

func TestInteractiveAPIKeyLoginSerializesWithNativeLoginSameProvider(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		firstStarted, releaseFirst := make(chan struct{}), make(chan struct{})
		var calls, active, overlap atomic.Int32
		provider := credentialTestProvider("alpha")
		provider.Name = "Alpha"
		provider.Auth.APIKey.Login = func(context.Context, ai.AuthInteraction) (ai.Credential, error) {
			if active.Add(1) > 1 {
				overlap.Add(1)
			}
			defer active.Add(-1)
			if calls.Add(1) == 1 {
				close(firstStarted)
				<-releaseFirst
				return ai.Credential{Type: ai.CredentialAPIKey, Key: "runtime-key"}, nil
			}
			return ai.Credential{Type: ai.CredentialAPIKey, Key: "interactive-key"}, nil
		}
		m, registry, store := newInteractiveCredentialQueueFixture(t, provider)
		firstDone, interactiveDone, release := startBlockedNativeAndInteractiveLogin(t, m, registry, provider.ID, tui.OAuthProvider{ID: provider.ID, Name: provider.Name, AuthType: "api_key"}, firstStarted, releaseFirst)
		if calls.Load() != 1 || overlap.Load() != 0 {
			t.Fatalf("interactive login overlapped active native login: calls=%d overlap=%d", calls.Load(), overlap.Load())
		}
		select {
		case err := <-interactiveDone:
			t.Fatalf("interactive login finished before active native login released: %v", err)
		default:
		}
		release()
		if err := <-firstDone; err != nil {
			t.Fatalf("native login = %v", err)
		}
		if err := <-interactiveDone; err != nil {
			t.Fatalf("interactive login = %v", err)
		}
		drainPostLoginTasks(m)
		if calls.Load() != 2 || overlap.Load() != 0 {
			t.Fatalf("calls=%d overlap=%d, want 2 and 0", calls.Load(), overlap.Load())
		}
		requireStoredRuntimeKey(t, store, provider.ID, "interactive-key")
		requireResolvedAPIKey(t, registry, provider.ID, "interactive-key")
		if text := plainRender(m.chatContainer); !strings.Contains(text, "Saved API key for Alpha") || strings.Contains(text, "Failed to save API key") {
			t.Fatalf("transcript = %q", text)
		}
	})
}

func TestInteractiveAPIKeyLoginAllowsDifferentProviderToProceed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		alphaStarted, releaseAlpha := make(chan struct{}), make(chan struct{})
		alpha, beta := credentialTestProvider("alpha"), credentialTestProvider("beta")
		alpha.Name, beta.Name = "Alpha", "Beta"
		alpha.Auth.APIKey.Login = func(context.Context, ai.AuthInteraction) (ai.Credential, error) {
			close(alphaStarted)
			<-releaseAlpha
			return ai.Credential{Type: ai.CredentialAPIKey, Key: "alpha-key"}, nil
		}
		m, registry, store := newInteractiveCredentialQueueFixture(t, alpha, beta)
		alphaDone, betaDone, release := startBlockedNativeAndInteractiveLogin(t, m, registry, alpha.ID, tui.OAuthProvider{ID: beta.ID, Name: beta.Name, AuthType: "api_key"}, alphaStarted, releaseAlpha)
		select {
		case err := <-betaDone:
			if err != nil {
				t.Fatalf("beta interactive login = %v", err)
			}
		default:
			t.Fatal("different provider interactive login blocked behind alpha")
		}
		requireStoredRuntimeKey(t, store, beta.ID, "beta-key")
		requireResolvedAPIKey(t, registry, beta.ID, "beta-key")
		requireStoredRuntimeKey(t, store, alpha.ID, "")
		if text := plainRender(m.chatContainer); !strings.Contains(text, "Saved API key for Beta") {
			t.Fatalf("transcript = %q", text)
		}
		release()
		if err := <-alphaDone; err != nil {
			t.Fatalf("alpha native login = %v", err)
		}
		drainPostLoginTasks(m)
		requireResolvedAPIKey(t, registry, alpha.ID, "alpha-key")
	})
}

func TestInteractiveAPIKeyLoginQueuedCancellationPreventsProviderAndPersistence(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		firstStarted, releaseFirst := make(chan struct{}), make(chan struct{})
		var calls atomic.Int32
		provider := credentialTestProvider("alpha")
		provider.Name = "Alpha"
		provider.Auth.APIKey.Login = func(context.Context, ai.AuthInteraction) (ai.Credential, error) {
			if calls.Add(1) == 1 {
				close(firstStarted)
				<-releaseFirst
				return ai.Credential{Type: ai.CredentialAPIKey, Key: "first-key"}, nil
			}
			return ai.Credential{Type: ai.CredentialAPIKey, Key: "cancelled-interactive-key"}, nil
		}
		m, registry, store := newInteractiveCredentialQueueFixture(t, provider)
		firstDone, interactiveDone, release := startBlockedNativeAndInteractiveLogin(t, m, registry, provider.ID, tui.OAuthProvider{ID: provider.ID, Name: provider.Name, AuthType: "api_key"}, firstStarted, releaseFirst)
		if calls.Load() != 1 {
			t.Fatalf("queued interactive login entered provider code: calls=%d", calls.Load())
		}
		inputCh, _ := m.modalRoute()
		if inputCh == nil {
			t.Fatal("modal input channel not armed for queued interactive login")
		}
		inputCh <- []byte("\x1b")
		synctest.Wait()
		select {
		case err := <-interactiveDone:
			if err != nil {
				t.Fatalf("cancelled interactive login = %v", err)
			}
		default:
			t.Fatal("cancelled queued interactive login did not settle")
		}
		if calls.Load() != 1 {
			t.Fatalf("cancelled interactive login ran provider code: calls=%d", calls.Load())
		}
		requireStoredRuntimeKey(t, store, provider.ID, "")
		if text := plainRender(m.chatContainer); !strings.Contains(text, "Failed to save API key for Alpha: This operation was aborted") || strings.Contains(text, "Saved API key for Alpha") {
			t.Fatalf("transcript = %q", text)
		}
		release()
		if err := <-firstDone; err != nil {
			t.Fatalf("first native login = %v", err)
		}
		drainPostLoginTasks(m)
		if calls.Load() != 1 {
			t.Fatalf("cancelled interactive login ran after predecessor settled: calls=%d", calls.Load())
		}
		requireStoredRuntimeKey(t, store, provider.ID, "first-key")
		requireResolvedAPIKey(t, registry, provider.ID, "first-key")
		if err := registry.LogoutNativeProvider(t.Context(), provider.ID); err != nil {
			t.Fatalf("follow-up logout = %v", err)
		}
		requireResolvedAPIKey(t, registry, provider.ID, "")
	})
}
