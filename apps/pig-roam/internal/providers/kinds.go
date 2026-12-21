package providers

// BuiltInProvider describes one pi-ai built-in provider as declared by the
// providers plugin without eagerly loading model catalogs.
// Upstream: apps/p4/plugins/providers/kinds.ts:13-18.
type BuiltInProvider struct {
	ProviderType string
	Name         string
	OAuth        string // non-empty when the provider supports OAuth sign-in
	APIKey       string // non-empty when the provider supports API key login
}

// ProviderTypeOf returns the branded ProviderTypeID for a BuiltInProvider.
// Upstream: apps/p4/plugins/providers/kinds.ts:76-78.
func ProviderTypeOf(p BuiltInProvider) ProviderTypeID {
	return ProviderTypeID(p.ProviderType)
}

// BuiltInProviders lists all 43 pi-ai built-in providers in upstream order.
// Pinned to PiG's ai.BuiltinProviders() by TestBuiltInProvidersListMatchesPiAI.
// Upstream: apps/p4/plugins/providers/kinds.ts:21-73.
var BuiltInProviders = []BuiltInProvider{
	{ProviderType: "amazon-bedrock", Name: "Amazon Bedrock", APIKey: "AWS credentials or bearer token"},
	{ProviderType: "ant-ling", Name: "Ant Ling", APIKey: "Ant Ling API key"},
	{ProviderType: "anthropic", Name: "Anthropic", OAuth: "Anthropic (Claude Pro/Max)", APIKey: "Anthropic API key"},
	{ProviderType: "azure", Name: "Azure", APIKey: "Azure OpenAI API key"},
	{ProviderType: "baseten", Name: "Baseten", APIKey: "Baseten API key"},
	{ProviderType: "cerebras", Name: "Cerebras", APIKey: "Cerebras API key"},
	{ProviderType: "cloudflare-ai-gateway", Name: "Cloudflare AI Gateway", APIKey: "Cloudflare API key"},
	{ProviderType: "cloudflare-workers-ai", Name: "Cloudflare Workers AI", APIKey: "Cloudflare API key"},
	{ProviderType: "deepseek", Name: "DeepSeek", APIKey: "DeepSeek API key"},
	{ProviderType: "fireworks", Name: "Fireworks", APIKey: "Fireworks API key"},
	{ProviderType: "github-copilot", Name: "GitHub Copilot", OAuth: "GitHub Copilot", APIKey: "GitHub Copilot token"},
	{ProviderType: "google", Name: "Google", APIKey: "Gemini API key"},
	{ProviderType: "google-vertex", Name: "Google Vertex AI", APIKey: "Google Cloud credentials"},
	{ProviderType: "groq", Name: "Groq", APIKey: "Groq API key"},
	{ProviderType: "huggingface", Name: "Hugging Face", APIKey: "Hugging Face token"},
	{ProviderType: "kimi-coding", Name: "Kimi For Coding", OAuth: "Sign in with Kimi Code", APIKey: "Kimi API key"},
	{ProviderType: "meta", Name: "Meta", OAuth: "Sign in with Meta", APIKey: "Meta Model API key"},
	{ProviderType: "minimax", Name: "MiniMax", APIKey: "MiniMax API key"},
	{ProviderType: "minimax-cn", Name: "MiniMax CN", APIKey: "MiniMax CN API key"},
	{ProviderType: "mistral", Name: "Mistral", APIKey: "Mistral API key"},
	{ProviderType: "moonshotai", Name: "Moonshot AI", APIKey: "Moonshot AI API key"},
	{ProviderType: "moonshotai-cn", Name: "Moonshot AI CN", APIKey: "Moonshot AI API key"},
	{ProviderType: "nvidia", Name: "NVIDIA", APIKey: "NVIDIA API key"},
	{ProviderType: "openai", Name: "OpenAI", OAuth: "Sign in with ChatGPT", APIKey: "OpenAI API key"},
	{ProviderType: "openai-codex", Name: "OpenAI Codex", OAuth: "OpenAI (ChatGPT Plus/Pro)"},
	{ProviderType: "opencode", Name: "OpenCode Zen", APIKey: "OpenCode API key"},
	{ProviderType: "opencode-go", Name: "OpenCode Go", APIKey: "OpenCode API key"},
	{ProviderType: "openrouter", Name: "OpenRouter", OAuth: "Sign in with OpenRouter", APIKey: "OpenRouter API key"},
	{ProviderType: "qwen-token-plan", Name: "Qwen Token Plan Team", APIKey: "Qwen Token Plan Team API key"},
	{ProviderType: "qwen-token-plan-cn", Name: "Qwen Token Plan Team CN", APIKey: "Qwen Token Plan Team CN API key"},
	{ProviderType: "qwen-token-plan-individual", Name: "Qwen Token Plan Individual", APIKey: "Qwen Token Plan Individual API key"},
	{ProviderType: "qwen-token-plan-individual-cn", Name: "Qwen Token Plan Individual CN", APIKey: "Qwen Token Plan Individual CN API key"},
	{ProviderType: "radius", Name: "Radius", OAuth: "Radius", APIKey: "Radius API key"},
	{ProviderType: "together", Name: "Together", APIKey: "Together API key"},
	{ProviderType: "typesafe", Name: "TypeSafe", APIKey: "TypeSafe API key"},
	{ProviderType: "vercel-ai-gateway", Name: "Vercel AI Gateway", APIKey: "Vercel AI Gateway API key"},
	{ProviderType: "xai", Name: "xAI", OAuth: "Sign in with SuperGrok or X Premium", APIKey: "xAI API key"},
	{ProviderType: "xiaomi", Name: "Xiaomi", APIKey: "Xiaomi API key"},
	{ProviderType: "xiaomi-token-plan-ams", Name: "Xiaomi Token Plan AMS", APIKey: "Xiaomi Token Plan AMS API key"},
	{ProviderType: "xiaomi-token-plan-cn", Name: "Xiaomi Token Plan CN", APIKey: "Xiaomi Token Plan CN API key"},
	{ProviderType: "xiaomi-token-plan-sgp", Name: "Xiaomi Token Plan SGP", APIKey: "Xiaomi Token Plan SGP API key"},
	{ProviderType: "zai", Name: "Z.AI", APIKey: "Z.AI API key"},
	{ProviderType: "zai-coding-cn", Name: "Z.AI Coding CN", APIKey: "Z.AI Coding CN API key"},
}
