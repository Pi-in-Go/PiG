package codingagent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/internal/codingagent/llama"
)

func TestResolveLinkURL(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "main.go")
	if err := os.WriteFile(target, []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, direct := range []string{"https://example.com/a", "http://localhost:8080", "mailto:hi@example.com", "file:///tmp/x"} {
		if got, ok := ResolveLinkURL(direct, dir); !ok || got != direct {
			t.Errorf("ResolveLinkURL(%q) = (%q, %v), want (%q, true)", direct, got, ok, direct)
		}
	}

	for _, href := range []string{"main.go", "main.go:12", "main.go:12:4", "main.go#L12", "main.go#L12-L20"} {
		got, ok := ResolveLinkURL(href, dir)
		if !ok || !strings.HasPrefix(got, "file://") || !strings.HasSuffix(got, "/main.go") {
			t.Errorf("ResolveLinkURL(%q) = (%q, %v), want file://.../main.go", href, got, ok)
		}
	}

	if got, ok := ResolveLinkURL("does-not-exist.go:10", dir); ok || got != "" {
		t.Errorf("ResolveLinkURL(missing) = (%q, %v), want empty, false", got, ok)
	}
}

func TestShowLinkUrlsSettingDefaultAndPersistence(t *testing.T) {
	dir := t.TempDir()
	sm := NewSettingsManager(dir, dir)
	if sm.GetShowLinkUrls() {
		t.Fatal("GetShowLinkUrls default should be false")
	}
	if err := sm.SetShowLinkUrls(true); err != nil {
		t.Fatal(err)
	}
	if !sm.GetShowLinkUrls() {
		t.Fatal("GetShowLinkUrls should be true after SetShowLinkUrls(true)")
	}
	reloaded := NewSettingsManager(dir, dir)
	if !reloaded.GetShowLinkUrls() {
		t.Fatal("GetShowLinkUrls did not persist across reload")
	}
}

func TestCompactedHistoryNoticeComponent(t *testing.T) {
	comp := NewCompactedHistoryNoticeComponent(12345, 1)
	lines := comp.Render(140)
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, "[earlier messages compacted]") {
		t.Fatalf("missing heading in %q", joined)
	}
	if !strings.Contains(joined, "12,345 tokens") {
		t.Fatalf("missing formatted token count in %q", joined)
	}
	if !strings.Contains(joined, "/tree shows the full history.") {
		t.Fatalf("missing /tree hint in %q", joined)
	}
	comp.SetOutputPad(2)
	if comp.PaddingX != 2 {
		t.Fatalf("PaddingX = %d, want 2", comp.PaddingX)
	}
}

type fakeDynamicInitialModelRuntime struct {
	models        []RuntimeModel
	recommended   string
	refreshCalled int
	refreshErr    error
	refreshAdded  []RuntimeModel
}

func (f *fakeDynamicInitialModelRuntime) GetModels(providerID string) []RuntimeModel {
	return f.models
}
func (f *fakeDynamicInitialModelRuntime) HasConfiguredAuth(providerID string) bool { return true }
func (f *fakeDynamicInitialModelRuntime) GetModel(providerID, modelID string) *RuntimeModel {
	for i := range f.models {
		if f.models[i].Provider == providerID && f.models[i].ID == modelID {
			m := f.models[i]
			return &m
		}
	}
	return nil
}
func (f *fakeDynamicInitialModelRuntime) GetAvailableSnapshot() []RuntimeModel { return f.models }
func (f *fakeDynamicInitialModelRuntime) GetProviderDefaultModelID(providerID string) string {
	if providerID == "radius" {
		return f.recommended
	}
	return ""
}
func (f *fakeDynamicInitialModelRuntime) DynamicDefaultProviders() []DynamicProviderInfo {
	return []DynamicProviderInfo{{ID: "radius", Name: "Radius"}}
}
func (f *fakeDynamicInitialModelRuntime) RefreshProviderCatalog(ctx context.Context, providerID string) (bool, error) {
	f.refreshCalled++
	f.models = append(f.models, f.refreshAdded...)
	return false, f.refreshErr
}

func TestFindProviderDefaultAndDynamicInitialModel(t *testing.T) {
	rt := &fakeDynamicInitialModelRuntime{
		recommended: "rec-model",
		refreshAdded: []RuntimeModel{
			{Provider: "radius", ID: "other-model"},
			{Provider: "radius", ID: "rec-model"},
		},
	}
	res, err := FindInitialModel(FindInitialModelOptions{
		ModelRuntime: rt,
	})
	if err != nil {
		t.Fatal(err)
	}
	if rt.refreshCalled != 1 {
		t.Fatalf("refreshCalled = %d, want 1", rt.refreshCalled)
	}
	if res.Model == nil || res.Model.ID != "rec-model" {
		t.Fatalf("selected model = %+v, want rec-model", res.Model)
	}
}

// Ports packages/coding-agent/test/model-resolver.test.ts (v1.12.0+8af3093b):
// provider default recommendation precedence over built-in defaults and saved settings.
func TestFindInitialModelProviderRecommendationUpstream(t *testing.T) {
	openaiDefault := DefaultModelPerProvider()["openai"]
	for _, tc := range []struct {
		name        string
		recommended string
		want        string
	}{
		{"available recommendation wins over built-in default", "account", "account"},
		{"missing recommendation falls back to built-in default", "missing", openaiDefault},
		{"empty recommendation falls back to built-in default", "", openaiDefault},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt := &fakeOpenAIRecommendationRuntime{
				models: []RuntimeModel{
					{Provider: "openai", ID: "first"},
					{Provider: "openai", ID: openaiDefault},
					{Provider: "openai", ID: "account"},
				},
				recommended: tc.recommended,
			}
			res, err := FindInitialModel(FindInitialModelOptions{ModelRuntime: rt})
			if err != nil {
				t.Fatal(err)
			}
			if res.Model == nil || res.Model.ID != tc.want {
				t.Fatalf("selected = %+v, want %q", res.Model, tc.want)
			}
			if res.FallbackMessage != "" {
				t.Fatalf("unexpected fallback message: %q", res.FallbackMessage)
			}
		})
	}

	t.Run("saved defaultProvider/defaultModel wins over provider recommendation", func(t *testing.T) {
		rt := &fakeOpenAIRecommendationRuntime{
			models: []RuntimeModel{
				{Provider: "openai", ID: "first"},
				{Provider: "openai", ID: "account"},
			},
			recommended: "account",
		}
		res, err := FindInitialModel(FindInitialModelOptions{
			ModelRuntime:    rt,
			DefaultProvider: "openai",
			DefaultModelId:  "first",
		})
		if err != nil {
			t.Fatal(err)
		}
		if res.Model == nil || res.Model.ID != "first" {
			t.Fatalf("selected = %+v, want first", res.Model)
		}
	})
}

type fakeOpenAIRecommendationRuntime struct {
	models      []RuntimeModel
	recommended string
}

func (f *fakeOpenAIRecommendationRuntime) GetModels(string) []RuntimeModel        { return f.models }
func (f *fakeOpenAIRecommendationRuntime) HasConfiguredAuth(string) bool          { return true }
func (f *fakeOpenAIRecommendationRuntime) GetAvailableSnapshot() []RuntimeModel   { return f.models }
func (f *fakeOpenAIRecommendationRuntime) GetProviderDefaultModelID(string) string { return f.recommended }
func (f *fakeOpenAIRecommendationRuntime) GetModel(providerID, modelID string) *RuntimeModel {
	for i := range f.models {
		if f.models[i].Provider == providerID && f.models[i].ID == modelID {
			m := f.models[i]
			return &m
		}
	}
	return nil
}

func TestLlamaModelsProviderListsChatAndClassifierAPIs(t *testing.T) {
	p := llama.CreateLlamaProvider().ModelsProvider()
	if len(p.ChatAPIs) != 1 || p.ChatAPIs[0] != ai.APIOpenAICompletions {
		t.Fatalf("ChatAPIs = %v, want [%s]", p.ChatAPIs, ai.APIOpenAICompletions)
	}
	if len(p.ClassifierAPIs) != 2 || p.ClassifierAPIs[0] != ai.ClassifierAPITypesafeSystemOne || p.ClassifierAPIs[1] != ai.ClassifierAPILlamaCppClassify {
		t.Fatalf("ClassifierAPIs = %v", p.ClassifierAPIs)
	}
}
