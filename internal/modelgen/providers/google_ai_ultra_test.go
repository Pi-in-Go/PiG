// SPDX-License-Identifier: MIT

package providers

import (
	"slices"
	"testing"

	"github.com/Pi-in-Go/PiG/internal/modelgen"
)

func TestGoogleAIUltraCatalogProvider(t *testing.T) {
	all := All()
	idx := slices.IndexFunc(all, func(p modelgen.ProviderDefinition) bool { return p.ID == "google-ai-ultra" })
	if idx < 0 {
		t.Fatal("google-ai-ultra missing from providers.All()")
	}
	def := all[idx]
	models, err := def.Models(&modelgen.ProviderContext{})
	if err != nil {
		t.Fatalf("def.Models: %v", err)
	}
	want := []struct {
		id      string
		name    string
		minimal any
		xhigh   any
	}{
		{"gemini-helium", "Gemini Helium", "minimal", "xhigh"},
		{"gemini-4-hydrogen", "Gemini Hydrogen", nil, "xhigh"},
		{"gemini-4-neon", "Gemini Neon", nil, "xhigh"},
		{"gemini-4-carbon", "Gemini Carbon", nil, nil},
		{"gemini-3.5-flash-lite", "Gemini 3.5 Flash-Lite", "minimal", nil},
	}
	if len(models) != len(want) {
		t.Fatalf("len(models) = %d, want %d", len(models), len(want))
	}
	for i, m := range models {
		if def.Finalize != nil {
			def.Finalize(m, &modelgen.ProviderContext{})
		}
		if m.Str("api") != "google-interactions" || m.Str("provider") != "google-ai-ultra" {
			t.Fatalf("unexpected model: %v", m)
		}
		if m.Str("id") != want[i].id || m.Str("name") != want[i].name {
			t.Fatalf("model[%d] = (%q, %q), want (%q, %q)", i, m.Str("id"), m.Str("name"), want[i].id, want[i].name)
		}
		levels := m.Object("thinkingLevelMap")
		if got, ok := levels.Get("minimal"); !ok || got != want[i].minimal {
			t.Fatalf("%s thinkingLevelMap.minimal = (%v, %v), want (%v, true)", want[i].id, got, ok, want[i].minimal)
		}
		if got, ok := levels.Get("xhigh"); !ok || got != want[i].xhigh {
			t.Fatalf("%s thinkingLevelMap.xhigh = (%v, %v), want (%v, true)", want[i].id, got, ok, want[i].xhigh)
		}
	}
}
