package roamharness

import (
	"context"
	"fmt"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/durable"
)

// RemovedResult is the structured output of the agents' `remove` tool.
type RemovedResult struct {
	Removed bool `json:"removed"`
}

// RemoveTool builds the agents' `remove` tool behind code mode for session
// (apps/p4/plugins/harness/remove-tool.ts:34).
func RemoveTool(session base.WorkspaceId, scope ChordScope) HarnessTool {
	return DefineTool(HarnessTool{
		Direct: false,
		ToolRegistration: &durable.ToolRegistration{
			ToolSchema: ai.ToolSchema{
				Name: RemoveToolName,
				Description: "Deletes, for good (nothing comes back; archiving stays a person's choice): a thing living at a place " +
					"(`thing`, a row with `from: \"here\"` of " +
					fmt.Sprintf("%s; `workspace` is where it lives, this session by default), or a ", AgentTool(WorkspaceKindName, "things")) +
					fmt.Sprintf("workspace with everything in it (`workspace` alone, a row of %s). ", AgentTool(WorkspaceKindName, "workspaces")) +
					"Your role decides: removing needs Move where the thing lives, or in the workspace's parent. Never this " +
					"session or a place above it. Answers `{ removed: true }`.",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"thing": map[string]any{
							"type":        "string",
							"minLength":   1,
							"description": "The thing's id to remove.",
						},
						"workspace": map[string]any{
							"type":        "string",
							"minLength":   1,
							"description": "The workspace's id.",
						},
					},
					"additionalProperties": false,
				},
			},
			StructuredOutputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"removed": map[string]any{"const": true},
				},
				"required":             []string{"removed"},
				"additionalProperties": false,
			},
			Execute: func(ctx context.Context, args any, api durable.ToolExecutionApi) (durable.ToolExecutionResult, error) {
				if scope == nil {
					return durable.ToolExecutionResult{}, fmt.Errorf("roamharness: remove tool scope unavailable")
				}
				argMap, _ := args.(map[string]any)
				thingStr, _ := argMap["thing"].(string)
				wsStr, _ := argMap["workspace"].(string)
				thing := base.ThingId(thingStr)
				workspace := base.WorkspaceId(wsStr)

				detailsVal, err := scope.Run(ctx, func(runCtx context.Context, call CallCtx) (any, error) {
					if thing == "" {
						if workspace == "" {
							return nil, data.Invalid(data.ReasonArgs, "give `thing` (with `workspace` where it lives, this session by default) or `workspace`")
						}
						return removeWorkspace(runCtx, workspace, session, call)
					}
					at := workspace
					if at == "" {
						at = session
					}
					return removeThing(runCtx, thing, at, call)
				})
				if err != nil {
					return durable.ToolExecutionResult{}, err
				}
				details, _ := detailsVal.(RemovedDetails)
				if err := api.Details(ctx, details); err != nil {
					return durable.ToolExecutionResult{}, err
				}
				res := Answered(RemovedResult{Removed: true})
				res.Details = details
				return res, nil
			},
		},
	})
}

func removeThing(ctx context.Context, thing base.ThingId, at base.WorkspaceId, call CallCtx) (RemovedDetails, error) {
	rawPlace, err := UnlessNotGiven(call.Get(ctx, WorkspaceKindName, map[string]any{
		"workspace": string(at),
	}))
	if err != nil {
		return RemovedDetails{}, err
	}
	place, _ := rawPlace.(WorkspaceRef)
	if place == nil || !place.HasMakes() {
		return RemovedDetails{}, NoPlace(at)
	}
	answer, err := located(ctx, at, thing, call)
	if err != nil {
		return RemovedDetails{}, err
	}
	if answer == nil || answer.Kind != "ready" || answer.Placement != "here" || !answer.Row.LetIn {
		return RemovedDetails{}, unreachableLiving(thing, at)
	}
	if !place.Granted()["move"] {
		return RemovedDetails{}, mayNotRemove(string(thing))
	}
	if err := place.RemoveThing(ctx, thing); err != nil {
		return RemovedDetails{}, err
	}
	return RemovedDetails{Name: answer.Row.Name, Removed: "thing"}, nil
}

func removeWorkspace(ctx context.Context, workspace, session base.WorkspaceId, call CallCtx) (RemovedDetails, error) {
	own, err := located(ctx, session, "", call)
	if err != nil {
		return RemovedDetails{}, err
	}
	if own != nil && own.Kind == "ready" {
		for _, step := range own.Path {
			if step.Workspace == workspace {
				return RemovedDetails{}, data.Forbidden("you can't remove your own session or a place above it")
			}
		}
	}
	answer, err := located(ctx, workspace, "", call)
	if err != nil {
		return RemovedDetails{}, err
	}
	if answer == nil || answer.Kind != "ready" || answer.Placement != "workspace" || !answer.Row.Present {
		return RemovedDetails{}, NoPlace(workspace)
	}
	var holder WorkspaceRef
	if len(answer.Path) >= 2 {
		parent := answer.Path[len(answer.Path)-2]
		rawHolder, err := UnlessNotGiven(call.Get(ctx, WorkspaceKindName, map[string]any{
			"workspace": string(parent.Workspace),
		}))
		if err != nil {
			return RemovedDetails{}, err
		}
		holder, _ = rawHolder.(WorkspaceRef)
	}
	if holder == nil || !holder.Granted()["move"] {
		return RemovedDetails{}, mayNotRemove(string(workspace))
	}
	if err := holder.RemoveWorkspace(ctx, workspace); err != nil {
		return RemovedDetails{}, err
	}
	return RemovedDetails{Name: answer.Row.Name, Removed: "workspace"}, nil
}

func located(ctx context.Context, at base.WorkspaceId, thing base.ThingId, call CallCtx) (*LocateAnswer, error) {
	params := map[string]any{"workspace": string(at)}
	if thing != "" {
		params["thing"] = string(thing)
	}
	raw, err := UnlessNotGiven(call.Get(ctx, ContractLocate, params))
	if err != nil || raw == nil {
		return nil, err
	}
	locRef, ok := raw.(LocateRef)
	if !ok {
		return nil, fmt.Errorf("roamharness: unexpected Locate ref %T", raw)
	}
	ans := locRef.Located()
	return &ans, nil
}

func unreachableLiving(thing base.ThingId, at base.WorkspaceId) error {
	return data.Forbidden(
		fmt.Sprintf(
			"%s is no thing living in %s that you can reach (%s lists what lives there: a row with `from: \"here\"`)",
			thing,
			at,
			AgentTool(WorkspaceKindName, "things"),
		),
		delta.JsonObjectOf("message", thingsMessage("notReachable")),
	)
}

func mayNotRemove(target string) error {
	return data.Forbidden(fmt.Sprintf("you may not remove %s: your role where it lives gives no Move (ask a person)", target))
}
