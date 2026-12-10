// SPDX-License-Identifier: MIT
package codingagent

import (
	"slices"
	"testing"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/tui"
)

// Ports packages/coding-agent/test/model-resolver.test.ts: fuzzy matches prefer the lowest rank.
func TestResolveModelReferencePrefersLowestRank(t *testing.T) {
	catalog := []RuntimeModel{
		{Provider: "llama.cpp", ID: "qwen3.8-27b", Name: "qwen3.8-27b", Rank: 0},
		{Provider: "llama.cpp", ID: "unsloth/Qwen3.8-27B-GGUF:Q4_K_M", Name: "unsloth/Qwen3.8-27B-GGUF:Q4_K_M", Rank: 2},
		{Provider: "llama.cpp", ID: "z-lab/Qwen3.8-27B-DFlash2-GGUF:Q4_K_M", Name: "z-lab/Qwen3.8-27B-DFlash2-GGUF:Q4_K_M", Rank: 3},
	}
	usable := func(string) bool { return true }

	for _, tc := range []struct {
		name string
		text string
	}{
		{name: "fuzzy matches prefer the lowest rank", text: "qwen3.8"},
		{name: "rank orders fuzzy matches inside an explicit provider", text: "llama.cpp/27b"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := ResolveModelReference(ModelReferenceRequest{
				Text:           tc.text,
				ThinkingSuffix: ThinkingSuffixStrict,
				Fuzzy:          true,
			}, catalog, usable)
			if res.Status != ModelReferenceResolved || res.Model == nil {
				t.Fatalf("ResolveModelReference(%q) = status %v, want resolved", tc.text, res.Status)
			}
			if got := res.Model.Provider + "/" + res.Model.ID; got != "llama.cpp/qwen3.8-27b" {
				t.Errorf("ResolveModelReference(%q) = %q, want llama.cpp/qwen3.8-27b", tc.text, got)
			}
		})
	}
}

// Ports packages/coding-agent/src/modes/interactive/interactive-mode.ts: /model argument autocomplete shows label and ranks by penalty.
func TestModelArgCompletionsShowsLabelAndRanksByPenalty(t *testing.T) {
	dir := t.TempDir()
	reg := NewModelRegistry(dir)
	if err := reg.RegisterExtensionProvider("llama.cpp", extension.ProviderConfig{
		BaseURL: "http://127.0.0.1:9931/v1",
		APIKey:  "local",
		API:     ai.APIOpenAICompletions,
		Models: []extension.ProviderModelConfig{
			{ID: "z-lab/Qwen3.8-27B-DFlash2-GGUF:Q4_K_M", Name: "z-lab/Qwen3.8-27B-DFlash2-GGUF:Q4_K_M", Input: []string{"text"}, ContextWindow: 8192, MaxTokens: 8192, Rank: 3, Label: "hf cache · draft for qwen3.8-27b"},
			{ID: "unsloth/Qwen3.8-27B-GGUF:Q4_K_M", Name: "unsloth/Qwen3.8-27B-GGUF:Q4_K_M", Input: []string{"text"}, ContextWindow: 8192, MaxTokens: 8192, Rank: 2, Label: "hf cache · same repo as qwen3.8-27b"},
			{ID: "qwen3.8-27b", Name: "qwen3.8-27b", Input: []string{"text"}, ContextWindow: 8192, MaxTokens: 8192, Rank: 0, Label: "preset"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	m := &InteractiveMode{opts: InteractiveModeOptions{ModelRegistry: reg, AgentDir: dir}}

	// Ranking by penalty: 27b orders preset, same-repo, draft.
	got27b := m.modelArgCompletions("27b")
	wantValues := []string{
		"llama.cpp/qwen3.8-27b",
		"llama.cpp/unsloth/Qwen3.8-27B-GGUF:Q4_K_M",
		"llama.cpp/z-lab/Qwen3.8-27B-DFlash2-GGUF:Q4_K_M",
	}
	gotValues := make([]string, len(got27b))
	for i, item := range got27b {
		gotValues[i] = item.Value
	}
	if !slices.Equal(gotValues, wantValues) {
		t.Errorf("27b completions = %v, want %v", gotValues, wantValues)
	}
	if got27b[0].Description != "llama.cpp · preset" {
		t.Errorf("preset description = %q, want %q", got27b[0].Description, "llama.cpp · preset")
	}

	// Searching by label finds the draft.
	gotDraft := m.modelArgCompletions("draft")
	wantDraft := []tui.AutocompleteItem{{
		Value:       "llama.cpp/z-lab/Qwen3.8-27B-DFlash2-GGUF:Q4_K_M",
		Label:       "z-lab/Qwen3.8-27B-DFlash2-GGUF:Q4_K_M",
		Description: "llama.cpp · hf cache · draft for qwen3.8-27b",
	}}
	if !slices.Equal(gotDraft, wantDraft) {
		t.Errorf("draft completions = %+v, want %+v", gotDraft, wantDraft)
	}
}
