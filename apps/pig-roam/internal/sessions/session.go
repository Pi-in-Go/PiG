package sessions

import (
	"context"
	"fmt"
	"slices"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// SessionMakeInput is the optional input to making a `p4.sessions.session` workspace
// (upstream apps/p4/plugins/sessions/contract.ts:246).
type SessionMakeInput struct {
	HasShared    bool
	Shared       bool
	HasModel     bool
	Model        *ModelChoice
	HasLocation  bool
	Location     *Location
	HasOpensWith bool
	OpensWith    *ViewID
}

// SessionMakePlan is the output of PlanSessionMake (upstream session.ts:17-40).
type SessionMakePlan struct {
	Shared       bool
	ShowsPeople  *bool // false when Shared == false
	View         *ViewID
	Model        *ModelChoice
	Start        StartLocation
	Requires     []Requirement
	AgentWithout things.Without
}

// PlanSessionMake runs the `p4.sessions.session` making logic:
//   - resolves nearestDefaults(parent)
//   - merges omitted input fields with defaults (explicit null stays null)
//   - resolves startLocation via R41
//   - builds requires (machine tick + model offer if model != nil)
//   - when shared == false, sets ShowsPeople = false and omits everyone read/send on AgentKind
//
// Upstream: apps/p4/plugins/sessions/session.ts:17-40.
func PlanSessionMake(
	ctx context.Context,
	world *things.World,
	defaultsRef *host.Reference,
	parent WorkspaceID,
	caller things.Caller,
	input SessionMakeInput,
	thisDevice MachineID,
) (*SessionMakePlan, error) {
	defaults, err := NearestDefaults(ctx, world, defaultsRef, parent)
	if err != nil {
		return nil, err
	}

	shared := defaults.Shared
	if input.HasShared {
		shared = input.Shared
	}
	opensWith := defaults.OpensWith
	if input.HasOpensWith {
		opensWith = input.OpensWith
	}
	model := defaults.Model
	if input.HasModel {
		model = input.Model
	}

	start, err := ResolveStartLocation(world, StartAsked{
		Parent:     parent,
		HasAsked:   input.HasLocation,
		Asked:      input.Location,
		Preset:     defaults.Location,
		Caller:     caller,
		ThisDevice: thisDevice,
	})
	if err != nil {
		return nil, err
	}

	reqs := slices.Clone(start.Requires)
	if model != nil {
		m := *model
		reqs = append(reqs, Requirement{
			Kind:      "model",
			Workspace: parent,
			Model:     &m,
		})
	}

	plan := &SessionMakePlan{
		Shared:   shared,
		View:     opensWith,
		Model:    model,
		Start:    start.Location,
		Requires: reqs,
	}
	if !shared {
		f := false
		plan.ShowsPeople = &f
		plan.AgentWithout = things.Without{
			Everyone: []string{"read", "send"},
		}
	}
	return plan, nil
}

// CheckRequirements validates all requirements emitted by PlanSessionMake before commit.
func CheckRequirements(ctx context.Context, world *things.World, modelChecker ModelOfferChecker, reqs []Requirement) error {
	for _, r := range reqs {
		switch r.Kind {
		case "answer":
			if world == nil {
				return forbiddenErr(fmt.Sprintf("sessions: missing world for requirement on %s", r.Thing))
			}
			answers := world.Answers(string(r.Workspace), r.Caller)
			ans := answers[string(r.Thing)]
			if ans == nil || !slices.Contains(ans.Ticks, r.Tick) {
				return forbiddenErr(fmt.Sprintf("sessions: requirement %s on %s in %s no longer holds", r.Tick, r.Thing, r.Workspace))
			}
		case "model":
			if r.Model == nil {
				continue
			}
			if modelChecker == nil {
				return forbiddenErr(
					fmt.Sprintf("sessions: model %s of %s is not offered in %s", r.Model.Model, r.Model.Provider, r.Workspace),
					Msg("modelNotOffered"),
				)
			}
			offered, err := modelChecker(ctx, r.Workspace, *r.Model)
			if err != nil {
				return err
			}
			if !offered {
				return forbiddenErr(
					fmt.Sprintf("sessions: model %s of %s is not offered in %s", r.Model.Model, r.Model.Provider, r.Workspace),
					Msg("modelNotOffered"),
				)
			}
		}
	}
	return nil
}

// CreateSession executes the complete session creation flow against World + AgentStore + DefaultsStore:
//  1. Plans the session make (merges defaults, resolves R41 startLocation, computes requires & privacy).
//  2. Validates pre-commit requirements (machine ticks + model offer).
//  3. Creates the `p4.sessions.session` workspace in World.
//  4. Applies privacy (`SetShowsPeople(false)`) and opening view (`SetWorkspaceView`) if requested.
//  5. Creates the fixed `p4.sessions.agent` thing in the new session workspace, which triggers
//     AgentKind's making hook (AgentStore.insert + 0700 work folder creation).
//
// Returns the new (sessionID, agentThingID).
func CreateSession(
	ctx context.Context,
	world *things.World,
	agentStoreRef *host.Reference,
	defaultsStoreRef *host.Reference,
	modelChecker ModelOfferChecker,
	parent WorkspaceID,
	name string,
	caller things.Caller,
	input SessionMakeInput,
	thisDevice MachineID,
) (SessionID, AgentThingID, error) {
	if world == nil {
		return "", "", invalidArgs("sessions: world is required")
	}
	plan, err := PlanSessionMake(ctx, world, defaultsStoreRef, parent, caller, input, thisDevice)
	if err != nil {
		return "", "", err
	}
	if err := CheckRequirements(ctx, world, modelChecker, plan.Requires); err != nil {
		return "", "", err
	}
	wsID, err := world.MakeWorkspace(caller, string(parent), SessionWorkspace.Name, name, nil, things.Without{})
	if err != nil {
		return "", "", err
	}
	if plan.ShowsPeople != nil && !*plan.ShowsPeople {
		if err := world.SetShowsPeople(things.ServerCaller(), wsID, false); err != nil {
			return "", "", err
		}
	}
	if plan.View != nil && *plan.View != "" {
		if err := world.SetWorkspaceView(things.ServerCaller(), string(parent), wsID, string(*plan.View)); err != nil {
			return "", "", err
		}
	}
	agentInput := delta.JsonObjectOf(
		"model", modelChoiceToJSON(plan.Model),
		"location", plan.Start.toJSON(),
	)
	agentID, err := world.MakeThing(things.ServerCaller(), wsID, AgentKind.Name, "Agent", agentInput, plan.AgentWithout, true)
	if err != nil {
		return "", "", err
	}
	// If AgentKind's making hook wasn't registered on World, insert directly so store stays in sync.
	if agentStoreRef != nil {
		q, qerr := refQuery(agentStoreRef, "agents", "one")
		if qerr == nil {
			page, perr := q.Page(delta.JsonObjectOf("agentThing", agentID), 1, ctx, contracts.QueryPageOptions{})
			if perr == nil && len(page.Items) == 0 {
				if _, ierr := agentStoreRef.Call("insert", delta.JsonObjectOf(
					"agentThing", agentID,
					"session", wsID,
					"model", modelChoiceToJSON(plan.Model),
					"location", plan.Start.toJSON(),
				), ctx); ierr != nil {
					return "", "", ierr
				}
			}
		}
	}
	return SessionID(wsID), agentID, nil
}
