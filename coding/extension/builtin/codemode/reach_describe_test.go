package codemode

import (
	"encoding/json"
	"testing"
)

// Ports packages/coding-agent/src/extensions/codemode/tool.ts (Pi d3a56cf94): codemode's reachesTools returns []
// because a script waits for pending namespaces itself.
func TestCodemodeReachesToolsReturnsEmpty(t *testing.T) {
	def := Definition(Options{})
	for _, input := range []string{`{"code":"await api('x')"}`, `{"code":"await tools.mcp.docs.search({})"}`, `{}`} {
		if got := def.ReachesTools(json.RawMessage(input)); got.All || len(got.Words) != 0 {
			t.Errorf("ReachesTools(%s) = %+v, want empty", input, got)
		}
	}
}
