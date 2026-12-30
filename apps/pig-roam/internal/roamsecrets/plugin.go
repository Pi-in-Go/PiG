// Package roamsecrets ports the open non-UI modules of upstream
// apps/p4/plugins/secrets (pi.secrets): plugin naming, person-facing error
// messages, SECRETS_OWNER, vault selection state machine, vault migration
// orchestration, the encrypted value store & Secrets server facet with
// AES-256-GCM custody, and the web Translations contribution.
package roamsecrets

// PluginName is the secrets plugin's declared name (`pi.secrets`).
// Upstream: apps/p4/plugins/secrets/plugin.ts:7.
const PluginName = "pi.secrets"

// PluginID builds a `pi.secrets.<short>` identifier.
// Upstream: apps/p4/plugins/secrets/plugin.ts:7.
func PluginID(short string) string {
	return PluginName + "." + short
}
