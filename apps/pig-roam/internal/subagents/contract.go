package subagents

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// Upstream apps/p4/plugins/subagents/contract.ts: the subagent tools kind
// (`pi.subagents.tools`). Whether the session's agents get the `subagent` tool.
// Use (the agents', Viewer) gives it; the plugin seeds one in Pi, so every
// session has it unless a place hides it or a nearer one overrides it.

// TickUse is the tick granting agents the `subagent` tool.
const TickUse = "use"

// SubagentToolsKindName is `pi.subagents.tools`.
var SubagentToolsKindName = PluginID("tools")

// SubagentToolsID is a subagent tools thing's id.
type SubagentToolsID = base.ThingId

// SubagentToolsIDSchema is the Chord schema for SubagentToolsID.
var SubagentToolsIDSchema = contracts.Str()

// SubagentToolsKind is the `pi.subagents.tools` ThingKind.
var SubagentToolsKind = mustSubagentToolsKind()

func mustSubagentToolsKind() *things.ThingKind {
	useLabel := Message("tickUse")
	viewLabel := things.Message(things.MsgTickPresent)
	inputSchema := contracts.Obj()
	k, err := things.DefineThing(SubagentToolsKindName, things.ThingDeclaration{
		Version:  1,
		Makers:   things.MakersAnyone,
		Stacking: things.StackingNearest,
		State:    map[string]contracts.Schema{},
		Ticks: map[string]things.TickDeclaration{
			TickUse: {
				Label: &useLabel,
				For:   things.TickForAgents,
			},
			"view": {Label: &viewLabel, For: things.TickForPeople},
		},
		DefaultTicks: things.DefaultTicks{
			Everyone: []string{"view"},
			Agents:   []string{TickUse},
		},
		Input: &inputSchema,
		One: &things.OneThingDeclaration{
			Name:  "Subagents",
			Input: map[string]any{},
		},
	})
	if err != nil {
		panic(fmt.Sprintf("subagents: define SubagentToolsKind: %v", err))
	}
	return k
}
