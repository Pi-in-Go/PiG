// Package shellenv ports upstream apps/p4/plugins/shell-env:
// login shell environment capture with bounded timeout and injection-safe argv/NUL
// sanitization, traced startup file/folder watching via fsnotify, Windows registry
// watch abstraction, and the ShellEnv / ShellVariableFollowers server contracts.
package shellenv

// PluginName is the shell-env plugin's declared name (`p4.shell-env`).
// Upstream: apps/p4/plugins/shell-env/plugin.ts:7.
const PluginName = "p4.shell-env"

// PluginID builds a `p4.shell-env.<short>` identifier.
// Upstream: apps/p4/plugins/shell-env/plugin.ts:7.
func PluginID(short string) string {
	return PluginName + "." + short
}
