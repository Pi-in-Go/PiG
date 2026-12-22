package control

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// AppliedProps are the fields of an apply as agents get them (`AgentApplied`;
// the apply tool's answer adds its kind).
var AppliedProps = []contracts.Property{
	contracts.Prop("plugins", contracts.Arr(contracts.Str())),
	contracts.Prop("record", ApplyRecordSchema),
}

// AgentAppliedSchema is the schema of AgentApplied (upstream agent-contract.ts).
var AgentAppliedSchema = contracts.Obj(AppliedProps...)

// AgentApplied is an apply as the agents get it: the plugins it added, changed
// or removed on some host (sorted; none when nothing had changed), and its
// record.
type AgentApplied struct {
	Plugins []string         `json:"plugins"`
	Record  base.ApplyRecord `json:"record"`
}

// AgentPlugins is `<plugin>.agent-plugins { session }`: the session's agents'
// control of the server, held by the session's worker only.
var AgentPlugins = mustAgentPlugins()

func mustAgentPlugins() *contracts.Contract {
	admission := contracts.Obj()
	c, err := contracts.Remote(PluginID(ShortAgentPlugins), contracts.RemoteDeclaration{
		Version: 1,
		Params: contracts.Params{
			contracts.Prop("session", contracts.Str()),
		},
		HostAddress: func(_ *delta.JsonObject) (contracts.Address, error) {
			return base.ServerAddress(), nil
		},
		Admission: &admission,
		State: []contracts.RemoteStateEntry{
			contracts.StateEntry("started", contracts.Int()),
		},
		Methods: []contracts.RemoteMethodEntry{
			contracts.Meth("apply", contracts.NewMethod(contracts.Obj(), AgentAppliedSchema)),
			contracts.Meth("restart", contracts.NewMethod(contracts.Obj(), contracts.Obj())),
		},
	})
	if err != nil {
		panic(fmt.Sprintf("p4 control: define AgentPlugins: %v", err))
	}
	return c
}
