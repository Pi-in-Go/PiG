package codemode

import (
	"context"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/durable"
	"github.com/Pi-in-Go/PiG/durable/harness"
)

func TestNestedStatusWatchHelpers(t *testing.T) {
	if !parkedStatus("sleeping") || !parkedStatus("waiting") || parkedStatus("running") || parkedStatus(nil) {
		t.Fatal("parkedStatus mismatch")
	}
	if !mayHaveParked(durable.Op{"r", []any{}, map[string]any{}}) {
		t.Fatal("replace op should match")
	}
	if !mayHaveParked(durable.Op{"s", []any{"nestedTools", 0, "status"}, "sleeping"}) {
		t.Fatal("nestedTools status=sleeping should match")
	}
	if mayHaveParked(durable.Op{"s", []any{"nestedTools", 0, "status"}, "running"}) {
		t.Fatal("nestedTools status=running should not match")
	}
	if mayHaveParked(durable.Op{"s", []any{"tools", 0, "status"}, "sleeping"}) {
		t.Fatal("non-nestedTools op should not match")
	}
	if !mayHaveParked(durable.Op{"p", []any{"nestedTools"}, 0, 0, []any{map[string]any{"status": "waiting"}}}) {
		t.Fatal("splice inserting waiting slot should match")
	}
}

type fakeScriptHintHookApi struct {
	harness.HookApi
	agent durable.Agent
}

func (a fakeScriptHintHookApi) Agent(context.Context) (durable.Agent, error) { return a.agent, nil }

func TestScriptOnlyHint(t *testing.T) {
	cmTool := &durable.ToolRegistration{ToolSchema: ai.ToolSchema{Name: ToolName}}
	mcpTool := &durable.ToolRegistration{ToolSchema: ai.ToolSchema{Name: "github__list-issues"}}
	api := fakeScriptHintHookApi{agent: durable.Agent{
		Tools:    []*durable.ToolRegistration{cmTool},
		Callable: []*durable.ToolRegistration{cmTool, mcpTool},
	}}
	res := durable.ToolExecutionResult{
		Diagnostics: []durable.ToolDiagnostic{
			{Severity: durable.SeverityError, Code: "tool_unavailable", Message: "Tool github__list-issues is not available"},
		},
	}
	updated, err := scriptOnlyHint(context.Background(), harness.ToolHookCall{Name: "github__list-issues"}, res, api)
	if err != nil || updated == nil {
		t.Fatalf("updated = %+v, err = %v", updated, err)
	}
	if got := updated.Diagnostics[0].Message; !strings.Contains(got, "call it from a codemode script") || !strings.Contains(got, "tools.github__list_issues(args)") {
		t.Fatalf("message = %q", got)
	}
	// Nested call is not rewritten.
	nested, err := scriptOnlyHint(context.Background(), harness.ToolHookCall{Name: "github__list-issues", Parent: &harness.ToolParent{TaskId: 1}}, res, api)
	if err != nil || nested != nil {
		t.Fatalf("nested = %+v, err = %v", nested, err)
	}
}

func TestCodemodeDeadlineTaskDefinition(t *testing.T) {
	def := CodemodeDeadlineTask.AnyDefinition()
	if def.Name != "pi.codemode.deadline" || def.Version != 1 {
		t.Fatalf("def = %+v", def)
	}
	if _, ok := def.Phases["arm"]; !ok {
		t.Fatal("missing arm phase")
	}
	if _, ok := def.Phases["end"]; !ok {
		t.Fatal("missing end phase")
	}
}
