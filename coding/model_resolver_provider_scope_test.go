// SPDX-License-Identifier: MIT

package coding

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/ai"
	icodingagent "github.com/Pi-in-Go/PiG/internal/codingagent"
)

// fullCatalogResolverRuntime is the reference lookup ResolveCliModel replaces: resolverRuntime's
// GetModels over every built catalog model. Pi resolves CLI selection over modelRuntime.getModels()
// (packages/coding-agent/src/core/model-resolver.ts:442-526 @ 8af3093b), restricting a candidate pool
// to --provider and then resolving exact/fuzzy references in catalog order.
type fullCatalogResolverRuntime struct {
	runtime *ModelRuntime
	models  []icodingagent.RuntimeModel
}

func newFullCatalogResolverRuntime(runtime *ModelRuntime) *fullCatalogResolverRuntime {
	return &fullCatalogResolverRuntime{runtime: runtime, models: runtimeModelsOf(runtime.GetModels())}
}

func (r *fullCatalogResolverRuntime) GetModels(providerID string) []icodingagent.RuntimeModel {
	if providerID == "" {
		return r.models
	}
	models := make([]icodingagent.RuntimeModel, 0, len(r.models))
	for _, model := range r.models {
		if model.Provider == providerID {
			models = append(models, model)
		}
	}
	return models
}

func (r *fullCatalogResolverRuntime) HasConfiguredAuth(providerID string) bool {
	return r.runtime.HasConfiguredAuth(providerID)
}

func resolveCliModelFullCatalog(options ResolveCliModelOptions, ref icodingagent.ModelResolverRuntime) ResolveCliModelResult {
	resolved := icodingagent.ResolveCliModel(options.CliProvider, options.CliModel, string(options.CliThinking), options.InlineApiKey, ref)
	result := ResolveCliModelResult{ThinkingLevel: resolved.ThinkingLevel, Warning: resolved.Warning, Error: resolved.Error}
	if resolved.Model != nil {
		result.Model = resolved.Model.SourceModel()
	}
	return result
}

func assertProviderScopedResolutionEqualsFullCatalog(t *testing.T, runtime *ModelRuntime, cases []ResolveCliModelOptions) {
	t.Helper()
	ref := newFullCatalogResolverRuntime(runtime)
	for _, options := range cases {
		options.ModelRuntime = runtime
		want := resolveCliModelFullCatalog(options, ref)
		got := ResolveCliModel(options)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("ResolveCliModel(%+v):\n got %+v\nwant %+v", options, got, want)
		}
	}
}

// ResolveCliModel's provider-scoped lookup returns exactly what resolution over every built catalog
// model returns for every model and selection form, including ambiguous results and their provider order.
func TestResolveCliModelProviderScopeEqualsFullCatalogOverAllModels(t *testing.T) {
	runtime := resolverRuntimeFixture(t)
	ref := newFullCatalogResolverRuntime(runtime)
	if len(ai.GeneratedModels) == 0 {
		t.Fatal("the catalog lists no models")
	}
	for i := range ai.GeneratedModels {
		model := &ai.GeneratedModels[i]
		options := []ResolveCliModelOptions{
			{CliModel: model.Provider + "/" + model.ID},
			{CliProvider: model.Provider, CliModel: model.ID},
			{CliModel: model.ID},
		}
		for _, option := range options {
			option.ModelRuntime = runtime
			want := resolveCliModelFullCatalog(option, ref)
			got := ResolveCliModel(option)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("model %s/%s ResolveCliModel(%+v):\n got %+v\nwant %+v", model.Provider, model.ID, option, got, want)
			}
		}
	}
}

// Named forms: patterns, fuzzy ids and names, thinking suffixes, aliases/routing variants, custom ids,
// ambiguity, and the exact error text and order of unknown provider and model.
func TestResolveCliModelProviderScopeEqualsFullCatalogForms(t *testing.T) {
	runtime := resolverRuntimeFixture(t)
	ref := newFullCatalogResolverRuntime(runtime)
	cases := []ResolveCliModelOptions{
		{},
		{CliModel: ""},
		{CliModel: "openai/gpt-4o"},
		{CliModel: "OpenAI/GPT-4o"},
		{CliProvider: "openai", CliModel: "gpt-4o"},
		{CliProvider: "OPENAI", CliModel: "openai/gpt-4o"},
		{CliModel: "gpt-4o"},
		{CliModel: "gpt-4o:high"},
		{CliModel: "openai/gpt-4o:xhigh"},
		{CliModel: "openai/not-a-model"},
		{CliModel: "openai/not-a-model:high"},
		{CliModel: "gpt-4o:extended"},
		{CliProvider: "openai", CliModel: "gpt-4o:extended"},
		{CliProvider: "openai", CliModel: "4o"},
		{CliProvider: "anthropic", CliModel: "sonnet"},
		{CliModel: "sonnet"},
		{CliModel: "sonnet:high"},
		{CliModel: "anthropic/sonnet:low"},
		{CliModel: "gpt"},
		{CliModel: "openrouter/openai/gpt-4o"},
		{CliModel: "openrouter/openai/ghost-model"},
		{CliProvider: "openrouter", CliModel: "openrouter/openai/ghost-model"},
		{CliProvider: "openai", CliModel: "custom-id", CliThinking: "medium"},
		{CliProvider: "anthropic", CliModel: "custom-id", CliThinking: "off"},
		{CliProvider: "nope", CliModel: "gpt-4o"},
		{CliModel: "nope/gpt-4o"},
		{CliModel: "definitely-missing"},
		{CliProvider: "nope", CliModel: "custom-id"},
		{CliProvider: "anthropic", CliModel: "my-custom-model"},
		{CliModel: "anthropic/my-custom-model"},
		{CliProvider: "openai", CliModel: "gpt-4o", InlineApiKey: true},
	}
	for _, tc := range cases {
		tc.ModelRuntime = runtime
		want := resolveCliModelFullCatalog(tc, ref)
		got := ResolveCliModel(tc)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("ResolveCliModel(%+v):\n got %+v\nwant %+v", tc, got, want)
		}
	}
	assertText := func(options ResolveCliModelOptions, want string) {
		t.Helper()
		options.ModelRuntime = runtime
		if got := ResolveCliModel(options); got.Error != want {
			t.Errorf("ResolveCliModel(%+v) error = %q, want %q", options, got.Error, want)
		}
	}
	assertText(ResolveCliModelOptions{CliProvider: "nope", CliModel: "gpt-4o"}, `Unknown provider "nope". Use --list-models to see available providers/models.`)
	assertText(ResolveCliModelOptions{CliModel: "definitely-missing"}, `Model "definitely-missing" not found. Use --list-models to see available models.`)
	// An id or name under two providers is ambiguous; both lookups report the same candidates in the same order.
	providersByID := map[string]string{}
	ambiguousID := ""
	for i := range ai.GeneratedModels {
		model := &ai.GeneratedModels[i]
		if first, ok := providersByID[model.ID]; ok && first != model.Provider {
			ambiguousID = model.ID
			break
		}
		providersByID[model.ID] = model.Provider
	}
	if ambiguousID == "" {
		t.Fatal("the catalog has no id shared by two providers")
	}
	ambiguous := ResolveCliModelOptions{CliModel: ambiguousID, ModelRuntime: runtime}
	gotAmbiguous := ResolveCliModel(ambiguous)
	if want := resolveCliModelFullCatalog(ResolveCliModelOptions{CliModel: ambiguousID}, ref); !reflect.DeepEqual(gotAmbiguous, want) || gotAmbiguous.Error == "" {
		t.Errorf("ambiguous %q = %+v, want %+v with an error", ambiguousID, gotAmbiguous, want)
	}
}

// Every default model resolves through the scoped lookup exactly as through the full catalog.
func TestResolveCliModelProviderScopeDefaultModels(t *testing.T) {
	runtime := resolverRuntimeFixture(t)
	ref := newFullCatalogResolverRuntime(runtime)
	for _, entry := range icodingagent.DefaultModelPerProviderOrder {
		for _, options := range []ResolveCliModelOptions{
			{CliProvider: entry.Provider, CliModel: entry.ModelID},
			{CliModel: entry.Provider + "/" + entry.ModelID},
		} {
			options.ModelRuntime = runtime
			want := resolveCliModelFullCatalog(options, ref)
			got := ResolveCliModel(options)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("default %s/%s ResolveCliModel(%+v):\n got %+v\nwant %+v", entry.Provider, entry.ModelID, options, got, want)
			}
		}
	}
}

// Custom models.json providers, built-in model overrides, and extension-registered providers resolve
// identically in both lookups, and the scoped source list is the full source list filtered to the provider.
func TestResolveCliModelProviderScopeCustomAndRegisteredProviders(t *testing.T) {
	t.Setenv("PIG_HOME", t.TempDir())
	agentDir := t.TempDir()
	modelsJSON := `{"providers":{
		"custom-json":{"baseUrl":"https://custom.invalid/v1","apiKey":"k","api":"openai-completions","models":[
			{"id":"json-a","name":"JSON A","input":["text"],"contextWindow":32000,"maxTokens":4000},
			{"id":"json-b","name":"JSON B","input":["text"],"contextWindow":32000,"maxTokens":4000}]},
		"openai":{"baseUrl":"https://override.invalid/v1","apiKey":"k","api":"openai-completions","modelOverrides":{"gpt-4o":{"name":"Overridden GPT"}}}
	}}`
	if err := os.WriteFile(filepath.Join(agentDir, "models.json"), []byte(modelsJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	services, err := CreateAgentSessionServices(CreateAgentSessionServicesOptions{CWD: t.TempDir(), AgentDir: agentDir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(services.Close)
	registerRegistryInput(t, services, "ext-gateway", registryInput("https://gateway.invalid/v1", "openai-completions", "gw-small", "gw-large"))
	registryRefresh(t, services)
	runtime := services.ModelRuntime()
	ref := newFullCatalogResolverRuntime(runtime)

	cases := []ResolveCliModelOptions{
		{CliModel: "custom-json/json-a"},
		{CliProvider: "custom-json", CliModel: "json-a"},
		{CliProvider: "CUSTOM-JSON", CliModel: "json-b"},
		{CliModel: "json-a"},
		{CliProvider: "custom-json", CliModel: "json-unknown"},
		{CliModel: "openai/gpt-4o"},
		{CliProvider: "openai", CliModel: "gpt-4o"},
		{CliModel: "ext-gateway/gw-small"},
		{CliProvider: "ext-gateway", CliModel: "gw-large"},
		{CliProvider: "EXT-GATEWAY", CliModel: "gw-small"},
		{CliModel: "gw-small"},
		{CliProvider: "custom-json", CliModel: "gw-small"},
	}
	for _, options := range cases {
		options.ModelRuntime = runtime
		want := resolveCliModelFullCatalog(options, ref)
		got := ResolveCliModel(options)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("ResolveCliModel(%+v):\n got %+v\nwant %+v", options, got, want)
		}
	}
	if got := ResolveCliModel(ResolveCliModelOptions{CliModel: "openai/gpt-4o", ModelRuntime: runtime}); got.Model == nil || got.Model.DisplayName != "Overridden GPT" {
		t.Errorf("openai/gpt-4o override = %+v, want Overridden GPT", got)
	}

	// ModelDataSourcesForProvider over the complete source list: same entries, same order, for every provider.
	registry := services.Registry()
	all := registry.GetAllModelDataSources()
	providerOf := func(source icodingagent.ModelDataSource) string {
		if source.Generated != nil {
			return source.Generated.Provider
		}
		return source.Model.ProviderMeta.ProviderID
	}
	key := func(source icodingagent.ModelDataSource) string {
		if source.Generated != nil {
			return providerOf(source) + "\x00" + source.ID() + "\x00" + source.Name()
		}
		return providerOf(source) + "\x00" + source.Model.ID + "\x00" + source.Model.DisplayName
	}
	providers := map[string]struct{}{}
	for _, source := range all {
		providers[providerOf(source)] = struct{}{}
	}
	for provider := range providers {
		for _, constraint := range []string{provider, strings.ToUpper(provider)} {
			var want []string
			for _, source := range all {
				if providerOf(source) == provider {
					want = append(want, key(source))
				}
			}
			var got []string
			for _, source := range registry.ModelDataSourcesForProvider(constraint) {
				got = append(got, key(source))
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("ModelDataSourcesForProvider(%q) = %v, want %v", constraint, got, want)
			}
		}
	}
}

// --models scope resolution reads GetAvailable and is unchanged; compare it to the complete available
// list resolved by the shared scope function.
func TestResolveModelScopePatternsEqualCompleteAvailableList(t *testing.T) {
	ctx := context.Background()
	runtime := resolverRuntimeFixture(t, "anthropic", "openai")
	patterns := []string{"anthropic/*", "openai/gpt-4o", "sonnet:high", "gpt-4o:invalid", "missing", "*sonnet*", "openai/*:low", "gpt", "nope/gpt-4o"}
	available, err := runtime.GetAvailable(ctx)
	if err != nil {
		t.Fatal(err)
	}
	refResult := icodingagent.ResolveModelScopeFromModels(patterns, runtimeModelsOf(available))
	want := scopedModelsOf(refResult.ScopedModels)
	got, err := ResolveModelScopeWithDiagnostics(ctx, patterns, runtime)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.ScopedModels, want) {
		t.Errorf("scope models:\n got %+v\nwant %+v", got.ScopedModels, want)
	}
	if !reflect.DeepEqual(got.Diagnostics, refResult.Diagnostics) {
		t.Errorf("scope diagnostics:\n got %+v\nwant %+v", got.Diagnostics, refResult.Diagnostics)
	}
	if len(got.ScopedModels) == 0 {
		t.Fatal("scope patterns matched no model")
	}
}
