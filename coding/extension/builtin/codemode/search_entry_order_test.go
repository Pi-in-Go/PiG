package codemode

import (
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/coding/extension"
)

// execute.ts createDiscoveryGlobals: each searchTools() match is `{ name, description }`, built in that order, and
// the script reads it through JSON.stringify or Object.keys, so the key order is model-visible.
func TestSearchToolsEntriesKeepPisKeyOrder(t *testing.T) {
	tools := []extension.AgentTool{{Name: "read_file", Description: "Read a file."}}
	globals := discoveryGlobals(tools, nil)
	got, err := callGlobal(t, globals, "searchTools", `["read"]`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(got), `[{"name":"read_file","description":"Read a file.`) {
		t.Fatalf("searchTools = %s, want {name, description} key order", got)
	}
}
