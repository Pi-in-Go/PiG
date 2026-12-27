package subagents

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/durable"
	durablecodemode "github.com/Pi-in-Go/PiG/durable/codemode"
	durableharness "github.com/Pi-in-Go/PiG/durable/harness"
)

// Upstream apps/p4/plugins/subagents/tool.ts: the `subagent` tool, one direct
// tool with six actions (`spawn`, `send`, `answer`, `configure`, `stop`, `list`).

// ToolDescription is the description the model reads for the `subagent` tool.
var ToolDescription = strings.Join([]string{
	"Subagents: other agents of this session, each in a conversation of its own beside you. Spawn them only when the " +
		"person asks or the work clearly splits. A subagent starts working at once, in your folder on your machine unless " +
		"`location` says otherwise; parallel subagents in one folder can edit the same files.",
	"Called directly, this tool gives you kept subagents. Their answers come to you as messages, also in the middle of " +
		"your turn: keep working, and when you have nothing left, end your turn (answer without a tool call). Never poll " +
		"with answer or list.\n" +
		`  {"action":"spawn","name":"docs","task":"Document the new CLI flags in README.md.","tools":["read","edit"]}` + "\n" +
		`  {"action":"send","to":"docs","message":"Also add an example for --watch."}`,
	"In a codemode script, when its next step needs the answer (to fan work out with Promise.all, wait on a kept " +
		"subagent, merge the answers before it returns): `wait: true` on spawn or send makes the call resolve " +
		"with it, `{ text }` (`{ result }` with a schema, `{ error }` if it failed), and nothing is reported to you; the " +
		"subagent stays for more. The script, and you with it, waits until then: to hand a kept subagent work and carry " +
		"on, send directly instead. `once: true` on spawn waits the same and archives it once it answered: for fan-out. " +
		"`schema` (a JSON Schema of an object, on spawn with wait or once) makes it answer through its `reply` tool. " +
		"wait, once and schema are refused in a direct call.\n" +
		`  const r = await tools.subagent({ action: "send", to: "critic", message: "Does this plan hold?\n" + plan, wait: true }); // r.text` + "\n" +
		`  const all = await Promise.all(["src", "test"].map((dir) => tools.subagent({ action: "spawn", name: "dead-" + dir, task: ` + "`List dead code in $" + `{dir}/.` + "`" + `, tools: ["read"], once: true, schema: { type: "object", properties: { items: { type: "array", items: { type: "string" } } }, required: ["items"] } })));` + "\n" +
		"  return all.map((a) => a.result?.items ?? a.error);",
	"Actions (spawn, configure and stop are the main agent's; a subagent may send, answer and list):\n" +
		"- spawn {name, task, context, model, location, tools, wait | once, schema}: answers its name and exactly the " +
		"tools it got. Names are unique among the session's subagents that aren't archived; a one-shot frees its name " +
		"once it answered.\n" +
		"- send {to, message, wait}: reaches the receiver at its next step, also mid-turn; its answer comes back to " +
		"whoever sent the message; restores an archived subagent.\n" +
		"- answer {name}: its latest answer now, never waiting: {state: working|idle|failed|stopped, text, result}.\n" +
		"- configure {name, model, location, tools}: null goes back to yours.\n" +
		"- stop {name, archive}: stops its work; archive also puts it away.\n" +
		"- list {archived}: the subagents, and for the main agent the tools it may give.",
}, "\n\n")

// ToolArgsSchema is the JSON Schema for the `subagent` tool parameters.
var ToolArgsSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"action": map[string]any{
			"type": "string",
			"enum": []string{"spawn", "send", "answer", "configure", "stop", "list"},
		},
		"name": map[string]any{
			"type":        "string",
			"minLength":   1,
			"maxLength":   200,
			"description": "The subagent's name (spawn, answer, configure, stop)",
		},
		"task": map[string]any{
			"type":        "string",
			"minLength":   1,
			"description": "spawn: its first message, everything it needs to know",
		},
		"context": map[string]any{
			"type": "string",
			"enum": []string{"fresh", "fork"},
			"description": "spawn: fresh (default) starts with the task alone; fork starts from your conversation as it was before this " +
				"turn (it knows what you discussed, and still works in your folder unless location says otherwise)",
		},
		"model": map[string]any{
			"description": "spawn, configure: its model; left out or null: yours",
			"anyOf": []any{
				map[string]any{
					"type": "object",
					"properties": map[string]any{
						"provider": map[string]any{"type": "string", "maxLength": 200},
						"model":    map[string]any{"type": "string", "maxLength": 200},
						"thinking": map[string]any{"type": "string", "enum": []string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}},
					},
					"required": []string{"provider", "model", "thinking"},
				},
				map[string]any{"type": "null"},
			},
		},
		"location": map[string]any{
			"description": "spawn, configure: where it works, a full folder path and a machine by id or name (machine left out: yours); left out or null: your folder on your machine",
			"anyOf": []any{
				map[string]any{
					"type": "object",
					"properties": map[string]any{
						"folder":  map[string]any{"type": "string", "minLength": 1, "maxLength": 4096, "pattern": "^/"},
						"machine": map[string]any{"type": "string", "minLength": 1, "maxLength": 200},
					},
					"required": []string{"folder"},
				},
				map[string]any{"type": "null"},
			},
		},
		"tools": map[string]any{
			"description": "spawn, configure: an allowlist from list's tools: direct tools, codemode, and whole code-mode namespaces (a " +
				"namespace gives all its tools, writing ones too, and brings codemode; without the namespace a subagent " +
				"can't use any of its tools, reading ones included; single tools inside a namespace can't be named). Left " +
				"out or null: all of yours; []: only subagent: it can talk, not act, not even read a file",
			"anyOf": []any{
				map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				map[string]any{"type": "null"},
			},
		},
		"wait": map[string]any{
			"type": "boolean",
			"description": "spawn, send, scripts only: the call resolves with its answer, { text } (a spawn with a schema: { result }) " +
				"or { error }; nothing is reported to you",
		},
		"once": map[string]any{
			"type":        "boolean",
			"description": "spawn, scripts only: wait, then archive it once it answered",
		},
		"schema": map[string]any{
			"type":                 "object",
			"additionalProperties": true,
			"description":          "spawn, with wait or once: a JSON Schema of an object; it answers through its reply tool and you get { result }",
		},
		"to": map[string]any{
			"type":        "string",
			"minLength":   1,
			"maxLength":   200,
			"description": "send: a subagent's name, or main",
		},
		"message": map[string]any{
			"type":        "string",
			"minLength":   1,
			"description": "send: the message",
		},
		"archive": map[string]any{
			"type":        "boolean",
			"description": "stop: also archive it (a send restores it)",
		},
		"archived": map[string]any{
			"type":        "boolean",
			"description": "list: include archived subagents",
		},
	},
	"required":             []string{"action"},
	"additionalProperties": false,
}

// ToolOutputSchema is the JSON Schema for the `subagent` tool's structured output.
var ToolOutputSchema = map[string]any{
	"anyOf": []any{
		map[string]any{
			"type": "object",
			"properties": map[string]any{
				"text":   map[string]any{"type": "string"},
				"result": map[string]any{},
				"error":  map[string]any{"type": "string"},
			},
		},
		map[string]any{
			"type": "object",
			"properties": map[string]any{
				"name":         map[string]any{"type": "string"},
				"conversation": map[string]any{"type": "string"},
				"tools":        map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"note":         map[string]any{"type": "string"},
			},
			"required": []string{"name", "conversation", "tools"},
		},
		map[string]any{
			"type":       "object",
			"properties": map[string]any{"sent": map[string]any{"const": true}},
			"required":   []string{"sent"},
		},
		map[string]any{
			"type": "object",
			"properties": map[string]any{
				"state":  map[string]any{"type": "string", "enum": []string{"working", "idle", "failed", "stopped"}},
				"text":   map[string]any{"type": "string"},
				"result": map[string]any{},
			},
			"required": []string{"state"},
		},
		map[string]any{
			"type": "object",
			"properties": map[string]any{
				"configured": map[string]any{"const": true},
				"tools":      map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"note":       map[string]any{"type": "string"},
			},
			"required": []string{"configured", "note"},
		},
		map[string]any{
			"type":       "object",
			"properties": map[string]any{"stopped": map[string]any{"const": true}},
			"required":   []string{"stopped"},
		},
		map[string]any{
			"type": "object",
			"properties": map[string]any{
				"agents": map[string]any{
					"type": "array",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"name":         map[string]any{"type": "string"},
							"conversation": map[string]any{"type": "string"},
							"state":        map[string]any{"type": "string", "enum": []string{"working", "idle", "failed", "stopped"}},
							"model":        map[string]any{},
							"location":     map[string]any{},
							"tools": map[string]any{
								"anyOf": []any{
									map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
									map[string]any{"type": "null"},
								},
							},
							"archived": map[string]any{"type": "boolean"},
						},
						"required": []string{"name", "conversation", "state", "archived"},
					},
				},
				"tools": map[string]any{
					"type": "array",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"name":  map[string]any{"type": "string"},
							"about": map[string]any{"type": "string"},
						},
						"required": []string{"name", "about"},
					},
				},
			},
			"required": []string{"agents"},
		},
	},
}

// ToolArgs holds parsed arguments to the `subagent` tool, preserving explicit
// omission vs null for model, location, and tools.
type ToolArgs struct {
	Action      string
	Name        string
	HasName     bool
	Task        string
	HasTask     bool
	Context     string
	HasModel    bool
	Model       *harness.ModelChoice
	HasLocation bool
	Location    any
	HasTools    bool
	Tools       []string
	Wait        bool
	Once        bool
	HasSchema   bool
	Schema      map[string]any
	To          string
	HasTo       bool
	Message     string
	HasMessage  bool
	Archive     bool
	Archived    bool
}

type toolCallCtx struct {
	args        ToolArgs
	api         durable.ToolExecutionApi
	objects     SessionObjects
	sources     SubagentSources
	carrierTask CarrierTask
	host        Runner
}

type resolvedAction struct {
	value        any
	conversation harness.ConversationKey
}

// NewSubagentTool constructs the direct `subagent` HarnessTool over objects,
// sources, carrierTask, and host.
func NewSubagentTool(
	objects SessionObjects,
	sources SubagentSources,
	carrierTask CarrierTask,
	host Runner,
) harness.HarnessTool {
	return harness.HarnessTool{
		Direct: true,
		ToolRegistration: &durable.ToolRegistration{
			ToolSchema: ai.ToolSchema{
				Name:        SubagentTool,
				Description: ToolDescription,
				Parameters:  ToolArgsSchema,
			},
			StructuredOutputSchema: ToolOutputSchema,
			Execute: func(ctx context.Context, rawArgs any, api durable.ToolExecutionApi) (durable.ToolExecutionResult, error) {
				args, err := parseToolArgs(rawArgs)
				if err != nil {
					return durable.ToolExecutionResult{}, data.Invalid(data.ReasonArgs, err.Error())
				}
				call := &toolCallCtx{
					args:        args,
					api:         api,
					objects:     objects,
					sources:     sources,
					carrierTask: carrierTask,
					host:        host,
				}
				if args.Once && args.Action != "spawn" {
					return durable.ToolExecutionResult{}, data.Invalid(data.ReasonArgs, "subagents: once is for spawn")
				}
				if args.Action == "list" {
					val, err := listAction(ctx, call)
					if err != nil {
						return durable.ToolExecutionResult{}, err
					}
					return answeredResult(val, nil)
				}
				var res resolvedAction
				switch args.Action {
				case "spawn":
					res, err = spawnAction(ctx, call)
				case "send":
					res, err = sendAction(ctx, call)
				case "answer":
					res, err = answerAction(ctx, call)
				case "configure":
					res, err = configureAction(ctx, call)
				case "stop":
					res, err = stopAction(ctx, call)
				default:
					return durable.ToolExecutionResult{}, data.Invalid(data.ReasonArgs, fmt.Sprintf("subagents: unknown action %q", args.Action))
				}
				if err != nil {
					return durable.ToolExecutionResult{}, err
				}
				return answeredResult(res.value, &res.conversation)
			},
		},
	}
}

func answeredResult(value any, conversation *harness.ConversationKey) (durable.ToolExecutionResult, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return durable.ToolExecutionResult{}, err
	}
	structured, err := durable.ToJsonValue(value)
	if err != nil {
		return durable.ToolExecutionResult{}, err
	}
	res := durable.ToolExecutionResult{
		Output:              []ai.ToolResultMessageContent{ai.TextContent{Text: string(raw)}},
		StructuredOutput:    structured,
		HasStructuredOutput: true,
	}
	if conversation != nil {
		res.Details = delta.JsonObjectOf("conversation", string(*conversation))
		res.HasDetails = true
	}
	return res, nil
}

func parseToolArgs(raw any) (ToolArgs, error) {
	var m map[string]any
	switch v := raw.(type) {
	case *delta.JsonObject:
		if v == nil {
			return ToolArgs{}, fmt.Errorf("subagents: arguments must be an object")
		}
		b, err := json.Marshal(v)
		if err != nil {
			return ToolArgs{}, err
		}
		if err := json.Unmarshal(b, &m); err != nil {
			return ToolArgs{}, err
		}
	case map[string]any:
		m = v
	default:
		b, err := json.Marshal(raw)
		if err != nil {
			return ToolArgs{}, err
		}
		if err := json.Unmarshal(b, &m); err != nil {
			return ToolArgs{}, err
		}
	}
	if m == nil {
		return ToolArgs{}, fmt.Errorf("subagents: arguments must be an object")
	}

	var args ToolArgs
	args.Action, _ = m["action"].(string)
	if v, ok := m["name"]; ok && v != nil {
		s, ok := v.(string)
		if !ok {
			return ToolArgs{}, fmt.Errorf("subagents: name must be a string")
		}
		args.Name = s
		args.HasName = true
	}
	if v, ok := m["task"]; ok && v != nil {
		s, ok := v.(string)
		if !ok {
			return ToolArgs{}, fmt.Errorf("subagents: task must be a string")
		}
		args.Task = s
		args.HasTask = true
	}
	if v, ok := m["context"].(string); ok {
		args.Context = v
	}
	if v, ok := m["model"]; ok {
		args.HasModel = true
		if v != nil {
			b, err := json.Marshal(v)
			if err != nil {
				return ToolArgs{}, err
			}
			var mc harness.ModelChoice
			if err := json.Unmarshal(b, &mc); err != nil {
				return ToolArgs{}, err
			}
			args.Model = &mc
		}
	}
	if v, ok := m["location"]; ok {
		args.HasLocation = true
		args.Location = v
	}
	if v, ok := m["tools"]; ok {
		args.HasTools = true
		if v != nil {
			arr, ok := v.([]any)
			if !ok {
				return ToolArgs{}, fmt.Errorf("subagents: tools must be an array or null")
			}
			tools := make([]string, len(arr))
			for i, item := range arr {
				s, ok := item.(string)
				if !ok {
					return ToolArgs{}, fmt.Errorf("subagents: tool entry must be a string")
				}
				tools[i] = s
			}
			args.Tools = tools
		}
	}
	if v, ok := m["wait"].(bool); ok {
		args.Wait = v
	}
	if v, ok := m["once"].(bool); ok {
		args.Once = v
	}
	if v, ok := m["schema"]; ok && v != nil {
		s, ok := v.(map[string]any)
		if !ok {
			return ToolArgs{}, fmt.Errorf("subagents: schema must be an object")
		}
		args.HasSchema = true
		args.Schema = s
	}
	if v, ok := m["to"]; ok && v != nil {
		s, ok := v.(string)
		if !ok {
			return ToolArgs{}, fmt.Errorf("subagents: to must be a string")
		}
		args.To = s
		args.HasTo = true
	}
	if v, ok := m["message"]; ok && v != nil {
		s, ok := v.(string)
		if !ok {
			return ToolArgs{}, fmt.Errorf("subagents: message must be a string")
		}
		args.Message = s
		args.HasMessage = true
	}
	if v, ok := m["archive"].(bool); ok {
		args.Archive = v
	}
	if v, ok := m["archived"].(bool); ok {
		args.Archived = v
	}
	return args, nil
}

func settingsOf(ctx context.Context, call *toolCallCtx) (*SettingsState, error) {
	return KnownSettings(ctx, call.sources)
}

func awaitSettings(ctx context.Context, sources SubagentSources, ready func(*SettingsState) bool) (*SettingsState, error) {
	st, err := WaitUntil(ctx, sources.Settings, func(v *SettingsState) bool {
		return v != nil && (v.Ended || (v.Known && ready(v)))
	})
	if err != nil {
		return nil, err
	}
	if st == nil || st.Ended || !st.Known {
		return nil, data.Invalid(data.ReasonArgs, "subagents: this worker has no session's settings")
	}
	return st, nil
}

func agentNamed(settings *SettingsState, name string, hasName bool) (harness.ConversationKey, error) {
	if !hasName || name == "" {
		return "", data.Invalid(data.ReasonArgs, "subagents: give the subagent's `name`")
	}
	key, ok := RegistryOf(settings)[name]
	if !ok {
		return "", data.Invalid(data.ReasonArgs, fmt.Sprintf("subagents: no subagent is named %s (see list)", name))
	}
	return key, nil
}

func mainOnly(ctx context.Context, call *toolCallCtx, action string) error {
	var top bool
	var err error
	if call.host != nil {
		top, err = call.host.TopLevel(ctx, call.api)
	} else {
		top, err = DefaultTopLevel(ctx, call.api)
	}
	if err != nil {
		return err
	}
	if !top {
		return data.Forbidden(fmt.Sprintf("subagents: %s is the main agent's; a subagent can't", action))
	}
	return nil
}

func agentWith(call *toolCallCtx, tick string) (AgentThing, error) {
	if call.objects == nil || call.objects.Agent() == nil || !call.objects.Agent().HasTick(tick) {
		return nil, data.Forbidden(fmt.Sprintf("subagents: the session's agents may no longer %s its subagents (ask a person)", tick))
	}
	return call.objects.Agent(), nil
}

func openHarness(call *toolCallCtx) OpenHarness {
	if call.sources.Harness == nil {
		return nil
	}
	return call.sources.Harness.Value()
}

// FromScript reports whether the tool call is a nested call from a codemode script
// (`<callId>/<key>`), as opposed to a direct call by the model.
func FromScript(api durable.ToolExecutionApi) bool {
	return api != nil && strings.Contains(api.CallId(), "/")
}

func scriptOnly(api durable.ToolExecutionApi) error {
	if !FromScript(api) {
		return data.Invalid(
			data.ReasonArgs,
			"subagents: wait, once and schema are for scripts; called directly, end your turn: the answer comes to you as a message",
		)
	}
	return nil
}

func callerKey(api durable.ToolExecutionApi) harness.ConversationKey {
	return harness.ConversationKeyOf(api.ConversationId())
}

func mainAuthor(api durable.ToolExecutionApi, settings *SettingsState) InputAuthor {
	conv := callerKey(api)
	return InputAuthor{
		Kind:         "conversation",
		Conversation: conv,
		Name:         MainName,
		Main:         conv == settings.Main,
	}
}

func spawnAction(ctx context.Context, call *toolCallCtx) (resolvedAction, error) {
	args := call.args
	if err := mainOnly(ctx, call, "spawn"); err != nil {
		return resolvedAction{}, err
	}
	if !args.HasName || !args.HasTask || args.Name == "" || args.Task == "" {
		return resolvedAction{}, data.Invalid(data.ReasonArgs, "subagents: spawn takes a `name` and a `task`")
	}
	waits := args.Wait || args.Once
	if waits {
		if err := scriptOnly(call.api); err != nil {
			return resolvedAction{}, err
		}
	}
	if args.HasSchema && !waits {
		return resolvedAction{}, data.Invalid(data.ReasonArgs, "subagents: schema needs wait or once (from a script)")
	}
	if args.HasSchema && args.Schema["type"] != "object" {
		return resolvedAction{}, data.Invalid(data.ReasonArgs, `subagents: `+"`schema`"+` is a JSON Schema of an object (`+"`type: \"object\"`"+`)`)
	}
	if args.Name == MainName {
		return resolvedAction{}, data.Invalid(data.ReasonArgs, "subagents: main names the main agent; give the subagent another name")
	}
	settings, err := settingsOf(ctx, call)
	if err != nil {
		return resolvedAction{}, err
	}
	if holder, exists := RegistryOf(settings)[args.Name]; exists && !settings.Conversations[holder].Archived {
		return resolvedAction{}, data.Invalid(data.ReasonArgs, fmt.Sprintf("subagents: %s exists already: send to it", args.Name))
	}
	fork := args.Context == "fork"
	var place *harness.Location
	if args.HasLocation && args.Location != nil {
		if call.host == nil {
			return resolvedAction{}, data.Invalid(data.ReasonArgs, "subagents: location resolution unavailable")
		}
		var currentLoc *harness.Location
		if open := openHarness(call); open != nil {
			currentLoc, err = open.Location(ctx, callerKey(call.api))
			if err != nil {
				return resolvedAction{}, err
			}
		}
		var here any
		if call.objects != nil {
			here = call.objects.Here()
		}
		place, err = call.host.ResolvePlace(ctx, here, args.Location, currentLoc)
		if err != nil {
			return resolvedAction{}, err
		}
	}
	offers, err := Offered(ctx, call.api)
	if err != nil {
		return resolvedAction{}, err
	}
	var allowed []string
	var hasAllowed bool
	if args.HasTools {
		hasAllowed = true
		if args.Tools != nil {
			allowed = Recognized(args.Tools, offers)
		}
	}
	author := mainAuthor(call.api, settings)

	type madeSpawn struct {
		anchor       durable.TaskId
		carrier      durable.TaskId
		conversation durable.ConversationId
		at           *durable.EntryId
	}
	callerConvID := call.api.ConversationId()
	rawMade, err := call.api.Commit(ctx, func(tx durable.Tx) (any, error) {
		var at *durable.EntryId
		if fork {
			at, err = forkPoint(tx, callerConvID)
			if err != nil {
				return nil, err
			}
		}
		anchorID, err := durable.CreateTask(tx, Anchor, nil, durable.TaskOptions{
			Ownership:      durable.TaskOwnership{Kind: durable.TaskOwnedByConversation},
			ConversationId: &callerConvID,
			Background:     true,
		})
		if err != nil {
			return nil, err
		}
		ownership := durable.ConversationOwnership{
			Kind:   durable.ConversationOwnedByTask,
			TaskId: anchorID,
		}
		var child durable.ConversationRecord
		if at == nil {
			child, err = tx.CreateConversation(durable.CreateConversationOptions{Ownership: ownership})
		} else {
			child, err = tx.ForkConversation(callerConvID, *at, durable.CreateConversationOptions{Ownership: ownership})
		}
		if err != nil {
			return nil, err
		}
		var carrierWaits *CarrierWaits
		if waits {
			carrierWaits = &CarrierWaits{
				Reply:   args.HasSchema,
				Archive: args.Once,
			}
		}
		first := CarrierInput{
			To:     child.Id,
			Name:   args.Name,
			Text:   args.Task,
			Author: author,
			First:  true,
			Waits:  carrierWaits,
		}
		firstJSON, err := durable.ToJsonValue(first)
		if err != nil {
			return nil, err
		}
		carrierID, err := tx.CreateTaskErased(call.carrierTask.Erased(), firstJSON, durable.TaskOptions{
			Ownership: durable.TaskOwnership{
				Kind:   durable.TaskOwnedByTask,
				TaskId: anchorID,
			},
			ConversationId: &callerConvID,
		})
		if err != nil {
			return nil, err
		}
		return madeSpawn{
			anchor:       anchorID,
			carrier:      carrierID,
			conversation: child.Id,
			at:           at,
		}, nil
	})
	if err != nil {
		return resolvedAction{}, err
	}
	made := rawMade.(madeSpawn)
	key := harness.ConversationKeyOf(made.conversation)

	cfgAgent, err := agentWith(call, "configure")
	if err != nil {
		if open := openHarness(call); open != nil && open.Durable() != nil {
			_, _ = open.Durable().AbortTask(ctx, made.anchor)
		}
		return resolvedAction{}, err
	}
	addReq := AddAgentRequest{
		Conversation: key,
		Name:         args.Name,
		ForkedAt:     made.at,
		HasModel:     args.HasModel,
		Model:        args.Model,
		HasLocation:  place != nil,
		Location:     place,
		HasTools:     hasAllowed,
		Tools:        allowed,
		Reply:        args.Schema,
	}
	if err := cfgAgent.AddAgent(ctx, addReq); err != nil {
		if open := openHarness(call); open != nil && open.Durable() != nil {
			_, _ = open.Durable().AbortTask(ctx, made.anchor)
		}
		return resolvedAction{}, err
	}

	if call.host != nil {
		call.host.EmitEvent(ctx, SubagentStreamEvent{
			Kind:           EventSubagentStarted,
			ID:             fmt.Sprintf("%d", made.carrier),
			Agent:          args.Name,
			ChildSessionID: string(key),
			State:          "starting",
		})
	}

	if waits {
		val, err := waitForCarrier(ctx, call.api, made.carrier, args.HasSchema)
		if err != nil {
			return resolvedAction{}, err
		}
		return resolvedAction{value: val, conversation: key}, nil
	}

	if _, err := awaitRegistration(ctx, call.sources, key, args.Name); err != nil {
		return resolvedAction{}, err
	}
	if open := openHarness(call); open != nil {
		if err := open.Ready(ctx); err != nil {
			return resolvedAction{}, err
		}
	}
	given := Granted(allowed, hasAllowed && allowed != nil, offers, false)
	if args.Model != nil && call.api.Models() != nil {
		if call.api.Models().GetModel(string(args.Model.Provider), string(args.Model.Model)) == nil {
			note := fmt.Sprintf("It never ran: the model %s of provider %s isn't available here; the task was not sent.", args.Model.Model, args.Model.Provider)
			return resolvedAction{
				value: map[string]any{
					"name":         args.Name,
					"conversation": string(key),
					"tools":        given,
					"note":         note,
				},
				conversation: key,
			}, nil
		}
	}
	childHandle, err := call.api.Conversation(ctx, made.conversation)
	if err != nil {
		return resolvedAction{}, err
	}
	if childHandle == nil {
		return resolvedAction{}, fmt.Errorf("subagents: spawned conversation %d missing", made.conversation)
	}
	if _, err := childHandle.Submit(ctx, MessageDraft(args.Task, author, RequestOf(made.carrier, false, 1), &made.carrier, 1)); err != nil {
		return resolvedAction{}, err
	}
	out := map[string]any{
		"name":         args.Name,
		"conversation": string(key),
		"tools":        given,
	}
	if fork && (args.HasModel || args.HasTools) {
		out["note"] = "Context not cached: a fork on another model or with fewer tools pays it in full."
	}
	return resolvedAction{value: out, conversation: key}, nil
}

func waitForCarrier(ctx context.Context, api durable.ToolExecutionApi, id durable.TaskId, reply bool) (map[string]any, error) {
	settled, err := api.WaitForTask(ctx, id)
	if err != nil {
		return nil, err
	}
	ended := settled.State.Outcome
	if ended == nil || ended.Status != durable.OutcomeCompleted || ended.Result == nil || *ended.Result == nil {
		status := ""
		if ended != nil {
			status = string(ended.Status)
		}
		return map[string]any{"error": fmt.Sprintf("It ended without an answer (%s).", status)}, nil
	}
	outcome, err := durable.FromJsonValue[Outcome](*ended.Result)
	if err != nil {
		return nil, err
	}
	// Preserve HasReply accurately from raw JSON map.
	if obj, ok := (*ended.Result).(*delta.JsonObject); ok && obj != nil {
		if replyVal, has := obj.Get("reply"); has {
			outcome.Reply = replyVal
			outcome.HasReply = true
		}
	} else if m, ok := (*ended.Result).(map[string]any); ok {
		if replyVal, has := m["reply"]; has {
			outcome.Reply = replyVal
			outcome.HasReply = true
		}
	}
	if outcome.State != OutcomeAnswered {
		return map[string]any{"error": outcome.Text}, nil
	}
	if !reply {
		return map[string]any{"text": outcome.Text}, nil
	}
	if !outcome.HasReply {
		return map[string]any{"error": "It answered without calling reply."}, nil
	}
	return map[string]any{"result": outcome.Reply}, nil
}

func archiveAgent(ctx context.Context, call *toolCallCtx, key harness.ConversationKey, archived bool) error {
	agent, err := agentWith(call, "archive")
	if err != nil {
		return err
	}
	return agent.ArchiveAgent(ctx, key, archived)
}

func forkPoint(tx durable.Tx, caller durable.ConversationId) (*durable.EntryId, error) {
	draft, err := durable.TxDoc(tx, durableharness.LiveDoc, caller)
	if err != nil {
		return nil, err
	}
	live, err := durable.DecodeDoc[durableharness.LiveState](draft.Snapshot())
	if err != nil {
		return nil, err
	}
	if live.Run == nil || live.Run.First == nil || *live.Run.First <= 1 {
		return nil, nil
	}
	maxID := *live.Run.First - 1
	page, err := tx.ScanEntries(durable.EntryQuery{
		ConversationId: caller,
		MaxEntryId:     &maxID,
	}, 1, nil)
	if err != nil {
		return nil, err
	}
	if len(page.Items) == 0 {
		return nil, nil
	}
	id := page.Items[0].Id
	return &id, nil
}

func startCarrier(
	ctx context.Context,
	call *toolCallCtx,
	to durable.ConversationId,
	name string,
	text string,
	author InputAuthor,
	waits *CarrierWaits,
	from *durable.ConversationId,
) (durable.TaskId, error) {
	input := CarrierInput{
		To:     to,
		Name:   name,
		Text:   text,
		Author: author,
		First:  false,
		Waits:  waits,
		From:   from,
	}
	rawInput, err := durable.ToJsonValue(input)
	if err != nil {
		return 0, err
	}
	callerConvID := call.api.ConversationId()
	res, err := call.api.Commit(ctx, func(tx durable.Tx) (any, error) {
		return tx.CreateTaskErased(call.carrierTask.Erased(), rawInput, durable.TaskOptions{
			Ownership:      durable.TaskOwnership{Kind: durable.TaskOwnedByConversation},
			ConversationId: &callerConvID,
			Background:     true,
		})
	})
	if err != nil {
		return 0, err
	}
	return res.(durable.TaskId), nil
}

func sendAction(ctx context.Context, call *toolCallCtx) (resolvedAction, error) {
	args := call.args
	if !args.HasTo || !args.HasMessage || args.To == "" || args.Message == "" {
		return resolvedAction{}, data.Invalid(data.ReasonArgs, "subagents: send takes `to` and a `message`")
	}
	if args.HasSchema {
		return resolvedAction{}, data.Invalid(data.ReasonArgs, "subagents: schema is for spawn")
	}
	if args.Wait {
		if err := scriptOnly(call.api); err != nil {
			return resolvedAction{}, err
		}
		if args.To == MainName {
			return resolvedAction{}, data.Invalid(data.ReasonArgs, "subagents: wait is for a subagent's answer, not main's")
		}
	}
	settings, err := settingsOf(ctx, call)
	if err != nil {
		return resolvedAction{}, err
	}
	caller := callerKey(call.api)
	self := settings.Conversations[caller].Name
	var key harness.ConversationKey
	if self != "" && args.To == MainName {
		key = settings.Main
	} else {
		key, err = agentNamed(settings, args.To, true)
		if err != nil {
			return resolvedAction{}, err
		}
	}
	if args.Wait && key == caller {
		return resolvedAction{}, data.Invalid(data.ReasonArgs, "subagents: a subagent cannot wait for itself")
	}
	if settings.Conversations[key].Archived {
		if self != "" {
			return resolvedAction{}, data.Forbidden(fmt.Sprintf("subagents: %s is archived; ask main", args.To))
		}
		if err := archiveAgent(ctx, call, key, false); err != nil {
			return resolvedAction{}, err
		}
	}
	var author InputAuthor
	if self == "" {
		author = mainAuthor(call.api, settings)
	} else {
		author = InputAuthor{
			Kind:         "conversation",
			Conversation: caller,
			Name:         self,
		}
	}
	var from *durable.ConversationId
	if self != "" {
		callerID := call.api.ConversationId()
		from = &callerID
	}
	targetID, err := harness.ConversationIDOf(key)
	if err != nil {
		return resolvedAction{}, err
	}
	if args.Wait {
		carried, err := startCarrier(ctx, call, targetID, args.To, args.Message, author, &CarrierWaits{Reply: false, Archive: false}, from)
		if err != nil {
			return resolvedAction{}, err
		}
		val, err := waitForCarrier(ctx, call.api, carried, false)
		if err != nil {
			return resolvedAction{}, err
		}
		return resolvedAction{value: val, conversation: key}, nil
	}
	if args.To == MainName {
		mainConv, err := call.api.Conversation(ctx, targetID)
		if err != nil {
			return resolvedAction{}, err
		}
		if mainConv == nil {
			return resolvedAction{}, fmt.Errorf("subagents: main conversation %d not found", targetID)
		}
		if _, err := mainConv.Submit(ctx, MessageDraft(args.Message, author, fmt.Sprintf("subagent:%d", call.api.TaskId()), nil, 1)); err != nil {
			return resolvedAction{}, err
		}
	} else {
		if _, err := startCarrier(ctx, call, targetID, args.To, args.Message, author, nil, from); err != nil {
			return resolvedAction{}, err
		}
	}
	return resolvedAction{value: map[string]any{"sent": true}, conversation: key}, nil
}

type answerValue struct {
	State  string            `json:"state"`
	Text   *string           `json:"text,omitempty"`
	Result durable.JsonValue `json:"result,omitempty"`
}

func answerAction(ctx context.Context, call *toolCallCtx) (resolvedAction, error) {
	settings, err := settingsOf(ctx, call)
	if err != nil {
		return resolvedAction{}, err
	}
	key, err := agentNamed(settings, call.args.Name, call.args.HasName)
	if err != nil {
		return resolvedAction{}, err
	}
	convID, err := harness.ConversationIDOf(key)
	if err != nil {
		return resolvedAction{}, err
	}
	raw, err := call.api.Commit(ctx, func(tx durable.Tx) (any, error) {
		draft, err := durable.TxDoc(tx, durableharness.LiveDoc, convID)
		if err != nil {
			return nil, err
		}
		live, err := durable.DecodeDoc[durableharness.LiveState](draft.Snapshot())
		if err != nil {
			return nil, err
		}
		if live.Run != nil {
			return answerValue{State: "working"}, nil
		}
		if live.RunFailure != nil {
			return answerOfOutcome(Ended(string(live.RunFailure.Reason), live.RunFailure.Detail)), nil
		}
		return lastAnswer(tx, convID)
	})
	if err != nil {
		return resolvedAction{}, err
	}
	return resolvedAction{value: raw, conversation: key}, nil
}

func answerOfOutcome(outcome Outcome) answerValue {
	switch outcome.State {
	case OutcomeAnswered:
		t := outcome.Text
		ans := answerValue{State: "idle", Text: &t}
		if outcome.HasReply {
			ans.Result = outcome.Reply
		}
		return ans
	default:
		t := outcome.Text
		return answerValue{State: string(outcome.State), Text: &t}
	}
}

const answerScanPage = 20

func lastAnswer(tx durable.Tx, conversation durable.ConversationId) (answerValue, error) {
	var cursor durable.Cursor
	desc := durable.ScanDescending
	for {
		page, err := tx.ScanEntries(durable.EntryQuery{
			ConversationId: conversation,
			Order:          &desc,
		}, answerScanPage, cursor)
		if err != nil {
			return answerValue{}, err
		}
		for _, entry := range page.Items {
			if entry.Kind == durable.AssistantEntry.Kind {
				out, err := AnsweredAt(tx, conversation, entry.Id)
				if err != nil {
					return answerValue{}, err
				}
				return answerOfOutcome(out), nil
			}
		}
		if page.Next == nil {
			return answerValue{State: "idle"}, nil
		}
		cursor = *page.Next
	}
}

func configureAction(ctx context.Context, call *toolCallCtx) (resolvedAction, error) {
	args := call.args
	if err := mainOnly(ctx, call, "configure"); err != nil {
		return resolvedAction{}, err
	}
	settings, err := settingsOf(ctx, call)
	if err != nil {
		return resolvedAction{}, err
	}
	key, err := agentNamed(settings, args.Name, args.HasName)
	if err != nil {
		return resolvedAction{}, err
	}
	reply := settings.Conversations[key].Reply != nil

	var offers *OfferedTools
	var tools []string
	var hasRecognized bool
	if args.HasTools {
		offeredVal, err := Offered(ctx, call.api)
		if err != nil {
			return resolvedAction{}, err
		}
		offers = &offeredVal
		if args.Tools != nil {
			tools = Recognized(args.Tools, *offers)
			hasRecognized = true
		}
	}

	cfg, err := agentWith(call, "configure")
	if err != nil {
		return resolvedAction{}, err
	}
	if args.HasModel {
		if err := cfg.SetModel(ctx, key, args.Model); err != nil {
			return resolvedAction{}, err
		}
	}
	if args.HasLocation {
		var loc *harness.Location
		if args.Location != nil {
			if call.host == nil {
				return resolvedAction{}, data.Invalid(data.ReasonArgs, "subagents: location resolution unavailable")
			}
			var now *harness.Location
			if open := openHarness(call); open != nil {
				now, err = open.Location(ctx, key)
				if err != nil {
					return resolvedAction{}, err
				}
			}
			var here any
			if call.objects != nil {
				here = call.objects.Here()
			}
			loc, err = call.host.ResolvePlace(ctx, here, args.Location, now)
			if err != nil {
				return resolvedAction{}, err
			}
		}
		if err := cfg.MoveLocation(ctx, key, loc); err != nil {
			return resolvedAction{}, err
		}
	}
	if args.HasTools {
		if err := cfg.SetTools(ctx, key, tools, hasRecognized); err != nil {
			return resolvedAction{}, err
		}
	}

	out := map[string]any{
		"configured": true,
		"note":       "A model or location applies from its next run.",
	}
	if args.HasTools {
		out["tools"] = Granted(tools, hasRecognized, *offers, reply)
	}
	return resolvedAction{value: out, conversation: key}, nil
}

func stopAction(ctx context.Context, call *toolCallCtx) (resolvedAction, error) {
	if err := mainOnly(ctx, call, "stop"); err != nil {
		return resolvedAction{}, err
	}
	settings, err := settingsOf(ctx, call)
	if err != nil {
		return resolvedAction{}, err
	}
	key, err := agentNamed(settings, call.args.Name, call.args.HasName)
	if err != nil {
		return resolvedAction{}, err
	}
	convID, err := harness.ConversationIDOf(key)
	if err != nil {
		return resolvedAction{}, err
	}
	rawCarriers, err := call.api.Commit(ctx, func(tx durable.Tx) (any, error) {
		return RunCarriers(tx, convID)
	})
	if err != nil {
		return resolvedAction{}, err
	}
	carriers, _ := rawCarriers.([]durable.TaskId)
	for _, carrierID := range carriers {
		cid := carrierID
		if _, err := call.api.Commit(ctx, func(tx durable.Tx) (any, error) {
			return durable.Signal(tx, cid, Quiet, QuietKey, map[string]any{})
		}); err != nil {
			return resolvedAction{}, err
		}
	}
	convHandle, err := call.api.Conversation(ctx, convID)
	if err != nil {
		return resolvedAction{}, err
	}
	if convHandle == nil {
		return resolvedAction{}, fmt.Errorf("subagents: conversation %d not found", convID)
	}
	if _, err := convHandle.Abort(ctx, nil); err != nil {
		return resolvedAction{}, err
	}
	if call.args.Archive {
		if err := archiveAgent(ctx, call, key, true); err != nil {
			return resolvedAction{}, err
		}
	}
	return resolvedAction{value: map[string]any{"stopped": true}, conversation: key}, nil
}

func listAction(ctx context.Context, call *toolCallCtx) (any, error) {
	settings, err := settingsOf(ctx, call)
	if err != nil {
		return nil, err
	}
	if call.objects == nil || call.objects.Agent() == nil {
		return nil, data.Forbidden("subagents: agent thing unavailable")
	}
	read := call.objects.Agent()
	var isMain bool
	if call.host != nil {
		isMain, err = call.host.TopLevel(ctx, call.api)
	} else {
		isMain, err = DefaultTopLevel(ctx, call.api)
	}
	if err != nil {
		return nil, err
	}
	var tools *OfferedTools
	if isMain {
		offered, err := Offered(ctx, call.api)
		if err != nil {
			return nil, err
		}
		tools = &offered
	}
	rows, err := read.Conversations(ctx)
	if err != nil {
		return nil, err
	}
	if call.args.Archived {
		archRows, err := read.ArchivedConversations(ctx)
		if err != nil {
			return nil, err
		}
		rows = append(rows, archRows...)
	}
	agents := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		own, ok := settings.Conversations[harness.ConversationKey(row.Conversation)]
		if !ok || own.Name == "" {
			continue
		}
		state := row.Run.Kind
		if state == "busy" {
			state = "working"
		}
		var grantedTools any
		if tools != nil {
			grantedTools = Granted(own.Tools, own.HasTools && own.Tools != nil, *tools, own.Reply != nil)
		} else if !own.HasTools || own.Tools == nil {
			grantedTools = nil
		} else {
			list := append([]string{}, own.Tools...)
			list = append(list, SubagentTool)
			if own.Reply != nil {
				list = append(list, ReplyTool)
			}
			grantedTools = list
		}
		agents = append(agents, map[string]any{
			"name":         own.Name,
			"conversation": string(row.Conversation),
			"state":        state,
			"model":        row.Model,
			"location":     row.Location,
			"tools":        grantedTools,
			"archived":     own.Archived,
		})
	}
	if tools == nil {
		return map[string]any{"agents": agents}, nil
	}
	allOffered := make([]OfferedTool, 0, len(tools.Direct)+len(tools.Codemode)+len(tools.Namespaces))
	allOffered = append(allOffered, tools.Direct...)
	allOffered = append(allOffered, tools.Codemode...)
	allOffered = append(allOffered, tools.Namespaces...)
	return map[string]any{
		"agents": agents,
		"tools":  allOffered,
	}, nil
}

// OfferedTool is a tool or code-mode namespace the main agent may give a subagent.
type OfferedTool struct {
	Name  string `json:"name"`
	About string `json:"about"`
}

// OfferedTools categorizes the tools the main agent offers.
type OfferedTools struct {
	Direct     []OfferedTool
	Codemode   []OfferedTool
	Namespaces []OfferedTool
}

// Offered returns the direct tools, codemode tool, and code-mode namespaces
// the calling agent may give to subagents.
func Offered(ctx context.Context, api durable.ToolExecutionApi) (OfferedTools, error) {
	agent, err := api.Agent(ctx)
	if err != nil {
		return OfferedTools{}, err
	}
	var direct []OfferedTool
	var codemode []OfferedTool
	for _, t := range agent.Tools {
		if t == nil || t.Name == SubagentTool {
			continue
		}
		item := OfferedTool{Name: t.Name, About: FirstSentence(t.Description)}
		if t.Name == durablecodemode.ToolName {
			codemode = append(codemode, item)
		} else {
			direct = append(direct, item)
		}
	}
	nsByTool := durablecodemode.NamespacesOf(agent.Extensions)
	seenNS := make(map[string]bool)
	var namespaces []OfferedTool
	for _, c := range agent.Callable {
		if c == nil {
			continue
		}
		if ns := nsByTool[c.Name]; ns != nil && !seenNS[ns.Name] {
			seenNS[ns.Name] = true
			namespaces = append(namespaces, OfferedTool{
				Name:  ns.Name,
				About: FirstSentence(ns.Description),
			})
		}
	}
	return OfferedTools{
		Direct:     direct,
		Codemode:   codemode,
		Namespaces: namespaces,
	}, nil
}

// Granted computes the concrete tool list a subagent receives given allowlist
// (`hasAllowed == false` means null/unrestricted, everything offered).
func Granted(allowed []string, hasAllowed bool, tools OfferedTools, reply bool) []string {
	filter := func(items []OfferedTool) []string {
		out := make([]string, 0, len(items))
		for _, item := range items {
			if !hasAllowed || slices.Contains(allowed, item.Name) {
				out = append(out, item.Name)
			}
		}
		return out
	}
	namespaces := filter(tools.Namespaces)
	hasCodemode := len(tools.Codemode) > 0 && (!hasAllowed || slices.Contains(allowed, durablecodemode.ToolName) || len(namespaces) > 0)

	result := filter(tools.Direct)
	if hasCodemode {
		result = append(result, durablecodemode.ToolName)
	}
	result = append(result, namespaces...)
	result = append(result, SubagentTool)
	if reply {
		result = append(result, ReplyTool)
	}
	return result
}

// Recognized filters allowlist selectors to those matching a direct tool,
// codemode, or namespace offered by the main agent.
func Recognized(allowed []string, tools OfferedTools) []string {
	known := make(map[string]bool, len(tools.Direct)+len(tools.Codemode)+len(tools.Namespaces))
	for _, t := range tools.Direct {
		known[t.Name] = true
	}
	for _, t := range tools.Codemode {
		known[t.Name] = true
	}
	for _, t := range tools.Namespaces {
		known[t.Name] = true
	}
	out := make([]string, 0, len(allowed))
	for _, name := range allowed {
		if known[name] {
			out = append(out, name)
		}
	}
	return out
}

var sentenceEndPattern = regexp.MustCompile(`\.(\s|$)`)

// FirstSentence returns the first sentence of a tool or namespace description.
func FirstSentence(text string) string {
	loc := sentenceEndPattern.FindStringIndex(text)
	if loc == nil {
		return text
	}
	return text[:loc[0]+1]
}
