// Package roamsignin ports the open non-UI modules of upstream
// apps/p4/plugins/sign-in (pi.sign-in): plugin naming, English message catalog,
// page signOut & pageSignIn helpers, MySignIns remote contract & server
// implementation, PeopleSignIns remote contract & server implementation,
// server facet composition, and web Translations contribution.
package roamsignin

// PluginName is the sign-in plugin's declared name (`pi.sign-in`).
// Upstream: apps/p4/plugins/sign-in/plugin.ts:7.
const PluginName = "pi.sign-in"

// PluginID builds a `pi.sign-in.<short>` identifier.
// Upstream: apps/p4/plugins/sign-in/plugin.ts:7.
func PluginID(short string) string {
	return PluginName + "." + short
}
