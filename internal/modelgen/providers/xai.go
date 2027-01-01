package providers

// Ports packages/ai/catalog/providers/xai.ts

import . "github.com/Pi-in-Go/PiG/internal/modelgen" //nolint:staticcheck // ST1001: provider files mirror packages/ai/catalog/providers; the dot import keeps the definition helpers (O, Spread, MergeCompat, ...) as unqualified as the TypeScript imports of ../define.ts

// Redundant variants, left out of pi's built-in catalog.
var xaiExcludedModelIDs = map[string]bool{
	"grok-4.20-0309-non-reasoning": true,
	"grok-4.20-0309-reasoning":     true,
}

// Limited enterprise beta, not yet listed by models.dev. Prices include the beta's 50% discount.
// https://docs.grok.com/developers/grok-5-beta
// Backport of Pi dda8e30b94d993bdf673a925f1307bd9dc4669b6 onto pin 1.12.0+8af3093b.
func grok5Beta() ChatModel {
	return O(
		"id", "grok-5-beta",
		"name", "Grok 5 Beta",
		"api", "openai-responses",
		"provider", "xai",
		"baseUrl", "https://api.grok.com/v1",
		"reasoning", true,
		"input", Strings("text", "image"),
		"contextWindow", 576000,
		// Documented default budget, including reasoning and tool calls, not a separate text-only limit.
		"maxTokens", 128000,
		"thinkingLevelMap", O("off", nil, "minimal", nil, "low", "low", "medium", "medium", "high", "high", "xhigh", nil, "max", "max"),
		"compat", O("supportsLongCacheRetention", false),
		"cost", O(
			"input", 1,
			"output", 3,
			"cacheRead", 0.1,
			"cacheWrite", 0,
			"tiers", []any{O(
				// Pi's threshold is exclusive; Grok charges the higher rates at 256k prompt tokens.
				"inputTokensAbove", 255999,
				"input", 2,
				"output", 6,
				"cacheRead", 0.2,
				"cacheWrite", 0,
			)},
		),
	)
}

func xai() ProviderDefinition {
	return ProviderDefinition{
		ID: "xai",
		Models: func(ctx *ProviderContext) ([]ChatModel, error) {
			models, err := ModelsDevModels(ctx, "xai", ModelsDevOptions{
				API:     "openai-responses",
				BaseURL: "https://api.x.ai/v1",
				Compat:  O("supportsLongCacheRetention", false),
				Include: func(source *ModelsDevModel) bool { return !xaiExcludedModelIDs[source.ID] },
			})
			if err != nil {
				return nil, err
			}
			return AddMissing(models, []ChatModel{grok5Beta()}), nil
		},
		Finalize: func(model ChatModel, _ *ProviderContext) {
			// Models without verified effort options must not send the undocumented
			// "none"/"minimal" efforts.
			if model.Str("api") == "openai-responses" && !model.Has("thinkingLevelMap") {
				MergeThinking(model, O("off", nil, "minimal", nil))
			}
		},
	}
}
