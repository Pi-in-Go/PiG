package control

import "strings"

// AgentKind writes a declared name as a session's agents read it: "." as "__",
// "-" as "_" (upstream shared/agent-names.ts).
func AgentKind(name string) string {
	return strings.ReplaceAll(strings.ReplaceAll(name, ".", "__"), "-", "_")
}

// AgentTool is the name tool verb (kebab case) on name is installed under:
// `<AgentKind(name)>__<verb, "-" written "_">`.
func AgentTool(name, verb string) string {
	return AgentKind(name) + "__" + strings.ReplaceAll(verb, "-", "_")
}

// The control plugin's agent tools' installed names (upstream tool-names.ts),
// for the worker facet that installs them and the web facet whose cards draw
// their calls.
var (
	// ControlPluginsName is the declared name of the owner's view, `<plugin>.plugins`.
	ControlPluginsName = PluginID(ShortPlugins)
	// ControlTools is the tools' namespace: the view of plugins, in agent form.
	ControlTools = AgentKind(ControlPluginsName)
	// ApplyTool is the apply tool, as installed.
	ApplyTool = AgentTool(ControlPluginsName, "apply")
	// RestartTool is the restart tool, as installed.
	RestartTool = AgentTool(ControlPluginsName, "restart")
)
