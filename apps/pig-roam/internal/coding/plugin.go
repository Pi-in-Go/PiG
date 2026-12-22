// Package coding ports upstream apps/p4/plugins/coding (the non-UI modules):
// the plugin's names and texts, the project kind's contract and `making`, the
// starter pass that opens Pi with the coding app, the rail's headless model, the
// registries' composition, the session area's pane grid and its moves, the app's
// route, the rail drawer's swipe and drag gesture rules, and the small stored
// preferences (rail switches, rail width). `.tsx` views and `.module.css` are out
// of scope: what a view needs from the page (a component, a hook) is data or a
// callback here.
package coding

// PluginName is the maker of the coding plugin's names (upstream plugin.ts:
// `plugin("pi.coding")`): each name is `pi.coding.<short>`.
const PluginName = "pi.coding"

// RuntimeName is the namespace the PiG Roam runtime registers the plugin's
// workspace kinds under (`p4.coding.project`); the stored and displayed names
// stay upstream's PluginName.
const RuntimeName = "p4.coding"

// PluginID builds `pi.coding.<short>`, upstream `codingPlugin.id(short)`.
func PluginID(short string) string { return PluginName + "." + short }

// The coding plugin's tokens, by their ids (upstream `CodingApp`, `ProjectView`).
var (
	// CodingApp is the coding app (`pi.coding.app`): the token other plugins
	// name it by (Recommended, "Opens with", a Face).
	CodingApp = PluginID("app")
	// ProjectView is the project kind's own view (`pi.coding.project`).
	ProjectView = PluginID("project")
)

// ProjectKind is the project workspace kind's name (`pi.coding.project`).
var ProjectKind = PluginID("project")
