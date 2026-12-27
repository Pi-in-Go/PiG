package coding

// Ports .upstream/v0.99.1/packages/coding-agent/test/suite/agent-session-tool-orchestration.test.ts (3 cases).
// Case 2 ("registers codemode and tool_search inactive until they are named", :115-131) is
// TestSessionToolOrchestrationRegistersCodemodeAndToolSearchInactiveUntilNamed (session_tool_orchestration_builtin_extensions_test.go)
// over the native builtin:codemode and builtin:tool-search extensions. TestToolsWithDefaultActiveFalseAreActiveOnlyWhenNamed guards the same rule with synthetic tools.

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/agent"
	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/coding/extension/builtin/codemode"
	"github.com/Pi-in-Go/PiG/coding/extension/host/inproc"
	icodingagent "github.com/Pi-in-Go/PiG/internal/codingagent"
)

func orchestrationTool(name, description string, definition extension.ToolDefinition) extension.RegisteredTool {
	definition.Name, definition.Label, definition.Description = name, name, description
	if definition.Parameters == nil {
		definition.Parameters = json.RawMessage(`{"type":"object","properties":{}}`)
	}
	return extension.RegisteredTool{Definition: definition}
}

func textOutcome(outcome extension.AgentToolCallOutcome) string {
	result := outcome.Result
	if len(result.Content) == 0 {
		return ""
	}
	text, _ := result.Content[0].(ai.TextContent)
	return text.Text
}

// orchestratorExtension is upstream's `orchestratorExtension` (:14-53): a tool that calls other tools, built only on the extension API.
func orchestratorExtension(toolCalls *[]string, mu *sync.Mutex) extension.Extension {
	echo := orchestrationTool("echo", "Echo text.", extension.ToolDefinition{
		Parameters: json.RawMessage(`{"type":"object","properties":{"text":{"type":"string"}},"required":["text"]}`),
		Execute: func(_ context.Context, _ string, params json.RawMessage, _ extension.AgentToolUpdateCallback) (extension.AgentToolResult, error) {
			var input struct{ Text string }
			_ = json.Unmarshal(params, &input)
			return textResult("echo: " + input.Text), nil
		},
	})
	helper := orchestrationTool("helper", "Only reachable from other tools.", extension.ToolDefinition{
		Exposure: extension.ToolExposureCodemode,
		Execute: func(context.Context, string, json.RawMessage, extension.AgentToolUpdateCallback) (extension.AgentToolResult, error) {
			return textResult("helped"), nil
		},
	})
	runTools := orchestrationTool("run_tools", "Runs tools.", extension.ToolDefinition{
		Exposure: extension.ToolExposureModelOnly,
		PrepareLoadout: func(loadout extension.ToolLoadout) *extension.ToolLoadoutChanges {
			names := make([]string, len(loadout.Callable))
			for i, tool := range loadout.Callable {
				names[i] = tool.Name
			}
			return &extension.ToolLoadoutChanges{
				Descriptions:       map[string]string{"run_tools": "Runs tools: " + strings.Join(names, ", "), "echo": "Echo text (also callable from run_tools)."},
				HiddenDeclarations: []string{"echo"},
			}
		},
		Execute: func(ctx context.Context, _ string, _ json.RawMessage, _ extension.AgentToolUpdateCallback) (extension.AgentToolResult, error) {
			tc := extension.ToolContextFromContext(ctx)
			helperOutcome, err := tc.ExecuteTool("helper", map[string]any{}, nil)
			if err != nil {
				return extension.AgentToolResult{}, err
			}
			echoOutcome, err := tc.ExecuteTool("echo", map[string]any{"text": "hi"}, nil)
			if err != nil {
				return extension.AgentToolResult{}, err
			}
			selfOutcome, err := tc.ExecuteTool("run_tools", map[string]any{}, nil)
			if err != nil {
				return extension.AgentToolResult{}, err
			}
			return textResult(strings.Join([]string{textOutcome(helperOutcome), textOutcome(echoOutcome), textOutcome(selfOutcome)}, " | ")), nil
		},
	})
	return extension.Extension{
		Tools:     map[string]extension.RegisteredTool{"echo": echo, "helper": helper, "run_tools": runTools},
		ToolOrder: []string{"echo", "helper", "run_tools"},
		Handlers: map[string][]extension.HandlerFn{"tool_call": {func(args ...any) (any, error) {
			event := args[0].(extension.CustomToolCallEvent)
			parent := event.ParentToolCallID
			if parent == "" {
				parent = "top"
			}
			mu.Lock()
			*toolCalls = append(*toolCalls, event.ToolName+":"+parent)
			mu.Unlock()
			return nil, nil
		}}},
	}
}

func newOrchestrationSession(t *testing.T, ext extension.Extension) (*Session, virtualFaux) {
	t.Helper()
	services := newTestServices(t)
	// The configured provider is registered first: registering it after the scripted one would replace faux-1 with the configured model.
	configureFauxAuth(t, services)
	faux := ai.NewFauxProvider(ai.FauxConfig{ProviderID: "faux", Model: "faux-1"})
	if err := services.ModelRuntime().RegisterNativeProvider(faux.Provider()); err != nil {
		t.Fatal(err)
	}
	runner := inproc.NewRunner([]extension.Extension{ext}, t.TempDir())
	session, err := NewSession(services, SessionOptions{Model: services.ModelRuntime().GetModel("faux", "faux-1"), Runner: runner, SkipBuiltinTools: true})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	eventsCh := session.Events()
	go func() {
		defer close(done)
		for event := range eventsCh {
			AcknowledgeEvent(event)
		}
	}()
	t.Cleanup(func() { _ = session.Close(); <-done })
	if err := session.BindExtensions(t.Context(), ExtensionBindings{}); err != nil {
		t.Fatal(err)
	}
	return session, faux
}

func toolResultOf(t *testing.T, session *Session) *agent.ToolResultMessage {
	t.Helper()
	for _, message := range session.Messages() {
		if message.ToolResult != nil {
			return message.ToolResult
		}
	}
	t.Fatal("no tool result")
	return nil
}

// upstream agent-session-tool-orchestration.test.ts:62-113
func TestSessionToolOrchestrationSupportsToolsThatCallOtherToolsUnderAnyNameThroughTheExtensionAPI(t *testing.T) {
	var toolCalls []string
	var mu sync.Mutex
	session, faux := newOrchestrationSession(t, orchestratorExtension(&toolCalls, &mu))

	assertEqual(t, "active tools", session.ActiveToolNames(), []string{"echo", "run_tools"})
	assertEqual(t, "callable tools", session.CallableToolNames(), []string{"echo", "helper"})
	description := func(name string) string {
		for _, tool := range session.Agent().Tools() {
			if tool.Name() == name {
				return tool.Schema().Description
			}
		}
		return ""
	}
	if got := description("run_tools"); got != "Runs tools: echo, helper" {
		t.Fatalf("run_tools description = %q", got)
	}
	if got := description("echo"); got != "Echo text (also callable from run_tools)." {
		t.Fatalf("echo description = %q", got)
	}

	var requestTools [][]string
	faux.SetResponses([]ai.FauxResponseStep{
		ai.FauxFactoryStep(func(request ai.TranscriptContext, _ ai.StreamOptions, _ *ai.FauxProviderState, _ *ai.Model) (ai.AssistantMessage, error) {
			var names []string
			for _, tool := range ai.GetCurrentTools(request.Messages()) {
				names = append(names, tool.Name)
			}
			requestTools = append(requestTools, names)
			return ai.FauxResponse{Content: []ai.FauxContentBlock{ai.FauxToolCall("run_tools", map[string]any{}, &ai.FauxToolCallOptions{ID: ""})}, StopReason: "toolUse"}.AssistantMessage(), nil
		}),
		fauxText("done"),
	})
	if err := session.Prompt(t.Context(), "go"); err != nil {
		t.Fatal(err)
	}

	// echo stays active, but its declaration is left out of requests.
	assertEqual(t, "request tools", requestTools, [][]string{{"run_tools"}})
	result := toolResultOf(t, session)
	if len(result.Content) != 1 || result.Content[0] != (ai.TextContent{Text: "helped | echo: hi | Tool run_tools not found"}) {
		t.Fatalf("content = %+v", result.Content)
	}
	parent := result.ToolCallID
	assertEqual(t, "tool_call events", toolCalls, []string{"run_tools:top", "helper:" + parent, "echo:" + parent})
	if result.NestedCalls == nil {
		t.Fatal("the tool result has no nestedCalls")
	}
	type row struct {
		id, name string
		status   ai.NestedToolCallStatus
	}
	var rows []row
	for _, call := range result.NestedCalls.Calls {
		rows = append(rows, row{call.ID, call.Name, call.Status})
	}
	want := []row{{parent + "/1", "helper", ai.NestedToolCallOK}, {parent + "/2", "echo", ai.NestedToolCallOK}, {parent + "/3", "run_tools", ai.NestedToolCallError}}
	assertEqual(t, "nested calls", rows, want)
	// The record is persisted with the session.
	var persisted *agent.ToolResultMessage
	for _, entry := range session.Inner().GetBranch() {
		if message, ok := entry.(icodingagent.MessageEntry); ok && message.Message.ToolResult != nil {
			persisted = message.Message.ToolResult
			break
		}
	}
	if persisted == nil || !reflect.DeepEqual(persisted.NestedCalls, result.NestedCalls) {
		t.Fatalf("persisted nestedCalls = %+v, want %+v", persisted, result.NestedCalls)
	}
}

// upstream agent-session-tool-orchestration.test.ts:133-144
func TestSessionToolOrchestrationLeavesResultsWithoutNestedCallsUnchanged(t *testing.T) {
	var toolCalls []string
	var mu sync.Mutex
	session, faux := newOrchestrationSession(t, orchestratorExtension(&toolCalls, &mu))
	faux.SetResponses([]ai.FauxResponseStep{
		ai.FauxStaticStep(ai.FauxResponse{Content: []ai.FauxContentBlock{ai.FauxToolCall("echo", map[string]any{"text": "x"}, &ai.FauxToolCallOptions{ID: ""})}, StopReason: "toolUse"}),
		fauxText("done"),
	})
	if err := session.Prompt(t.Context(), "go"); err != nil {
		t.Fatal(err)
	}
	result := toolResultOf(t, session)
	raw, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if result.NestedCalls != nil || strings.Contains(string(raw), "nestedCalls") {
		t.Fatalf("a result without nested calls carries nestedCalls: %s", raw)
	}
}

// Go guard for the rule of agent-session-tool-orchestration.test.ts:115-131 (case 2, pending on family 8's codemode and tool-search
// extensions) and agent-session.ts:3507-3519 (_isDeclarable, _isActivatedOnRegistration): a tool with defaultActive false is not
// active on registration; naming it in the allowed tools activates it. `direct` and `model-only` tools are declarable; `codemode`,
// `deferred` and `hidden` tools are never activated.
func TestToolsWithDefaultActiveFalseAreActiveOnlyWhenNamed(t *testing.T) {
	define := func(name string, exposure extension.ToolExposure, defaultActive *bool) extension.RegisteredTool {
		return orchestrationTool(name, name, extension.ToolDefinition{Exposure: exposure, DefaultActive: defaultActive, Execute: func(context.Context, string, json.RawMessage, extension.AgentToolUpdateCallback) (extension.AgentToolResult, error) {
			return textResult(name), nil
		}})
	}
	inactive := false
	ext := extension.Extension{
		Tools: map[string]extension.RegisteredTool{
			"plain": define("plain", "", nil), "lazy": define("lazy", extension.ToolExposureDirect, &inactive), "modelonly": define("modelonly", extension.ToolExposureModelOnly, nil),
			"script": define("script", extension.ToolExposureCodemode, nil), "search": define("search", extension.ToolExposureDeferred, nil), "gone": define("gone", extension.ToolExposureHidden, nil),
		},
		ToolOrder: []string{"plain", "lazy", "modelonly", "script", "search", "gone"},
	}
	session, _ := newOrchestrationSession(t, ext)
	assertEqual(t, "active by default", session.ActiveToolNames(), []string{"plain", "modelonly"})
	assertEqual(t, "callable", session.CallableToolNames(), []string{"plain", "script", "search"})

	session.SetActiveToolsByName([]string{"lazy", "script", "gone", "unknown"})
	// Unknown and hidden names are ignored; a codemode tool named explicitly is active, and stays callable.
	assertEqual(t, "active after naming", session.ActiveToolNames(), []string{"lazy", "script"})
	assertEqual(t, "callable after naming", session.CallableToolNames(), []string{"lazy", "script", "search"})
}

// Pi 1.1.0 types.ts:454 and nested-tool-calls.ts:246: the outcome a tool gets from executeTool carries how long the nested tool's execute() took
// (agent-loop.ts runToolCall), and none when the nested call did not run (an unknown tool).
func TestSessionExecuteToolOutcomeCarriesDurationMs(t *testing.T) {
	var timed, missing *int64
	slow := orchestrationTool("slow", "Sleeps.", extension.ToolDefinition{
		Exposure: extension.ToolExposureCodemode,
		Execute: func(context.Context, string, json.RawMessage, extension.AgentToolUpdateCallback) (extension.AgentToolResult, error) {
			time.Sleep(30 * time.Millisecond)
			return textResult("slept"), nil
		},
	})
	caller := orchestrationTool("caller", "Calls other tools.", extension.ToolDefinition{
		Execute: func(ctx context.Context, _ string, _ json.RawMessage, _ extension.AgentToolUpdateCallback) (extension.AgentToolResult, error) {
			tc := extension.ToolContextFromContext(ctx)
			outcome, err := tc.ExecuteTool("slow", map[string]any{}, nil)
			if err != nil {
				return extension.AgentToolResult{}, err
			}
			timed = outcome.DurationMs
			outcome, err = tc.ExecuteTool("nope", map[string]any{}, nil)
			if err != nil {
				return extension.AgentToolResult{}, err
			}
			missing = outcome.DurationMs
			return textResult("called"), nil
		},
	})
	session, faux := newOrchestrationSession(t, extension.Extension{
		Tools:     map[string]extension.RegisteredTool{"slow": slow, "caller": caller},
		ToolOrder: []string{"slow", "caller"},
	})
	faux.SetResponses([]ai.FauxResponseStep{
		ai.FauxFactoryStep(func(ai.TranscriptContext, ai.StreamOptions, *ai.FauxProviderState, *ai.Model) (ai.AssistantMessage, error) {
			return ai.FauxResponse{Content: []ai.FauxContentBlock{ai.FauxToolCall("caller", map[string]any{}, &ai.FauxToolCallOptions{ID: ""})}, StopReason: "toolUse"}.AssistantMessage(), nil
		}),
		fauxText("done"),
	})
	if err := session.Prompt(t.Context(), "go"); err != nil {
		t.Fatal(err)
	}
	if timed == nil || *timed < 25 || *timed >= 1000 {
		t.Errorf("slow outcome durationMs = %v, want at least 25", timed)
	}
	if missing != nil {
		t.Errorf("unknown tool outcome durationMs = %d, want none", *missing)
	}
}

// Ports packages/coding-agent/test/suite/agent-session-tool-orchestration.test.ts (v1.12.0+8af3093b):
// "answers the model's direct call of a tool it does not have with an active tool's directCallError"
func TestSessionToolOrchestrationDirectCallErrorUpstream(t *testing.T) {
	var toolCalls []string
	var mu sync.Mutex
	ext := orchestratorExtension(&toolCalls, &mu)
	guide := orchestrationTool("guide", "Says where tools are.", extension.ToolDefinition{
		Exposure: extension.ToolExposureModelOnly,
		DirectCallError: func(name string, loadout extension.ToolLoadout) (string, bool) {
			if name == "boom" {
				panic("guide failed")
			}
			if name == "ghost" {
				return "ghost is elsewhere", true
			}
			for _, tool := range loadout.Callable {
				if tool.Name == name {
					return "Call " + name + " through run_tools", true
				}
			}
			return "", false
		},
		Execute: func(ctx context.Context, _ string, _ json.RawMessage, _ extension.AgentToolUpdateCallback) (extension.AgentToolResult, error) {
			tc := extension.ToolContextFromContext(ctx)
			nested, err := tc.ExecuteTool("ghost", map[string]any{}, nil)
			if err != nil {
				return extension.AgentToolResult{}, err
			}
			return nested.Result, nil
		},
	})
	ext.Tools["guide"] = guide
	ext.ToolOrder = append(ext.ToolOrder, "guide")

	session, faux := newOrchestrationSession(t, ext)
	call := func(name string) string {
		t.Helper()
		faux.SetResponses([]ai.FauxResponseStep{
			ai.FauxFactoryStep(func(ai.TranscriptContext, ai.StreamOptions, *ai.FauxProviderState, *ai.Model) (ai.AssistantMessage, error) {
				return ai.FauxResponse{
					Content:    []ai.FauxContentBlock{ai.FauxToolCall(name, map[string]any{}, &ai.FauxToolCallOptions{ID: ""})},
					StopReason: "toolUse",
				}.AssistantMessage(), nil
			}),
			fauxText("done"),
		})
		if err := session.Prompt(t.Context(), "go"); err != nil {
			t.Fatal(err)
		}
		msgs := session.Messages()
		for i := len(msgs) - 1; i >= 0; i-- {
			if msgs[i].ToolResult != nil && len(msgs[i].ToolResult.Content) > 0 {
				if tc, ok := msgs[i].ToolResult.Content[0].(ai.TextContent); ok {
					return tc.Text
				}
			}
		}
		t.Fatalf("no toolResult found for %q", name)
		return ""
	}

	if got := call("helper"); got != "Call helper through run_tools" {
		t.Fatalf("helper directCallError = %q", got)
	}
	if got := call("nope"); got != "Tool nope not found" {
		t.Fatalf("nope directCallError = %q", got)
	}
	if got := call("boom"); got != "Tool boom not found" {
		t.Fatalf("boom directCallError = %q", got)
	}
	// Calls tools make keep the loop's text: the hook answers only the model.
	if got := call("ghost"); got != "ghost is elsewhere" {
		t.Fatalf("ghost directCallError = %q", got)
	}
	if got := call("guide"); got != "Tool ghost not found" {
		t.Fatalf("guide nested call = %q", got)
	}
}

// Ports packages/coding-agent/test/suite/agent-session-codemode.test.ts and agent-session-mcp.test.ts (v1.12.0+8af3093b):
// direct call to a codemode-only tool or MCP tool returns the codemode directCallError message.
func TestSessionCodemodeDirectCallErrorEndToEndUpstream(t *testing.T) {
	cmDef := codemode.Definition(codemode.Options{})
	cmTool := extension.RegisteredTool{Definition: cmDef}
	noteAdd := orchestrationTool("note_add", "Adds a note.", extension.ToolDefinition{
		Exposure: extension.ToolExposureCodemode,
		Execute: func(context.Context, string, json.RawMessage, extension.AgentToolUpdateCallback) (extension.AgentToolResult, error) {
			return textResult("added"), nil
		},
	})
	mcpSearch := orchestrationTool("mcp__docs__search", "Searches docs.", extension.ToolDefinition{
		Exposure: extension.ToolExposureCodemode,
		Execute: func(context.Context, string, json.RawMessage, extension.AgentToolUpdateCallback) (extension.AgentToolResult, error) {
			return textResult("found"), nil
		},
	})
	echo := orchestrationTool("echo", "Echoes.", extension.ToolDefinition{
		Execute: func(context.Context, string, json.RawMessage, extension.AgentToolUpdateCallback) (extension.AgentToolResult, error) {
			return textResult("ok"), nil
		},
	})
	ext := extension.Extension{
		Tools: map[string]extension.RegisteredTool{
			cmDef.Name:          cmTool,
			"note_add":          noteAdd,
			"mcp__docs__search": mcpSearch,
			"echo":              echo,
		},
		ToolOrder: []string{cmDef.Name, "note_add", "mcp__docs__search", "echo"},
	}
	session, faux := newOrchestrationSession(t, ext)
	session.SetActiveToolsByName([]string{cmDef.Name, "echo"})

	direct := func(name string) string {
		t.Helper()
		faux.SetResponses([]ai.FauxResponseStep{
			ai.FauxFactoryStep(func(ai.TranscriptContext, ai.StreamOptions, *ai.FauxProviderState, *ai.Model) (ai.AssistantMessage, error) {
				return ai.FauxResponse{
					Content:    []ai.FauxContentBlock{ai.FauxToolCall(name, map[string]any{}, &ai.FauxToolCallOptions{ID: ""})},
					StopReason: "toolUse",
				}.AssistantMessage(), nil
			}),
			fauxText("done"),
		})
		if err := session.Prompt(t.Context(), "go"); err != nil {
			t.Fatal(err)
		}
		msgs := session.Messages()
		for i := len(msgs) - 1; i >= 0; i-- {
			if msgs[i].ToolResult != nil && len(msgs[i].ToolResult.Content) > 0 {
				if tc, ok := msgs[i].ToolResult.Content[0].(ai.TextContent); ok {
					return tc.Text
				}
			}
		}
		t.Fatalf("no toolResult found for %q", name)
		return ""
	}

	wantNote := "Tool note_add is not available as a direct tool call: call it from a codemode script, as `await tools.note_add(args)`"
	if got := direct("note_add"); got != wantNote {
		t.Fatalf("note_add = %q, want %q", got, wantNote)
	}
	wantMCP := "Tool mcp__docs__search is not available as a direct tool call: call it from a codemode script, as `await tools.mcp__docs__search(args)`"
	if got := direct("mcp__docs__search"); got != wantMCP {
		t.Fatalf("mcp__docs__search = %q, want %q", got, wantMCP)
	}
	if got := direct("nope"); got != "Tool nope not found" {
		t.Fatalf("nope = %q, want Tool nope not found", got)
	}
	// Without codemode active, nothing says to call it from a script.
	session.SetActiveToolsByName([]string{"echo"})
	if got := direct("note_add"); got != "Tool note_add not found" {
		t.Fatalf("note_add without codemode = %q, want Tool note_add not found", got)
	}
}
