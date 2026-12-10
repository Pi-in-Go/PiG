// SPDX-License-Identifier: MIT
package tui

import (
	"slices"
	"testing"
)

// Ports packages/tui/test/fuzzy.test.ts: getPenalty.
func TestFuzzyFilterPenalty(t *testing.T) {
	type entry struct {
		text    string
		penalty float64
	}
	items := []entry{
		{text: "qwen3.8-27b-draft", penalty: 40},
		{text: "qwen3.8-27b", penalty: 0},
		{text: "llama-3b", penalty: 20},
	}
	text := func(item entry) string { return item.text }
	penalty := func(item entry) float64 { return item.penalty }
	texts := func(list []entry) []string {
		out := make([]string, len(list))
		for i, item := range list {
			out[i] = item.text
		}
		return out
	}

	// Equal scores keep the input order, so the draft comes first without a penalty.
	if got, want := texts(FuzzyFilter(items, "qwen", text)), []string{"qwen3.8-27b-draft", "qwen3.8-27b"}; !slices.Equal(got, want) {
		t.Errorf("without penalty = %v, want %v", got, want)
	}
	if got, want := texts(FuzzyFilter(items, "qwen", text, penalty)), []string{"qwen3.8-27b", "qwen3.8-27b-draft"}; !slices.Equal(got, want) {
		t.Errorf("with penalty = %v, want %v", got, want)
	}
	// "3b" matches llama-3b as a word, qwen3.8-27b only through scattered letters.
	got3b := FuzzyFilter(items, "3b", text, penalty)
	if len(got3b) == 0 || got3b[0].text != "llama-3b" {
		t.Errorf("3b top match = %v, want llama-3b", got3b)
	}
}
