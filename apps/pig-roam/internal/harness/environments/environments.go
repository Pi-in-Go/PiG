// Package environments ports upstream apps/p4/plugins/environments/ (backend):
// MachineV1 interface (p4.environments.machine), ThisDevice kind (p4.environments.this-device),
// Machines remote contract & projection (p4.environments.machines), machine rule helpers,
// MachineHosts server registry & ThisDevice host connector, and MachineEnvs worker registry
// with ThisDevice env and interface-wide machine harness part.
package environments

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/durable"
	"github.com/Pi-in-Go/PiG/durable/env"
	envnode "github.com/Pi-in-Go/PiG/durable/env/node"
)

// PluginNamespace is the maker of the environments plugin's names (apps/p4/plugins/environments/plugin.ts).
var PluginNamespace = mustPluginNamespace("p4.environments")

func mustPluginNamespace(name string) base.PluginNamespace {
	ns, err := base.NewPluginNamespace(name)
	if err != nil {
		panic(err)
	}
	return ns
}

func mustPluginID(ns base.PluginNamespace, short string) string {
	id, err := ns.ID(short)
	if err != nil {
		panic(err)
	}
	return id
}

// Environments messages (apps/p4/plugins/environments/messages.ts:8).
const (
	envMsgPrefix      = "p4.environments."
	MsgTickUseKey     = envMsgPrefix + "tickUse"
	MsgTickUseText    = "Use"
	MsgTickWorkKey    = envMsgPrefix + "tickWork"
	MsgTickWorkText   = "Work here"
	MsgMachinesKey    = envMsgPrefix + "machines"
	MsgMachinesText   = "Machines"
	MsgThisDeviceKey  = envMsgPrefix + "thisDevice"
	MsgThisDeviceText = "This device"
	MsgNotHereKey     = envMsgPrefix + "notHere"
	MsgNotHereText    = "This machine is not available here."
	MsgNoUseKey       = envMsgPrefix + "noUse"
	MsgNoUseText      = "You may not use this machine here."
	MsgNoWorkKey      = envMsgPrefix + "noWork"
	MsgNoWorkText     = "Agents may not work on this machine here."
)

// NoMachineText is what the agent reads when no machine gives it an environment
// (apps/p4/plugins/environments/worker.ts:82).
const NoMachineText = "No machine is available here: commands cannot run."

func msgData(key, _ string) *contracts.MessageData {
	return &contracts.MessageData{Namespace: string(PluginNamespace.Name), Key: key, Params: []any{}}
}

// MachineStatusSchema is oneOf("ready", "unavailable") (apps/p4/plugins/environments/contract.ts:15).
var MachineStatusSchema = contracts.OneOf("ready", "unavailable")

// MachineV1 is the p4.environments.machine thing interface v1 (apps/p4/plugins/environments/contract.ts:18).
var MachineV1 = mustMachineV1()

func mustMachineV1() *things.ThingInterface {
	iface, err := things.DefineInterface(mustPluginID(PluginNamespace, "machine"), things.InterfaceDeclaration{
		Version: 1,
		State: map[string]contracts.Schema{
			"status": MachineStatusSchema,
		},
		Ticks: map[string]things.TickDeclaration{
			"use":  {Label: msgData(MsgTickUseKey, MsgTickUseText), For: things.TickForPeople},
			"work": {Label: msgData(MsgTickWorkKey, MsgTickWorkText), For: things.TickForAgents},
		},
		DefaultTicks: things.DefaultTicks{
			Everyone: []string{"use"},
			Agents:   []string{"work"},
		},
	})
	if err != nil {
		panic(fmt.Sprintf("p4 environments: define MachineV1: %v", err))
	}
	return iface
}

// ThisDevice is the p4.environments.this-device singleton thing kind implementing MachineV1
// (apps/p4/plugins/environments/contract.ts:35).
var ThisDevice = mustThisDevice()

func mustThisDevice() *things.ThingKind {
	emptyObj := contracts.Obj()
	k, err := things.DefineThing(mustPluginID(PluginNamespace, "this-device"), things.ThingDeclaration{
		Implements: MachineV1,
		Version:    1,
		Makers:     things.MakersPlugin,
		One:        &things.OneThingDeclaration{Name: "This device", Input: map[string]any{}},
		Input:      &emptyObj,
		Ticks:      map[string]things.TickDeclaration{},
	})
	if err != nil {
		panic(fmt.Sprintf("p4 environments: define ThisDevice: %v", err))
	}
	return k
}

// MachineRow is one row of Machines { workspace } (apps/p4/plugins/environments/contract.ts:50).
type MachineRow struct {
	Machine    harness.MachineId `json:"machine"`
	Name       string            `json:"name"`
	Usable     bool              `json:"usable"`
	AgentsWork bool              `json:"agentsWork"`
}

// MachineRowSchema is the Chord schema for MachineRow.
var MachineRowSchema = contracts.Obj(
	contracts.Prop("machine", contracts.Str()),
	contracts.Prop("name", contracts.Str()),
	contracts.Prop("usable", contracts.Bool()),
	contracts.Prop("agentsWork", contracts.Bool()),
)

// MachinesContract is the remote contract p4.environments.machines v1 (apps/p4/plugins/environments/contract.ts:62).
var MachinesContract = mustMachinesContract()

func mustMachinesContract() *contracts.Contract {
	c, err := contracts.Remote(mustPluginID(PluginNamespace, "machines"), contracts.RemoteDeclaration{
		Version: 1,
		Params: contracts.Params{
			contracts.Prop("workspace", contracts.Str()),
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
		panic(fmt.Sprintf("p4 environments: define MachinesContract: %v", err))
	}
	return c
}

// MachineAnswer is a caller's answer on a machine in a workspace (apps/p4/plugins/environments/contract.server.ts:32).
type MachineAnswer struct {
	Ticks []string
}

// MachineAnswerOf reads caller's answer on machine in workspace from Things World,
// returning nil when the caller has no access or the thing does not implement MachineV1
// (apps/p4/plugins/environments/contract.server.ts:38).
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

// MachineTick returns the tick required by the machine rule: "use" for person, "work" for agent, "" for server
// (apps/p4/plugins/environments/contract.server.ts:52).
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

// MachineAvailable reports whether caller may use a machine given its answer
// (apps/p4/plugins/environments/contract.server.ts:64).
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

// CheckMachine refuses caller with a localized forbidden error unless MachineAvailable
// (apps/p4/plugins/environments/contract.server.ts:73).
func CheckMachine(machine base.ThingId, caller things.Caller, answer *MachineAnswer) error {
	if MachineAvailable(caller, answer) {
		return nil
	}
	var shortKey, text string
	switch {
	case answer == nil:
		shortKey, text = "notHere", MsgNotHereText
	case caller.Kind == "agent":
		shortKey, text = "noWork", MsgNoWorkText
	default:
		shortKey, text = "noUse", MsgNoUseText
	}
	return data.Forbidden(
		fmt.Sprintf("environments: machine %s is not available to the caller here (%s)", machine, shortKey),
		delta.JsonObjectOf("message", text),
	)
}

// MachineHost is a server-side machine connection: its ExecutionEnv and hidden paths (Pi's own data)
// (apps/p4/plugins/environments/contract.server.ts:82).
type MachineHost struct {
	Env    env.ExecutionEnv
	Hidden []string
}

// MachineConnector connects the server to a machine of Kind (apps/p4/plugins/environments/contract.server.ts:89).
type MachineConnector struct {
	Kind    base.KindName
	Connect func(ctx context.Context, machine harness.MachineId) (*MachineHost, error)
}

// MachineHostsRegistry is the server registry p4.environments.hosts v1 (apps/p4/plugins/environments/contract.server.ts:96).
var MachineHostsRegistry = mustRegistry[MachineConnector, map[base.KindName]MachineConnector]("p4.environments.hosts", 1)

// ComposeMachineHosts composes MachineHosts by kind (first by plugin name wins) (apps/p4/plugins/environments/hosts.ts:13).
func ComposeMachineHosts(
	table registries.RegistryTable[MachineConnector],
	_ registries.ComposeContext,
) (map[base.KindName]MachineConnector, error) {
	kinds := make(map[base.KindName]MachineConnector)
	for _, entry := range table {
		if _, exists := kinds[entry.Value.Kind]; !exists {
			kinds[entry.Value.Kind] = entry.Value
		}
	}
	return kinds, nil
}

// ReachMachine finds a machine's host as the server reaches it in workspace
// (apps/p4/plugins/environments/contract.server.ts:105).
func ReachMachine(
	ctx context.Context,
	world *things.World,
	hosts map[base.KindName]MachineConnector,
	workspace base.WorkspaceId,
	machine base.ThingId,
) (*MachineHost, error) {
	if world == nil {
		return nil, nil
	}
	answers := world.Answers(string(workspace), things.ServerCaller())
	ans := answers[string(machine)]
	if ans == nil || ans.Implements != MachineV1.Name {
		return nil, nil
	}
	conn, exists := hosts[base.KindName(ans.Kind)]
	if !exists || conn.Connect == nil {
		return nil, nil
	}
	return conn.Connect(ctx, machine)
}

// AdmitPresent checks whether caller is present in workspace (apps/p4/plugins/environments/machines.ts:68).
func AdmitPresent(world *things.World, workspace base.WorkspaceId, caller things.Caller) error {
	if world == nil {
		return data.Forbidden("environments: not present in this workspace", delta.JsonObjectOf("message", MsgNotHereText))
	}
	answers := world.Answers(string(workspace), caller)
	if answers[string(workspace)] == nil {
		return data.Forbidden("environments: not present in this workspace", delta.JsonObjectOf("message", MsgNotHereText))
	}
	return nil
}

// ProjectMachines derives the sorted MachineRow list for caller in workspace from Things GivesTo maps
// (apps/p4/plugins/environments/machines.ts:35).
func ProjectMachines(world *things.World, workspace base.WorkspaceId, caller things.Caller) ([]MachineRow, error) {
	if err := AdmitPresent(world, workspace, caller); err != nil {
		return nil, err
	}
	mine := world.Answers(string(workspace), caller)
	agents := world.Answers(string(workspace), things.AgentsCaller())

	rows := make([]MachineRow, 0)
	for id, ans := range mine {
		if ans == nil || ans.Implements != MachineV1.Name {
			continue
		}
		machineID := base.ThingId(id)
		usable := MachineAvailable(caller, &MachineAnswer{Ticks: ans.Ticks})
		agentsWork := false
		if agentAns := agents[id]; agentAns != nil {
			agentsWork = slices.Contains(agentAns.Ticks, "work")
		}
		rows = append(rows, MachineRow{
			Machine:    machineID,
			Name:       ans.Name,
			Usable:     usable,
			AgentsWork: agentsWork,
		})
	}
	slices.SortFunc(rows, func(a, b MachineRow) int {
		if a.Machine < b.Machine {
			return -1
		}
		if a.Machine > b.Machine {
			return 1
		}
		return 0
	})
	return rows, nil
}

// RegisterServer registers MachineV1 interface and ThisDevice kind with Things World
// (apps/p4/plugins/environments/server.ts:20-21).
func RegisterServer(world *things.World) error {
	world.RegisterInterfaceOwner(MachineV1)
	world.RegisterKind(ThisDevice)
	return nil
}

// ThisDeviceHostConnector builds the server MachineConnector for ThisDevice hiding dataDir
// (apps/p4/plugins/environments/server.ts:24-32).
func ThisDeviceHostConnector(dataDir func() string) MachineConnector {
	localEnv := envnode.NewNodeExecutionEnv(envnode.NodeExecutionEnvOptions{Cwd: "/"})
	return MachineConnector{
		Kind: base.KindName(ThisDevice.Name),
		Connect: func(_ context.Context, _ harness.MachineId) (*MachineHost, error) {
			var hidden []string
			if dataDir != nil {
				if dir := dataDir(); dir != "" {
					hidden = []string{dir}
				}
			}
			return &MachineHost{Env: localEnv, Hidden: hidden}, nil
		},
	}
}

// ServerFacet returns the p4.environments server Chord facet serving MachineHosts and contributing ThisDevice's host
// (apps/p4/plugins/environments/server.ts:19).
func ServerFacet(dataDir func() string) host.Facet {
	return host.DefineFacet(func(h host.FacetHost, self host.FacetSelf) error {
		if err := h.Serve(
			base.EraseRegistry(MachineHostsRegistry),
			registries.RegistryProvider[MachineConnector, map[base.KindName]MachineConnector]{
				Compose: ComposeMachineHosts,
			}.Erase(),
			host.ServeOptions{},
		); err != nil {
			return err
		}
		return self.Contribute(base.EraseRegistry(MachineHostsRegistry), ThisDeviceHostConnector(dataDir))
	})
}

// MachineEnvironment is a machine kind's worker-side execution environment factory
// (apps/p4/plugins/environments/contract.worker.ts:16).
type MachineEnvironment struct {
	Kind base.KindName
	Env  func(ctx context.Context, machine harness.MachineId, location harness.Location) (env.ExecutionEnv, error)
}

// MachineEnvsRegistry is the worker registry p4.environments.envs v1
// (apps/p4/plugins/environments/contract.worker.ts:22).
var MachineEnvsRegistry = mustRegistry[[]MachineEnvironment, map[base.KindName]MachineEnvironment]("p4.environments.envs", 1)

// ComposeMachineEnvs composes MachineEnvs by kind, reporting duplicates (apps/p4/plugins/environments/worker.ts:100).
func ComposeMachineEnvs(
	table registries.RegistryTable[[]MachineEnvironment],
	ctx registries.ComposeContext,
) (map[base.KindName]MachineEnvironment, error) {
	byKind := make(map[base.KindName]MachineEnvironment)
	owners := make(map[base.KindName]string)
	for _, entry := range table {
		for _, me := range entry.Value {
			if owner, exists := owners[me.Kind]; exists {
				ctx.Report(registries.RegistryConflict{
					Message: fmt.Sprintf("the environment of %q is contributed twice", me.Kind),
					Plugins: []string{owner, entry.Plugin},
				})
				continue
			}
			owners[me.Kind] = entry.Plugin
			byKind[me.Kind] = me
		}
	}
	return byKind, nil
}

// ThisDeviceWorkerEnv returns the worker MachineEnvironment for ThisDevice (apps/p4/plugins/environments/worker.ts:39).
func ThisDeviceWorkerEnv() MachineEnvironment {
	return MachineEnvironment{
		Kind: base.KindName(ThisDevice.Name),
		Env: func(_ context.Context, _ harness.MachineId, location harness.Location) (env.ExecutionEnv, error) {
			return envnode.NewNodeExecutionEnv(envnode.NodeExecutionEnvOptions{Cwd: string(location.Folder)}), nil
		},
	}
}

// ThisDeviceThingHarness returns the ThingHarness registration for ThisDevice (apps/p4/plugins/environments/worker.ts:38).
func ThisDeviceThingHarness() harness.ThingHarness {
	return harness.ThingHarness{
		Kind: base.KindName(ThisDevice.Name),
		Info: ThisDevice.Info,
	}
}

// MachinePart returns the interface-wide harness part for MachineV1 (apps/p4/plugins/environments/worker.ts:44-97).
// It provides Env() for held machines with live Work tick and the "machine" prompt section.
func MachinePart(envs func() map[base.KindName]MachineEnvironment) harness.InterfaceHarness {
	var givenMu sync.RWMutex
	given := make(map[env.ExecutionEnv]string)

	promptSection := &durable.PromptSection{
		Key: "machine",
		Render: func(_ context.Context, ctx durable.PromptInput) (*string, error) {
			if ctx.Env == nil {
				s := NoMachineText
				return &s, nil
			}
			givenMu.RLock()
			machineName, ok := given[ctx.Env]
			givenMu.RUnlock()
			if !ok {
				return nil, nil
			}
			s := fmt.Sprintf("Tools run on %s, in %s.", machineName, ctx.Env.Cwd())
			return &s, nil
		},
	}

	return harness.InterfaceHarness{
		Interface: MachineV1.Identity,
		Part: func(held []harness.HeldThing, _ harness.HarnessSession) harness.HarnessPart {
			if len(held) == 0 {
				return harness.HarnessPart{Prompt: []*durable.PromptSection{promptSection}}
			}
			return harness.HarnessPart{
				Prompt: []*durable.PromptSection{promptSection},
				Env: func(ctx context.Context, location harness.Location) (env.ExecutionEnv, error) {
					envMap := envs()
					var found *harness.HeldThing
					for i := range held {
						h := &held[i]
						if h.Thing == location.Machine && h.Granted["work"] {
							if _, ok := envMap[h.Kind]; ok {
								found = h
								break
							}
						}
					}
					if found == nil || found.Ref == nil {
						return nil, nil
					}
					st := found.Ref.State()
					if st == nil || st.Value().Kind != harness.RefStateLive || !found.Ref.Granted()["work"] {
						return nil, nil
					}
					me := envMap[found.Kind]
					execEnv, err := me.Env(ctx, found.Thing, location)
					if err != nil || execEnv == nil {
						return nil, err
					}
					givenMu.Lock()
					given[execEnv] = found.Ref.Name()
					givenMu.Unlock()
					return execEnv, nil
				},
			}
		},
	}
}

// WorkerFacet returns the p4.environments worker Chord facet serving MachineEnvs, registering ThisDevice,
// contributing ThisDeviceWorkerEnv, and contributing the MachineV1 interface harness part
// (apps/p4/plugins/environments/worker.ts:36).
func WorkerFacet(envs func() map[base.KindName]MachineEnvironment) host.Facet {
	return host.DefineFacet(func(h host.FacetHost, self host.FacetSelf) error {
		if err := h.Serve(
			base.EraseRegistry(MachineEnvsRegistry),
			registries.RegistryProvider[[]MachineEnvironment, map[base.KindName]MachineEnvironment]{
				Compose: ComposeMachineEnvs,
			}.Erase(),
			host.ServeOptions{},
		); err != nil {
			return err
		}
		if err := self.Contribute(base.EraseRegistry(MachineEnvsRegistry), []MachineEnvironment{ThisDeviceWorkerEnv()}); err != nil {
			return err
		}
		if err := self.Contribute(base.EraseRegistry(harness.ThingHarnessPartsRegistry), []harness.ThingHarness{ThisDeviceThingHarness()}); err != nil {
			return err
		}
		return self.Contribute(base.EraseRegistry(harness.InterfaceHarnessPartsRegistry), []harness.InterfaceHarness{MachinePart(envs)})
	})
}

func mustRegistry[C, V any](name string, version int) registries.Registry[C, V] {
	r, err := registries.DefineRegistry[C, V](name, registries.DefineRegistryOptions{Version: version})
	if err != nil {
		panic(fmt.Sprintf("p4 environments: define registry %q: %v", name, err))
	}
	return r
}
