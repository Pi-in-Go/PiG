package codemode

import (
	"encoding/json"
	"testing"

	sandbox "github.com/Pi-in-Go/PiG/codemode"
)

// Ports packages/coding-agent/test/suite/agent-session-codemode.test.ts "summarizes output fields behind local schema references" (Pi 6d3e342b2,
// #11803): the `resolves to` summary of DescribeToolOutput follows local `$ref`s through the root, a field, a const, and the variants of a union.
func TestDescribeOutputSummarizesFieldsBehindLocalSchemaReferences(t *testing.T) {
	report := json.RawMessage(`{"$ref":"#/$defs/Report","$defs":{"Report":{"type":"object","properties":{"kind":{"$ref":"#/$defs/Kind"},"summary":{"$ref":"#/$defs/Summary"}},"required":["kind","summary"]},"Kind":{"const":"ledger"},"Summary":{"type":"object","properties":{"total":{"type":"number"}},"required":["total"]}}}`)
	got, ok := sandbox.DescribeToolOutput("report", report)
	if !ok || got != "`{ kind: \"ledger\", summary: { total } }`" {
		t.Fatalf("report = %q, %v", got, ok)
	}
	result := json.RawMessage(`{"anyOf":[{"$ref":"#/$defs/Ok"},{"$ref":"#/$defs/Failed"}],"$defs":{"Ok":{"type":"object","properties":{"value":{"type":"string"}},"required":["value"]},"Failed":{"type":"object","properties":{"error":{"type":"string"}},"required":["error"]}}}`)
	got, ok = sandbox.DescribeToolOutput("result", result)
	if !ok || got != "`{ value } | { error }`" {
		t.Fatalf("result = %q, %v", got, ok)
	}
}
