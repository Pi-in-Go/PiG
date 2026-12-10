package mcp_test

import (
	"encoding/json"
	"testing"

	"github.com/Pi-in-Go/PiG/mcp"
)

// Ports packages/mcp/test/input-schema.test.ts (Pi 76c040a2a).

func TestNormalizeMcpInputSchemaAddsTypeObjectAndEmptyPropertiesWhenMissing(t *testing.T) {
	jsonEqual(t, json.RawMessage(mcp.NormalizeMcpInputSchema(json.RawMessage(`{}`))), `{"type":"object","properties":{}}`)
	jsonEqual(t, json.RawMessage(mcp.NormalizeMcpInputSchema(json.RawMessage(`{"type":"object"}`))), `{"type":"object","properties":{}}`)
}

func TestNormalizeMcpInputSchemaKeepsTheSchemasOwnKeywords(t *testing.T) {
	schema := `{"type":"object","properties":{"query":{"type":"string"}},"required":["query"],"additionalProperties":false}`
	jsonEqual(t, json.RawMessage(mcp.NormalizeMcpInputSchema(json.RawMessage(schema))), schema)
	jsonEqual(t, json.RawMessage(mcp.NormalizeMcpInputSchema(json.RawMessage(`{"properties":{"a":{}},"$defs":{"x":{}}}`))), `{"type":"object","properties":{"a":{}},"$defs":{"x":{}}}`)
}

func TestIsMcpInputSchemaDeclarableAcceptsPropertyNamesEveryProviderTakesAtAnyDepth(t *testing.T) {
	if !mcp.IsMcpInputSchemaDeclarable(json.RawMessage(`{"type":"object","properties":{"a.b-c_1":{"type":"string"}}}`)) {
		t.Fatal("expected valid property name to be declarable")
	}
	// Names in data (enum values, defaults) are not property names.
	if !mcp.IsMcpInputSchemaDeclarable(json.RawMessage(`{"properties":{"op":{"enum":["$gt"],"default":{"$gt":1}}}}`)) {
		t.Fatal("expected names in enum/default data to be declarable")
	}
}

func TestIsMcpInputSchemaDeclarableRejectsOtherPropertyNamesAlsoNestedAndInDefinitions(t *testing.T) {
	if mcp.IsMcpInputSchemaDeclarable(json.RawMessage(`{"properties":{"$vectorSearch":{}}}`)) {
		t.Fatal("expected $vectorSearch property name to be rejected")
	}
	if mcp.IsMcpInputSchemaDeclarable(json.RawMessage(`{"properties":{"filter":{"properties":{"StartTime<":{}}}}}`)) {
		t.Fatal("expected nested StartTime< property name to be rejected")
	}
	if mcp.IsMcpInputSchemaDeclarable(json.RawMessage(`{"properties":{},"$defs":{"x":{"properties":{"a b":{}}}}}`)) {
		t.Fatal("expected $defs property name with space to be rejected")
	}
	longName := make([]byte, 65)
	for i := range longName {
		longName[i] = 'x'
	}
	if mcp.IsMcpInputSchemaDeclarable(json.RawMessage(`{"properties":{"` + string(longName) + `":{}}}`)) {
		t.Fatal("expected 65-char property name to be rejected")
	}
}
