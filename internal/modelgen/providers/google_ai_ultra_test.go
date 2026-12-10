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
	if len(models) != 4 {
		t.Fatalf("len(models) = %d, want 4", len(models))
	}
	for _, m := range models {
		if def.Finalize != nil {
			def.Finalize(m, &modelgen.ProviderContext{})
		}
		if m.Str("api") != "google-interactions" || m.Str("provider") != "google-ai-ultra" {
			t.Fatalf("unexpected model: %v", m)
		}
	}
}
