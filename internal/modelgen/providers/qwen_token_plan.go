package providers

// Ports packages/ai/catalog/providers/qwen-token-plan.ts

import . "github.com/Pi-in-Go/PiG/internal/modelgen" //nolint:staticcheck // ST1001: provider files mirror packages/ai/catalog/providers; the dot import keeps the definition helpers (O, Spread, MergeCompat, ...) as unqualified as the TypeScript imports of ../define.ts

// Qwen Token Plan: QwenCloud (international) and Qianwen AI Platform (China). Each region has its
// own endpoint and API keys (sk-sp- prefix). models.dev lists them as "alibaba-token-plan[-cn]".
// The former token-plan.{ap-southeast-1,cn-beijing}.maas.aliyuncs.com hosts resolve to the same
// gateways and keep working for configurations that still name them.
// https://docs.qwencloud.com/developer-guides/getting-started/regions
// https://platform.qianwenai.com/docs/developer-guides/clients-and-developer-tools/other-tools
const interationalBaseURL = "https://token-plan.maas.qwencloudapi.com/compatible-mode/v1"
const cnBaseURL = "https://token-plan.maas.qianwenaiapi.com/compatible-mode/v1"

func qwenTokenPlanCompat() *Obj {
	return O(
		"thinkingFormat", "qwen",
		"supportsStore", false,
		"supportsReasoningEffort", true,
	)
}

func qwenTokenPlanFallbackThinkingLevels() *Obj {
	return O(
		"minimal", nil,
		"low", nil,
		"medium", nil,
		"high", "high",
		"xhigh", nil,
		"max", "max",
	)
}

var qwenTokenPlanReasoningEffortFallbackModelIDs = map[string]bool{"glm-5": true, "glm-5.1": true}

// qwenTokenPlanModels maps one models.dev token plan provider. A nil modelIds keeps every model.
func qwenTokenPlanModels(ctx *ProviderContext, source, baseURL string, modelIds map[string]bool) ([]ChatModel, error) {
	return ModelsDevModels(ctx, source, ModelsDevOptions{
		API:               "openai-completions",
		BaseURL:           baseURL,
		NoRecordReasoning: true,
		// models.dev marks models dropped from the Token Plan lists deprecated, e.g. qwen3.8-max-preview,
		// deepseek-v3.2 and deepseek-v4-flash.
		SkipDeprecated: true,
		Include: func(model *ModelsDevModel) bool {
			return modelIds == nil || modelIds[model.ID]
		},
		Map: func(model ChatModel, source *ModelsDevModel) (ChatModel, error) {
			options := source.ReasoningOptions
			effortLevels := GetEffortThinkingLevelMap(options)
			// The qwen format turns thinking off with enable_thinking: false, not with a reasoning_effort value,
			// so a model with the toggle supports off even when its effort values lack "none" (#12996).
			var thinkingLevelMap *Obj
			if effortLevels != nil {
				if v, ok := effortLevels.Get("off"); ok && v == nil && hasToggleOption(options) {
					thinkingLevelMap = effortLevels.Clone()
					thinkingLevelMap.Delete("off")
				} else {
					thinkingLevelMap = effortLevels
				}
			} else if qwenTokenPlanReasoningEffortFallbackModelIDs[model.Str("id")] {
				thinkingLevelMap = qwenTokenPlanFallbackThinkingLevels()
			}
			if thinkingLevelMap != nil {
				return Spread(model, O("compat", qwenTokenPlanCompat(), "thinkingLevelMap", thinkingLevelMap)), nil
			}
			// Toggle-only models otherwise think up to the whole response limit. thinking_budget caps them; it is
			// only for models without effort levels, because the gateway rejects it next to reasoning_effort
			// (#12996). Kimi's entries list a budget without a range and stay uncapped until verified.
			compat := Spread(qwenTokenPlanCompat(), O("supportsReasoningEffort", false))
			if hasBudgetRangeOption(options) {
				compat.Set("thinkingTokenBudgetField", "thinking_budget")
			}
			return Spread(model, O("compat", compat)), nil
		},
	})
}

func hasToggleOption(options []ModelsDevReasoningOption) bool {
	for _, option := range options {
		if option.Type == "toggle" {
			return true
		}
	}
	return false
}

func hasBudgetRangeOption(options []ModelsDevReasoningOption) bool {
	for _, option := range options {
		if option.Type == "budget_tokens" && option.Max != nil {
			return true
		}
	}
	return false
}

func qwenCompletionsCompat() *Obj { return O("supportsStrictMode", true) }

func qwenTokenPlan() ProviderDefinition {
	return ProviderDefinition{
		ID: "qwen-token-plan",
		Models: func(ctx *ProviderContext) ([]ChatModel, error) {
			return qwenTokenPlanModels(ctx, "alibaba-token-plan", interationalBaseURL, nil)
		},
		Compat: ApiCompatDefaults{"openai-completions": FixedCompat(qwenCompletionsCompat())},
	}
}
