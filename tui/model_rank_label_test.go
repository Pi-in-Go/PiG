// SPDX-License-Identifier: MIT
package tui

import (
	"slices"
	"strings"
	"testing"
)

func TestModelSearchLabelAndPenalty(t *testing.T) {
	item := ModelSearchItem{ID: "qwen3.8-27b", Provider: "llama.cpp", Label: "preset"}
	if got, want := GetModelSearchText(item), "qwen3.8-27b llama.cpp llama.cpp/qwen3.8-27b llama.cpp qwen3.8-27b preset"; got != want {
		t.Errorf("GetModelSearchText = %q, want %q", got, want)
	}
	if got, want := GetModelSelectorSearchText(item), "llama.cpp llama.cpp/qwen3.8-27b llama.cpp qwen3.8-27b preset"; got != want {
		t.Errorf("GetModelSelectorSearchText = %q, want %q", got, want)
	}
	if got := GetModelSearchPenalty(0); got != 0 {
		t.Errorf("GetModelSearchPenalty(0) = %v, want 0", got)
	}
	if got := GetModelSearchPenalty(3); got != 15 {
		t.Errorf("GetModelSearchPenalty(3) = %v, want 15", got)
	}
}

func modelSelectorListedRows(selector *ModelSelectorComponent) []string {
	var rows []string
	for _, line := range selector.Render(160) {
		clean := StripANSI(line)
		if (strings.HasPrefix(clean, "→ ") || strings.HasPrefix(clean, "  ")) &&
			len(clean) > 4 &&
			strings.Contains(clean, " [") {
			rest := strings.TrimPrefix(clean, "→ ")
			if rest == clean {
				rest = strings.TrimPrefix(clean, "  ")
			}
			if strings.HasPrefix(rest, "✓ ") {
				rest = strings.TrimPrefix(rest, "✓ ")
			} else if strings.HasPrefix(rest, "  ") {
				rest = strings.TrimPrefix(rest, "  ")
			} else {
				continue
			}
			if rest != "" && rest[0] != ' ' {
				rows = append(rows, strings.TrimRight(rest, " "))
			}
		}
	}
	return rows
}

// Ports packages/coding-agent/test/model-selector.test.ts: shows model labels and finds models by them.
func TestModelSelectorShowsLabelsAndSearchesByLabel(t *testing.T) {
	selector := NewStaticModelSelectorComponent("Select model", nil, []ModelSelectorItem{
		{Provider: "faux", ID: "qwen3.8-27b", Name: "qwen3.8-27b", Label: "preset"},
		{Provider: "faux", ID: "z-lab/Qwen3.8-27B-DFlash2-GGUF:Q4_K_M", Name: "z-lab/Qwen3.8-27B-DFlash2-GGUF:Q4_K_M", Label: "hf cache · draft for qwen3.8-27b", Rank: 3},
	}, "")
	selector.SetFilter("draft")

	got := modelSelectorListedRows(selector)
	want := []string{"z-lab/Qwen3.8-27B-DFlash2-GGUF:Q4_K_M · hf cache · draft for qwen3.8-27b [faux]"}
	if !slices.Equal(got, want) {
		t.Errorf("listedRows = %#v, want %#v", got, want)
	}
}

// Ports packages/coding-agent/test/model-selector.test.ts: orders search matches by rank.
func TestModelSelectorOrdersSearchMatchesByRank(t *testing.T) {
	models := []ModelSelectorItem{
		{Provider: "faux", ID: "z-lab/Qwen3.8-27B-DFlash2-GGUF:Q4_K_M", Rank: 3},
		{Provider: "faux", ID: "unsloth/Qwen3.8-27B-GGUF:Q4_K_M", Rank: 2},
		{Provider: "faux", ID: "bartowski/Llama-3.2-3B-Instruct-GGUF:Q4_K_M", Rank: 1},
		{Provider: "faux", ID: "qwen3.8-27b"},
		{Provider: "faux", ID: "gemma-3-12b"},
	}
	search := func(query string) []string {
		selector := NewStaticModelSelectorComponent("Select model", nil, models, "")
		selector.SetFilter(query)
		rows := modelSelectorListedRows(selector)
		ids := make([]string, len(rows))
		for i, row := range rows {
			ids[i] = strings.SplitN(row, " ", 2)[0]
		}
		return ids
	}

	// By score alone, the draft comes before the cached model file.
	if got, want := search("27b"), []string{
		"qwen3.8-27b",
		"unsloth/Qwen3.8-27B-GGUF:Q4_K_M",
		"z-lab/Qwen3.8-27B-DFlash2-GGUF:Q4_K_M",
	}; !slices.Equal(got, want) {
		t.Errorf("search(27b) = %v, want %v", got, want)
	}

	// "3B" is a word in the Llama ID; the presets match only through a 3 and a later b.
	got3b := search("3b")
	if len(got3b) == 0 || got3b[0] != "bartowski/Llama-3.2-3B-Instruct-GGUF:Q4_K_M" {
		t.Errorf("search(3b) = %v, want top match bartowski/Llama-3.2-3B-Instruct-GGUF:Q4_K_M", got3b)
	}
}

// Ports packages/coding-agent/test/scoped-models-selector.test.ts: shows model labels and orders search matches by rank.
func TestScopedModelsListShowsLabelsAndOrdersByRank(t *testing.T) {
	list := NewScopedModelsList(ScopedModelsConfig{
		AllModels: []ModelItem{
			{FullID: "faux/z-lab/Qwen3.8-27B-DFlash2-GGUF:Q4_K_M", Provider: "faux", Rank: 3, Label: "draft"},
			{FullID: "faux/unsloth/Qwen3.8-27B-GGUF:Q4_K_M", Provider: "faux", Rank: 2, Label: "same repo"},
		},
	})
	for _, ch := range "qwen" {
		list.HandleInput(string(ch))
	}
	var rows []string
	for _, line := range list.Render(120) {
		clean := StripANSI(line)
		if !strings.Contains(clean, "[faux]") {
			continue
		}
		// Strip cursor ("→ " or "  ") and status ("✓ " or "  ")
		rest := strings.TrimPrefix(clean, "→ ")
		if rest == clean {
			rest = strings.TrimPrefix(clean, "  ")
		}
		rest = strings.TrimPrefix(rest, "✓ ")
		rest = strings.TrimPrefix(rest, "  ")
		rows = append(rows, strings.TrimRight(rest, " "))
	}
	want := []string{
		"unsloth/Qwen3.8-27B-GGUF:Q4_K_M · same repo [faux]",
		"z-lab/Qwen3.8-27B-DFlash2-GGUF:Q4_K_M · draft [faux]",
	}
	if !slices.Equal(rows, want) {
		t.Errorf("rows = %#v, want %#v", rows, want)
	}
}
