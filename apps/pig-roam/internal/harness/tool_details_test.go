// SPDX-License-Identifier: MIT

package harness

import (
	"strings"
	"testing"
)

func TestToolDetailsOf(t *testing.T) {
	of := func(details any) any { return map[string]any{"details": details} }
	for name, result := range map[string]any{
		"none": nil, "text": "ok", "no details": map[string]any{}, "a list": of([]any{"diff"}),
		"another type": of(map[string]any{"diff": 3.0}), "empty": of(map[string]any{"diff": ""}),
	} {
		if got := ToolDetailsOf(result); got != nil {
			t.Errorf("%s: %+v", name, got)
		}
	}
	if got := ToolDetailsOf(of(map[string]any{"diff": "+1 a", "patch": "p"})); got == nil || got.Diff != "+1 a" {
		t.Errorf("got %+v", got)
	}
	long := ToolDetailsOf(of(map[string]any{"diff": strings.Repeat("+1 \u00e9\n", maxToolDiff/5)}))
	if long == nil || len(long.Diff) > maxToolDiff+4 || !strings.HasSuffix(long.Diff, "\n+1 \u00e9\n ...") {
		t.Errorf("a very long diff does not end at a whole line")
	}
	if ev, _ := ParseNDJSONLine([]byte(`{"type":"tool_execution_end","toolCallId":"t","toolName":"edit","isError":true,"result":{"details":{"diff":"+1 a"}}}`)); ev.Details != nil {
		t.Errorf("a failed edit says it changed %+v", ev.Details)
	}
}
