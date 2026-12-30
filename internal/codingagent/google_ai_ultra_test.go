// SPDX-License-Identifier: MIT

package codingagent

import (
	"slices"
	"testing"
)

func TestGoogleAIUltraCodingAgentWiring(t *testing.T) {
	if got := DefaultModelPerProvider()["google-ai-ultra"]; got != "gemini-helium" {
		t.Fatalf("DefaultModelPerProvider()[google-ai-ultra] = %q, want gemini-helium", got)
	}

	t.Run("unconfigured by default (D26: no hardcoded Pi client)", func(t *testing.T) {
		t.Setenv("PIG_GOOGLE_AI_ULTRA_CLIENT_ID", "")
		t.Setenv("PIG_GOOGLE_AI_ULTRA_CLIENT_SECRET", "")
		if _, ok := GoogleAIUltraClientConfig(); ok {
			t.Fatal("expected GoogleAIUltraClientConfig() to be unconfigured by default")
		}
		registry := NewModelRegistry(t.TempDir())
		if provider := registry.GetTypedProvider("google-ai-ultra", nil); provider != nil {
			t.Fatalf("expected nil provider when unconfigured, got %+v", provider)
		}
	})

	t.Run("registers google-ai-ultra when PiG client env vars are configured", func(t *testing.T) {
		t.Setenv("PIG_GOOGLE_AI_ULTRA_CLIENT_ID", "test-pig-client-id")
		t.Setenv("PIG_GOOGLE_AI_ULTRA_CLIENT_SECRET", "test-pig-client-secret")
		client, ok := GoogleAIUltraClientConfig()
		if !ok || client.ClientID != "test-pig-client-id" || client.ClientSecret != "test-pig-client-secret" {
			t.Fatalf("GoogleAIUltraClientConfig() = %+v, %v", client, ok)
		}
		registry := NewModelRegistry(t.TempDir())
		provider := registry.GetTypedProvider("google-ai-ultra", nil)
		if provider == nil {
			t.Fatal("ModelRegistry missing google-ai-ultra provider when configured")
		}
		if provider.Name != "Google AI Ultra plan" {
			t.Fatalf("provider.Name = %q", provider.Name)
		}
		if provider.Auth.OAuth == nil || provider.Auth.OAuth.SignedInLabel != "Google AI Ultra plan connected" || provider.Auth.OAuth.LoginLabel != "Sign in with Google (AI Ultra)" {
			t.Fatalf("provider.Auth.OAuth = %+v", provider.Auth.OAuth)
		}
		models, err := provider.GetModels()
		if err != nil || len(models) != 5 {
			t.Fatalf("models = %d, err = %v", len(models), err)
		}
		ids := make([]string, len(models))
		for i, m := range models {
			ids[i] = m.ID
		}
		for _, wantID := range []string{"gemini-helium", "gemini-4-hydrogen", "gemini-4-neon", "gemini-4-carbon", "gemini-3.5-flash-lite"} {
			if !slices.Contains(ids, wantID) {
				t.Fatalf("missing model %q in %v", wantID, ids)
			}
		}
	})
}
