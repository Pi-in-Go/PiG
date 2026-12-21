// Package home ports the non-UI modules of upstream apps/p4/plugins/home:
// the plugin's names (plugin.ts), the HomeApp token (contract.ts), the English
// message catalog (messages.ts), and the server facet that offers HomeApp as
// the install's default app when none is set (server.ts).
//
// The `.tsx` launcher views (`home-app.tsx`, `about-radius.tsx`, `web.tsx`) and
// `.module.css` belong to the browser shell and are out of scope.
package home

// PluginName is the home plugin's declared name (`pi.home`).
// Upstream: apps/p4/plugins/home/plugin.ts.
const PluginName = "pi.home"

// PluginID builds a `pi.home.<short>` identifier (upstream `homePlugin.id(short)`).
func PluginID(short string) string {
	return PluginName + "." + short
}
