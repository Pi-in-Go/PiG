package codemode

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/agent"
	"github.com/Pi-in-Go/PiG/ai"
	sandbox "github.com/Pi-in-Go/PiG/codemode"
	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/internal/jsstring"
)

func utf16Units(s string) []uint16 { return jsstring.ToUTF16(s) }

func decodeUnits(units []uint16) string { return jsstring.FromUTF16(units) }

// run is the state of one script: the nested call rows the result reports. Nested calls run in their own goroutines, so
// the rows are guarded.
type run struct {
	toolCallID string
	onUpdate   agent.ToolUpdateCallback
	tc         *extension.ToolContext
	options    Options

	mu    sync.Mutex
	calls []*NestedCall
	// modelUsage is the usage of the script's `models.*` calls.
	modelUsage *ai.Usage
	// generatedImages counts the images `models.generateImages()` returned, to notice a script that never shows them.
	generatedImages int
}

func (r *run) snapshot() []NestedCall {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]NestedCall, len(r.calls))
	for i, call := range r.calls {
		out[i] = *call
	}
	return out
}

func (r *run) publish() {
	if r.onUpdate != nil {
		r.onUpdate(agent.AgentToolResult{Content: []ai.ToolResultMessageContent{}, Details: ToolDetails{Calls: r.snapshot()}})
	}
}

func (r *run) update(record *NestedCall, change func(*NestedCall)) {
	r.mu.Lock()
	change(record)
	r.mu.Unlock()
	r.publish()
}

// finishCalls marks the calls still running as cancelled (the script ended, timed out or was aborted) and returns the rows.
func (r *run) finishCalls() []NestedCall {
	r.mu.Lock()
	for _, call := range r.calls {
		if call.Status == StatusRunning {
			call.Status = StatusCancelled
		}
	}
	r.mu.Unlock()
	return r.snapshot()
}

// nestedCall runs a nested tool through the agent loop's pipeline, so validation, hooks and permission checks apply as
// for direct calls.
func (r *run) nestedCall(tool extension.AgentTool) func(context.Context, json.RawMessage) (json.RawMessage, error) {
	return func(callCtx context.Context, args json.RawMessage) (json.RawMessage, error) {
		record := &NestedCall{ID: r.toolCallID + "/?", Name: tool.Name, Args: previewArgs(args), Status: StatusRunning}
		r.mu.Lock()
		r.calls = append(r.calls, record)
		r.mu.Unlock()
		r.publish()
		startedAt := time.Now()
		// The nested runner calls this once the call has its id and its place in call order; the script's next call waits for it.
		callCtx = extension.WithCallInitiation(callCtx, func() { sandbox.CallInitiated(callCtx) })
		outcome, err := r.tc.ExecuteTool(tool.Name, args, &extension.ExecuteToolOptions{Signal: callCtx})
		if err != nil {
			// upstream: a rejected ctx.executeTool leaves the row running without a duration, and the script rejects
			// with the error; the row becomes cancelled when the script ends (execute.ts executeCodemode).
			return nil, err
		}
		duration := millisSince(startedAt)
		r.update(record, func(c *NestedCall) {
			c.ID, c.DurationMs = outcome.ToolCall.ID, &duration
			if outcome.IsError {
				c.Status = StatusError
				if callCtx.Err() != nil {
					c.Status = StatusCancelled
				}
				text := textOf(resultOf(outcome))
				if text == "" {
					text = fmt.Sprintf("Tool %q failed", tool.Name)
				}
				c.Error = truncateText(text, errorPreviewChars)
			} else {
				c.Status = StatusOK
			}
		})
		return toScriptValue(tool, outcome)
	}
}

func resultOf(outcome extension.AgentToolCallOutcome) agent.AgentToolResult {
	return outcome.Result
}

// discoveryGlobals are `api()`, `searchTools()`, `describeTool()`, and `describeNamespace()`: lookup and ranked search
// over the script's nested tools and their namespaces. The catalog is built on the first call, so scripts that look
// nothing up do not pay for it.
//
// Ports packages/coding-agent/src/extensions/codemode/execute.ts (createDiscoveryGlobals).
func discoveryGlobals(tools []extension.AgentTool, tc *extension.ToolContext) []sandbox.Tool {
	var once sync.Once
	var catalog sandbox.DiscoveryCatalog
	buildCatalog := func() sandbox.DiscoveryCatalog {
		once.Do(func() {
			guidelines := map[string][]string{}
			nsByTool := map[string]*extension.ToolNamespace{}
			if tc != nil {
				for _, info := range tc.GetAllTools() {
					if _, seen := guidelines[info.Name]; !seen {
						guidelines[info.Name] = info.PromptGuidelines
					}
					if _, seen := nsByTool[info.Name]; !seen && info.Namespace != nil {
						nsByTool[info.Name] = info.Namespace
					}
				}
			}
			seenNS := map[string]bool{}
			var namespaces []sandbox.DiscoveryNamespace
			catalogTools := make([]sandbox.DiscoveryTool, len(tools))
			for i, tool := range tools {
				decl := toDeclaration(tool, guidelines[tool.Name])
				dt := sandbox.DiscoveryTool{
					Name:         decl.Name,
					Description:  decl.Description,
					InputSchema:  decl.InputSchema,
					OutputSchema: decl.OutputSchema,
				}
				if ns := nsByTool[tool.Name]; ns != nil {
					dt.Namespace = ns.Name
					if !seenNS[ns.Name] {
						seenNS[ns.Name] = true
						namespaces = append(namespaces, sandbox.DiscoveryNamespace{
							Name:         ns.Name,
							Description:  ns.Description,
							Instructions: ns.Instructions,
							Aliases:      ns.Aliases,
						})
					}
				}
				catalogTools[i] = dt
			}
			catalog = sandbox.DiscoveryCatalog{Tools: catalogTools, Namespaces: namespaces}
		})
		return catalog
	}
	globals := make([]sandbox.Tool, len(sandbox.DiscoveryGlobals))
	for i, name := range sandbox.DiscoveryGlobals {
		globalName := name
		globals[i] = sandbox.Tool{
			Name:   string(globalName),
			Spread: true,
			Execute: func(ctx context.Context, args json.RawMessage) (json.RawMessage, error) {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				cat := buildCatalog()
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				return sandbox.Discover(cat, globalName, args)
			},
		}
	}
	return globals
}
