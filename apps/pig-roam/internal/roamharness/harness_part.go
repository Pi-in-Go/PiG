package roamharness

import (
	"context"
	"encoding/json"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/durable"
	"github.com/Pi-in-Go/PiG/durable/env"
	durableharness "github.com/Pi-in-Go/PiG/durable/harness"
)

// GivenAnswer describes where a thing is in the list its kind's part was given once that give is installed
// (apps/p4/plugins/harness/harness-part.ts:35).
type GivenAnswer string

const (
	GivenAnswerLast     GivenAnswer = "last"
	GivenAnswerNotLast  GivenAnswer = "not-last"
	GivenAnswerNotGiven GivenAnswer = "not-given"
)

// SessionObjects provides the session's own objects held as its worker (its Workspace and agent thing),
// given only while both are live (apps/p4/plugins/harness/harness-part.ts:41).
type SessionObjects interface {
	Here() WorkspaceRef
	Agent() AgentRef
	Given(ctx context.Context, kind base.KindName, thing base.ThingId) GivenAnswer
}

// HeldThing is one thing the agent holds (apps/p4/plugins/harness/harness-part.ts:63).
type HeldThing struct {
	Thing      base.ThingId
	Workspace  base.WorkspaceId
	Depth      int
	Kind       base.KindName
	Implements base.KindName
	Ref        any
	// Granted is the grant as the published list has it (decides which tools to offer);
	// the reference decides at the call, so a tick taken back after the offer refuses it.
	Granted map[string]bool
}

// HarnessLocation is where a conversation works: a machine id and a folder path
// (apps/p4/plugins/harness/harness-part.ts:87).
type HarnessLocation struct {
	Machine base.ThingId
	Folder  base.FolderPath
}

// HarnessTool is what a part or always-installed extension gives: a tool behind code mode
// or a direct tool offered to the model (apps/p4/plugins/harness/harness-part.ts:96-122).
type HarnessTool struct {
	*durable.ToolRegistration
	// Scope restricts the tool; "main" keeps it to top-level conversations.
	Scope string
	// Direct offers the tool directly to the model rather than behind code mode.
	Direct bool
	// Thing optionally identifies the thing whose tools a tool in its own namespace holds (e.g. an MCP server).
	Thing base.ThingId
}

// DefineTool returns tool unchanged, mirroring upstream defineTool type-narrowing helper
// (apps/p4/plugins/harness/harness-part.ts:134).
func DefineTool(tool HarnessTool) HarnessTool {
	return tool
}

// Answered builds a tool execution result with both JSON text (what the model reads)
// and structured output (what scripts receive) (apps/p4/plugins/harness/harness-part.ts:141).
func Answered[T any](value T) durable.ToolExecutionResult {
	raw, err := json.Marshal(value)
	if err != nil {
		raw = []byte("null")
	}
	return durable.ToolExecutionResult{
		Output:              []ai.ToolResultMessageContent{ai.TextContent{Text: string(raw)}},
		StructuredOutput:    value,
		HasStructuredOutput: true,
	}
}

// SubmissionView is a submission handle without Wait, so effects cannot enable scheduling before resume
// (apps/p4/plugins/harness/harness-part.ts:153).
type SubmissionView interface {
	Id() durable.SubmissionId
	Status(ctx context.Context) (durable.SubmissionRecord, error)
	Abort(ctx context.Context) (durable.SubmissionAbortResult, error)
}

// HarnessEffects is the restricted Durable surface passed to a part's one-time effect
// (apps/p4/plugins/harness/harness-part.ts:152).
type HarnessEffects interface {
	Commit(ctx context.Context, change func(tx durable.Tx) (any, error), options ...durable.CommitOptions) (any, error)
	SnapshotErased(ctx context.Context, token durable.AnyDocToken, args ...any) (durable.JsonObject, error)
	Inspect(ctx context.Context) (durableharness.HarnessInspection, error)
	Submission(ctx context.Context, id durable.SubmissionId) (SubmissionView, error)
	Agent(ctx context.Context, id durable.ConversationId) (durable.Agent, error)
}

// HarnessPart is what the things of one kind or interface give the agent together
// (apps/p4/plugins/harness/harness-part.ts:158).
type HarnessPart struct {
	Description  string
	Instructions string
	Tools        []HarnessTool
	Namespaces   []*durable.ToolNamespace
	Prompt       []*durable.PromptSection
	Hooks        []durable.HookRegistration
	Tasks        []durable.AnyTask
	Effect       func(ctx context.Context, effects HarnessEffects) error
	Again        func(refresh func()) (stop func())
	Env          func(ctx context.Context, location HarnessLocation) (env.ExecutionEnv, error)
	Providers    []*ai.ModelsProvider
	Ready        func(ctx context.Context) error
}
