package control

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// PluginsHost is the small typed interface for registering the control
// plugin's remote objects on a Chord server host.
type PluginsHost interface {
	ServePluginsObject(contract *contracts.Contract, accepts contracts.AcceptsTable, obj *PluginsObject) error
	ServeAgentPlugins(contract *contracts.Contract, obj *AgentPluginsObject) error
}

// ServerDeps holds the runtime dependencies wired into ServerFacet.
type ServerDeps struct {
	Control     func() ServerControl
	Owner       OwnerGate
	Work        WorkGate
	PluginsHost PluginsHost
	StartedAt   base.EpochMs
}

// StopCommand returns the `stop` ServerCommand contribution (upstream server.ts).
func StopCommand(control func() ServerControl) base.ServerCommand {
	return base.ServerCommand{
		Name: ShortStop,
		Run: func(_ context.Context) (delta.JsonValue, error) {
			if control != nil {
				if c := control(); c != nil {
					c.Stop()
				}
			}
			return "stopping", nil
		},
	}
}

// ApplyCommand returns the `apply` ServerCommand contribution (upstream server.ts).
func ApplyCommand(control func() ServerControl) base.ServerCommand {
	return base.ServerCommand{
		Name: ShortApply,
		Run: func(ctx context.Context) (delta.JsonValue, error) {
			var c ServerControl
			if control != nil {
				c = control()
			}
			if c == nil {
				return nil, fmt.Errorf("control: apply unavailable")
			}
			res, err := c.Apply(ctx)
			if err != nil {
				return nil, err
			}
			ans := ApplyAnswer(res.Record)
			raw, err := json.Marshal(ans)
			if err != nil {
				return nil, err
			}
			var val delta.JsonValue
			if err := json.Unmarshal(raw, &val); err != nil {
				return nil, err
			}
			return val, nil
		},
	}
}

// ServerFacet builds the control plugin's server Chord facet: contributes
// `stop` and `apply` to ServerCommands (one local object per command, because
// one object contributes one value to a registry) and, when PluginsHost is
// provided, serves `<plugin>.plugins` and `<plugin>.agent-plugins`
// (upstream server.ts).
func ServerFacet(deps ServerDeps) host.Facet {
	return host.DefineFacet(func(h host.FacetHost, _ host.FacetSelf) error {
		if err := contributeCommand(h, PluginID(ShortStop), StopCommand(deps.Control)); err != nil {
			return err
		}
		if err := contributeCommand(h, PluginID(ShortApply), ApplyCommand(deps.Control)); err != nil {
			return err
		}
		if deps.PluginsHost != nil {
			po := NewPluginsObject(deps.Control, deps.Owner)
			if err := deps.PluginsHost.ServePluginsObject(ControlPlugins, ControlPluginsAccepts, po); err != nil {
				return err
			}
			ap := NewAgentPluginsObject(deps.Control, deps.Work, deps.StartedAt)
			if err := deps.PluginsHost.ServeAgentPlugins(AgentPlugins, ap); err != nil {
				return err
			}
		}
		return nil
	})
}

func contributeCommand(h host.FacetHost, id string, cmd base.ServerCommand) error {
	c, err := contracts.Local(id, contracts.LocalDeclaration{
		Version: 1,
		Params:  contracts.Params{},
		Members: []contracts.LocalEntry{},
	})
	if err != nil {
		return err
	}
	return h.Serve(c, func(_ *delta.JsonObject, self host.Self) (contracts.MembersImplementation, error) {
		self.(host.StoreSelf).Contribute(base.EraseRegistry(base.ServerCommandsRegistry), cmd)
		return contracts.MembersImplementation{}, nil
	}, host.ServeOptions{})
}
