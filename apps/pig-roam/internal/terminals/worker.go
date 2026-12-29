package terminals

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamapi"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/durable"
)

// WorkerFacet installs the terminal namespace for every conversation. The
// session belongs to the worker; the open harness can change between calls.
func WorkerFacet() host.Facet {
	return roamapi.DefineFacet(func(h host.FacetHost, _ host.FacetSelf) error {
		return roamapi.Contribute(h, PluginID("agent"), func(self host.StoreSelf) error {
			runtime, _ := self.Registry(base.EraseRegistry(base.WorkerRuntimeRegistry)).Value().(*base.WorkerRuntime)
			if runtime == nil {
				return fmt.Errorf("terminals: worker runtime unavailable")
			}
			open := self.Registry(base.EraseRegistry(harness.SessionHarnessRegistry))
			ext := WorkerExtension(workerClient{session: runtime.Session, host: runtime.Host}, func() harness.OpenHarness {
				current, _ := open.Value().(harness.OpenHarness)
				return current
			})
			self.Contribute(base.EraseRegistry(harness.HarnessPluginsRegistry), []harness.HarnessPluginExtension{{Extension: ext}})
			return nil
		})
	})
}

// WorkerExtension binds the session's tool client to the calling conversation.
// In particular, a closed harness means there is nowhere to open a new window;
// listing and operating existing windows do not depend on a working directory.
func WorkerExtension(client ToolsClient, current func() harness.OpenHarness) *durable.Extension {
	part := BuildWorkerTools(func(ctx context.Context, conversation durable.ConversationId) (*harness.Location, error) {
		open := current()
		if open == nil {
			return nil, nil
		}
		return open.Location(ctx, harness.ConversationKeyOf(conversation))
	}, client)
	ext := &durable.Extension{
		Name:      PluginID("agent"),
		Namespace: &durable.ToolNamespace{Name: part.NamespaceName, Description: part.NamespaceDescription},
		Tools:     make([]*durable.ToolRegistration, 0, len(part.Tools)),
	}
	for _, tool := range part.Tools {
		parameters, answer := toolSchemas(tool.Name)
		registration := &durable.ToolRegistration{
			ToolSchema:             ai.ToolSchema{Name: tool.Name, Description: tool.Description, Parameters: schemaObject(parameters)},
			StructuredOutputSchema: schemaObject(answer),
			Replay:                 durable.ToolReplay(tool.Replay),
			Execute: func(ctx context.Context, args any, api durable.ToolExecutionApi) (durable.ToolExecutionResult, error) {
				input, ok := args.(map[string]any)
				if !ok {
					var err error
					input, err = durable.FromJsonValue[map[string]any](args)
					if err != nil {
						return durable.ToolExecutionResult{}, err
					}
				}
				result, err := tool.Execute(ctx, input, WorkerToolAPI{
					ConversationID: api.ConversationId(), TaskID: strconv.FormatInt(int64(api.TaskId()), 10),
					Memo: api,
				})
				if err != nil {
					return durable.ToolExecutionResult{}, err
				}
				return workerAnswer(result)
			},
		}
		ext.Tools = append(ext.Tools, harness.InstalledTool(harness.HarnessTool{ToolRegistration: registration}))
	}
	return ext
}

func workerAnswer(result WorkerToolResult) (durable.ToolExecutionResult, error) {
	// Capture's optional fields are typed pointers in the tool client. Missing
	// fields must be absent, not null, for the structured answer schema.
	if capture, ok := result.StructuredOutput.(map[string]any); ok {
		if foreground, ok := capture["foreground"].(*string); ok && foreground == nil {
			delete(capture, "foreground")
		}
		if exit, ok := capture["exitCode"].(*int); ok && exit == nil {
			delete(capture, "exitCode")
		}
	}
	value, err := durable.ToJsonValue(result.StructuredOutput)
	if err != nil {
		return durable.ToolExecutionResult{}, err
	}
	answer := durable.ToolExecutionResult{
		Output:           []ai.ToolResultMessageContent{ai.TextContent{Text: result.Text}},
		StructuredOutput: value, HasStructuredOutput: true,
	}
	if used := result.Details; used != nil {
		answer.HasDetails = true
		answer.Details = delta.JsonObjectOf("terminal", string(used.Terminal), "window", used.Window)
	}
	return answer, nil
}

// Chord contracts and Durable both use JSON Schema. Convert the ordered Chord
// nodes once at registration, not at every invocation.
func schemaObject(s contracts.Schema) map[string]any {
	raw, err := json.Marshal(s.Node)
	if err != nil {
		panic(err)
	}
	var value map[string]any
	if err := json.Unmarshal(raw, &value); err != nil {
		panic(err)
	}
	return value
}

func toolSchemas(name string) (contracts.Schema, contracts.Schema) {
	window := contracts.Prop("window", roamapi.Described(WindowNameSchema, "The window's number (1, 2, ...) or the name it was opened with."))
	withWait := func(fields ...contracts.Property) contracts.Schema {
		return contracts.Obj(append(fields,
			optProp("wait", roamapi.Described(contracts.OneOf("quiet", "exit", "none"), "Wait for quiet output, program exit, or nothing. Ignored when match is given.")),
			optProp("match", roamapi.Described(contracts.Str(contracts.Min(1), contracts.Max(1000)), "Wait for new output matching this multiline JavaScript regular expression.")),
			optProp("ignoreCase", roamapi.Described(contracts.Bool(), "Match regardless of case.")),
			optProp("timeout", roamapi.Described(contracts.Num(contracts.Min(0), contracts.Max(MaxTimeoutS)), "Maximum seconds to wait. On timeout the answer has the output so far.")),
		)...)
	}
	switch name {
	case OpenTool:
		return withWait(
			optProp("name", roamapi.Described(TerminalNameSchema, "A short name for the window; window takes it later.")),
			optProp("cwd", roamapi.Described(contracts.Str(contracts.Min(1), contracts.Max(4096)), "Starting folder, absolute or relative to your working directory.")),
			optProp("command", roamapi.Described(contracts.Str(contracts.Min(1), contracts.Max(64*1024)), "A command line typed once the shell is ready.")),
		), ReadAnswerSchema
	case SendTool:
		return withWait(window, contracts.Prop("keys", roamapi.Described(contracts.Arr(contracts.Str(contracts.Max(64*1024)), contracts.Min(1)), "Key names and literal texts to type in order."))), ReadAnswerSchema
	case ReadTool:
		return withWait(window), ReadAnswerSchema
	case CaptureTool:
		return contracts.Obj(window, optProp("scrollback", roamapi.Described(contracts.Int(contracts.Min(0), contracts.Max(100_000)), "Lines before the screen to put first (default 0)."))), CaptureAnswerSchema
	case ListTool:
		return contracts.Obj(), ListAnswerSchema
	case CloseTool:
		return contracts.Obj(window), CloseAnswerSchema
	default:
		panic("terminals: no schema for " + name)
	}
}

// A tool uses the worker's host and principal, with the calling task's
// cancellation. No terminal reference lives beyond the Chord scope.
type workerClient struct {
	session base.SessionId
	host    host.Host
}

func workerCall[T any](ctx context.Context, client workerClient, method string, args map[string]any) (T, error) {
	return roamapi.Chord(roamapi.WithChordHost(client.host, ctx), func(c host.Ctx) (T, error) {
		var zero T
		ref, err := c.Get(TerminalToolsContract, delta.JsonObjectOf("session", string(client.session)), host.GetOptions{})
		if err != nil {
			return zero, err
		}
		params, err := durable.ToJsonObject(args)
		if err != nil {
			return zero, err
		}
		value, err := ref.Call(method, params, c)
		if err != nil {
			return zero, err
		}
		return durable.FromJsonValue[T](value)
	})
}

func workerTarget(target WindowTarget) *delta.JsonObject {
	if target.Kind == "terminal" {
		return delta.JsonObjectOf("kind", "terminal", "terminal", string(target.Terminal))
	}
	if target.WindowNum != nil {
		return delta.JsonObjectOf("kind", "window", "window", *target.WindowNum)
	}
	return delta.JsonObjectOf("kind", "window", "window", *target.WindowName)
}

func (c workerClient) List(ctx context.Context) ([]ListedWindow, error) {
	answer, err := workerCall[struct {
		Windows []ListedWindow `json:"windows"`
	}](ctx, c, "list", map[string]any{})
	return answer.Windows, err
}

func (c workerClient) Open(ctx context.Context, args ToolsOpenArgs) (ToolRead, error) {
	params := map[string]any{"key": args.Key, "location": args.Location}
	if args.Name != nil {
		params["name"] = *args.Name
	}
	if args.Command != nil {
		params["command"] = *args.Command
	}
	return c.readCall(ctx, "open", params, nil, args.Wait)
}

func (c workerClient) Send(ctx context.Context, args ToolsSendArgs) (ToolRead, error) {
	params := map[string]any{"key": args.Key, "target": workerTarget(args.Target), "keys": args.Keys}
	return c.readCall(ctx, "send", params, args.From, args.Wait)
}

func (c workerClient) Read(ctx context.Context, target WindowTarget, from *int, wait *TerminalWait) (ToolRead, error) {
	return c.readCall(ctx, "read", map[string]any{"target": workerTarget(target)}, from, wait)
}

func (c workerClient) readCall(ctx context.Context, method string, params map[string]any, from *int, wait *TerminalWait) (ToolRead, error) {
	if from != nil {
		params["from"] = *from
	}
	if wait != nil {
		// The match variant requires ignoreCase even when false.
		if wait.Until == "match" {
			params["wait"] = delta.JsonObjectOf("until", wait.Until, "timeoutMs", wait.TimeoutMs, "pattern", wait.Pattern, "ignoreCase", wait.IgnoreCase)
		} else {
			params["wait"] = wait
		}
	}
	return workerCall[ToolRead](ctx, c, method, params)
}

func (c workerClient) Cursor(ctx context.Context, target WindowTarget) (TerminalId, int, error) {
	answer, err := workerCall[readStartMemo](ctx, c, "cursor", map[string]any{"target": workerTarget(target)})
	return answer.Terminal, answer.Offset, err
}

func (c workerClient) Capture(ctx context.Context, target WindowTarget, scrollback int) (ToolWindow, string, error) {
	type capture struct {
		ToolWindow
		Output string `json:"output"`
	}
	answer, err := workerCall[capture](ctx, c, "capture", map[string]any{"target": workerTarget(target), "scrollback": scrollback})
	return answer.ToolWindow, answer.Output, err
}

func (c workerClient) Close(ctx context.Context, key string, target WindowTarget) (int, TerminalId, error) {
	answer, err := workerCall[UsedTerminal](ctx, c, "close", map[string]any{"key": key, "target": workerTarget(target)})
	return answer.Window, answer.Terminal, err
}
