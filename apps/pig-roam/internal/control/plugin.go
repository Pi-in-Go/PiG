// Package control ports upstream apps/p4/plugins/control (the non-UI .ts files):
// the owner's live view of plugins and Apply (`<plugin>.plugins`), the agents'
// apply and restart (`<plugin>.agent-plugins { session }` and the worker tools
// that call it), the server commands `stop` and `apply`, the one restart rule,
// the answer's lines, the message catalog and the tools' installed names.
//
// Pure logic (names, schemas, messages, answer lines, restart rule, plugin
// state, apply/restart tool behavior, owner and worker admission, the live
// followed view) is real Go. What is bound to the chord framework (facets,
// hosts, the machine rule's Things store, the harness's call scope) is reached
// through the small typed interfaces ServerControl, PluginsHost, WorkGate,
// AgentPluginsRef and ToolEnv, which the composition root implements.
//
// Naming: the Go port's plugin names use the `p4` prefix, as the sibling
// packages and internal/harness/control do (upstream spells it `pi.control`);
// the agent forms follow (`p4__control__plugins__apply`).
//
// Out of scope here: cards.tsx and web.tsx (UI), and the browser end-to-end
// cases of upstream test/agent-e2e.test.ts and test/plugins-e2e.test.ts, whose
// pure rules are covered by the unit tests of this package.
package control

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
)

// PluginName is the control plugin's name: the maker of its names
// (upstream plugin.ts: `plugin("pi.control")`).
const PluginName = "p4.control"

// Short names of the control plugin's declared things.
const (
	ShortPlugins      = "plugins"
	ShortAgentPlugins = "agent-plugins"
	ShortAgent        = "agent"
	ShortStop         = "stop"
	ShortApply        = "apply"
)

// Plugin is the maker of the control plugin's names (`pi.control.<short>`).
var Plugin = mustPluginNamespace(PluginName)

func mustPluginNamespace(name string) base.PluginNamespace {
	ns, err := base.NewPluginNamespace(name)
	if err != nil {
		panic(fmt.Sprintf("p4 control: plugin namespace %q: %v", name, err))
	}
	return ns
}

// PluginID returns `<plugin>.<short>`; it panics on a short name that is not
// one (a declaration error, as upstream's `plugin().id` refuses at load).
func PluginID(short string) string {
	id, err := Plugin.ID(short)
	if err != nil {
		panic(fmt.Sprintf("p4 control: %v", err))
	}
	return id
}
