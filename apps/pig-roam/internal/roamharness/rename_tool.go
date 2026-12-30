package roamharness

import (
	"context"
	"fmt"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/durable"
)

// NameMax is the maximum character length of a thing or workspace name.
const NameMax = 200

// RenameResult is the structured output of the agents' `rename` tool.
type RenameResult struct {
	Name string `json:"name"`
}

// RenameTool builds the agents' `rename` tool behind code mode for session
// (apps/p4/plugins/harness/rename-tool.ts:35).
func RenameTool(session base.WorkspaceId, scope ChordScope) HarnessTool {
	return DefineTool(HarnessTool{
		Direct: false,
		ToolRegistration: &durable.ToolRegistration{
			Replay: durable.ReplaySafe,
			ToolSchema: ai.ToolSchema{
				Name: RenameToolName,
				Description: "Renames the session you are in (no `workspace`, no `thing`), a place (`workspace`), or a thing living at a " +
					"place (`thing`; `workspace` defaults to this session), as you: your role there decides. Answers `{ name }`, " +
					"the name stored. Renaming this session updates your prompt's `where` line (on some models the next request " +
					"then reads the whole conversation again): name the session once, when its topic is clear.",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"name": map[string]any{
							"type":        "string",
							"minLength":   1,
							"maxLength":   NameMax,
							"description": "The new name.",
						},
						"workspace": map[string]any{
							"type":        "string",
							"minLength":   1,
							"description": "The workspace's id.",
						},
						"thing": map[string]any{
							"type":        "string",
							"minLength":   1,
							"description": "The thing's id.",
						},
					},
					"required":             []string{"name"},
					"additionalProperties": false,
				},
			},
			StructuredOutputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name": map[string]any{"type": "string"},
				},
				"required":             []string{"name"},
				"additionalProperties": false,
			},
			Execute: func(ctx context.Context, args any, _ durable.ToolExecutionApi) (durable.ToolExecutionResult, error) {
				if scope == nil {
					return durable.ToolExecutionResult{}, fmt.Errorf("roamharness: rename tool scope unavailable")
				}
				argMap, _ := args.(map[string]any)
				name, _ := argMap["name"].(string)
				wsStr, _ := argMap["workspace"].(string)
				thingStr, _ := argMap["thing"].(string)
				at := base.WorkspaceId(wsStr)
				if at == "" {
					at = session
				}
				thing := base.ThingId(thingStr)

				if _, err := scope.Run(ctx, func(runCtx context.Context, call CallCtx) (any, error) {
					return nil, renamedTarget(runCtx, name, at, thing, call)
				}); err != nil {
					return durable.ToolExecutionResult{}, err
				}
				return Answered(RenameResult{Name: name}), nil
			},
		},
	})
}

func renamedTarget(ctx context.Context, name string, at base.WorkspaceId, thing base.ThingId, call CallCtx) error {
	rawPlace, err := UnlessNotGiven(call.Get(ctx, WorkspaceKindName, map[string]any{
		"workspace": string(at),
	}))
	if err != nil {
		return err
	}
	place, _ := rawPlace.(WorkspaceRef)
	if place == nil || !place.HasMakes() {
		return NoPlace(at)
	}
	if !place.Granted()["rename"] {
		return data.Forbidden(fmt.Sprintf("you may not rename at %s: your role there gives no Rename (ask a person for a role there)", at))
	}
	if thing == "" {
		return place.SetName(ctx, name)
	}
	if err := livingThere(ctx, at, thing, call); err != nil {
		return err
	}
	return place.RenameThing(ctx, thing, name)
}

func livingThere(ctx context.Context, at base.WorkspaceId, thing base.ThingId, call CallCtx) error {
	ans, err := located(ctx, at, thing, call)
	if err != nil {
		return err
	}
	if ans != nil && ans.Kind == "ready" && ans.Placement == "here" && ans.Row.LetIn {
		return nil
	}
	return unreachableLiving(thing, at)
}
