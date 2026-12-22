package environments

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// MachineStatus describes whether a machine can be used now (`ready` or `unavailable`).
// Upstream: apps/p4/plugins/environments/contract.ts (`MachineStatus`).
type MachineStatus string

const (
	MachineStatusReady       MachineStatus = "ready"
	MachineStatusUnavailable MachineStatus = "unavailable"
)

// MachineStatusSchema is `oneOf("ready", "unavailable")`.
// Upstream: apps/p4/plugins/environments/contract.ts (`MachineStatus`).
var MachineStatusSchema = contracts.OneOf(string(MachineStatusReady), string(MachineStatusUnavailable))

// MachineId is the identifier of a thing of any kind implementing `pi.environments.machine`.
// Upstream: apps/p4/plugins/environments/contract.ts (`MachineId`).
type MachineId = base.ThingId

// MachineIdSchema validates a machine id on the wire: 1 to 200 characters.
// Upstream: apps/p4/plugins/environments/contract.ts (`MachineId`).
var MachineIdSchema = contracts.Str(contracts.Min(1), contracts.Max(200))

// WorkspaceIdSchema validates a workspace id on the wire.
var WorkspaceIdSchema = contracts.Str()

// FolderPathSchema validates a POSIX folder path on the wire: 1 to 4096 characters starting with `/`.
var FolderPathSchema = contracts.Str(contracts.Min(1), contracts.Max(4096), contracts.Pattern("^/"))

// TickRung records the minimum access rung for a MachineV1 tick per audience (ERNDL-1534).
// Upstream: apps/p4/plugins/environments/contract.ts (`atLeast` on `MachineV1.ticks`).
type TickRung struct {
	People string
	Agents string
}

// MachineV1TickRungs records the upstream rung thresholds for MachineV1's ticks:
// Read from viewer, Use from participant, Work from viewer.
var MachineV1TickRungs = map[string]TickRung{
	"read": {People: "viewer", Agents: "viewer"},
	"use":  {People: "participant", Agents: "participant"},
	"work": {People: "viewer", Agents: "viewer"},
}

// MachineV1 is the `pi.environments.machine` thing interface v1:
// plain `status`, people's `read` and `use` (`use` gives `read`), and agents' `work`.
// Upstream: apps/p4/plugins/environments/contract.ts (`MachineV1`).
var MachineV1 = mustMachineV1()

func mustMachineV1() *things.ThingInterface {
	iface, err := things.DefineInterface(PluginID("machine"), things.InterfaceDeclaration{
		Version: 1,
		State: map[string]contracts.Schema{
			"status": MachineStatusSchema,
		},
		Ticks: map[string]things.TickDeclaration{
			"read": {Label: messagePtr("tickRead"), For: things.TickForPeople},
			"use":  {Label: messagePtr("tickUse"), For: things.TickForPeople, Gives: []string{"read"}},
			"work": {Label: messagePtr("tickWork"), For: things.TickForAgents},
		},
		DefaultTicks: things.DefaultTicks{
			Everyone: []string{"use"},
			Agents:   []string{"work"},
		},
	})
	if err != nil {
		panic(fmt.Sprintf("environments: define MachineV1: %v", err))
	}
	return iface
}

// ThisDevice is the `pi.environments.this-device` singleton thing kind implementing MachineV1.
// Made only by this plugin as its seeded thing in Pi, with no data or ticks of its own.
// Upstream: apps/p4/plugins/environments/contract.ts (`ThisDevice`).
var ThisDevice = mustThisDevice()

func mustThisDevice() *things.ThingKind {
	emptyObj := contracts.Obj()
	k, err := things.DefineThing(PluginID("this-device"), things.ThingDeclaration{
		Implements: MachineV1,
		Version:    1,
		Makers:     things.MakersPlugin,
		One:        &things.OneThingDeclaration{Name: "This device", Input: map[string]any{}},
		Input:      &emptyObj,
		Ticks:      map[string]things.TickDeclaration{},
	})
	if err != nil {
		panic(fmt.Sprintf("environments: define ThisDevice: %v", err))
	}
	return k
}

// MachineRow is one row of `Machines { workspace }` as shown by the machine picker.
// Upstream: apps/p4/plugins/environments/contract.ts (`MachineRow`).
type MachineRow struct {
	Machine    MachineId     `json:"machine"`
	Name       string        `json:"name"`
	Usable     bool          `json:"usable"`
	AgentsWork bool          `json:"agentsWork"`
	Status     MachineStatus `json:"status"`
}

// MachineRowSchema is the Chord schema for MachineRow.
// Upstream: apps/p4/plugins/environments/contract.ts (`MachineRow`).
var MachineRowSchema = contracts.Obj(
	contracts.Prop("machine", MachineIdSchema),
	contracts.Prop("name", contracts.Str()),
	contracts.Prop("usable", contracts.Bool()),
	contracts.Prop("agentsWork", contracts.Bool()),
	contracts.Prop("status", MachineStatusSchema),
)

// Machines is the remote contract `pi.environments.machines` v3:
// the live list of machines a caller is let in on in a workspace.
// Upstream: apps/p4/plugins/environments/contract.ts (`Machines`).
var Machines = mustMachinesContract()

func mustMachinesContract() *contracts.Contract {
	c, err := contracts.Remote(PluginID("machines"), contracts.RemoteDeclaration{
		Version: 3,
		Params: contracts.Params{
			contracts.Prop("workspace", WorkspaceIdSchema),
		},
		HostAddress: func(_ *delta.JsonObject) (contracts.Address, error) {
			return base.ServerAddress(), nil
		},
		Admission: new(contracts.Obj()),
		State: []contracts.RemoteStateEntry{
			contracts.StateEntry("machines", contracts.Arr(MachineRowSchema)),
		},
	})
	if err != nil {
		panic(fmt.Sprintf("environments: define Machines: %v", err))
	}
	return c
}
