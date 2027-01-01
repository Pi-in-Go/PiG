package providers

// Ports packages/ai/catalog/providers/google-vertex.ts

import (
	"strings"

	. "github.com/Pi-in-Go/PiG/internal/modelgen" //nolint:staticcheck // ST1001: provider files mirror packages/ai/catalog/providers; the dot import keeps the definition helpers (O, Spread, MergeCompat, ...) as unqualified as the TypeScript imports of ../define.ts
)

func googleVertex() ProviderDefinition {
	return ProviderDefinition{
		ID: "google-vertex",
		Models: func(ctx *ProviderContext) ([]ChatModel, error) {
			return ModelsDevModels(ctx, "google-vertex", ModelsDevOptions{
				API:               "google-vertex",
				BaseURL:           "https://{location}-aiplatform.googleapis.com",
				NoRecordReasoning: true,
				// The models.dev catalog also includes Claude, OpenAI, and other MaaS models
				// that do not use the @google/genai Gemini streaming path.
				Include: func(source *ModelsDevModel) bool {
					return strings.HasPrefix(source.ID, "gemini-")
				},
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
					result.Set("cost", O(
						"input", googleOr(source.Cost.Input, 0),
						"output", googleOr(source.Cost.Output, 0),
						"cacheRead", googleOr(source.Cost.CacheRead, 0),
						"cacheWrite", 0,
					))
					result.Set("contextWindow", googleOrNumber(source.ContextWindow, 4096))
					result.Set("maxTokens", googleOrNumber(source.MaxTokens, 4096))
					return result, nil
				},
			})
		},
	}
}
