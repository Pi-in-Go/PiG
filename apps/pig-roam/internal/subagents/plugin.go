// Package subagents ports upstream apps/p4/plugins/subagents (the 14 non-UI
// TypeScript modules) into Go.
//
// Parity classification of the ported modules:
//
//   - Pure Go / PiG-durable complete:
//     plugin.go (plugin.ts), names.go (names.ts), messages.go (messages.ts),
//     contract.go (contract.ts), contract_web.go (contract.web.ts),
//     server.go (server.ts), card_words.go (card-words.ts),
//     agents.go (agents.ts), outcome.go (outcome.ts),
//     orphans.go (orphans.ts), legacy.go (legacy.ts).
//
//   - Backed by typed SubagentHost / Runner interfaces (for live PiG-core NDJSON
//     subagent streaming, unported sessions AgentKind extensions such as
//     addAgent/archiveAgent/setTools/StopsDoc, and unported harness
//     topLevel/reply/placeOf hooks):
//     host.go, tasks.go (tasks.ts), tool.go (tool.ts), worker.go (worker.ts).
package subagents

// PluginName is the maker of the subagents plugin's names (upstream plugin.ts:
// `plugin("pi.subagents")`). Each name is `pi.subagents.<short>`.
const PluginName = "pi.subagents"

// PluginID builds `pi.subagents.<short>`, matching upstream `subagentsPlugin.id(short)`.
func PluginID(short string) string {
	return PluginName + "." + short
}
