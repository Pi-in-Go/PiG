package codemode

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Pi-in-Go/PiG/agent"
	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/coding/extension"
)

// A server registers its tools before its pending namespace settles. A registration can land between the script's
// snapshots of pending namespaces and tools; taking pending first keeps the tool reachable: the namespace is in the
// pending snapshot, and its call resolves through the later live read of tools.
func TestScriptCallsToolRegisteredAsItsPendingNamespaceSettles(t *testing.T) {
	namespace := extension.ToolNamespace{Name: "mcp__docs"}
	search := extension.AgentTool{
		Name:        "mcp__docs__search",
		Description: "Search the docs.",
		Parameters:  json.RawMessage(`{"type":"object","properties":{"query":{"type":"string"}}}`),
	}
	info := extension.ToolInfo{
		Name:        search.Name,
		Description: search.Description,
		Parameters:  search.Parameters,
		Exposure:    extension.ToolExposureDeferred,
		Namespace:   &namespace,
	}
	ready, settle := extension.NewPendingNamespaceReady()
	var tools []extension.AgentTool
	registered := false
	var calls atomic.Int32

	base := extension.NewContext(t.TempDir(), nil, func() error { return nil }, extension.ContextActions{
		GetAllTools: func() []extension.ToolInfo {
			if !registered {
				return nil
			}
			return []extension.ToolInfo{info}
		},
	})
	tc := extension.NewToolContext(base, "call", context.Background(), extension.ToolActions{
		GetCallableTools: func() []extension.AgentTool {
			snapshot := slices.Clone(tools)
			if !registered {
				// The server registers its tools and the pending namespace settles right after this snapshot.
				registered = true
				tools = append(tools, search)
				settle(nil)
			}
			return snapshot
		},
		ExecuteTool: func(_ context.Context, _, name string, _ json.RawMessage, _ extension.ExecuteToolOptions) (extension.AgentToolCallOutcome, error) {
			calls.Add(1)
			if name != search.Name {
				return extension.AgentToolCallOutcome{}, fmt.Errorf("nested call %q, want %q", name, search.Name)
			}
			return extension.AgentToolCallOutcome{Result: agent.AgentToolResult{Content: []ai.ToolResultMessageContent{ai.TextContent{Text: "q guide"}}}}, nil
		},
	})
	ctx := extension.WithToolContext(t.Context(), tc)
	options := Options{GetPendingNamespaces: func() []extension.PendingNamespace {
		select {
		case <-ready.Done():
			return nil
		default:
			return []extension.PendingNamespace{{Namespace: namespace, Ready: ready}}
		}
	}}
	params, _ := json.Marshal(map[string]string{"code": `return await tools.mcp__docs__search({ query: "q" });`})
	result, err := Execute(ctx, "call", params, nil, options)
	if err != nil {
		t.Fatal(err)
	}
	if text := resultText(result); !strings.Contains(text, "q guide") {
		t.Fatalf("script result = %q, want the registered tool's result", text)
	}
	if calls.Load() != 1 {
		t.Fatalf("nested tool calls = %d, want 1", calls.Load())
	}
}
