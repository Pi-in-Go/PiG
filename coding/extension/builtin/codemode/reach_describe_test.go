package codemode

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/Pi-in-Go/PiG/coding/extension"
)

// Ports packages/coding-agent/src/extensions/codemode/tool.ts (getScriptReach, Pi 4d1a0f0fa): every tool for a script
// that uses a discovery global (`api(...)` or searchTools/describeNamespace/describeTool/ALL_TOOLS), else the words of
// its source with dotted chains joined by `__`.
func TestScriptReachIsAllForDiscoveryGlobalsAndTheWordsOfTheSourceOtherwise(t *testing.T) {
	reach := func(input string) extension.ToolReach { return scriptReach(json.RawMessage(input)) }
	for _, code := range []string{"await api('x')", "await api ('x')", "await searchTools('x')", "describeNamespace('a')", "ALL_TOOLS.map(f)", "x = describeTool"} {
		if got := reach(`{"code":` + string(mustJSON(t, code)) + `}`); !got.All {
			t.Errorf("reach(%q) = %+v, want all", code, got)
		}
	}
	// Bare `api` without a call paren is not a discovery global call.
	if got := reach(`{"code":"const api = 1; await tools.mcp.docs.search({})"}`); got.All {
		t.Errorf("bare api variable should not set All: %+v", got)
	}
	got := reach(`{"code":"await tools.mcp__docs__search({ query: 'q' }); await tools.mcp.slow.search({}); tools[\"mcp__x__\" + name]"}`)
	want := []string{"await", "tools__mcp__docs__search", "query", "q", "await", "tools__mcp__slow__search", "tools", "mcp__x__", "name"}
	if got.All || !reflect.DeepEqual(got.Words, want) {
		t.Errorf("reach(source) = %+v, want words %v", got, want)
	}
	for _, input := range []string{`{}`, `{"code":7}`, `{"code":null}`, `[]`, ``} {
		if got := reach(input); got.All || len(got.Words) != 0 {
			t.Errorf("reach(%q) = %+v, want nothing", input, got)
		}
	}
	if got := reach(`{"code":"searchToolsX describeToolbox"}`); got.All {
		t.Errorf("a word that only contains a discovery global is not one: %+v", got)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
