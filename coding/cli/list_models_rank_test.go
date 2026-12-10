// SPDX-License-Identifier: MIT
package cli

import (
	"slices"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/internal/codingagent"
)

func TestModelListLinesSortsByRankAndSearchesLabels(t *testing.T) {
	entries := []codingagent.ModelEntry{
		{ProviderID: "llama.cpp", ModelID: "z-lab/Qwen3.8-27B-DFlash2-GGUF:Q4_K_M", ContextWindow: 262100, MaxTokens: 262100, Rank: 3, Label: "hf cache · draft for qwen3.8-27b"},
		{ProviderID: "llama.cpp", ModelID: "unsloth/Qwen3.8-27B-GGUF:Q4_K_M", ContextWindow: 262100, MaxTokens: 262100, Rank: 2, Label: "hf cache · same repo as qwen3.8-27b"},
		{ProviderID: "llama.cpp", ModelID: "bartowski/Llama-3.2-3B-Instruct-GGUF:Q4_K_M", ContextWindow: 25600, MaxTokens: 25600, Rank: 1, Label: "hf cache"},
		{ProviderID: "llama.cpp", ModelID: "qwen3.8-27b", ContextWindow: 8200, MaxTokens: 8200, Rank: 0, Label: "preset"},
		{ProviderID: "llama.cpp", ModelID: "my-finetune", ContextWindow: 262100, MaxTokens: 262100, Rank: 0, Label: "models-dir"},
		{ProviderID: "llama.cpp", ModelID: "gemma-3-12b", ContextWindow: 8200, MaxTokens: 8200, Rank: 0, Label: "preset"},
	}

	// Unfiltered: sorted by provider, then rank, then model ID, with no label column.
	lines := modelListLines(entries, "")
	if len(lines) != len(entries)+1 {
		t.Fatalf("len(lines) = %d, want %d", len(lines), len(entries)+1)
	}
	var ids []string
	for _, line := range lines[1:] {
		if strings.Contains(line, "preset") || strings.Contains(line, "hf cache") {
			t.Errorf("table line must not include label column: %q", line)
		}
		fields := strings.Fields(line)
		ids = append(ids, fields[1])
	}
	wantIDs := []string{
		"gemma-3-12b",
		"my-finetune",
		"qwen3.8-27b",
		"bartowski/Llama-3.2-3B-Instruct-GGUF:Q4_K_M",
		"unsloth/Qwen3.8-27B-GGUF:Q4_K_M",
		"z-lab/Qwen3.8-27B-DFlash2-GGUF:Q4_K_M",
	}
	if !slices.Equal(ids, wantIDs) {
		t.Errorf("model order = %v, want %v", ids, wantIDs)
	}

	// Searching by label finds the draft.
	draftLines := modelListLines(entries, "draft")
	if len(draftLines) != 2 {
		t.Fatalf("draft search lines = %v, want header + 1 match", draftLines)
	}
	if fields := strings.Fields(draftLines[1]); len(fields) < 2 || fields[1] != "z-lab/Qwen3.8-27B-DFlash2-GGUF:Q4_K_M" {
		t.Errorf("draft search matched %q, want z-lab/Qwen3.8-27B-DFlash2-GGUF:Q4_K_M", draftLines[1])
	}
}
