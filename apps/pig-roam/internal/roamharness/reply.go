package roamharness

import (
	"context"
	"strings"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/durable"
	durableharness "github.com/Pi-in-Go/PiG/durable/harness"
)

// ReplyTool is every one-shot subagent's reply tool name (apps/p4/plugins/harness/reply.ts:24).
const ReplyTool = "reply"

// ReplyExtensionPrefix is the prefix of per-conversation reply extension names
// (apps/p4/plugins/harness/reply.ts:27).
var ReplyExtensionPrefix = PluginID("reply") + "."

// IsReplyExtension reports whether name is a conversation's reply extension
// (apps/p4/plugins/harness/reply.ts:30).
func IsReplyExtension(name string) bool {
	return strings.HasPrefix(name, ReplyExtensionPrefix)
}

type replyGivenState struct {
	Phase string `json:"phase"`
}

// ReplyGiven ends the run whose round's afterTools hook asked for it
// (apps/p4/plugins/harness/reply.ts:35).
var ReplyGiven = durable.DefineTask(durable.TaskDefinition[any, replyGivenState, durableharness.AfterToolsDecision, struct{}]{
	Name:    PluginID("reply-given"),
	Version: 1,
	Initial: func(any) replyGivenState {
		return replyGivenState{Phase: "done"}
	},
	Phases: map[string]durable.PhaseHandler[any, replyGivenState, durableharness.AfterToolsDecision, struct{}]{
		"done": func(ctx context.Context, _ durable.RunningTask[any, replyGivenState, durableharness.AfterToolsDecision], runtime durable.TaskRuntime[any, replyGivenState, durableharness.AfterToolsDecision, struct{}]) error {
			return runtime.Commit(ctx, func(_ durable.Tx, _ durable.RunningTask[any, replyGivenState, durableharness.AfterToolsDecision]) (*durable.NextTaskState[replyGivenState, durableharness.AfterToolsDecision], error) {
				return &durable.NextTaskState[replyGivenState, durableharness.AfterToolsDecision]{
					Status: durable.TaskTerminal,
					Outcome: &durable.TaskOutcome[durableharness.AfterToolsDecision]{
						Status: durable.OutcomeCompleted,
						Result: &durableharness.AfterToolsDecision{Terminate: true},
					},
				}, nil
			})
		},
	},
	Abort: func(ctx context.Context, _ durable.RunningTask[any, replyGivenState, durableharness.AfterToolsDecision], runtime durable.TaskRuntime[any, replyGivenState, durableharness.AfterToolsDecision, struct{}]) error {
		return runtime.Commit(ctx, func(_ durable.Tx, _ durable.RunningTask[any, replyGivenState, durableharness.AfterToolsDecision]) (*durable.NextTaskState[replyGivenState, durableharness.AfterToolsDecision], error) {
			return &durable.NextTaskState[replyGivenState, durableharness.AfterToolsDecision]{
				Status: durable.TaskTerminal,
				Outcome: &durable.TaskOutcome[durableharness.AfterToolsDecision]{
					Status: durable.OutcomeAborted,
				},
			}, nil
		})
	},
})

// RepliesExtension returns the harness's extension containing ReplyGiven, installed once
// for every conversation's reply extension hook (apps/p4/plugins/harness/reply.ts:51).
func RepliesExtension() *durable.Extension {
	return &durable.Extension{
		Name:  PluginID("replies"),
		Tasks: []durable.AnyTask{ReplyGiven.Erased()},
	}
}

// ReplyExtension returns conversation's reply extension: its direct `reply` tool over schema
// and the GenerationTask afterTools hook that terminates the run after a successful reply call
// (apps/p4/plugins/harness/reply.ts:57).
func ReplyExtension(conversation harness.ConversationKey, schema map[string]any) *durable.Extension {
	return &durable.Extension{
		Name: ReplyExtensionPrefix + string(conversation),
		Tools: []*durable.ToolRegistration{
			{
				ToolSchema: ai.ToolSchema{
					Name: ReplyTool,
					Description: "Gives your result to the agent that started you, in the shape it asked for, and ends your work after " +
						"this step. Call it once, when you are done.",
					Parameters: schema,
				},
				Execute: func(_ context.Context, args any, _ durable.ToolExecutionApi) (durable.ToolExecutionResult, error) {
					return durable.ToolExecutionResult{
						Output:  []ai.ToolResultMessageContent{ai.TextContent{Text: "Replied."}},
						Details: map[string]any{"reply": args},
					}, nil
				},
			},
		},
		Hooks: []durable.HookRegistration{
			durableharness.Hook(durableharness.GenerationTask, &durableharness.GenerationHooks{
				AfterTools: func(ctx context.Context, _ durable.EntryId, results []durable.EntryId, api durableharness.HookApi) (*durableharness.HookTasks, error) {
					for _, id := range results {
						entry, err := api.Entry(ctx, id)
						if err != nil {
							return nil, err
						}
						if entry == nil || len(entry.Model) == 0 {
							continue
						}
						if res, ok := entry.Model[0].(ai.ToolResultMessage); ok {
							if res.ToolName == ReplyTool && !res.IsError {
								return &durableharness.HookTasks{
									Tasks: []durableharness.HookTask{
										durableharness.HookTaskOf(ReplyGiven, nil),
									},
								}, nil
							}
						}
					}
					return nil, nil
				},
			}),
		},
	}
}
