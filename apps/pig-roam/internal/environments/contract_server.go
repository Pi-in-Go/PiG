package environments

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/durable/env"
)

// MachineAnswer is a caller's answer on a machine in a workspace, as the things layer gives it:
// nil when the caller gets nothing there or the thing does not implement MachineV1.
// Upstream: apps/p4/plugins/environments/contract.server.ts (`MachineAnswer`).
type MachineAnswer struct {
	Ticks []string
}

// MachineAnswerOf reads caller's answer on machine in workspace from Things World,
// returning nil when the caller gets nothing there or the thing does not implement MachineV1.
// Upstream: apps/p4/plugins/environments/contract.server.ts (`machineAnswer`).
func MachineAnswerOf(world *things.World, workspace base.WorkspaceId, machine base.ThingId, caller things.Caller) *MachineAnswer {
	if world == nil {
		return nil
	}
	answers := world.Answers(string(workspace), caller)
	ans := answers[string(machine)]
	if ans == nil || ans.Implements != MachineV1.Name {
		return nil
	}
	return &MachineAnswer{Ticks: ans.Ticks}
}

// MachineTick returns the tick required by the machine rule:
// "use" for a person, "work" for an agent, "" for the server (which always may).
// Upstream: apps/p4/plugins/environments/contract.server.ts (`machineTick`).
func MachineTick(caller things.Caller) string {
	switch caller.Kind {
	case "person":
		return "use"
	case "agent":
		return "work"
	case "server":
		return ""
	default:
		return ""
	}
}

// MachineAvailable reports whether caller may use a machine given its answer in a workspace:
// the server always may; otherwise the caller needs MachineTick(caller).
// Upstream: apps/p4/plugins/environments/contract.server.ts (`machineAvailable`).
func MachineAvailable(caller things.Caller, answer *MachineAnswer) bool {
	tick := MachineTick(caller)
	if tick == "" {
		return true
	}
	if answer == nil {
		return false
	}
	return slices.Contains(answer.Ticks, tick)
}

// MachineDenial explains why the machine rule refuses a caller:
// Text is for logs and agents, Message is the localized data shown to the person or agent.
// Upstream: apps/p4/plugins/environments/contract.server.ts (`MachineDenial`).
type MachineDenial struct {
	Text    string
	Message contracts.MessageData
}

// MachineDenialOf returns why the machine rule refuses caller machine given its answer:
// nil when MachineAvailable; else notHere (no answer), noWork (agent without Work), or noUse (person without Use).
// Upstream: apps/p4/plugins/environments/contract.server.ts (`machineDenial`).
func MachineDenialOf(machine base.ThingId, caller things.Caller, answer *MachineAnswer) *MachineDenial {
	if MachineAvailable(caller, answer) {
		return nil
	}
	var key string
	switch {
	case answer == nil:
		key = "notHere"
	case caller.Kind == "agent":
		key = "noWork"
	default:
		key = "noUse"
	}
	return &MachineDenial{
		Text:    fmt.Sprintf("environments: machine %s is not available to the caller here (%s)", machine, key),
		Message: Message(key),
	}
}

// CheckMachine refuses caller machine unless MachineAvailable, returning a Chord forbidden error
// carrying MachineDenialOf's text and message data.
// Upstream: apps/p4/plugins/environments/contract.server.ts (`checkMachine`).
func CheckMachine(machine base.ThingId, caller things.Caller, answer *MachineAnswer) error {
	denial := MachineDenialOf(machine, caller, answer)
	if denial == nil {
		return nil
	}
	return data.Forbidden(denial.Text, delta.JsonObjectOf("message", messageDataToJSON(denial.Message)))
}

// MachinePlatform is a machine's operating system family: POSIX or Windows.
// Upstream: apps/p4/plugins/environments/contract.server.ts (`MachinePlatform`).
type MachinePlatform string

const (
	PlatformPOSIX   MachinePlatform = "posix"
	PlatformWindows MachinePlatform = "windows"
)

// MachineHost is a server-side machine host: its execution environment, home folder,
// hidden Pi paths, operating system platform, and optional kept terminals.
// Valid until the keeper drops its connection; callers reach again for each use.
// Upstream: apps/p4/plugins/environments/contract.server.ts (`MachineHost`).
type MachineHost struct {
	Env       env.ExecutionEnv
	Home      base.FolderPath
	Hidden    []string
	Platform  MachinePlatform
	Terminals KeptTerminals
}

// MachineConnection is an open machine connection created by a MachineConnector:
// the host callers use and a close function called once by the keeper.
// Upstream: apps/p4/plugins/environments/contract.server.ts (`MachineConnection`).
type MachineConnection struct {
	Host  *MachineHost
	Close func()
}

// MachineConnector is a machine kind's connector contributed to MachineHosts.
// Pointers are compared by identity when the keeper detects replaced connectors.
// Upstream: apps/p4/plugins/environments/contract.server.ts (`MachineConnector`).
type MachineConnector struct {
	Kind    base.KindName
	Connect func(ctx context.Context, machine MachineId) (*MachineConnection, error)
}

// MachineHosts is the server registry `pi.environments.hosts` v2 mapping machine kinds to connectors.
// Version 2: a connector's host carries `Home`.
// Upstream: apps/p4/plugins/environments/contract.server.ts (`MachineHosts`).
var MachineHosts = mustRegistry[*MachineConnector, map[base.KindName]*MachineConnector](PluginID("hosts"), 2)

// MachineKeep is the keeper's side for server code: reaching a machine's kept host and reading its status.
// Upstream: apps/p4/plugins/environments/contract.server.ts (`MachineKeep`).
type MachineKeep interface {
	Reach(ctx context.Context, machine MachineId, kind base.KindName) (*MachineHost, error)
	Status(machine MachineId) MachineStatus
}

// MachineConnections is the server registry `pi.environments.connections` v2 holding the keeper's MachineKeep.
// Version 2: a reached host carries `Home`.
// Upstream: apps/p4/plugins/environments/contract.server.ts (`MachineConnections`).
var MachineConnections = mustRegistry[MachineKeep, MachineKeep](PluginID("connections"), 2)

// ReachMachine reaches machine's host as the server sees it in workspace through keep.
// Returns (nil, nil) when machine isn't present in workspace, does not implement MachineV1,
// or its kind has no connector. The kind comes from the server's answer, never from a caller.
// Upstream: apps/p4/plugins/environments/contract.server.ts (`reachMachine`).
func ReachMachine(
	ctx context.Context,
	world *things.World,
	keep MachineKeep,
	workspace base.WorkspaceId,
	machine base.ThingId,
) (*MachineHost, error) {
	if world == nil || keep == nil {
		return nil, nil
	}
	answers := world.Answers(string(workspace), things.ServerCaller())
	ans := answers[string(machine)]
	if ans == nil || ans.Implements != MachineV1.Name {
		return nil, nil
	}
	return keep.Reach(ctx, machine, base.KindName(ans.Kind))
}

// MachineStatusWatch derives machine's live status from the MachineConnections registry.
// Upstream: apps/p4/plugins/environments/contract.server.ts (`machineStatus`).
func MachineStatusWatch(self host.Self, machine MachineId) chord.Watchable[delta.JsonValue] {
	reg := self.Registry(base.EraseRegistry(MachineConnections))
	return self.Derive([]any{reg}, func(values []any) (delta.JsonValue, error) {
		keep, ok := values[0].(MachineKeep)
		if !ok || keep == nil {
			return string(MachineStatusReady), nil
		}
		return string(keep.Status(machine)), nil
	})
}

// MachineHome queries the server's MachineKeeper for machine's home folder in workspace.
// Returns ("", false, nil) when the machine isn't there, is no machine, or its kind has no connector.
// Upstream: apps/p4/plugins/environments/contract.server.ts (`machineHome`).
func MachineHome(ctx host.Ctx, workspace base.WorkspaceId, machine MachineId) (base.FolderPath, bool, error) {
	if ctx == nil {
		return "", false, errors.New("environments: missing host context")
	}
	keeper, err := ctx.Get(MachineKeeper, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		return "", false, err
	}
	res, err := keeper.Call("home", delta.JsonObjectOf("workspace", string(workspace), "machine", string(machine)), ctx)
	if err != nil {
		return "", false, err
	}
	if res == nil {
		return "", false, nil
	}
	home, ok := res.(string)
	if !ok {
		return "", false, fmt.Errorf("environments: unexpected home result %T", res)
	}
	return base.FolderPath(home), true, nil
}

// MachineGone notifies the server's MachineKeeper that machine was deleted:
// closes its kept connection and forgets its status.
// Upstream: apps/p4/plugins/environments/contract.server.ts (`machineGone`).
func MachineGone(ctx host.Ctx, machine MachineId) error {
	if ctx == nil {
		return errors.New("environments: missing host context")
	}
	keeper, err := ctx.Get(MachineKeeper, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		return err
	}
	_, err = keeper.Call("forget", delta.JsonObjectOf("machine", string(machine)), ctx)
	return err
}

// ReconnectMachine notifies the server's MachineKeeper to drop machine's kept connection
// so the next reach connects anew.
// Upstream: apps/p4/plugins/environments/contract.server.ts (`reconnectMachine`).
func ReconnectMachine(ctx host.Ctx, machine MachineId) error {
	if ctx == nil {
		return errors.New("environments: missing host context")
	}
	keeper, err := ctx.Get(MachineKeeper, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		return err
	}
	_, err = keeper.Call("reconnect", delta.JsonObjectOf("machine", string(machine)), ctx)
	return err
}

func mustRegistry[C, V any](name string, version int) registries.Registry[C, V] {
	r, err := registries.DefineRegistry[C, V](name, registries.DefineRegistryOptions{Version: version})
	if err != nil {
		panic(fmt.Sprintf("environments: define registry %q: %v", name, err))
	}
	return r
}
