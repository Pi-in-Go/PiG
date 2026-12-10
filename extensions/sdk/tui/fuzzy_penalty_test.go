// SPDX-License-Identifier: MIT
package tui_test

import (
	"slices"
	"testing"

	"github.com/Pi-in-Go/PiG/extensions/sdk/tui"
)

func TestSDKFuzzyFilterPenalty(t *testing.T) {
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

	if got, want := texts(tui.FuzzyFilter(items, "qwen", text, penalty)), []string{"qwen3.8-27b", "qwen3.8-27b-draft"}; !slices.Equal(got, want) {
		t.Errorf("with penalty = %v, want %v", got, want)
	}
	got3b := tui.FuzzyFilter(items, "3b", text, penalty)
	if len(got3b) == 0 || got3b[0].text != "llama-3b" {
		t.Errorf("3b top match = %v, want llama-3b", got3b)
	}
}
