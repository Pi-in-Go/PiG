// Package prompt ports upstream apps/p4/plugins/prompt (all 34 non-UI modules):
// the prompt plugin's four kinds (instructions, agents-files, skills, templates),
// frontmatter/skill/template parsers, argument filling and slash rewrites,
// workspace-contained discovery of AGENTS.md files, skills, and prompt templates,
// Chord stores and server services, live location-following objects, watched
// per-location loads, prompt sections, and skill mention expansion.
package prompt

import "github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"

// PluginName is the prompt plugin's name prefix ("pi.prompt").
// Upstream: apps/p4/plugins/prompt/plugin.ts:7.
const PluginName = "pi.prompt"

// PluginNamespace is the validated PluginNamespace for pi.prompt.
var PluginNamespace = mustPluginNamespace(PluginName)

func mustPluginNamespace(name string) base.PluginNamespace {
	ns, err := base.NewPluginNamespace(name)
	if err != nil {
		panic(err)
	}
	return ns
}

// PluginID builds a validated "pi.prompt.<short>" identifier.
func PluginID(short string) string {
	id, err := PluginNamespace.ID(short)
	if err != nil {
		panic(err)
	}
	return id
}
