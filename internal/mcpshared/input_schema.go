// SPDX-FileCopyrightText: Copyright Hewlett Packard Enterprise Development LP
// SPDX-License-Identifier: MIT

package mcpshared

import (
	"bytes"
	"encoding/json"

	"github.com/Pi-in-Go/PiG/internal/lazyregexp"
	"github.com/Pi-in-Go/PiG/internal/orderedjson"
)

// IsSchemaDataKeyword reports JSON Schema keywords whose values are data, so a `$ref`
// or `properties` key inside them is not a schema keyword.
func IsSchemaDataKeyword(key string) bool {
	switch key {
	case "const", "default", "enum", "examples":
		return true
	}
	return false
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
			if IsSchemaDataKeyword(key) {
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
