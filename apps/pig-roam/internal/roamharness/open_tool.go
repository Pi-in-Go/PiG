package roamharness

import (
	"context"
	"fmt"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/durable"
	durableharness "github.com/Pi-in-Go/PiG/durable/harness"
)

// OpenResult is the structured output of the agents' `open` tool.
type OpenResult struct {
	Opened bool   `json:"opened"`
	For    string `json:"for"`
}

// OpenTool builds the agents' `open` tool behind code mode for session
// (apps/p4/plugins/harness/open-tool.ts:37).
func OpenTool(session base.WorkspaceId, scope ChordScope) HarnessTool {
	return DefineTool(HarnessTool{
		Direct: false,
		ToolRegistration: &durable.ToolRegistration{
			Replay: durable.ReplaySafe,
			ToolSchema: ai.ToolSchema{
				Name: OpenToolName,
				Description: "Shows a thing to the person whose message started this turn: it opens beside the conversation on their " +
					"screen (without taking their focus), and the transcript shows a card with Open for everyone. `thing` is a " +
					fmt.Sprintf("row's `thing` from %s. Answers `{ opened: true, for }`, `for` ", AgentTool(WorkspaceKindName, "things")) +
					"the person's name; refused when you can't reach the thing, or when no person started this turn.",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"thing": map[string]any{
							"type":        "string",
							"minLength":   1,
							"description": "The thing's id.",
						},
					},
					"required":             []string{"thing"},
					"additionalProperties": false,
				},
			},
			StructuredOutputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"opened": map[string]any{"const": true},
					"for":    map[string]any{"type": "string"},
				},
				"required":             []string{"opened", "for"},
				"additionalProperties": false,
			},
			Execute: func(ctx context.Context, args any, api durable.ToolExecutionApi) (durable.ToolExecutionResult, error) {
				if scope == nil {
					return durable.ToolExecutionResult{}, fmt.Errorf("roamharness: open tool scope unavailable")
				}
				argMap, _ := args.(map[string]any)
				thingStr, _ := argMap["thing"].(string)
				thing := base.ThingId(thingStr)

				to, err := askerOf(ctx, api)
				if err != nil {
					return durable.ToolExecutionResult{}, err
				}
				wsVal, err := scope.Run(ctx, func(runCtx context.Context, call CallCtx) (any, error) {
					return openPlaceOf(runCtx, thing, session, call)
				})
				if err != nil {
					return durable.ToolExecutionResult{}, err
				}
				ws, _ := wsVal.(base.WorkspaceId)
				details := OpenDetails{
					Thing:     thing,
					Workspace: ws,
					To:        to,
				}
				if err := api.Details(ctx, details); err != nil {
					return durable.ToolExecutionResult{}, err
				}
				res := Answered(OpenResult{Opened: true, For: to.Name})
				res.Details = details
				return res, nil
			},
		},
	})
}

func askerOf(ctx context.Context, api durable.ToolExecutionApi) (OpenRecipient, error) {
	liveState, err := durable.Snapshot(ctx, api, durableharness.LiveDoc, api.ConversationId())
	if err != nil {
		return OpenRecipient{}, err
	}
	var first *durable.EntryId
	if liveState.Run != nil {
		first = liveState.Run.First
	}
	var entry *durable.EntryRecord
	if first != nil {
		entryVal, err := api.Commit(ctx, func(tx durable.Tx) (any, error) {
			return tx.Entry(*first)
		})
		if err != nil {
			return OpenRecipient{}, err
		}
		entry, _ = entryVal.(*durable.EntryRecord)
	}
	if entry != nil {
		if author, ok := InputAuthorOf(entry.Kind, entry.Data); ok && author.Kind == InputAuthorPerson {
			return OpenRecipient{Person: author.Person, Name: author.Name}, nil
		}
	}
	return OpenRecipient{}, data.Forbidden("nobody to show it to: this turn was not started by a person's message")
}

func openPlaceOf(ctx context.Context, thing base.ThingId, session base.WorkspaceId, call CallCtx) (base.WorkspaceId, error) {
	here, err := letInFrom(ctx, session, thing, call)
	if err != nil {
		return "", err
	}
	if here != "" {
		return here, nil
	}
	placeRaw, err := UnlessNotGiven(call.Get(ctx, ContractThingPlace, map[string]any{
		"thing": string(thing),
	}))
	if err != nil {
		return "", err
	}
	if placeRaw != nil {
		placeRef, ok := placeRaw.(ThingPlaceRef)
		if !ok {
			return "", fmt.Errorf("roamharness: unexpected ThingPlace ref %T", placeRaw)
		}
		at, err := letInFrom(ctx, placeRef.Workspace(), thing, call)
		if err != nil {
			return "", err
		}
		if at != "" {
			return at, nil
		}
	}
	return "", data.Forbidden(
		fmt.Sprintf(
			"%s is no thing you can reach: it is gone, or you have no role where it is (%s lists what you can reach here and above).",
			thing,
			AgentTool(WorkspaceKindName, "things"),
		),
		delta.JsonObjectOf("message", thingsMessage("notReachable")),
	)
}

func letInFrom(ctx context.Context, workspace base.WorkspaceId, thing base.ThingId, call CallCtx) (base.WorkspaceId, error) {
	raw, err := UnlessNotGiven(call.Get(ctx, ContractLocate, map[string]any{
		"workspace": string(workspace),
		"thing":     string(thing),
	}))
	if err != nil || raw == nil {
		return "", err
	}
	locRef, ok := raw.(LocateRef)
	if !ok {
		return "", fmt.Errorf("roamharness: unexpected Locate ref %T", raw)
	}
	ans := locRef.Located()
	if ans.Kind != "ready" {
		return "", nil
	}
	if ans.Placement != "here" && ans.Placement != "above" && ans.Placement != "hidden" {
		return "", nil
	}
	if !ans.Row.LetIn {
		return "", nil
	}
	if ans.Row.From != nil && *ans.Row.From != "" {
		return *ans.Row.From, nil
	}
	return workspace, nil
}
