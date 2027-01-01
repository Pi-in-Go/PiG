package providers

// Ports packages/ai/catalog/providers/google.ts

import . "github.com/Pi-in-Go/PiG/internal/modelgen" //nolint:staticcheck // ST1001: provider files mirror packages/ai/catalog/providers; the dot import keeps the definition helpers (O, Spread, MergeCompat, ...) as unqualified as the TypeScript imports of ../define.ts

// googleOr is `value || fallback` on an optional models.dev price.
func googleOr(value *float64, fallback float64) float64 {
	if value == nil || *value == 0 || *value != *value {
		return fallback
	}
	return *value
}

func googleOrNumber(value, fallback float64) float64 {
	if value == 0 || value != value {
		return fallback
	}
	return value
}

func google() ProviderDefinition {
	return ProviderDefinition{
		ID: "google",
		Models: func(ctx *ProviderContext) ([]ChatModel, error) {
			return ModelsDevModels(ctx, "google", ModelsDevOptions{
				API:               "google-generative-ai",
				BaseURL:           "https://generativelanguage.googleapis.com/v1beta",
				NoRecordReasoning: true,
				Map: func(model ChatModel, source *ModelsDevModel) (ChatModel, error) {
					thinkingLevelMap := GoogleThinkingLevels(model.Str("id"), source.ReasoningOptions)
					result := Spread(model, O("reasoning", source.Reasoning))
					if thinkingLevelMap != nil {
						result.Set("thinkingLevelMap", thinkingLevelMap)
					}
					if source.ImageInput {
						result.Set("input", Strings("text", "image"))
					} else {
						result.Set("input", Strings("text"))
					}
					result.Set("cost", ModelsDevToCost(source.Cost))
					result.Set("contextWindow", googleOrNumber(source.ContextWindow, 4096))
					result.Set("maxTokens", googleOrNumber(source.MaxTokens, 4096))
					return result, nil
				},
			})
		},
		Finalize: func(model ChatModel, _ *ProviderContext) {
			WithInputLimits(model, O("maxRequestBytes", 20*1024*1024, "images", O("maxPerRequest", 3600)))
		},
	}
}
