// Package loginimport ports upstream apps/p4/plugins/login-import:
// provider API key discovery from login-shell env, process env, and pi's
// auth.json, secret redaction/masking and deduplication, import-plan holding
// and application hooks, and live environment variable following via shellenv.
package loginimport

// PluginName is the login-import plugin's declared name (`p4.login-import`).
// Upstream: apps/p4/plugins/login-import/plugin.ts:7.
const PluginName = "p4.login-import"

// PluginID builds a `p4.login-import.<short>` identifier.
// Upstream: apps/p4/plugins/login-import/plugin.ts:7.
func PluginID(short string) string {
	return PluginName + "." + short
}
