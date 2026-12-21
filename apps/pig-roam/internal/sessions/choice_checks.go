package sessions

import (
	"context"
	"fmt"
	"slices"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

// MachineInterfaceName is the upstream MachineV1 interface name (`p4.environments.machine`).
const MachineInterfaceName = "p4.environments.machine"

// ThisDeviceKindName is the upstream ThisDevice kind name (`p4.environments.this-device`).
const ThisDeviceKindName = "p4.environments.this-device"

// MachineAnswer is a caller's answer on a machine in a workspace (nil when unavailable or not a machine).
type MachineAnswer struct {
	Ticks []string
}

// MachineTick returns the tick required by the machine rule for caller:
// "use" for people, "work" for agents, "" for server.
// Upstream: apps/p4/plugins/environments/contract.server.ts:52.
func MachineTick(caller things.Caller) string {
	switch caller.Kind {
	case "person":
		return "use"
	case "agent":
		return "work"
	default:
		return ""
	}
}

// MachineAvailable reports whether caller may use a machine given its answer.
// Upstream: apps/p4/plugins/environments/contract.server.ts:64.
func MachineAvailable(caller things.Caller, answer *MachineAnswer) bool {
	tick := MachineTick(caller)
	if tick == "" {
		return true
	}
	return answer != nil && slices.Contains(answer.Ticks, tick)
}

// CheckMachine refuses caller access to machine unless MachineAvailable holds.
// Upstream: apps/p4/plugins/environments/contract.server.ts:73.
func CheckMachine(machine MachineID, caller things.Caller, answer *MachineAnswer) error {
	if MachineAvailable(caller, answer) {
		return nil
	}
	key := "noUse"
	if answer == nil {
		key = "notHere"
	} else if caller.Kind == "agent" {
		key = "noWork"
	}
	return forbiddenErr(fmt.Sprintf("environments: machine %s is not available to the caller here (%s)", machine, key))
}

// MachineAnswerOf looks up caller's answer on machine in workspace via World.Answers.
// Returns nil when the caller has no answer or the thing does not implement MachineV1.
func MachineAnswerOf(world *things.World, workspace WorkspaceID, machine MachineID, caller things.Caller) *MachineAnswer {
	if world == nil || machine == "" {
		return nil
	}
	answers := world.Answers(string(workspace), caller)
	ans := answers[string(machine)]
	if ans == nil || ans.Implements != MachineInterfaceName {
		return nil
	}
	return &MachineAnswer{Ticks: ans.Ticks}
}

// ModelOfferChecker reports whether session (or workspace for new sessions) is currently offered model.
type ModelOfferChecker func(ctx context.Context, workspaceOrSession WorkspaceID, model ModelChoice) (bool, error)

// CheckModel refuses model unless the session's model providers offer it.
// Upstream: apps/p4/plugins/sessions/choice-checks.ts:25-40.
func CheckModel(ctx context.Context, checker ModelOfferChecker, session SessionID, model ModelChoice) error {
	if checker == nil {
		return forbiddenErr(
			fmt.Sprintf("sessions: model %s of %s is not offered to session %s", model.Model, model.Provider, session),
			Msg("modelNotOffered"),
		)
	}
	offered, err := checker(ctx, WorkspaceID(session), model)
	if err != nil {
		return err
	}
	if !offered {
		return forbiddenErr(
			fmt.Sprintf("sessions: model %s of %s is not offered to session %s", model.Model, model.Provider, session),
			Msg("modelNotOffered"),
		)
	}
	return nil
}

// CheckMove refuses moving session's conversation to location unless the machine rule
// allows location.Machine to both caller (Use for person, Work for agent) and the
// session's agents (Work).
//
// Upstream: apps/p4/plugins/sessions/choice-checks.ts:47-57.
func CheckMove(world *things.World, session SessionID, location Location, caller things.Caller) error {
	if err := CheckMachine(location.Machine, caller, MachineAnswerOf(world, WorkspaceID(session), location.Machine, caller)); err != nil {
		return err
	}
	agents := things.AgentCaller(string(session))
	return CheckMachine(location.Machine, agents, MachineAnswerOf(world, WorkspaceID(session), location.Machine, agents))
}

// Requirement describes a pre-commit check emitted by SessionWorkspace's making hook.
// Upstream: apps/p4/plugins/things/requires.ts.
type Requirement struct {
	Kind      string        // "answer" | "model"
	Workspace WorkspaceID   // workspace to check in
	Thing     ThingID       // for "answer"
	Caller    things.Caller // for "answer"
	Tick      string        // for "answer"
	Model     *ModelChoice  // for "model"
}

// StartAsked is the input to ResolveStartLocation (upstream start-location.ts:32).
type StartAsked struct {
	Parent     WorkspaceID
	HasAsked   bool
	Asked      *Location
	Preset     *Location
	Caller     things.Caller
	ThisDevice MachineID // resolved singleton ThisDevice thing ID ("" if none)
}

// Started is the result of ResolveStartLocation (upstream start-location.ts:40).
type Started struct {
	Location StartLocation
	Requires []Requirement
}

// ResolveStartLocation implements R41 start location resolution:
//  1. Explicit non-null location: server takes as-is; non-server must pass CheckMachine.
//  2. Omitted location with non-null preset: use preset if machine exists & MachineAvailable.
//  3. Otherwise: ownFolder on ThisDevice if ThisDevice exists & MachineAvailable.
//  4. Otherwise: nowhere.
//
// Upstream: apps/p4/plugins/sessions/start-location.ts:43-80.
func ResolveStartLocation(world *things.World, req StartAsked) (Started, error) {
	answerOn := func(machine MachineID) *MachineAnswer {
		return MachineAnswerOf(world, req.Parent, machine, req.Caller)
	}
	reqsOn := func(machine MachineID) []Requirement {
		tick := MachineTick(req.Caller)
		if tick == "" {
			return nil
		}
		return []Requirement{{
			Kind:      "answer",
			Workspace: req.Parent,
			Thing:     ThingID(machine),
			Caller:    req.Caller,
			Tick:      tick,
		}}
	}

	if req.HasAsked && req.Asked != nil {
		if req.Caller.Kind != "server" {
			if err := CheckMachine(req.Asked.Machine, req.Caller, answerOn(req.Asked.Machine)); err != nil {
				return Started{}, err
			}
		}
		loc := *req.Asked
		return Started{
			Location: StartLocation{Kind: "at", Location: &loc},
			Requires: reqsOn(req.Asked.Machine),
		}, nil
	}

	if !req.HasAsked && req.Preset != nil {
		ans := answerOn(req.Preset.Machine)
		if ans != nil && MachineAvailable(req.Caller, ans) {
			loc := *req.Preset
			return Started{
				Location: StartLocation{Kind: "at", Location: &loc},
				Requires: reqsOn(req.Preset.Machine),
			}, nil
		}
	}

	device := req.ThisDevice
	if device == "" && world != nil {
		device = findThisDevice(world)
	}
	if device != "" {
		ans := answerOn(device)
		if ans != nil && MachineAvailable(req.Caller, ans) {
			return Started{
				Location: StartLocation{Kind: "ownFolder", Machine: device},
				Requires: reqsOn(device),
			}, nil
		}
	}

	return Started{Location: StartLocation{Kind: "nowhere"}}, nil
}

func findThisDevice(world *things.World) MachineID {
	rows, err := world.ThingsList(things.ServerCaller(), world.Pi(), ThisDeviceKindName, "here")
	if err != nil || len(rows) == 0 {
		return ""
	}
	return MachineID(rows[0].Thing)
}
