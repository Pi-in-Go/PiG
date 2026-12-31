package providers

// Ports packages/ai/catalog/providers/cloudflare-workers-ai.ts

import (
	"strings"

	. "github.com/Pi-in-Go/PiG/internal/modelgen" //nolint:staticcheck // ST1001: provider files mirror packages/ai/catalog/providers; the dot import keeps the definition helpers (O, Spread, MergeCompat, ...) as unqualified as the TypeScript imports of ../define.ts
)

// Copied from packages/ai/src/api/cloudflare.ts.
const (
	// Workers AI direct endpoint.
	cloudflareWorkersAiBaseURL = "https://api.cloudflare.com/client/v4/accounts/{CLOUDFLARE_ACCOUNT_ID}/ai/v1"
	// Workers AI REST endpoint root; model runs are posted to `run`.
	cloudflareWorkersAiRestBaseURL = "https://api.cloudflare.com/client/v4/accounts/{CLOUDFLARE_ACCOUNT_ID}/ai"
)

// TypeSafe's Jev models on Workers AI, which models.dev does not list: Workers AI has no unauthenticated
// catalog, so they come from Cloudflare's model pages. They take PNG and JPEG images as System One assets.
// https://developers.cloudflare.com/ai/models/typesafe/jev/ (jev-latest)
// and https://developers.cloudflare.com/ai/models/typesafe/jev-1.14.0/
func cloudflareWorkersAiJev(id, name string) *Obj {
	return O(
		"type", "classifier",
		"id", id,
		"name", name,
		"api", "cloudflare-workers-ai-system-one",
		"provider", "cloudflare-workers-ai",
		"baseUrl", cloudflareWorkersAiRestBaseURL,
		"input", Strings("text", "image"),
		"cost", O("input", 0.042, "output", 0, "cacheRead", 0, "cacheWrite", 0),
		"contextWindow", 32000,
		"compat", O("imageInput", "assets"),
	)
}

func cloudflareWorkersAiJevModels() []*Obj {
	return []*Obj{
		cloudflareWorkersAiJev("typesafe/jev", "Jev"),
		cloudflareWorkersAiJev("typesafe/jev-1.14.0", "Jev 1.14"),
	}
}

// Images per request each Clef model accepts, which models.dev does not carry: `images.maxItems` in the
// model pages' input schema. Clef Omni also takes audio and video, which classifier contexts do not carry.
// https://developers.cloudflare.com/workers-ai/models/clef-2/, https://developers.cloudflare.com/workers-ai/models/clef/,
// https://developers.cloudflare.com/workers-ai/models/clef-flash/, https://developers.cloudflare.com/workers-ai/models/clef-omni/
var cloudflareWorkersAiClefMaxImages = map[string]int{
	"@cf/cloudflare/clef-2":     32,
	"@cf/cloudflare/clef":       4,
	"@cf/cloudflare/clef-flash": 4,
	"@cf/cloudflare/clef-omni":  4,
}

// Clef models from models.dev. They take PNG, JPEG, or WebP images as an `images` list of data URLs.
func cloudflareWorkersAiClefModels(ctx *ProviderContext) []*Obj {
	raw := ModelsDevClassifiers(ctx, "cloudflare-workers-ai", ModelsDevClassifierOptions{
		API:      "cloudflare-workers-ai-system-one",
		Protocol: "workers-ai-run",
		Compat:   O("imageInput", "images"),
	})
	models := raw[:0]
	for _, model := range raw {
		id := model.Str("id")
		// Other decision models on Workers AI may take images in another form.
		if !strings.HasPrefix(id, "@cf/cloudflare/clef") {
			continue
		}
		// models.dev lists the full /ai/run URL; the API appends "run" itself.
		model.Set("baseUrl", cloudflareWorkersAiRestBaseURL)
		// models.dev lists 65,536; Cloudflare's page lists 64,000.
		if id == "@cf/cloudflare/clef-omni" {
			model.Set("contextWindow", 64000)
		}
		if maxPerRequest := cloudflareWorkersAiClefMaxImages[id]; maxPerRequest > 0 {
			model.Set("inputLimits", O("images", O("maxPerRequest", maxPerRequest)))
		}
		models = append(models, model)
	}
	return models
}

// These models reject null content when an assistant message contains only tool calls.
var cloudflareWorkersAiNonNullAssistantContentModels = map[string]bool{
	"@cf/ibm-granite/granite-4.0-h-micro":      true,
	"@cf/meta/llama-3.3-70b-instruct-fp8-fast": true,
	"@cf/openai/gpt-oss-120b":                  true,
	"@cf/openai/gpt-oss-20b":                   true,
}

func cloudflareWorkersAi() ProviderDefinition {
	return ProviderDefinition{
		ID: "cloudflare-workers-ai",
		Models: func(ctx *ProviderContext) ([]ChatModel, error) {
			return ModelsDevModels(ctx, "cloudflare-workers-ai", ModelsDevOptions{
				API:     "openai-completions",
				BaseURL: cloudflareWorkersAiBaseURL,
				Compat:  O("sendSessionAffinityHeaders", true),
				Map: func(model ChatModel, _ *ModelsDevModel) (ChatModel, error) {
					if cloudflareWorkersAiNonNullAssistantContentModels[model.Str("id")] {
						MergeCompat(model, O("requiresNonNullAssistantContent", true))
					}
					return model, nil
				},
			})
		},
		Classifiers: func(ctx *ProviderContext) ([]*Obj, error) {
			return append(cloudflareWorkersAiClefModels(ctx), cloudflareWorkersAiJevModels()...), nil
		},
		Compat: ApiCompatDefaults{"openai-completions": FixedCompat(O(
			"supportsStore", false,
			"supportsStrictMode", true,
			"supportsLongCacheRetention", false,
		))},
	}
}
