package roamthings

import (
	"context"
	"fmt"
	"slices"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

// A workspace kind's make requirements checked before/at commit.
// Upstream: apps/p4/src/things/requires.ts.

// RequirementKind distinguishes commit-time answer checks from pre-commit server checks.
type RequirementKind string

const (
	RequirementKindAnswer RequirementKind = "answer"
	RequirementKindCheck  RequirementKind = "check"
)

// Requirement describes a condition that must still hold when a workspace make commits.
type Requirement struct {
	Kind      RequirementKind
	Workspace string
	Thing     string
	Caller    *things.Caller // nil when Agents == true
	Agents    bool           // true represents upstream caller === "agents" (new session's own agents)
	Tick      string         // optional tick required in the answer
	Check     func(ctx context.Context) error
}

// AnswerRequirement constructs an answer Requirement for a specific caller.
func AnswerRequirement(workspace, thing string, caller things.Caller, tick string) Requirement {
	c := caller
	return Requirement{
		Kind:      RequirementKindAnswer,
		Workspace: workspace,
		Thing:     thing,
		Caller:    &c,
		Tick:      tick,
	}
}

// NewAgentsAnswerRequirement constructs an answer Requirement for a new session's own agents.
func NewAgentsAnswerRequirement(workspace, thing, tick string) Requirement {
	return Requirement{
		Kind:      RequirementKindAnswer,
		Workspace: workspace,
		Thing:     thing,
		Agents:    true,
		Tick:      tick,
	}
}

// CheckRequirement constructs a pre-commit server check Requirement.
func CheckRequirement(check func(ctx context.Context) error) Requirement {
	return Requirement{
		Kind:  RequirementKindCheck,
		Check: check,
	}
}

// RequirementAsks is the commit-step query interface used by CheckRequirements.
type RequirementAsks interface {
	AnswerTicks(workspace, thing string, caller things.Caller) []string
	NewAgentsTicks(workspace, thing string) []string
}

// AsServer runs fn as the server principal bounded by ctx.
type AsServer func(ctx context.Context, fn func(ctx context.Context) error) error

// CheckRequirements validates all answer requirements in requires against asks,
// returning a forbidden error with requirementLost on the first failure.
func CheckRequirements(asks RequirementAsks, requires []Requirement) error {
	for _, req := range requires {
		if req.Kind != RequirementKindAnswer {
			continue
		}
		if !requirementAnswered(asks, req) {
			return requirementLostError(req)
		}
	}
	return nil
}

// RunChecks executes all check requirements in order via asServer (or directly if nil).
func RunChecks(ctx context.Context, requires []Requirement, asServer AsServer) error {
	for _, req := range requires {
		if req.Kind != RequirementKindCheck || req.Check == nil {
			continue
		}
		var err error
		if asServer != nil {
			err = asServer(ctx, req.Check)
		} else {
			err = req.Check(ctx)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func requirementAnswered(asks RequirementAsks, req Requirement) bool {
	var ticks []string
	if req.Agents {
		ticks = asks.NewAgentsTicks(req.Workspace, req.Thing)
	} else if req.Caller != nil {
		ticks = asks.AnswerTicks(req.Workspace, req.Thing, *req.Caller)
	}
	if len(ticks) == 0 {
		return false
	}
	return req.Tick == "" || slices.Contains(ticks, req.Tick)
}

func requirementLostError(req Requirement) error {
	what := "an answer"
	if req.Tick != "" {
		what = fmt.Sprintf("%q", req.Tick)
	}
	return newForbidden(
		fmt.Sprintf("things: requirement lost: %s on %s in %s", what, req.Thing, req.Workspace),
		things.Message(things.MessageKey("requirementLost")),
	)
}
