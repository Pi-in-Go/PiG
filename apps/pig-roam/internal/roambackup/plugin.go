// Package roambackup ports upstream apps/p4/plugins/backup (pi.backup): the plugin identifier, web component token,
// English message catalog, plugin-own contracts and error codes, worker chunked upload relay, streamed slot upload,
// continuous store/session uploaders, whole-Pi onboarding restore, owner server commands, and the server facet that
// wires them together. Browser UI components (`backup-settings.tsx`, `restore-card.tsx`, `web.tsx`) and stylesheets
// stay out of scope; `contract_web.go` keeps only the component token and props as data.
//
// It sits beside internal/backup (which carries the earlier `p4.backup` namespace); this package faithfully implements
// the `pi.backup` namespace and current upstream semantics.
package roambackup

// PluginName is the backup plugin's declared name (`pi.backup`): the maker of each of its names, `pi.backup.<short>`.
// Upstream: apps/p4/plugins/backup/plugin.ts.
const PluginName = "pi.backup"

// PluginID builds a `pi.backup.<short>` identifier.
// Upstream: apps/p4/plugins/backup/plugin.ts (`backupPlugin.id`).
func PluginID(short string) string {
	return PluginName + "." + short
}
