package coding

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/MichaelKinsy/PiG/agent"
	"github.com/MichaelKinsy/PiG/ai"
)

type baselineStubTool struct {
	name   string
	schema ai.ToolSchema
}

func (t baselineStubTool) Name() string                           { return t.name }
func (t baselineStubTool) Label() string                          { return t.name }
func (t baselineStubTool) Schema() ai.ToolSchema                  { return t.schema }
func (t baselineStubTool) ExecutionMode() agent.ToolExecutionMode { return agent.ToolModeParallel }
func (t baselineStubTool) Execute(context.Context, string, json.RawMessage, agent.ToolUpdateCallback) (agent.AgentToolResult, error) {
	return agent.AgentToolResult{}, nil
}

func TestSessionContextBaselineTokensPreTurn(t *testing.T) {
	h := newRecoveryHarness(t, harnessOptions{})
	// Set a system prompt and active tool before any turn is recorded.
	prompt := strings.Repeat("System instructions for the agent. ", 20)
	h.session.agent.SetSystemPrompt(prompt)
	h.session.agent.SetTools([]agent.AgentTool{
		baselineStubTool{
			name: "read",
			schema: ai.ToolSchema{
				Name:        "read",
				Description: "Read a file from disk with line numbers.",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"path": map[string]any{"type": "string", "description": "Path to file"},
					},
				},
			},
		},
	})

	// PiG's own ContextUsage remains 0 before any turn (classic footer unchanged).
	usage := h.session.ContextUsage()
	if usage == nil || usage.Tokens == nil || *usage.Tokens != 0 {
		t.Fatalf("pre-turn ContextUsage = %#v, want Tokens=0", usage)
	}

	// Pre-turn baseline is non-zero and reflects both system prompt and tool schema.
	baseline := h.session.ContextBaselineTokens()
	promptOnly := (len(prompt) + 3) / 4
	if baseline <= promptOnly {
		t.Fatalf("ContextBaselineTokens() = %d, want > promptOnly (%d) to include tool schema", baseline, promptOnly)
	}

	// Extension host context action exposes BaselineTokens while preserving Tokens=0.
	_, contextActions := ExtensionHostSessionActions(func() *Session { return h.session }, nil)
	extUsage := contextActions.GetContextUsage()
	if extUsage == nil || extUsage.Tokens == nil || *extUsage.Tokens != 0 {
		t.Fatalf("extension GetContextUsage = %#v, want Tokens=0", extUsage)
	}
	if extUsage.BaselineTokens == nil || *extUsage.BaselineTokens != baseline {
		t.Fatalf("extension BaselineTokens = %v, want %d", extUsage.BaselineTokens, baseline)
	}

	// SessionContextUsage JSON wire stays exact 3-field Pi shape (no baselineTokens).
	raw, err := json.Marshal(usage)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "baselineTokens") {
		t.Fatalf("SessionContextUsage JSON must not contain baselineTokens: %s", raw)
	}
}
