package codingagent

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/internal/pigstrip"
)

func cacheableRevision(t *testing.T, r *ModelRegistry) uint64 {
	t.Helper()
	revision, ok := r.ExtensionCatalogRevision()
	if !ok {
		t.Fatal("registry-owned metadata was not cacheable")
	}
	return revision
}

func TestExtensionCatalogRevisionPrecedesRegistrationObservers(t *testing.T) {
	r := NewModelRegistryWithModelsPath("")
	t.Cleanup(r.CloseModelTasks)
	previous := cacheableRevision(t, r)
	// The availability projection reads after each commit but before observers.
	var seen []string
	r.SetAvailabilitySnapshot(nil, func(id string, _ *ai.AuthCheck, _ func() []string) {
		current := cacheableRevision(t, r)
		if current == previous {
			t.Error("committed catalog still has the previous revision")
		}
		previous = current
		for _, model := range r.GetProviderModelData(id) {
			seen = append(seen, model.DisplayName)
		}
	})
	config := extension.ProviderConfig{BaseURL: "https://example.invalid", API: ai.APIOpenAICompletions, Models: []extension.ProviderModelConfig{{ID: "same", Name: "before"}}}
	if err := r.RegisterExtensionProvider("revision", config); err != nil {
		t.Fatal(err)
	}
	if err := r.RegisterExtensionProvider("revision", extension.ProviderConfig{Models: []extension.ProviderModelConfig{{ID: "invalid"}}}); err == nil || cacheableRevision(t, r) != previous {
		t.Fatal("a rejected registration must not invalidate the previous catalog")
	}
	r.SetRuntimeAPIKey("revision", "key")
	if cacheableRevision(t, r) != previous || !r.HasConfiguredAuth("revision") {
		t.Fatal("an auth-only update must be visible without replacing the catalog")
	}
	config.Models[0].Name = "after"
	r.SetProvider("revision", config)
	r.UnregisterProvider("revision")
	if !slices.Equal(seen, []string{"before", "after"}) || r.GetProviderModelDataByID("revision", "same") != nil {
		t.Fatalf("models at registration commits: %v", seen)
	}
}

func TestExtensionCatalogRevisionOwnsModelsJSONOrder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "models.json")
	write := func(first, second string) {
		t.Helper()
		const config = `:{"api":"openai-completions","baseUrl":"https://example.invalid","models":[{"id":"m"}]}`
		data := `{"providers":{"` + first + `"` + config + `,"` + second + `"` + config + `}}`
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("revision-z", "revision-a")
	r := NewModelRegistryWithModelsPath(path)
	before := cacheableRevision(t, r)
	write("revision-a", "revision-z")
	if ids := r.modelProviderIDs(); !slices.Equal(ids[len(ids)-2:], []string{"revision-z", "revision-a"}) {
		t.Fatalf("an uncommitted file edit changed provider order: %v", ids)
	}
	r.refreshContext(context.WithValue(t.Context(), backgroundRefreshKey{}, true), nil)
	if ids := r.modelProviderIDs(); cacheableRevision(t, r) == before || !slices.Equal(ids[len(ids)-2:], []string{"revision-a", "revision-z"}) {
		t.Fatalf("the background reload did not publish the reordered catalog: %v", ids)
	}
}

func TestExtensionCatalogRevisionRejectsUnversionedSources(t *testing.T) {
	r := NewModelRegistryWithModelsPath("")
	t.Cleanup(r.CloseModelTasks)
	before := cacheableRevision(t, r)
	provider := countingNativeProvider(new(atomic.Int32))
	if err := r.RegisterNativeProvider(t.Context(), provider); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.ExtensionCatalogRevision(); ok {
		t.Error("native carrier was cacheable")
	}
	r.UnregisterProvider(provider.ID)
	if cacheableRevision(t, r) == before {
		t.Error("a listing spanning a native registration and removal could be reused")
	}
	image := catalogImageModel()
	if err := r.RegisterProviderInput(image.Provider, ProviderConfigInput{Models: []ai.AnyModel{image}}, nil); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.ExtensionCatalogRevision(); ok {
		t.Error("caller-owned typed models were cacheable")
	}
	r.UnregisterProvider(image.Provider)
	cacheableRevision(t, r)
	collection := r.NativeModels()
	collection.SetProvider(credentialTestProvider("direct"))
	collection.DeleteProvider("direct")
	if _, ok := r.ExtensionCatalogRevision(); ok {
		t.Error("a retained collection handle can still replace providers outside the registry")
	}
}

func TestExtensionCatalogRevisionRejectsReentrantNativeRecomposition(t *testing.T) {
	r, _, _ := radiusTestRegistry(t, `{"providers":{"live":{"baseUrl":"https://example.invalid"}}}`, nil)
	t.Cleanup(r.CloseModelTasks)
	remove := false
	provider := &ai.ModelsProvider{ID: "live", GetModels: func() ([]*ai.Model, error) {
		if remove {
			remove = false
			r.UnregisterProvider("live")
		}
		return []*ai.Model{{ID: "current", ProviderMeta: ai.ProviderMetadata{ProviderID: "live"}}}, nil
	}}
	if err := r.RegisterNativeModelsProvider(provider); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.ExtensionCatalogRevision(); ok {
		t.Fatal("a live provider callback was cacheable")
	}
	remove = true
	r.recomposeNativeProviders(nil)
	if r.GetProvider("live") != nil || r.GetProviderModelDataByID("live", "current") != nil {
		t.Fatal("recomposition restored a provider that was unregistered by its callback")
	}
	cacheableRevision(t, r)
}

func TestExtensionCatalogRevisionTracksTypedRemoteAndRadiusCommits(t *testing.T) {
	r, _, store := radiusTestRegistry(t, "", map[string]ai.Credential{RadiusProviderID: radiusOAuthCredential(radiusTestConfigJSON("https://radius.example.com/v1"))})
	t.Cleanup(r.CloseModelTasks)
	if err := store.Write(t.Context(), RadiusProviderID, ai.ModelsStoreEntry{
		Source: ai.DefaultRadiusGateway,
		Models: []ai.AnyModel{&ai.Model{
			ID:           "auto",
			ProviderMeta: ai.ProviderMetadata{ProviderID: RadiusProviderID, API: ai.APIPiMessages, BaseURL: ai.DefaultRadiusGateway + "/v1"},
		}},
	}); err != nil {
		t.Fatal(err)
	}
	before := cacheableRevision(t, r)
	image := catalogImageModel()
	image.Provider, image.ID = "openai", "revision-image"
	overlay := r.remoteOverlay(image.Provider)
	overlay.set([]ai.AnyModel{image})
	contains := func() bool {
		return slices.ContainsFunc(r.GetProviderAllModelData(image.Provider), func(model ai.AnyModel) bool { return model.ModelID() == image.ID })
	}
	loaded := cacheableRevision(t, r)
	if loaded == before || !contains() {
		t.Fatal("an image-only remote replacement was not published")
	}
	overlay.set(nil)
	cleared := cacheableRevision(t, r)
	if cleared == loaded || contains() {
		t.Fatal("removing the remote overlay did not restore the bundled catalog")
	}
	ctx := context.WithValue(t.Context(), backgroundRefreshKey{}, true)
	if result := r.RefreshCatalogs(ctx, CatalogRefreshOptions{Providers: []string{RadiusProviderID}}); result.Aborted || len(result.Errors) > 0 {
		t.Fatalf("Radius restore: %+v", result)
	}
	if cacheableRevision(t, r) == cleared || r.GetProviderModelDataByID(RadiusProviderID, "auto") == nil {
		t.Fatal("offline Radius restore did not invalidate the catalog")
	}
}

func TestExtensionCatalogRevisionTracksBuiltinVisibility(t *testing.T) {
	r := NewModelRegistryWithModelsPath("")
	t.Setenv("PIG_GOOGLE_AI_ULTRA_CLIENT_ID", "revision-client")
	t.Setenv("PIG_GOOGLE_AI_ULTRA_CLIENT_SECRET", "")
	without := cacheableRevision(t, r)
	t.Setenv("PIG_GOOGLE_AI_ULTRA_CLIENT_SECRET", "revision-secret")
	before := cacheableRevision(t, r)
	if without == before || !slices.Contains(r.modelProviderIDs(), ai.GoogleAIUltraProviderID) {
		t.Fatal("enabling Google AI Ultra did not invalidate the provider list")
	}
	undo := pigstrip.Strip(pigstrip.ListAPIs, string(ai.APIOpenAICompletions))
	t.Cleanup(undo)
	if cacheableRevision(t, r) == before {
		t.Fatal("stripping a bundled API did not invalidate its models")
	}
}
