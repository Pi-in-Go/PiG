package mcp

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// McpFilesID is an `McpFilesKind` thing's id.
// Upstream: apps/p4/plugins/mcp/files-kind.ts:59.
type McpFilesID = string

// McpFilesSwitches controls which `mcp.json` files run stdio servers in a session.
// Upstream: apps/p4/plugins/mcp/files-kind.ts:24.
type McpFilesSwitches struct {
	MachineFile bool `json:"machineFile"`
	ProjectFile bool `json:"projectFile"`
}

// SomeFilesSwitches is a partial update for McpFilesSwitches.
// Upstream: apps/p4/plugins/mcp/files-kind.ts:29.
type SomeFilesSwitches struct {
	MachineFile *bool `json:"machineFile,omitempty"`
	ProjectFile *bool `json:"projectFile,omitempty"`
}

// FirstSwitches is the default switches for a newly created McpFilesKind thing:
// machine file on, project file off.
// Upstream: apps/p4/plugins/mcp/files-kind.ts:32.
var FirstSwitches = McpFilesSwitches{
	MachineFile: true,
	ProjectFile: false,
}

// Schemas for McpFilesKind and McpFilesStore.
var (
	McpFilesIDSchema = contracts.Str()

	McpFilesSwitchesSchema = contracts.Obj(
		contracts.Prop("machineFile", contracts.Bool()),
		contracts.Prop("projectFile", contracts.Bool()),
	)

	SomeFilesSwitchesSchema = contracts.Obj(
		optProp("machineFile", contracts.Bool()),
		optProp("projectFile", contracts.Bool()),
	)
)

// McpFilesKind is `pi.mcp.files` v1: nearest-override switches for `mcp.json` files,
// seeded as `"mcp.json"` in Pi.
// Upstream: apps/p4/plugins/mcp/files-kind.ts:35-56.
var McpFilesKind = mustDefineMcpFilesKind()

func mustDefineMcpFilesKind() *things.ThingKind {
	readMsg := Message("filesTickRead")
	editMsg := Message("filesTickEdit")
	inputSchema := SomeFilesSwitchesSchema

	k, err := things.DefineThing(PluginID("files"), things.ThingDeclaration{
		Version:    1,
		Makers:     things.MakersAnyone,
		Workspaces: things.WorkspacesOne,
		Stacking:   things.StackingNearest,
		State: map[string]contracts.Schema{
			"machineFile": contracts.Bool(),
			"projectFile": contracts.Bool(),
		},
		Methods: map[string]*contracts.Method{
			"set": contracts.NewMethod(SomeFilesSwitchesSchema),
		},
		Ticks: map[string]things.TickDeclaration{
			"read": {
				Label: &readMsg,
				Gives: []string{"machineFile", "projectFile"},
				For:   things.TickForAll,
			},
			"edit": {
				Label: &editMsg,
				Gives: []string{"read", "set"},
				For:   things.TickForAll,
			},
		},
		DefaultTicks: things.DefaultTicks{
			Everyone: []string{"read", "edit"},
			Agents:   []string{"read"},
		},
		Input: &inputSchema,
		One:   &things.OneThingDeclaration{Name: "mcp.json", Input: map[string]any{}},
	})
	if err != nil {
		panic(fmt.Sprintf("mcp: define McpFilesKind: %v", err))
	}
	return k
}
