// Package roamproviders ports the open non-UI modules of upstream
// apps/p4/plugins/providers (pi.providers): plugin naming, v2/v3 contracts and
// 43 built-in model provider kinds with LoginSourceInfo, page hooks and watch
// management, EnvLogins forwarding, listOffers, model-offer/model-list ranking,
// model & thinking-level mention types, page mention matching, worker mention
// expansion, return-focus state machine, ModelProviderV1 kind hosting,
// ModelProviderModels, and SessionModels v3 (own/new agents + provider names).
package roamproviders

// PluginName is the providers plugin's declared name (`pi.providers`).
// Upstream: apps/p4/plugins/providers/plugin.ts:7.
const PluginName = "pi.providers"

// PluginID builds a `pi.providers.<short>` identifier.
// Upstream: apps/p4/plugins/providers/plugin.ts:7.
func PluginID(short string) string {
	return PluginName + "." + short
}
