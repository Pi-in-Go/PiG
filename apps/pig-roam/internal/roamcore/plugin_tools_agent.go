// This file ports upstream apps/p4/plugins/tools/agent-tools.ts: the coding
// tools kind's three agent tools (`make`, `read`, `switch`). `make` reads
// everything that can fail (nearest in-effect coding tools, session path via
// Locate) before writing, commits with Name="Coding tools", and maps the
// harness's GivenAnswer into Applies (`in-effect`, `overridden`, `not-yet`,
// `elsewhere`).
package roamcore

import (
	"context"
	"fmt"
	"slices"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
)

// CodingToolsApplies describes where a made coding tools thing applies for the
// agent that made it (upstream Applies).
type CodingToolsApplies string

const (
	AppliesInEffect   CodingToolsApplies = "in-effect"
	AppliesOverridden CodingToolsApplies = "overridden"
	AppliesNotYet     CodingToolsApplies = "not-yet"
	AppliesElsewhere  CodingToolsApplies = "elsewhere"
)

// GivenAnswer is the harness's answer for whether a newly made thing was given
// to the session's agents (upstream GivenAnswer).
type GivenAnswer string

const (
	GivenLast     GivenAnswer = "last"
	GivenNotLast  GivenAnswer = "not-last"
	GivenNotGiven GivenAnswer = "not-given"
)

// MapGivenToApplies maps a harness GivenAnswer to CodingToolsApplies
// (upstream APPLIES, apps/p4/plugins/tools/agent-tools.ts:45-49).
func MapGivenToApplies(answer GivenAnswer) CodingToolsApplies {
	switch answer {
	case GivenLast:
		return AppliesInEffect
	case GivenNotLast:
		return AppliesOverridden
	default:
		return AppliesNotYet
	}
}

// Tool description constants matching upstream agent-tools.ts.
const (
	CodingToolsAgentDescription = "Coding tools: which of read, write, edit and bash the agents at and below their place get."
	WorkspaceThingsToolName     = "pi__things__workspace__things"
	WorkspaceWorkspacesToolName = "pi__things__workspace__workspaces"
	CodingToolsFrom             = "`codingTools` from " + WorkspaceThingsToolName + " or a make's answer"
	WorkspaceFrom               = "`workspace` from " + WorkspaceWorkspacesToolName
	MakerNote                   = "You become its maker, with Admin on it."
)

// LocatedPathResult mirrors Locate's located value (`kind: "ready"` with path,
// or `"denied"`).
type LocatedPathResult struct {
	Kind string             // "ready" | "denied"
	Path []base.WorkspaceId // ancestor chain ending at the located workspace
}

// CodingToolsSessionObjects abstracts the session host operations used by the
// coding tools agent tools (upstream SessionObjects + chord helpers).
type CodingToolsSessionObjects interface {
	// SessionWorkspace returns this session's own workspace id (`here.info.value.workspace`).
	SessionWorkspace() base.WorkspaceId
	// InEffectDisabled returns the disabled tools of the nearest coding tools in
	// effect at workspace (if readable), or an empty slice if none / unreadable.
	InEffectDisabled(ctx context.Context, workspace base.WorkspaceId) ([]CodingToolName, error)
	// LocateSession locates session's workspace path (`Locate`).
	LocateSession(ctx context.Context, session base.WorkspaceId) (LocatedPathResult, error)
	// MakeCodingTools creates a coding tools thing in workspace as the session's
	// agents (`makeAsAgents`).
	MakeCodingTools(ctx context.Context, workspace base.WorkspaceId, name string, disabled []CodingToolName) (base.ThingId, error)
	// Given waits on ctx for the harness to observe thingID for CodingToolsKindName.
	Given(ctx context.Context, kind string, thingID base.ThingId) GivenAnswer
	// ReadDisabled reads the disabled list of thingID (requires "read" tick).
	ReadDisabled(ctx context.Context, thingID base.ThingId) ([]CodingToolName, error)
	// SwitchTool flips tool to on/off on thingID atomically (requires "edit" tick).
	SwitchTool(ctx context.Context, thingID base.ThingId, tool CodingToolName, on bool) ([]CodingToolName, error)
}

// MakeCodingToolsParams are the inputs to the `make` agent tool.
type MakeCodingToolsParams struct {
	Workspace *base.WorkspaceId
	Disabled  *[]CodingToolName
}

// MakeCodingToolsResult is the structured output of the `make` agent tool.
type MakeCodingToolsResult struct {
	CodingTools base.ThingId       `json:"codingTools"`
	Applies     CodingToolsApplies `json:"applies"`
}

// ReadCodingToolsParams are the inputs to the `read` agent tool.
type ReadCodingToolsParams struct {
	CodingTools base.ThingId
}

// SwitchCodingToolParams are the inputs to the `switch` agent tool.
type SwitchCodingToolParams struct {
	CodingTools base.ThingId
	Tool        CodingToolName
	On          bool
}

// CodingToolsDisabledResult is the structured output of `read` and `switch`.
type CodingToolsDisabledResult struct {
	Disabled []CodingToolName `json:"disabled"`
}

// AgentToolSpec describes one agent tool registered for the coding tools kind.
type AgentToolSpec struct {
	Name        string
	Description string
	Replay      string // "" or "safe"
	Execute     func(ctx context.Context, params any) (any, error)
}

// CodingToolsAgentTools builds the three coding tools agent tools (`make`,
// `read`, `switch`) bound to objects (upstream AGENT_TOOLS,
// apps/p4/plugins/tools/agent-tools.ts:55-134).
func CodingToolsAgentTools(objects CodingToolsSessionObjects) []AgentToolSpec {
	return []AgentToolSpec{
		codingToolsMakeTool(objects),
		codingToolsReadTool(objects),
		codingToolsSwitchTool(objects),
	}
}

// NoPlaceError formats the refusal when Locate returns a non-ready result
// (matching upstream harness noPlace).
func NoPlaceError(workspace base.WorkspaceId) error {
	return fmt.Errorf("%s is no place you have a role in (%s lists them)", workspace, WorkspaceWorkspacesToolName)
}

func codingToolsMakeTool(objects CodingToolsSessionObjects) AgentToolSpec {
	return AgentToolSpec{
		Name: "make",
		Description: fmt.Sprintf(
			"Makes coding tools in your session, or in a place (%s; one place holds one: if one lives "+
				"there, switch its tools instead), starting from those in effect there; `disabled` lists the tools switched "+
				"off. Answers `{ codingTools, applies }`: `in-effect` (your next request has them), `overridden` (a nearer "+
				"one applies to you), `not-yet` (they apply at a later request, or are hidden in your session) or "+
				"`elsewhere` (not on your session's path). %s",
			WorkspaceFrom,
			MakerNote,
		),
		Execute: func(ctx context.Context, raw any) (any, error) {
			params, ok := raw.(MakeCodingToolsParams)
			if !ok {
				if ptr, ok2 := raw.(*MakeCodingToolsParams); ok2 && ptr != nil {
					params = *ptr
				} else {
					return nil, fmt.Errorf("pi.tools.coding.make: invalid parameters")
				}
			}
			session := objects.SessionWorkspace()
			target := session
			if params.Workspace != nil && *params.Workspace != "" {
				target = *params.Workspace
			}

			// Read everything that can fail BEFORE writing.
			from, err := objects.InEffectDisabled(ctx, target)
			if err != nil {
				return nil, err
			}
			located, err := objects.LocateSession(ctx, session)
			if err != nil {
				return nil, err
			}
			if located.Kind != "ready" {
				return nil, NoPlaceError(session)
			}
			onPath := slices.Contains(located.Path, target)

			var inputDisabled []CodingToolName
			if params.Disabled != nil {
				for _, t := range *params.Disabled {
					if !IsValidCodingTool(t) {
						return nil, fmt.Errorf("pi.tools.coding.make: unknown coding tool %q", t)
					}
				}
				inputDisabled = slices.Clone(*params.Disabled)
			} else if from != nil {
				inputDisabled = slices.Clone(from)
			} else {
				inputDisabled = []CodingToolName{}
			}

			madeID, err := objects.MakeCodingTools(ctx, target, "Coding tools", inputDisabled)
			if err != nil {
				return nil, err
			}

			applies := AppliesElsewhere
			if onPath {
				applies = MapGivenToApplies(objects.Given(ctx, CodingToolsKindName, madeID))
			}
			return MakeCodingToolsResult{
				CodingTools: madeID,
				Applies:     applies,
			}, nil
		},
	}
}

func codingToolsReadTool(objects CodingToolsSessionObjects) AgentToolSpec {
	return AgentToolSpec{
		Name:        "read",
		Description: fmt.Sprintf("Reads which tools coding tools switch off (%s).", CodingToolsFrom),
		Replay:      "safe",
		Execute: func(ctx context.Context, raw any) (any, error) {
			params, ok := raw.(ReadCodingToolsParams)
			if !ok {
				if ptr, ok2 := raw.(*ReadCodingToolsParams); ok2 && ptr != nil {
					params = *ptr
				} else {
					return nil, fmt.Errorf("pi.tools.coding.read: invalid parameters")
				}
			}
			disabled, err := objects.ReadDisabled(ctx, params.CodingTools)
			if err != nil {
				return nil, err
			}
			if disabled == nil {
				disabled = []CodingToolName{}
			}
			return CodingToolsDisabledResult{Disabled: disabled}, nil
		},
	}
}

func codingToolsSwitchTool(objects CodingToolsSessionObjects) AgentToolSpec {
	return AgentToolSpec{
		Name: "switch",
		Description: fmt.Sprintf(
			"Switches `tool` on (`on: true`) or off in coding tools you may edit (%s); the other "+
				"tools stay as they are. Answers `{ disabled }`: the tools switched off now.",
			CodingToolsFrom,
		),
		Execute: func(ctx context.Context, raw any) (any, error) {
			params, ok := raw.(SwitchCodingToolParams)
			if !ok {
				if ptr, ok2 := raw.(*SwitchCodingToolParams); ok2 && ptr != nil {
					params = *ptr
				} else {
					return nil, fmt.Errorf("pi.tools.coding.switch: invalid parameters")
				}
			}
			if !IsValidCodingTool(params.Tool) {
				return nil, fmt.Errorf("pi.tools.coding.switch: unknown coding tool %q", params.Tool)
			}
			disabled, err := objects.SwitchTool(ctx, params.CodingTools, params.Tool, params.On)
			if err != nil {
				return nil, err
			}
			if disabled == nil {
				disabled = []CodingToolName{}
			}
			return CodingToolsDisabledResult{Disabled: disabled}, nil
		},
	}
}
