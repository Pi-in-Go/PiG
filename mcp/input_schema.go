package mcp

import (
	"bytes"
	"encoding/json"

	"github.com/Pi-in-Go/PiG/internal/lazyregexp"
	"github.com/Pi-in-Go/PiG/internal/orderedjson"
)

// Ports packages/mcp/src/input-schema.ts (Pi 76c040a2a, moved from coding-agent's extensions/mcp/tools.ts toParameters).

// NormalizeMcpInputSchema is the tool's input schema as an object schema. Tool parameters must be objects, MCP servers may omit `type`, and some
// providers reject object schemas without `properties`. Other keywords are kept.
func NormalizeMcpInputSchema(schema json.RawMessage) json.RawMessage {
	obj, err := orderedjson.Parse(schema)
	if err != nil {
		obj = orderedjson.New()
	}
	if raw, ok := obj.Get("type"); !ok || string(raw) == "null" {
		_ = obj.SetValue("type", "object")
	}
	if !obj.Has("properties") {
		obj.Set("properties", json.RawMessage("{}"))
	}
	raw, _ := obj.MarshalJSON()
	return raw
}

// propertyNamePattern matches property names every provider accepts: Anthropic rejects a whole request with a tool schema that has another.
var propertyNamePattern = lazyregexp.New(`^[a-zA-Z0-9_.-]{1,64}$`)

// IsMcpInputSchemaDeclarable reports whether every property name in the input schema, at any depth, is one LLM tool APIs accept.
// A tool with another name (`$vectorSearch`, `StartTime<`) cannot be declared to the model, only called by programs such as code mode scripts.
func IsMcpInputSchemaDeclarable(schema json.RawMessage) bool {
	trimmed := bytes.TrimSpace(schema)
	if len(trimmed) == 0 {
		return true
	}
	switch trimmed[0] {
	case '[':
		var items []json.RawMessage
		if json.Unmarshal(trimmed, &items) != nil {
			return true
		}
		for _, item := range items {
			if !IsMcpInputSchemaDeclarable(item) {
				return false
			}
		}
		return true
	case '{':
		obj, err := orderedjson.Parse(trimmed)
		if err != nil {
			return true
		}
		for _, key := range obj.Keys() {
			value, _ := obj.Get(key)
			if key == "properties" && orderedjson.IsObject(value) {
				props, err := orderedjson.Parse(value)
				if err != nil {
					return true
				}
				for _, name := range props.Keys() {
					if !propertyNamePattern.MatchString(name) {
						return false
					}
					prop, _ := props.Get(name)
					if !IsMcpInputSchemaDeclarable(prop) {
						return false
					}
				}
				continue
			}
			if isSchemaDataKeyword(key) {
				continue
			}
			if !IsMcpInputSchemaDeclarable(value) {
				return false
			}
		}
		return true
	}
	return true
}
