// SPDX-License-Identifier: MIT

package providers

// Ports packages/ai/catalog/providers/google-ai-ultra.ts

import . "github.com/Pi-in-Go/PiG/internal/modelgen" //nolint:staticcheck // ST1001: provider files mirror packages/ai/catalog/providers; the dot import keeps the definition helpers (O, Spread, MergeCompat, ...) as unqualified as the TypeScript imports of ../define.ts

func googleAiUltra() ProviderDefinition {
	minimalToXHigh := O(
		"off", nil,
		"minimal", "minimal",
		"low", "low",
		"medium", "medium",
		"high", "high",
		"xhigh", "xhigh",
		"max", nil,
	)
	gemini4XHigh := O(
		"off", nil,
		"minimal", nil,
		"low", "low",
		"medium", "medium",
		"high", "high",
		"xhigh", "xhigh",
		"max", nil,
	)
	gemini4 := O(
		"off", nil,
		"minimal", nil,
		"low", "low",
		"medium", "medium",
		"high", "high",
		"xhigh", nil,
		"max", nil,
	)
	flashLite := O(
		"off", nil,
		"minimal", "minimal",
		"low", "low",
		"medium", "medium",
		"high", "high",
		"xhigh", nil,
		"max", nil,
	)

	specs := []struct {
		id               string
		name             string
		thinkingLevelMap *Obj
	}{
		{"gemini-helium", "Gemini Helium", minimalToXHigh},
		{"gemini-4-hydrogen", "Gemini Hydrogen", gemini4XHigh},
		{"gemini-4-neon", "Gemini Neon", gemini4XHigh},
		{"gemini-4-carbon", "Gemini Carbon", gemini4},
		{"gemini-3.5-flash-lite", "Gemini 3.5 Flash-Lite", flashLite},
	}

	return ProviderDefinition{
		ID: "google-ai-ultra",
		Models: func(_ *ProviderContext) ([]ChatModel, error) {
			models := make([]ChatModel, 0, len(specs))
			for _, spec := range specs {
				models = append(models, O(
					"id", spec.id,
					"name", spec.name,
					"api", "google-interactions",
					"provider", "google-ai-ultra",
					"baseUrl", "https://generativelanguage.googleapis.com/v1beta",
					"reasoning", true,
					"thinkingLevelMap", spec.thinkingLevelMap,
					"input", Strings("text", "image"),
					"cost", O("input", 0, "output", 0, "cacheRead", 0, "cacheWrite", 0),
					"contextWindow", 1048576,
					"maxTokens", 65536,
				))
			}
			return models, nil
		},
		Finalize: func(model ChatModel, _ *ProviderContext) {
			WithInputLimits(model, O("maxRequestBytes", 100*1024*1024, "images", O("maxPerRequest", 3600)))
		},
	}
}
