package codingagent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/ai"
)

// provider-composer applies custom model upserts before modelOverrides, and
// composes headers/auth for Radius just as for other built-in providers.
func TestRadiusModelsJSONComposition(t *testing.T) {
	t.Setenv("RADIUS_API_KEY", "")
	registry, _, store := radiusTestRegistry(t, `{"providers":{"radius-dev":{
		"oauth":"radius","baseUrl":"https://configured.example/v1","apiKey":"configured-key",
		"headers":{"X-Provider":"provider"},"modelOverrides":{"auto":{"name":"Override","contextWindow":4242,"headers":{"X-Model":"override"}}},
		"models":[{"id":"auto","name":"Defined","maxTokens":77},{"id":"custom","api":"pi-messages","name":"Custom"}]
	}}}`, nil)
	config, _ := ai.GetRadiusCredentialConfig(&ai.Credential{GatewayConfig: json.RawMessage(radiusTestConfigJSON("https://catalog.example/v1"))})
	models := ai.GetRadiusModelsFromConfig("radius-dev", config)
	if err := store.Write(t.Context(), "radius-dev", ai.ModelsStoreEntry{Models: []ai.AnyModel{models[0]}, Source: "https://configured.example"}); err != nil {
		t.Fatal(err)
	}
	registry.RefreshCatalogs(t.Context(), CatalogRefreshOptions{})
	entry, ok := registry.Resolve("radius-dev", "auto")
	if !ok || entry.DisplayName != "Override" || entry.ContextWindow != 4242 || entry.MaxTokens != 77 || entry.BaseURL != "https://configured.example/v1" || entry.API != "pi-messages" || entry.Headers["X-Provider"] != "provider" || entry.Headers["X-Model"] != "override" {
		t.Errorf("composed auto = %+v, %t", entry, ok)
	}
	if custom, ok := registry.Resolve("radius-dev", "custom"); !ok || custom.DisplayName != "Custom" || custom.API != "pi-messages" || !registry.HasModelDefinition("radius-dev", "custom") {
		t.Errorf("custom definition = %+v, %t", custom, ok)
	}
	for name, entries := range map[string][]ModelEntry{"all": registry.GetAll(), "available": registry.GetAvailable()} {
		seen := map[string]int{}
		for _, entry := range entries {
			if entry.ProviderID == "radius-dev" {
				seen[entry.ModelID]++
				if entry.ModelID == "auto" && entry.DisplayName != "Override" {
					t.Errorf("%s returned uncomposed auto: %+v", name, entry)
				}
			}
		}
		if seen["auto"] != 1 || seen["custom"] != 1 || len(seen) != 2 {
			t.Errorf("%s identities = %v; want each composed model once", name, seen)
		}
	}
	if !registry.HasConfiguredAuth("radius-dev") {
		t.Error("configured API key did not make Radius available")
	}
	if key, err := registry.RadiusAPIKey(context.Background(), "radius-dev"); err != nil || key != "configured-key" {
		t.Errorf("request key = %q, %v", key, err)
	}
}

func TestRadiusCatalogRefreshUsesConfiguredAPIKey(t *testing.T) {
	t.Setenv("RADIUS_API_KEY", "environment-key")
	gateway := newRadiusTestGateway(t, func(w http.ResponseWriter, r *http.Request, origin string) {
		if got := r.Header.Get("Authorization"); got != "Bearer configured-key" {
			t.Errorf("catalog auth = %q", got)
		}
		serveRadiusConfig(w, r, origin)
	})
	registry, _, _ := radiusTestRegistry(t, `{"providers":{"radius-dev":{"oauth":"radius","baseUrl":"`+gateway.server.URL+`/v1","apiKey":"configured-key","modelOverrides":{"auto":{"name":"Configured override"}}}}}`, nil)
	result := registry.RefreshCatalogs(t.Context(), CatalogRefreshOptions{AllowNetwork: true, Providers: []string{"radius-dev"}})
	if len(result.Errors) != 0 || result.Aborted {
		t.Fatal(result)
	}
	entry, ok := registry.Resolve("radius-dev", "auto")
	if !ok || entry.DisplayName != "Configured override" || entry.BaseURL != gateway.server.URL+"/v1" {
		t.Fatalf("refreshed composed model = %+v, %t", entry, ok)
	}
}

func TestRadiusCompositionPreservesCatalogURLUnlessPlainOverride(t *testing.T) {
	for _, oauth := range []bool{false, true} {
		config := `{"providers":{"radius":{"baseUrl":"https://configured.example/v1","modelOverrides":{"balanced":{"name":"Renamed"}}`
		if oauth {
			config += `,"oauth":"radius"`
		}
		config += `}}}`
		registry, _, store := radiusTestRegistry(t, config, nil)
		source := ai.DefaultRadiusGateway
		if oauth {
			source = "https://configured.example"
		}
		if err := store.Write(t.Context(), "radius", ai.ModelsStoreEntry{Models: mustStoredModels([]json.RawMessage{json.RawMessage(`{"id":"balanced","name":"Cached","provider":"radius","api":"pi-messages","baseUrl":"https://catalog.example/v1","input":["text"],"cost":{"input":1},"contextWindow":1000,"maxTokens":50}`)}), Source: source}); err != nil {
			t.Fatal(err)
		}
		registry.RefreshCatalogs(t.Context(), CatalogRefreshOptions{})
		wantURL := "https://configured.example/v1"
		if oauth {
			wantURL = "https://catalog.example/v1"
		}
		entry, ok := registry.Resolve("radius", "balanced")
		if !ok || entry.BaseURL != wantURL || entry.DisplayName != "Renamed" || entry.InputCost != 1 || entry.MaxTokens != 50 {
			t.Errorf("oauth=%t entry=%+v found=%t", oauth, entry, ok)
		}
	}
}

func TestRadiusConfiguredCredentialPrecedence(t *testing.T) {
	t.Setenv("RADIUS_API_KEY", "environment-key")
	t.Setenv("RADIUS_TEST_MISSING", "")
	for _, tc := range []struct {
		name, configured string
		stored           *ai.Credential
		want             string
		wantError        bool
	}{
		{name: "configured", configured: "configured-key", want: "configured-key"},
		{name: "stored", configured: "configured-key", stored: &ai.Credential{Type: ai.CredentialAPIKey, Key: "stored-key"}, want: "stored-key"},
		{name: "empty-stored-falls-to-env", configured: "configured-key", stored: &ai.Credential{Type: ai.CredentialAPIKey}, want: "environment-key"},
		{name: "missing-configured-env-errors", configured: "$RADIUS_TEST_MISSING", wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			credentials := map[string]ai.Credential{}
			if tc.stored != nil {
				credentials["radius"] = *tc.stored
			}
			registry, _, _ := radiusTestRegistry(t, `{"providers":{"radius":{"apiKey":"`+tc.configured+`"}}}`, credentials)
			key, err := registry.RadiusAPIKey(t.Context(), "radius")
			if (err != nil) != tc.wantError || key != tc.want {
				t.Fatalf("key=%q err=%v; want %q error=%t", key, err, tc.want, tc.wantError)
			}
			if tc.wantError && registry.HasConfiguredAuth("radius") {
				t.Fatal("missing configured variable fell through to unrelated environment key")
			}
		})
	}
}

// radius-config.ts:61-68 getRadiusModelsFromConfig spreads each gateway model, so a model's samplingParamsByThinkingLevel (types.ts:1133)
// travels from the stored Radius catalog to the composed catalog entry that simple-options.ts:30 reads per effective thinking level.
func TestRadiusCatalogEntryCarriesSamplingParamsByThinkingLevel(t *testing.T) {
	t.Setenv("RADIUS_API_KEY", "")
	registry, _, store := radiusTestRegistry(t, `{"providers":{"radius-dev":{"oauth":"radius","baseUrl":"https://configured.example/v1","apiKey":"configured-key"}}}`, nil)
	document := `{"baseUrl":"https://catalog.example/v1","models":[{"id":"auto","name":"Radius Auto","reasoning":true,"input":["text"],"cost":{"input":1,"output":2,"cacheRead":0,"cacheWrite":0},"contextWindow":1000,"maxTokens":100,"samplingParamsByThinkingLevel":{"high":{"temperature":0.2}}}]}`
	config, _ := ai.GetRadiusCredentialConfig(&ai.Credential{GatewayConfig: json.RawMessage(document)})
	if err := store.Write(t.Context(), "radius-dev", ai.ModelsStoreEntry{Source: "https://configured.example", Models: []ai.AnyModel{ai.GetRadiusModelsFromConfig("radius-dev", config)[0]}}); err != nil {
		t.Fatal(err)
	}
	registry.RefreshCatalogs(t.Context(), CatalogRefreshOptions{})
	entry, ok := registry.Resolve("radius-dev", "auto")
	want := ai.SamplingParamsByThinkingLevel{"high": {"temperature": 0.2}}
	if !ok || !reflect.DeepEqual(entry.SamplingParamsByThinkingLevel, want) {
		t.Fatalf("entry = %+v, %t; want samplingParamsByThinkingLevel %#v", entry.SamplingParamsByThinkingLevel, ok, want)
	}
}

// provider-composer.ts modelFromJson:216-221 with an "oauth" provider: the catalog's models are the defaults, so a models.json model with no api is
// rejected only while the catalog has no model to take the api from. getError() reports `Provider "<id>": <error>` and the provider keeps its catalog
// models without the configuration.
func TestRadiusModelsJSONModelWithoutAnAPIIsRejectedUntilTheCatalogProvidesOne(t *testing.T) {
	t.Setenv("RADIUS_API_KEY", "")
	registry, _, store := radiusTestRegistry(t, `{"providers":{"radius-dev":{"oauth":"radius","baseUrl":"https://configured.example/v1","apiKey":"configured-key","models":[{"id":"custom","name":"Custom"}]}}}`, nil)
	want := `Provider "radius-dev": Provider radius-dev, model custom: no "api" specified. Set at provider or model level.`
	if got := registry.LoadError(); !strings.Contains(got, want) {
		t.Fatalf("empty catalog: error = %q, want %q", got, want)
	}
	if _, ok := registry.Resolve("radius-dev", "custom"); ok {
		t.Fatal("a model without an api was composed from an empty catalog")
	}

	config, _ := ai.GetRadiusCredentialConfig(&ai.Credential{GatewayConfig: json.RawMessage(radiusTestConfigJSON("https://catalog.example/v1"))})
	if err := store.Write(t.Context(), "radius-dev", ai.ModelsStoreEntry{Source: "https://configured.example", Models: []ai.AnyModel{ai.GetRadiusModelsFromConfig("radius-dev", config)[0]}}); err != nil {
		t.Fatal(err)
	}
	registry.RefreshCatalogs(t.Context(), CatalogRefreshOptions{})
	if got := registry.LoadError(); strings.Contains(got, "no \"api\" specified") {
		t.Fatalf("catalog loaded: error = %q", got)
	}
	entry, ok := registry.Resolve("radius-dev", "custom")
	if !ok || entry.API == "" {
		t.Fatalf("catalog loaded: custom resolved=%v api=%q, want the api taken from the catalog", ok, entry.API)
	}
}

func TestRadiusBuiltinBaseAndDefaultModelID(t *testing.T) {
	t.Setenv("RADIUS_API_KEY", "")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"baseUrl":"` + "http://" + r.Host + `/v1","defaultModel":"recommended","models":[{"id":"first","name":"First","reasoning":false,"input":["text"],"cost":{"input":1,"output":2,"cacheRead":0,"cacheWrite":0},"contextWindow":1000,"maxTokens":100},{"id":"recommended","name":"Recommended","reasoning":true,"input":["text"],"cost":{"input":1,"output":2,"cacheRead":0,"cacheWrite":0},"contextWindow":2000,"maxTokens":200}]}`))
	}))
	defer server.Close()

	registry, _, _ := radiusTestRegistry(t, `{"providers":{"radius-dev":{"oauth":"radius","baseUrl":"`+server.URL+`/v1","apiKey":"configured-key"}}}`, nil)
	base := registry.builtinBase("radius-dev", nil)
	if base == nil || base.GetDefaultModelID == nil || base.RefreshModels == nil {
		t.Fatalf("builtinBase(radius-dev) = %+v, want non-nil GetDefaultModelID and RefreshModels", base)
	}
	if got := registry.ProviderDefaultModelID("radius-dev"); got != "" {
		t.Fatalf("ProviderDefaultModelID before refresh = %q, want empty", got)
	}
	dynamic := registry.DynamicDefaultProviders()
	if !slices.ContainsFunc(dynamic, func(info DynamicProviderInfo) bool { return info.ID == "radius" }) {
		t.Fatalf("DynamicDefaultProviders = %+v, want built-in radius included", dynamic)
	}
	if !slices.ContainsFunc(dynamic, func(info DynamicProviderInfo) bool { return info.ID == "radius-dev" }) {
		t.Fatalf("DynamicDefaultProviders = %+v, want configured radius-dev included", dynamic)
	}

	res := registry.RefreshCatalogs(t.Context(), CatalogRefreshOptions{AllowNetwork: true, Providers: []string{"radius-dev"}})
	if err := res.Errors["radius-dev"]; err != nil {
		t.Fatalf("RefreshCatalogs error: %v", err)
	}
	if got := registry.ProviderDefaultModelID("radius-dev"); got != "recommended" {
		t.Fatalf("ProviderDefaultModelID after refresh = %q, want %q", got, "recommended")
	}
	if got := base.GetDefaultModelID(); got != "recommended" {
		t.Fatalf("builtinBase.GetDefaultModelID() = %q, want %q", got, "recommended")
	}
}

func TestDropUncomposableProvidersAllowsImageAndClassifierModelOverrides(t *testing.T) {
	config := &modelsConfig{
		Providers: map[string]providerConfig{
			"img-only": {
				ImageModelOverrides: map[string]imageModelOverrideJSON{
					"flux": {Name: "Flux Custom"},
				},
			},
			"cls-only": {
				ClassifierModelOverrides: map[string]classifierModelOverrideJSON{
					"jev": {Name: "Jev Custom"},
				},
			},
			"empty": {},
		},
	}
	failures := dropUncomposableProviders(config)
	if _, ok := config.Providers["img-only"]; !ok {
		t.Fatal("provider with only imageModelOverrides was dropped")
	}
	if _, ok := config.Providers["cls-only"]; !ok {
		t.Fatal("provider with only classifierModelOverrides was dropped")
	}
	if _, ok := config.Providers["empty"]; ok {
		t.Fatal("empty provider was not dropped")
	}
	if len(failures) != 1 || !strings.Contains(failures[0], `"imageModelOverrides"`) || !strings.Contains(failures[0], `"classifierModelOverrides"`) {
		t.Fatalf("failures = %v, want message naming imageModelOverrides and classifierModelOverrides", failures)
	}
}

func TestRequestAuthRuntimeRawModelHeadersImageAndClassifierOverrides(t *testing.T) {
	dir := t.TempDir()
	modelsJSON := `{
		"providers": {
			"openai": {
				"modelOverrides": {
					"shared": {"headers": {"X-Role": "chat"}}
				},
				"imageModelOverrides": {
					"shared": {"headers": {"X-Role": "image", "X-Image": "yes"}}
				},
				"classifierModelOverrides": {
					"shared": {"headers": {"X-Role": "classifier", "X-Classifier": "yes"}}
				}
			}
		}
	}`
	if err := os.WriteFile(filepath.Join(dir, "models.json"), []byte(modelsJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	creds := ai.NewInMemoryCredentialStore()
	if _, err := creds.Modify(t.Context(), "openai", func(*ai.Credential) (*ai.Credential, error) {
		c := ai.Credential{Type: ai.CredentialAPIKey, Key: "sk-test"}
		return &c, nil
	}); err != nil {
		t.Fatal(err)
	}
	rt, err := NewRequestAuthRuntime(t.Context(), RequestAuthRuntimeOptions{
		Credentials:     creds,
		AgentDir:        dir,
		RefreshOnCreate: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	hdrVal := func(h ai.ProviderHeaders, k string) string {
		if ptr := h[k]; ptr != nil {
			return *ptr
		}
		return ""
	}

	imgAuth, err := rt.GetModelAuth(t.Context(), RuntimeModel{Provider: "openai", ID: "shared", NativeModel: &ai.Model{Type: ai.ModelTypeImage}}, ai.AuthResolutionOverrides{})
	if err != nil || imgAuth == nil {
		t.Fatalf("image GetModelAuth = %+v, %v", imgAuth, err)
	}
	if hdrVal(imgAuth.Auth.Headers, "X-Role") != "image" || hdrVal(imgAuth.Auth.Headers, "X-Image") != "yes" || hdrVal(imgAuth.Auth.Headers, "X-Classifier") != "" {
		t.Fatalf("image headers = %v, want X-Role=image X-Image=yes", imgAuth.Auth.Headers)
	}

	clsAuth, err := rt.GetModelAuth(t.Context(), RuntimeModel{Provider: "openai", ID: "shared", NativeModel: &ai.Model{Type: ai.ModelTypeClassifier}}, ai.AuthResolutionOverrides{})
	if err != nil || clsAuth == nil {
		t.Fatalf("classifier GetModelAuth = %+v, %v", clsAuth, err)
	}
	if hdrVal(clsAuth.Auth.Headers, "X-Role") != "classifier" || hdrVal(clsAuth.Auth.Headers, "X-Classifier") != "yes" || hdrVal(clsAuth.Auth.Headers, "X-Image") != "" {
		t.Fatalf("classifier headers = %v, want X-Role=classifier X-Classifier=yes", clsAuth.Auth.Headers)
	}

	chatAuth, err := rt.GetModelAuth(t.Context(), RuntimeModel{Provider: "openai", ID: "shared", NativeModel: &ai.Model{Type: ai.ModelTypeChat}}, ai.AuthResolutionOverrides{})
	if err != nil || chatAuth == nil {
		t.Fatalf("chat GetModelAuth = %+v, %v", chatAuth, err)
	}
	if hdrVal(chatAuth.Auth.Headers, "X-Role") != "chat" || hdrVal(chatAuth.Auth.Headers, "X-Image") != "" || hdrVal(chatAuth.Auth.Headers, "X-Classifier") != "" {
		t.Fatalf("chat headers = %v, want X-Role=chat only", chatAuth.Auth.Headers)
	}
}

func TestResolveRegistryTypedModelAuthAppliesImageAndClassifierOverrideHeaders(t *testing.T) {
	dir := t.TempDir()
	modelsJSON := `{
		"providers": {
			"openai": {
				"headers": {"X-Provider": "base", "X-Role": "provider"},
				"modelOverrides": {
					"shared": {"headers": {"X-Role": "chat"}}
				},
				"imageModelOverrides": {
					"shared": {"headers": {"X-Role": "image", "X-Image": "yes"}}
				},
				"classifierModelOverrides": {
					"shared": {"headers": {"X-Role": "classifier", "X-Classifier": "yes"}}
				}
			}
		}
	}`
	if err := os.WriteFile(filepath.Join(dir, "models.json"), []byte(modelsJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	creds := ai.NewInMemoryCredentialStore()
	if _, err := creds.Modify(t.Context(), "openai", func(*ai.Credential) (*ai.Credential, error) {
		c := ai.Credential{Type: ai.CredentialAPIKey, Key: "sk-test"}
		return &c, nil
	}); err != nil {
		t.Fatal(err)
	}
	registry := NewModelRegistry(dir)
	if loadErr := registry.LoadError(); loadErr != "" {
		t.Fatalf("unexpected models.json load error: %s", loadErr)
	}
	registry.SetCredentialStore(creds)

	hdrVal := func(h ai.ProviderHeaders, k string) (string, bool) {
		ptr, ok := h[k]
		if !ok || ptr == nil {
			return "", ok
		}
		return *ptr, true
	}

	imgModel := &ai.ImageModel{
		ID:       "shared",
		Provider: "openai",
		API:      ai.ImageAPI("openai-images"),
		Headers:  map[string]string{"X-Role": "intrinsic-image", "X-Intrinsic": "img"},
	}
	imgAuth, err := registry.ResolveRegistryTypedModelAuth(t.Context(), imgModel)
	if err != nil || imgAuth == nil {
		t.Fatalf("ResolveRegistryTypedModelAuth(image) = %+v, %v", imgAuth, err)
	}
	if v, _ := hdrVal(imgAuth.Auth.Headers, "X-Role"); v != "image" {
		t.Fatalf("image X-Role = %q, want %q", v, "image")
	}
	if v, _ := hdrVal(imgAuth.Auth.Headers, "X-Image"); v != "yes" {
		t.Fatalf("image X-Image = %q, want %q", v, "yes")
	}
	if v, _ := hdrVal(imgAuth.Auth.Headers, "X-Provider"); v != "base" {
		t.Fatalf("image X-Provider = %q, want %q", v, "base")
	}
	if v, _ := hdrVal(imgAuth.Auth.Headers, "X-Intrinsic"); v != "img" {
		t.Fatalf("image X-Intrinsic = %q, want %q", v, "img")
	}
	if _, ok := hdrVal(imgAuth.Auth.Headers, "X-Classifier"); ok {
		t.Fatalf("image headers leaked X-Classifier: %v", imgAuth.Auth.Headers)
	}

	clsModel := &ai.ClassifierModel{
		ID:       "shared",
		Provider: "openai",
		API:      ai.ClassifierAPIOpenAIDecisions,
		Headers:  map[string]string{"X-Role": "intrinsic-classifier", "X-Intrinsic": "cls"},
	}
	clsAuth, err := registry.ResolveRegistryTypedModelAuth(t.Context(), clsModel)
	if err != nil || clsAuth == nil {
		t.Fatalf("ResolveRegistryTypedModelAuth(classifier) = %+v, %v", clsAuth, err)
	}
	if v, _ := hdrVal(clsAuth.Auth.Headers, "X-Role"); v != "classifier" {
		t.Fatalf("classifier X-Role = %q, want %q", v, "classifier")
	}
	if v, _ := hdrVal(clsAuth.Auth.Headers, "X-Classifier"); v != "yes" {
		t.Fatalf("classifier X-Classifier = %q, want %q", v, "yes")
	}
	if v, _ := hdrVal(clsAuth.Auth.Headers, "X-Provider"); v != "base" {
		t.Fatalf("classifier X-Provider = %q, want %q", v, "base")
	}
	if v, _ := hdrVal(clsAuth.Auth.Headers, "X-Intrinsic"); v != "cls" {
		t.Fatalf("classifier X-Intrinsic = %q, want %q", v, "cls")
	}
	if _, ok := hdrVal(clsAuth.Auth.Headers, "X-Image"); ok {
		t.Fatalf("classifier headers leaked X-Image: %v", clsAuth.Auth.Headers)
	}
}
