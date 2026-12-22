package control

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness/environments"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// NoWorkAgent is the forbidden error message when a session's agents lack
// Work on This device (upstream agent-plugins.ts).
const NoWorkAgent = "control: applying and restarting need Work on This device (the server's machine) for this session's agents: ask a person for that role"

// NoSupervisorAgent is the unavailable error message when a session's agents
// ask to restart an unsupervised server (upstream agent-plugins.ts).
const NoSupervisorAgent = "control: this server runs without a supervisor (`pig-roam server`), so a restart would only stop it: ask a person to restart it"

// StartedAt is when this server process started: one value for its life, also
// across a reload of the control plugin (upstream `STARTED = epochOf(performance.timeOrigin)`).
var StartedAt = base.EpochNow()

// WorkGate checks whether a session's agents hold Work on This device (the
// server's machine).
type WorkGate interface {
	HasWorkOnThisDevice(ctx context.Context, session base.SessionId) (bool, error)
}

// NewThingsWorkGate implements WorkGate over the server's *things.World using
// the machine rule on `ThisDevice` (upstream agent-plugins.ts `mayControl`).
func NewThingsWorkGate(world func() *things.World) WorkGate {
	return thingsWorkGate{world: world}
}

type thingsWorkGate struct {
	world func() *things.World
}

func (g thingsWorkGate) HasWorkOnThisDevice(_ context.Context, session base.SessionId) (bool, error) {
	if g.world == nil {
		return false, nil
	}
	w := g.world()
	if w == nil {
		return false, nil
	}
	device := w.OneThingID(environments.ThisDevice.Name)
	if device == "" {
		return false, nil
	}
	agents := things.Caller{Kind: "agent", Session: string(session)}
	ans := environments.MachineAnswerOf(w, base.WorkspaceId(session), base.ThingId(device), agents)
	return environments.MachineAvailable(agents, ans), nil
}

// AgentPluginsObject serves `<plugin>.agent-plugins { session }`
// (upstream agent-plugins.ts).
type AgentPluginsObject struct {
	control func() ServerControl
	work    WorkGate
	started base.EpochMs
}

// NewAgentPluginsObject constructs an AgentPluginsObject. When started is zero
// (NoTime), StartedAt is used.
func NewAgentPluginsObject(control func() ServerControl, work WorkGate, started base.EpochMs) *AgentPluginsObject {
	if started == base.NoTime {
		started = StartedAt
	}
	return &AgentPluginsObject{
		control: control,
		work:    work,
		started: started,
	}
}

// Admit checks that principal is the session's own worker
// (`principal.kind === "worker" && principal.session === session`).
func (a *AgentPluginsObject) Admit(session base.SessionId, principal base.P4Principal) error {
	if principal.Kind == "worker" && principal.Session == session {
		return nil
	}
	return data.Forbidden("control: a session's own worker only")
}

// AdmitResult returns a Chord admission decision for `<plugin>.agent-plugins`.
func (a *AgentPluginsObject) AdmitResult(session base.SessionId, principal base.P4Principal) delta.JsonValue {
	if err := a.Admit(session, principal); err != nil {
		return host.Deny("control: a session's own worker only")
	}
	return host.Allow(delta.NewJsonObject(0))
}

// Started returns when this server process started.
func (a *AgentPluginsObject) Started() base.EpochMs {
	return a.started
}

func (a *AgentPluginsObject) mayControl(ctx context.Context, session base.SessionId) error {
	ok := false
	if a.work != nil {
		allowed, err := a.work.HasWorkOnThisDevice(ctx, session)
		if err != nil {
			return err
		}
		ok = allowed
	}
	if !ok {
		return data.Forbidden(NoWorkAgent, delta.JsonObjectOf("message", Message(MsgNoWork)))
	}
	return nil
}

// Apply verifies Work on This device, runs the server's apply path, and
// returns the sorted changed plugin names plus the apply record.
func (a *AgentPluginsObject) Apply(ctx context.Context, session base.SessionId) (AgentApplied, error) {
	if err := a.mayControl(ctx, session); err != nil {
		return AgentApplied{}, err
	}
	var c ServerControl
	if a.control != nil {
		c = a.control()
	}
	if c == nil {
		return AgentApplied{}, fmt.Errorf("control: apply unavailable")
	}
	applied, err := c.Apply(ctx)
	if err != nil {
		return AgentApplied{}, err
	}
	return AgentApplied{
		Plugins: PluginsOf(applied),
		Record:  applied.Record,
	}, nil
}

// Restart verifies Work on This device, then restarts a supervised server
// asynchronously after returning (or refuses `unavailable` with NoSupervisorAgent).
func (a *AgentPluginsObject) Restart(ctx context.Context, session base.SessionId) error {
	if err := a.mayControl(ctx, session); err != nil {
		return err
	}
	var c ServerControl
	if a.control != nil {
		c = a.control()
	}
	return RestartSupervised(c, NoSupervisorAgent)
}

// PluginsOf returns the plugins an apply added, changed, or removed on any
// reloaded host, sorted and deduplicated (upstream agent-plugins.ts `pluginsOf`).
func PluginsOf(applied ApplyOutcome) []string {
	seen := make(map[string]struct{})
	for _, step := range applied.Steps {
		for _, h := range step.Hosts {
			if h.Kind != "reloaded" {
				continue
			}
			for _, p := range h.Plugins.Added {
				seen[p] = struct{}{}
			}
			for _, p := range h.Plugins.Changed {
				seen[p] = struct{}{}
			}
			for _, p := range h.Plugins.Removed {
				seen[p] = struct{}{}
			}
		}
	}
	// Fallback when an adapter populated Record.Steps without Steps plugin deltas:
	// no plugin names exist on base.AppliedHost, so seen stays empty unless Steps was populated.
	out := make([]string, 0, len(seen))
	for p := range seen {
		out = append(out, p)
	}
	slices.SortFunc(out, strings.Compare)
	return out
}
