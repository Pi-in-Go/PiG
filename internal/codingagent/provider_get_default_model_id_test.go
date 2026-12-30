package codingagent

import (
	"testing"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/coding/extension"
)

// TestRegisterExtensionProviderPreservesGetDefaultModelID verifies that
// ProviderConfig.GetDefaultModelID (packages/coding-agent/src/core/extensions/types.ts:2078,
// packages/coding-agent/src/core/provider-composer.ts:91) is preserved through
// RegisterExtensionProvider onto the composed ModelsProvider.
func TestRegisterExtensionProviderPreservesGetDefaultModelID(t *testing.T) {
	registry := NewModelRegistry(t.TempDir())
	want := "recommended-model"
	err := registry.RegisterExtensionProvider("dyn-default", extension.ProviderConfig{
		BaseURL: "https://dyn-default.test/v1",
		API:     ai.APIOpenAICompletions,
		APIKey:  "test-key",
		Models: []extension.ProviderModelConfig{
			{ID: "first-model", Name: "First"},
			{ID: want, Name: "Recommended"},
		},
		GetDefaultModelID: func() string { return want },
	})
	if err != nil {
		t.Fatalf("RegisterExtensionProvider: %v", err)
	}
	provider := registry.GetProvider("dyn-default")
	if provider == nil {
		t.Fatal("GetProvider(dyn-default) = nil")
	}
	if provider.GetDefaultModelID == nil {
		t.Fatal("provider.GetDefaultModelID = nil, want callback")
	}
	if got := provider.GetDefaultModelID(); got != want {
		t.Fatalf("provider.GetDefaultModelID() = %q, want %q", got, want)
	}
}
