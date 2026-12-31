package providers

// Ports packages/ai/catalog/providers/nvidia.ts

import . "github.com/Pi-in-Go/PiG/internal/modelgen" //nolint:staticcheck // ST1001: provider files mirror packages/ai/catalog/providers; the dot import keeps the definition helpers (O, Spread, MergeCompat, ...) as unqualified as the TypeScript imports of ../define.ts

// Listed by NIM but unusable through pi (no tool calls, broken streaming, or retired).
var nvidiaUnsupportedModelIDs = map[string]bool{
	"mistralai/mistral-nemotron": true,
	"sarvamai/sarvam-m":          true,
}

func nvidia() ProviderDefinition {
	return ProviderDefinition{
		ID: "nvidia",
		Models: func(ctx *ProviderContext) ([]ChatModel, error) {
			liveIds := ctx.Sources.NvidiaModelIDs
			liveID := func(id string) (string, bool) {
				if live, ok := liveIds[id]; ok {
					return live, true
				}
				live, ok := liveIds[NormalizeNvidiaModelID(id)]
				return live, ok
			}
			return ModelsDevModels(ctx, "nvidia", ModelsDevOptions{
				API:     "openai-completions",
				BaseURL: NvidiaBaseURL,
				Headers: O("NVCF-POLL-SECONDS", "3600"),
				Compat: O(
					"supportsStore", false,
					"supportsReasoningEffort", false,
					"maxTokensField", "max_tokens",
					"supportsStrictMode", false,
					"supportsLongCacheRetention", false,
				),
				// Only models the live NIM API serves, under the id it uses.
				Include: func(source *ModelsDevModel) bool {
					if !source.TextInput || !source.TextOutput {
						return false
					}
					id, ok := liveID(source.ID)
					return ok && !nvidiaUnsupportedModelIDs[id]
				},
				Map: func(model ChatModel, _ *ModelsDevModel) (ChatModel, error) {
					id, ok := liveID(model.Str("id"))
					if !ok {
						id = model.Str("id")
					}
					name, _ := model.Get("name")
					if model.Str("name") == model.Str("id") {
						name = id
					}
					return Spread(model, O("id", id, "name", name)), nil
				},
			})
		},
		Compat: ApiCompatDefaults{"openai-completions": FixedCompat(O(
			"supportsStore", false,
			"supportsReasoningEffort", false,
			"maxTokensField", "max_tokens",
			"supportsLongCacheRetention", false,
		))},
	}
}
