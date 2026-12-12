package codemode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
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

// nestedRow is a row of the script's calls and when it started showing as running.
type nestedRow struct {
	record    *NestedCall
	startedAt time.Time
}

func (r *run) startRow(name string, args json.RawMessage) nestedRow {
	record := &NestedCall{ID: r.toolCallID + "/?", Name: name, Args: previewArgs(args), Status: StatusRunning}
	r.mu.Lock()
	r.calls = append(r.calls, record)
	r.mu.Unlock()
	r.publish()
	return nestedRow{record: record, startedAt: time.Now()}
}

func (r *run) failRow(row nestedRow, err error, callCtx context.Context) {
	duration := millisSince(row.startedAt)
	r.update(row.record, func(c *NestedCall) {
		c.DurationMs = &duration
		c.Status = StatusError
		if callCtx.Err() != nil {
			c.Status = StatusCancelled
		}
		c.Error = truncateText(err.Error(), errorPreviewChars)
	})
}

func (r *run) runRow(row nestedRow, tool extension.AgentTool, args json.RawMessage, callCtx context.Context) (json.RawMessage, error) {
	if r.tc == nil {
		return nil, errors.New("Tool calls need a session")
	}
	r.mu.Lock()
	row.record.Name = tool.Name
	r.mu.Unlock()
	// The nested runner calls this once the call has its id and its place in call order; the script's next call waits for it.
	callCtx = extension.WithCallInitiation(callCtx, func() { sandbox.CallInitiated(callCtx) })
	outcome, err := r.tc.ExecuteTool(tool.Name, args, &extension.ExecuteToolOptions{Signal: callCtx})
	if err != nil {
		// upstream: a rejected ctx.executeTool leaves the row running without a duration, and the script rejects
		// with the error; the row becomes cancelled when the script ends (execute.ts executeCodemode).
		return nil, err
	}
	duration := millisSince(row.startedAt)
	r.update(row.record, func(c *NestedCall) {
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

// nestedCall runs a nested tool through the agent loop's pipeline, so validation, hooks and permission checks apply as
// for direct calls.
func (r *run) nestedCall(tool extension.AgentTool) func(context.Context, json.RawMessage) (json.RawMessage, error) {
	return func(callCtx context.Context, args json.RawMessage) (json.RawMessage, error) {
		return r.runRow(r.startRow(tool.Name, args), tool, args, callCtx)
	}
}

// pendingWait is how long a call, or a lookup, waits for a pending namespace's tools.
const pendingWait = 60 * time.Second

// missingToolList is how many tools a missing tool's error lists of its namespace.
const missingToolList = 10

// scriptPending holds the namespaces pending when a script starts, and what it knows of them while it runs.
type scriptPending struct {
	entries []extension.PendingNamespace
	names   []string
	tc      *extension.ToolContext
	run     *run
}

func createPendingCalls(tc *extension.ToolContext, options Options, r *run) *scriptPending {
	var entries []extension.PendingNamespace
	if tc != nil && options.GetPendingNamespaces != nil {
		entries = options.GetPendingNamespaces()
	}
	names := make([]string, len(entries))
	for i, entry := range entries {
		names[i] = entry.Namespace.Name
	}
	return &scriptPending{entries: entries, names: names, tc: tc, run: r}
}

func (p *scriptPending) named(wanted []string) []extension.PendingNamespace {
	var out []extension.PendingNamespace
	for _, entry := range p.entries {
		if slices.Contains(wanted, entry.Namespace.Name) {
			out = append(out, entry)
		}
	}
	return out
}

func (p *scriptPending) toolsUnder(namespace string) []extension.AgentTool {
	if p.tc == nil {
		return nil
	}
	tools, err := p.tc.Tools()
	if err != nil {
		return nil
	}
	prefix := namespace + "__"
	var out []extension.AgentTool
	for _, tool := range callableTools(tools) {
		if strings.HasPrefix(tool.Name, prefix) {
			out = append(out, tool)
		}
	}
	return out
}

func isEntrySettled(entry extension.PendingNamespace) bool {
	select {
	case <-entry.Ready.Done():
		return true
	default:
		return false
	}
}

func (p *scriptPending) stillPending() []extension.ToolNamespace {
	var out []extension.ToolNamespace
	for _, entry := range p.entries {
		if !isEntrySettled(entry) {
			out = append(out, entry.Namespace)
		}
	}
	return out
}

func (p *scriptPending) arrived() []extension.AgentTool {
	var out []extension.AgentTool
	for _, name := range p.names {
		out = append(out, p.toolsUnder(name)...)
	}
	return out
}

func (p *scriptPending) settled() int {
	count := 0
	for _, entry := range p.entries {
		if isEntrySettled(entry) {
			count++
		}
	}
	return count
}

func (p *scriptPending) waitFor(ctx context.Context, wanted []string) error {
	entries := p.named(wanted)
	if len(entries) == 0 {
		return nil
	}
	timer := time.NewTimer(pendingWait)
	defer timer.Stop()
	for _, entry := range entries {
		select {
		case <-entry.Ready.Done():
		case <-timer.C:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

func (p *scriptPending) unavailable(name string, entry extension.PendingNamespace) string {
	ns := entry.Namespace.Name
	if !isEntrySettled(entry) {
		return fmt.Sprintf("Tool %q is not available: %s is still connecting after a minute", name, ns)
	}
	if err := entry.Ready.Err(); err != nil {
		return fmt.Sprintf("Tool %q is not available: %s failed to connect: %s", name, ns, err.Error())
	}
	tools := p.toolsUnder(ns)
	if len(tools) == 0 {
		return fmt.Sprintf("Tool %q is not available: %s has no tools", name, ns)
	}
	listed := make([]string, 0, min(len(tools), missingToolList))
	for i := range min(len(tools), missingToolList) {
		listed = append(listed, tools[i].Name)
	}
	suffix := ""
	if len(tools) > missingToolList {
		suffix = ", ..."
	}
	return fmt.Sprintf("Tool %q is not available: %s has no such tool. Its tools: %s%s", name, ns, strings.Join(listed, ", "), suffix)
}

func (p *scriptPending) execute(callCtx context.Context, name string, args json.RawMessage) (json.RawMessage, error) {
	nsName, ok := sandbox.PendingNamespaceOf(name, p.names)
	if !ok {
		return nil, fmt.Errorf("Unknown tool %q", name)
	}
	entries := p.named([]string{nsName})
	if len(entries) == 0 {
		return nil, fmt.Errorf("Unknown tool %q", name)
	}
	entry := entries[0]
	row := p.run.startRow(name, args)
	if err := p.waitFor(callCtx, []string{entry.Namespace.Name}); err != nil {
		p.run.failRow(row, err, callCtx)
		return nil, err
	}
	tool, found := sandbox.FindToolNamed(p.toolsUnder(entry.Namespace.Name), func(t extension.AgentTool) string { return t.Name }, name)
	if !found {
		err := errors.New(p.unavailable(name, entry))
		p.run.failRow(row, err, callCtx)
		return nil, err
	}
	return p.run.runRow(row, tool, args, callCtx)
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
	return discoveryGlobalsWithPending(tools, nil, tc)
}

func discoveryGlobalsWithPending(tools []extension.AgentTool, pending *scriptPending, tc *extension.ToolContext) []sandbox.Tool {
	var mu sync.Mutex
	built := false
	builtSettled := -1
	var catalog sandbox.DiscoveryCatalog
	buildCatalog := func() sandbox.DiscoveryCatalog {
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
		known := make(map[string]bool, len(tools))
		combined := make([]extension.AgentTool, 0, len(tools))
		for _, tool := range tools {
			known[tool.Name] = true
			combined = append(combined, tool)
		}
		if pending != nil {
			for _, tool := range pending.arrived() {
				if !known[tool.Name] {
					known[tool.Name] = true
					combined = append(combined, tool)
				}
			}
		}
		nsIndex := map[string]int{}
		var namespaces []sandbox.DiscoveryNamespace
		catalogTools := make([]sandbox.DiscoveryTool, len(combined))
		for i, tool := range combined {
			decl := toDeclaration(tool, guidelines[tool.Name])
			dt := sandbox.DiscoveryTool{
				Name:         decl.Name,
				Description:  decl.Description,
				InputSchema:  decl.InputSchema,
				OutputSchema: decl.OutputSchema,
			}
			if ns := nsByTool[tool.Name]; ns != nil {
				dt.Namespace = ns.Name
				if _, exists := nsIndex[ns.Name]; !exists {
					nsIndex[ns.Name] = len(namespaces)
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
		if pending != nil {
			for _, ns := range pending.stillPending() {
				if idx, exists := nsIndex[ns.Name]; exists {
					namespaces[idx].Pending = true
				} else {
					nsIndex[ns.Name] = len(namespaces)
					namespaces = append(namespaces, sandbox.DiscoveryNamespace{
						Name:         ns.Name,
						Description:  ns.Description,
						Instructions: ns.Instructions,
						Aliases:      ns.Aliases,
						Pending:      true,
					})
				}
			}
		}
		return sandbox.DiscoveryCatalog{Tools: catalogTools, Namespaces: namespaces}
	}
	current := func() sandbox.DiscoveryCatalog {
		settled := 0
		if pending != nil {
			settled = pending.settled()
		}
		mu.Lock()
		defer mu.Unlock()
		if !built || builtSettled != settled {
			catalog = buildCatalog()
			built = true
			builtSettled = settled
		}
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
				cat := current()
				if pending != nil {
					var wait []string
					for _, ns := range sandbox.NamedNamespaces(cat, globalName, args) {
						if ns.Pending {
							wait = append(wait, ns.Name)
						}
					}
					if err := pending.waitFor(ctx, wait); err != nil {
						return nil, err
					}
					cat = current()
				}
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				return sandbox.Discover(cat, globalName, args)
			},
		}
	}
	return globals
}
