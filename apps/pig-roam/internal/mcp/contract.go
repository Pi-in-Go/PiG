package mcp

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamauth"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// McpServerID is an MCP server thing's id.
// Upstream: apps/p4/plugins/mcp/contract.ts:179.
type McpServerID = string

// Schemas matching upstream apps/p4/plugins/mcp/contract.ts.
var (
	McpServerIDSchema = contracts.Str()

	// McpURLSchema validates an MCP server's http/https URL.
	McpURLSchema = contracts.Str(contracts.Min(1), contracts.Max(2048), contracts.Pattern(`^https?://\S+$`))

	// CommandSchema validates a stdio command word (no control chars).
	CommandSchema = contracts.Str(contracts.Min(1), contracts.Max(4096), contracts.Pattern(`^[^\x00-\x1f\x7f]+$`))

	// ArgumentSchema validates one stdio argument (no NUL bytes).
	ArgumentSchema = contracts.Str(contracts.Max(4096), contracts.Pattern(`^[^\x00]*$`))

	// FolderPathSchema validates a full folder path on the machine.
	FolderPathSchema = base.MachinePathSchema

	// McpTransportSchema validates how Pi reaches an MCP server ("http" or "stdio").
	McpTransportSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(
			contracts.Prop("kind", contracts.Lit("http")),
			contracts.Prop("url", McpURLSchema),
		),
		contracts.Obj(
			contracts.Prop("kind", contracts.Lit("stdio")),
			contracts.Prop("command", CommandSchema),
			contracts.Prop("args", contracts.Arr(ArgumentSchema, contracts.Max(256))),
			optProp("folder", FolderPathSchema),
		),
	})

	// McpStatusSchema validates the connection status union.
	McpStatusSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(
			contracts.Prop("kind", contracts.Lit("connecting")),
			contracts.Prop("problem", contracts.Union([]contracts.Schema{ProblemSchema, contracts.Nul()})),
		),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("connected"))),
		contracts.Obj(
			contracts.Prop("kind", contracts.Lit("signIn")),
			contracts.Prop("problem", ProblemSchema),
		),
		contracts.Obj(
			contracts.Prop("kind", contracts.Lit("failed")),
			contracts.Prop("problem", ProblemSchema),
		),
	})

	// McpToolSchema validates a listed MCP tool summary.
	McpToolSchema = contracts.Obj(
		contracts.Prop("name", contracts.Str()),
		contracts.Prop("title", contracts.Str()),
		contracts.Prop("description", contracts.Str()),
	)

	// McpToolCallSchema validates a `call` method input.
	McpToolCallSchema = contracts.Obj(
		contracts.Prop("tool", contracts.Str(contracts.Min(1), contracts.Max(1024))),
		contracts.Prop("arguments", contracts.Map(contracts.Unknown())),
	)

	// McpServerInputV1Schema validates v1 make input.
	McpServerInputV1Schema = contracts.Obj(
		contracts.Prop("transport", McpTransportSchema),
	)

	// McpServerInputSchema validates v4 make input (with optional sign-in source).
	McpServerInputSchema = contracts.Obj(
		contracts.Prop("transport", McpTransportSchema),
		optProp("source", contracts.Str(contracts.Min(1), contracts.Max(200))),
	)
)

// McpTransport describes how Pi's server reaches an MCP server.
// Upstream: apps/p4/plugins/mcp/contract.ts:44-47.
type McpTransport struct {
	Kind    string           `json:"kind"` // "http" | "stdio"
	URL     string           `json:"url,omitempty"`
	Command string           `json:"command,omitempty"`
	Args    []string         `json:"args,omitempty"`
	Folder  *base.FolderPath `json:"folder,omitempty"`
}

// McpStatus describes an MCP server connection's current state.
// Upstream: apps/p4/plugins/mcp/contract.ts:57-62.
type McpStatus struct {
	Kind    string   `json:"kind"` // "connecting" | "connected" | "signIn" | "failed"
	Problem *Problem `json:"problem,omitempty"`
}

// McpTool is the summary of one tool listed by an MCP server.
// Upstream: apps/p4/plugins/mcp/contract.ts:68.
type McpTool struct {
	Name        string `json:"name"`
	Title       string `json:"title"`
	Description string `json:"description"`
}

// McpToolCall is the input to `McpServerKind`'s `call` method.
// Upstream: apps/p4/plugins/mcp/contract.ts:74.
type McpToolCall struct {
	Tool      string         `json:"tool"`
	Arguments map[string]any `json:"arguments"`
}

// McpServerInput is the make input for `McpServerKind` (v4).
// Upstream: apps/p4/plugins/mcp/contract.ts:80.
type McpServerInput struct {
	Transport McpTransport `json:"transport"`
	Source    string       `json:"source,omitempty"`
}

// McpSourceLabel is the Read state `source` when non-null.
type McpSourceLabel struct {
	Label contracts.MessageData `json:"label"`
}

// McpServerKind is the evolved `pi.mcp.server` v4 ThingKind (v1 -> v2 -> v3 -> v4).
// Upstream: apps/p4/plugins/mcp/contract.ts:91-177.
var McpServerKind = mustDefineMcpServerKind()

func mustDefineMcpServerKind() *things.ThingKind {
	readMsg := Message("tickRead")
	useMsg := Message("tickUse")
	editMsg := Message("tickEdit")

	v1, err := things.DefineThing(PluginID("server"), things.ThingDeclaration{
		Version: 1,
		Makers:  things.MakersPeople,
		State: map[string]contracts.Schema{
			"transport": contracts.Union([]contracts.Schema{McpTransportSchema, contracts.Nul()}),
			"status":    McpStatusSchema,
			"tools": contracts.Arr(contracts.Obj(
				contracts.Prop("name", contracts.Str()),
				contracts.Prop("title", contracts.Str()),
				contracts.Prop("description", contracts.Str()),
				contracts.Prop("inputSchema", contracts.Unknown()),
			)),
		},
		Methods: map[string]*contracts.Method{
			"setTransport": contracts.NewMethod(contracts.Obj(contracts.Prop("transport", McpTransportSchema)), contracts.Nul()),
			"reconnect":    contracts.NewMethod(contracts.Schema{}, contracts.Nul()),
			"call":         contracts.NewMethod(McpToolCallSchema, contracts.Unknown()),
		},
		Ticks: map[string]things.TickDeclaration{
			"read": {Label: &readMsg, Gives: []string{"status", "tools"}, For: things.TickForAll},
			"use":  {Label: &useMsg, For: things.TickForAgents, Gives: []string{"read", "call"}},
			"edit": {Label: &editMsg, For: things.TickForPeople, Gives: []string{"read", "transport", "setTransport", "reconnect"}},
		},
		DefaultTicks: things.DefaultTicks{
			Everyone: []string{"read"},
			Agents:   []string{"use"},
		},
		Input: &McpServerInputV1Schema,
	})
	if err != nil {
		panic(fmt.Sprintf("mcp: define McpServerV1: %v", err))
	}

	v2, err := v1.Evolve(func(e *things.ThingEditor) *things.ThingEditor {
		return e.
			State("tools", contracts.Arr(McpToolSchema)).
			AddState("inputSchemas", contracts.Map(contracts.Unknown())).
			AddState("signedIn", contracts.Bool()).
			AddMethod("startSignIn", contracts.Obj(contracts.Prop("method", contracts.Str(contracts.Min(1), contracts.Max(100)))), roamauth.AttemptIDSchema).
			AddMethod("signIn", contracts.Obj(contracts.Prop("attempt", roamauth.AttemptIDSchema)), contracts.Nul()).
			AddMethod("signOut", contracts.Obj(), contracts.Nul()).
			ChangeTick("use", things.TickChangeSpec{HasGives: true, Gives: []string{"read", "inputSchemas", "call"}}).
			ChangeTick("edit", things.TickChangeSpec{HasGives: true, Gives: []string{
				"read", "transport", "signedIn", "setTransport", "reconnect", "startSignIn", "signIn", "signOut",
			}})
	}, things.KindData{Input: &McpServerInputV1Schema})
	if err != nil {
		panic(fmt.Sprintf("mcp: evolve McpServerV2: %v", err))
	}

	v3, err := v2.Evolve(func(e *things.ThingEditor) *things.ThingEditor {
		return e.
			AddState("instructions", contracts.Str()).
			AddState("outputSchemas", contracts.Map(contracts.Unknown())).
			ChangeTick("use", things.TickChangeSpec{HasGives: true, Gives: []string{
				"read", "inputSchemas", "outputSchemas", "instructions", "call",
			}})
	})
	if err != nil {
		panic(fmt.Sprintf("mcp: evolve McpServerV3: %v", err))
	}

	v4, err := v3.Evolve(func(e *things.ThingEditor) *things.ThingEditor {
		return e.
			AddState("source", contracts.Union([]contracts.Schema{
				contracts.Nul(),
				contracts.Obj(contracts.Prop("label", contracts.MessageSchema)),
			})).
			ChangeTick("read", things.TickChangeSpec{HasGives: true, Gives: []string{"status", "tools", "source"}})
	}, things.KindData{Input: &McpServerInputSchema})
	if err != nil {
		panic(fmt.Sprintf("mcp: evolve McpServerV4: %v", err))
	}
	return v4
}

func transportToJSON(t *McpTransport) delta.JsonValue {
	if t == nil {
		return nil
	}
	switch t.Kind {
	case "http":
		return delta.JsonObjectOf("kind", "http", "url", t.URL)
	case "stdio":
		args := make([]any, len(t.Args))
		for i, a := range t.Args {
			args[i] = a
		}
		obj := delta.JsonObjectOf("kind", "stdio", "command", t.Command, "args", args)
		if t.Folder != nil && *t.Folder != "" {
			obj.Set("folder", string(*t.Folder))
		}
		return obj
	default:
		return nil
	}
}

func transportFromJSON(v delta.JsonValue) (*McpTransport, bool) {
	obj, ok := v.(*delta.JsonObject)
	if !ok || obj == nil {
		return nil, false
	}
	kind, _ := obj.Value("kind").(string)
	switch kind {
	case "http":
		u, _ := obj.Value("url").(string)
		return &McpTransport{Kind: "http", URL: u}, true
	case "stdio":
		cmd, _ := obj.Value("command").(string)
		rawArgs, _ := obj.Value("args").([]any)
		args := make([]string, 0, len(rawArgs))
		for _, a := range rawArgs {
			if s, ok := a.(string); ok {
				args = append(args, s)
			}
		}
		t := &McpTransport{Kind: "stdio", Command: cmd, Args: args}
		if f, ok := obj.Value("folder").(string); ok && f != "" {
			fp := base.FolderPath(f)
			t.Folder = &fp
		}
		return t, true
	default:
		return nil, false
	}
}

func statusToJSON(s McpStatus) *delta.JsonObject {
	obj := delta.JsonObjectOf("kind", s.Kind)
	switch s.Kind {
	case "connecting":
		obj.Set("problem", problemToJSON(s.Problem))
	case "signIn", "failed":
		if s.Problem != nil {
			obj.Set("problem", problemToJSON(s.Problem))
		}
	}
	return obj
}

func toolToJSON(t McpTool) *delta.JsonObject {
	return delta.JsonObjectOf(
		"name", t.Name,
		"title", t.Title,
		"description", t.Description,
	)
}
