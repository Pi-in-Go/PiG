package subagents

import (
	"context"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

// Upstream apps/p4/plugins/subagents/server.ts: registers SubagentToolsKind
// with the things server layer (`thingServer(host, SubagentToolsKind, { implement: () => ({}) })`).
// It keeps no state: a thing of it says only whether the agents below get the
// `subagent` tool (its Use tick).

// ThingServerHost registers stateless ThingKinds on the server.
type ThingServerHost interface {
	RegisterThingKind(ctx context.Context, kind *things.ThingKind, implement func() map[string]any) error
}

// ServeSubagents wires the subagents plugin's server facet on host.
func ServeSubagents(ctx context.Context, host ThingServerHost) error {
	if host == nil {
		return nil
	}
	return host.RegisterThingKind(ctx, SubagentToolsKind, func() map[string]any {
		return map[string]any{}
	})
}

// RegisterServer registers SubagentToolsKind directly with a Things World.
func RegisterServer(world *things.World) error {
	if world == nil {
		return nil
	}
	world.RegisterKind(SubagentToolsKind)
	return nil
}
