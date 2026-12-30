package roamapi

import (
	"github.com/Pi-in-Go/PiG/ai"
)

// ProviderFactory constructs a built-in ai.ModelsProvider on demand
// (apps/p4/src/api/v1/shared/providers.ts).
type ProviderFactory func() *ai.ModelsProvider

// BuiltInProviders maps each of the 43 upstream built-in provider IDs to its factory.
var BuiltInProviders = map[string]ProviderFactory{
	"amazon-bedrock":                ai.AmazonBedrockProvider,
	"ant-ling":                      ai.AntLingProvider,
	"anthropic":                     func() *ai.ModelsProvider { return ai.AnthropicProvider() },
	"azure":                         ai.AzureProvider,
	"baseten":                       ai.BasetenProvider,
	"cerebras":                      ai.CerebrasProvider,
	"cloudflare-ai-gateway":         ai.CloudflareAIGatewayProvider,
	"cloudflare-workers-ai":         ai.CloudflareWorkersAIProvider,
	"deepseek":                      ai.DeepseekProvider,
	"fireworks":                     ai.FireworksProvider,
	"github-copilot":                ai.GithubCopilotProvider,
	"google":                        ai.GoogleProvider,
	"google-vertex":                 ai.GoogleVertexProvider,
	"groq":                          ai.GroqProvider,
	"huggingface":                   ai.HuggingFaceProvider,
	"kimi-coding":                   ai.KimiCodingProvider,
	"meta":                          ai.MetaProvider,
	"minimax":                       ai.MinimaxProvider,
	"minimax-cn":                    ai.MinimaxCnProvider,
	"mistral":                       ai.MistralProvider,
	"moonshotai":                    ai.MoonshotaiProvider,
	"moonshotai-cn":                 ai.MoonshotaiCnProvider,
	"nvidia":                        ai.NvidiaProvider,
	"openai":                        ai.OpenaiProvider,
	"openai-codex":                  ai.OpenaiCodexProvider,
	"opencode":                      ai.OpencodeProvider,
	"opencode-go":                   ai.OpenCodeGoProvider,
	"openrouter":                    ai.OpenrouterProvider,
	"qwen-token-plan":               ai.QwenTokenPlanProvider,
	"qwen-token-plan-cn":            ai.QwenTokenPlanCnProvider,
	"qwen-token-plan-individual":    ai.QwenTokenPlanIndividualProvider,
	"qwen-token-plan-individual-cn": ai.QwenTokenPlanIndividualCnProvider,
	"radius":                        func() *ai.ModelsProvider { return ai.NewRadiusProvider() },
	"together":                      ai.TogetherProvider,
	"typesafe":                      ai.TypesafeProvider,
	"vercel-ai-gateway":             ai.VercelAIGatewayProvider,
	"xai":                           ai.XaiProvider,
	"xiaomi":                        ai.XiaomiProvider,
	"xiaomi-token-plan-ams":         ai.XiaomiTokenPlanAmsProvider,
	"xiaomi-token-plan-cn":          ai.XiaomiTokenPlanCnProvider,
	"xiaomi-token-plan-sgp":         ai.XiaomiTokenPlanSgpProvider,
	"zai":                           ai.ZaiProvider,
	"zai-coding-cn":                 ai.ZaiCodingCnProvider,
}

// BuiltInProviderIDs lists every built-in provider ID in upstream alphabetical order.
var BuiltInProviderIDs = []string{
	"amazon-bedrock",
	"ant-ling",
	"anthropic",
	"azure",
	"baseten",
	"cerebras",
	"cloudflare-ai-gateway",
	"cloudflare-workers-ai",
	"deepseek",
	"fireworks",
	"github-copilot",
	"google",
	"google-vertex",
	"groq",
	"huggingface",
	"kimi-coding",
	"meta",
	"minimax",
	"minimax-cn",
	"mistral",
	"moonshotai",
	"moonshotai-cn",
	"nvidia",
	"openai",
	"openai-codex",
	"opencode",
	"opencode-go",
	"openrouter",
	"qwen-token-plan",
	"qwen-token-plan-cn",
	"qwen-token-plan-individual",
	"qwen-token-plan-individual-cn",
	"radius",
	"together",
	"typesafe",
	"vercel-ai-gateway",
	"xai",
	"xiaomi",
	"xiaomi-token-plan-ams",
	"xiaomi-token-plan-cn",
	"xiaomi-token-plan-sgp",
	"zai",
	"zai-coding-cn",
}

// LoadProvider loads and constructs built-in provider id on first use;
// returns (nil, false) for an unknown provider ID.
func LoadProvider(id string) (*ai.ModelsProvider, bool) {
	factory, ok := BuiltInProviders[id]
	if !ok || factory == nil {
		return nil, false
	}
	return factory(), true
}
