// SPDX-License-Identifier: MIT
package ai_test

import (
	"testing"

	"github.com/Pi-in-Go/PiG/ai"
)

// pi: packages/ai/src/providers/faux.ts:463-488
func TestFauxModelDefinitionRankAndLabel(t *testing.T) {
	core := ai.CreateFauxCore(ai.RegisterFauxProviderOptions{
		ProviderID: "llama.cpp",
		Models: []ai.FauxModelDefinition{
			{ID: "qwen3.8-27b", Label: "preset"},
			{ID: "z-lab/Qwen3.8-27B-DFlash2-GGUF:Q4_K_M", Rank: 3, Label: "hf cache · draft for qwen3.8-27b"},
		},
	})
	if len(core.Models) != 2 {
		t.Fatalf("len(core.Models) = %d, want 2", len(core.Models))
	}
	if core.Models[0].Rank != 0 || core.Models[0].Label != "preset" {
		t.Errorf("model[0] = (rank=%v, label=%q), want (0, %q)", core.Models[0].Rank, core.Models[0].Label, "preset")
	}
	if core.Models[1].Rank != 3 || core.Models[1].Label != "hf cache · draft for qwen3.8-27b" {
		t.Errorf("model[1] = (rank=%v, label=%q), want (3, %q)", core.Models[1].Rank, core.Models[1].Label, "hf cache · draft for qwen3.8-27b")
	}
}

func TestStoredModelRankAndLabelRoundTrip(t *testing.T) {
	chat := &ai.Model{
		ID:          "qwen3.8-27b",
		DisplayName: "qwen3.8-27b",
		ProviderMeta: ai.ProviderMetadata{
			ProviderID: "llama.cpp",
			API:        ai.APIOpenAICompletions,
			BaseURL:    "http://127.0.0.1:9931/v1",
		},
		Input: []ai.ModelInputModality{"text"},
		Rank:  2,
		Label: "hf cache · same repo as qwen3.8-27b",
	}
	img := &ai.ImageModel{
		ID:       "img-1",
		Name:     "Image 1",
		API:      "openrouter-images",
		Provider: "acme",
		BaseURL:  "https://acme.test",
		Input:    []string{"text"},
		Output:   []string{"image"},
		Rank:     1,
		Label:    "secondary",
	}
	cls := &ai.ClassifierModel{
		ID:            "cls-1",
		Name:          "Classifier 1",
		API:           "llama-cpp-classify",
		Provider:      "llama.cpp",
		BaseURL:       "http://127.0.0.1:9931",
		Input:         []string{"text"},
		ContextWindow: 8192,
		Rank:          3,
		Label:         "hf cache · draft for qwen3.8-27b",
	}

	rawChat, err := ai.EncodeStoredModel(chat)
	if err != nil {
		t.Fatalf("EncodeStoredModel(chat): %v", err)
	}
	decChat, known, err := ai.DecodeStoredModel(rawChat)
	if err != nil || !known {
		t.Fatalf("DecodeStoredModel(chat): known=%v err=%v", known, err)
	}
	gotChat := decChat.(*ai.Model)
	if gotChat.Rank != 2 || gotChat.Label != "hf cache · same repo as qwen3.8-27b" {
		t.Errorf("chat = (rank=%v, label=%q), want (2, %q)", gotChat.Rank, gotChat.Label, "hf cache · same repo as qwen3.8-27b")
	}

	rawImg, err := ai.EncodeStoredModel(img)
	if err != nil {
		t.Fatalf("EncodeStoredModel(img): %v", err)
	}
	decImg, known, err := ai.DecodeStoredModel(rawImg)
	if err != nil || !known {
		t.Fatalf("DecodeStoredModel(img): known=%v err=%v", known, err)
	}
	gotImg := decImg.(*ai.ImageModel)
	if gotImg.Rank != 1 || gotImg.Label != "secondary" {
		t.Errorf("img = (rank=%v, label=%q), want (1, %q)", gotImg.Rank, gotImg.Label, "secondary")
	}

	rawCls, err := ai.EncodeStoredModel(cls)
	if err != nil {
		t.Fatalf("EncodeStoredModel(cls): %v", err)
	}
	decCls, known, err := ai.DecodeStoredModel(rawCls)
	if err != nil || !known {
		t.Fatalf("DecodeStoredModel(cls): known=%v err=%v", known, err)
	}
	gotCls := decCls.(*ai.ClassifierModel)
	if gotCls.Rank != 3 || gotCls.Label != "hf cache · draft for qwen3.8-27b" {
		t.Errorf("cls = (rank=%v, label=%q), want (3, %q)", gotCls.Rank, gotCls.Label, "hf cache · draft for qwen3.8-27b")
	}
}
