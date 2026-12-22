package environments

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// MachineKeeper is the environments plugin's server-only local contract `pi.environments.keeper` v3:
// what MachineHome, MachineGone, and ReconnectMachine call on the server.
// Upstream: apps/p4/plugins/environments/own.server.ts (`MachineKeeper`).
var MachineKeeper = mustMachineKeeperContract()

func mustMachineKeeperContract() *contracts.Contract {
	c, err := contracts.Local(PluginID("keeper"), contracts.LocalDeclaration{
		// 2: `home`. 3: `machine` checked as `MachineId` (1 to 200 characters).
		Version: 3,
		Params:  contracts.Params{},
		Members: []contracts.LocalEntry{
			contracts.Mem("home", contracts.NewMethod(
				contracts.Obj(
					contracts.Prop("workspace", WorkspaceIdSchema),
					contracts.Prop("machine", MachineIdSchema),
				),
				contracts.Union([]contracts.Schema{FolderPathSchema, contracts.Nul()}),
			)),
			contracts.Mem("forget", contracts.NewMethod(
				contracts.Obj(contracts.Prop("machine", MachineIdSchema)),
			)),
			contracts.Mem("reconnect", contracts.NewMethod(
				contracts.Obj(contracts.Prop("machine", MachineIdSchema)),
			)),
		},
	})
	if err != nil {
		panic(fmt.Sprintf("environments: define MachineKeeper: %v", err))
	}
	return c
}
