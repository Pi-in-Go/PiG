package configschema

// Ports the runtime side of packages/coding-agent/src/core/model-config.ts: the document check that ModelConfig.load runs against the schema
// trees of this package, with typebox's localized errors formatted by formatValidationPath. The schema trees are the only definition of models.json:
// the same value renders the JSON Schema artifact and validates the file at run time.

import (
	"bytes"
	"cmp"
	"encoding/json/jsontext"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/Pi-in-Go/PiG/internal/jsonopts"
)

type jsonKind uint8

const (
	jsonNull jsonKind = iota
	jsonBool
	jsonNumber
	jsonString
	jsonArray
	jsonObject
)

// jsonNode is a parsed JSON value that keeps the order JavaScript enumerates an object's keys in: integer-like keys
// ascending, then the rest in first-insertion order.
type jsonNode struct {
	kind   jsonKind
	text   string
	flag   bool
	number float64
	items  []jsonNode
	keys   []string
	fields map[string]jsonNode
}

func parseJSONNode(data []byte) (jsonNode, error) {
	decoder := jsontext.NewDecoder(bytes.NewReader(data), jsonopts.Parse)
	return parseJSONValue(decoder)
}

func parseJSONValue(decoder *jsontext.Decoder) (jsonNode, error) {
	token, err := decoder.ReadToken()
	if err != nil {
		return jsonNode{}, err
	}
	switch token.Kind() {
	case '[':
		node := jsonNode{kind: jsonArray}
		for decoder.PeekKind() != ']' {
			item, err := parseJSONValue(decoder)
			if err != nil {
				return jsonNode{}, err
			}
			node.items = append(node.items, item)
		}
		_, err := decoder.ReadToken()
		return node, err
	case '{':
		node := jsonNode{kind: jsonObject, fields: map[string]jsonNode{}}
		for decoder.PeekKind() != '}' {
			key, err := jsonopts.ReadName(decoder) // the JavaScript key, not Token.String(): see jsonopts.ReadName
			if err != nil {
				return jsonNode{}, err
			}
			item, err := parseJSONValue(decoder)
			if err != nil {
				return jsonNode{}, err
			}
			if _, seen := node.fields[key]; !seen {
				node.keys = append(node.keys, key)
			}
			node.fields[key] = item
		}
		if _, err := decoder.ReadToken(); err != nil {
			return jsonNode{}, err
		}
		node.keys = jsKeyOrder(node.keys)
		return node, nil
	case '"':
		return jsonNode{kind: jsonString, text: token.String()}, nil
	case '0':
		number, err := strconv.ParseFloat(token.String(), 64)
		if err != nil && !math.IsInf(number, 0) {
			return jsonNode{}, err
		}
		return jsonNode{kind: jsonNumber, number: number}, nil
	case 't':
		return jsonNode{kind: jsonBool, number: 1}, nil
	case 'f':
		return jsonNode{kind: jsonBool, flag: token.Bool()}, nil
	}
	return jsonNode{kind: jsonNull}, nil
}

func arrayIndexKey(key string) (uint64, bool) {
	if key == "" || key[0] < '0' || key[0] > '9' || (len(key) > 1 && key[0] == '0') {
		return 0, false
	}
	for i := 1; i < len(key); i++ {
		if key[i] < '0' || key[i] > '9' {
			return 0, false
		}
	}
	index, err := strconv.ParseUint(key, 10, 64)
	return index, err == nil && index < 1<<32-1
}

func jsKeyOrder(keys []string) []string {
	hasIndex := false
	for _, key := range keys {
		if _, ok := arrayIndexKey(key); ok {
			hasIndex = true
			break
		}
	}
	if !hasIndex {
		return keys
	}
	var indexes, rest []string
	for _, key := range keys {
		if _, ok := arrayIndexKey(key); ok {
			indexes = append(indexes, key)
		} else {
			rest = append(rest, key)
		}
	}
	slices.SortStableFunc(indexes, func(a, b string) int {
		x, _ := arrayIndexKey(a)
		y, _ := arrayIndexKey(b)
		return cmp.Compare(x, y)
	})
	return append(indexes, rest...)
}

// maxSchemaErrors is typebox's maxErrors: collection stops after this many errors.
// upstream: node_modules/typebox/build/system/settings/settings.mjs:maxErrors
const maxSchemaErrors = 8

type schemaError struct{ path, message string }

// formatSchemaPath is formatValidationPath: typebox does not escape "/" in an instance path, so a key containing one reads as nested.
func formatSchemaPath(instancePath []string, required string) string {
	segments := instancePath
	if required != "" {
		segments = append(slices.Clone(segments), required)
	}
	path := strings.ReplaceAll(strings.Join(segments, "/"), "/", ".")
	if path == "" {
		return "root"
	}
	return path
}

// Errors is validate.Errors(parsed) of the compiled schema as ModelConfig.load lists them: "  - path: message" per error, at most eight, in
// typebox's order. The error is the JSON syntax error of content; a document that matches the schema returns no lines.
func (s *Schema) Errors(content []byte) ([]string, error) {
	node, err := parseJSONNode(content)
	if err != nil {
		return nil, err
	}
	var errs []schemaError
	if s.check(node, nil, &errs) {
		return nil, nil
	}
	errs = errs[:min(len(errs), maxSchemaErrors)]
	lines := make([]string, len(errs))
	for i, e := range errs {
		lines[i] = "  - " + e.path + ": " + e.message
	}
	return lines, nil
}

// ModelsConfigErrors ports modelsConfigErrors of packages/coding-agent/src/core/model-config.ts:
// validate the outer shape with models left open, then validate each models entry against the schema its `type` (default "chat") selects.
func ModelsConfigErrors(content []byte) ([]string, error) {
	node, err := parseJSONNode(content)
	if err != nil {
		return nil, err
	}
	parts := newModelSchemaParts()
	if ModelsConfigSchema().check(node, nil, &[]schemaError{}) {
		return nil, nil
	}
	var errs []schemaError
	shape := Object([]Prop{
		Optional("$schema", String()),
		P("providers", Record(providerConfigShapeSchema(parts))),
	})
	shape.check(node, nil, &errs)
	errs = errs[:min(len(errs), maxSchemaErrors)]
	lines := make([]string, len(errs))
	for i, e := range errs {
		lines[i] = "  - " + e.path + ": " + e.message
	}
	if node.kind == jsonObject {
		if providers, ok := node.fields["providers"]; ok && providers.kind == jsonObject {
			for _, providerID := range providers.keys {
				provider := providers.fields[providerID]
				if provider.kind != jsonObject {
					continue
				}
				models, ok := provider.fields["models"]
				if !ok || models.kind != jsonArray {
					continue
				}
				base := []string{"providers", providerID, "models"}
				for i, entry := range models.items {
					entryPath := append(slices.Clone(base), strconv.Itoa(i))
					selected := "chat"
					if entry.kind == jsonObject {
						if typ, has := entry.fields["type"]; has {
							if typ.kind == jsonString && (typ.text == "chat" || typ.text == "image" || typ.text == "classifier") {
								selected = typ.text
							} else {
								lines = append(lines, "  - "+formatSchemaPath(entryPath, "type")+`: must be "chat", "image" or "classifier"`)
								continue
							}
						}
					}
					var def *Schema
					switch selected {
					case "chat":
						def = chatModelDefinitionSchema(parts)
					case "image":
						def = imageModelDefinitionSchema(parts)
					case "classifier":
						def = classifierModelDefinitionSchema(parts)
					}
					var entryErrs []schemaError
					def.check(entry, entryPath, &entryErrs)
					entryErrs = entryErrs[:min(len(entryErrs), maxSchemaErrors)]
					for _, e := range entryErrs {
						lines = append(lines, "  - "+e.path+": "+e.message)
					}
				}
			}
		}
	}
	return lines, nil
}

func providerConfigShapeSchema(parts modelSchemaParts) *Schema {
	return Object([]Prop{
		Optional("name", nonEmptyString(D("Display name."))),
		Optional("baseUrl", nonEmptyString(D("API base URL. Also applies to the provider's built-in models."))),
		Optional("apiKey", nonEmptyString(D(`Literal key, "$NAME" environment interpolation, or "!command" output.`))),
		Optional("api", nonEmptyString(D(`API for the provider's chat models, such as "openai-completions", "openai-responses", "anthropic-messages", or "google-generative-ai".`))),
		Optional("oauth", Literal("radius", D("OAuth login flow. Requires baseUrl."))),
		Optional("headers", parts.headers),
		Optional("compat", parts.compat),
		Optional("authHeader", Boolean(Default(false), D("Whether to send the resolved API key as Authorization: Bearer."))),
		Optional("models", Array(Unknown())),
		Optional("modelOverrides", Record(modelOverrideSchema(parts))),
		Optional("imageModelOverrides", Record(imageModelOverrideSchema(parts))),
		Optional("classifierModelOverrides", Record(classifierModelOverrideSchema(parts))),
	})
}

func (s *Schema) number(key string) (float64, bool) {
	switch v, _ := s.get(key); n := v.(type) {
	case int:
		return float64(n), true
	case float64:
		return n, true
	}
	return 0, false
}

func (s *Schema) strings(key string) []string {
	list, _ := s.get(key)
	items, _ := list.([]any)
	out := make([]string, len(items))
	for i, item := range items {
		out[i], _ = item.(string)
	}
	return out
}

func (s *Schema) alternatives(key string) []*Schema {
	list, _ := s.get(key)
	items, _ := list.([]any)
	out := make([]*Schema, len(items))
	for i, item := range items {
		out[i], _ = item.(*Schema)
	}
	return out
}

func (s *Schema) child(key string) *Schema {
	v, _ := s.get(key)
	child, _ := v.(*Schema)
	return child
}

// modelledKeyword reports the schema keywords check reads or deliberately ignores (annotations). A tree that uses another keyword, or a type
// that check does not handle, panics, so a schema edit cannot silently weaken the validation of models.json. A switch, unlike a map, costs
// package initialization nothing.
func modelledKeyword(keyword string) bool {
	switch keyword {
	case "type", "const", "enum", "anyOf", "items", "contains", "properties", "required", "patternProperties",
		"pattern", "minLength", "minimum", "maximum", "exclusiveMinimum", "maxItems", "additionalProperties",
		"description", "default", "deprecated", "title":
		return true
	}
	return false
}

func (s *Schema) check(node jsonNode, path []string, errs *[]schemaError) bool {
	for _, o := range s.kv {
		if !modelledKeyword(o.K) {
			panic("configschema: the validator does not model the keyword " + o.K)
		}
	}
	if kind, has := s.get("type"); has {
		switch kind {
		case "string", "number", "integer", "boolean", "null", "array", "object":
		default:
			panic(fmt.Sprintf("configschema: the validator does not model the type %v", kind))
		}
	}
	fail := func(message string) bool {
		*errs = append(*errs, schemaError{formatSchemaPath(path, ""), message})
		return false
	}
	if raw, ok := s.get("anyOf"); ok {
		items, _ := raw.([]any)
		var branchErrs []schemaError
		for _, item := range items {
			alt, _ := item.(*Schema)
			var altErrs []schemaError
			if alt.check(node, path, &altErrs) {
				return true
			}
			branchErrs = append(branchErrs, altErrs...)
		}
		*errs = append(*errs, branchErrs...)
		return fail("must match a schema in anyOf")
	}
	if raw, ok := s.get("enum"); ok {
		matched := false
		if node.kind == jsonString {
			items, _ := raw.([]any)
			for _, item := range items {
				if v, _ := item.(string); v == node.text {
					matched = true
					break
				}
			}
		}
		if !matched {
			return fail("must be equal to one of the allowed values")
		}
		return true
	}
	kind, hasType := s.get("type")
	if !hasType {
		if literal, isLiteral := s.get("const"); isLiteral {
			switch v := literal.(type) {
			case string:
				if node.kind != jsonString || node.text != v {
					return fail("must be equal to constant")
				}
			case bool:
				if node.kind != jsonBool || node.flag != v {
					return fail("must be equal to constant")
				}
			case int:
				if node.kind != jsonNumber || node.number != float64(v) {
					return fail("must be equal to constant")
				}
			case float64:
				if node.kind != jsonNumber || node.number != v {
					return fail("must be equal to constant")
				}
			}
			return true
		}
	}
	isNumber := node.kind == jsonNumber && !math.IsInf(node.number, 0) && !math.IsNaN(node.number)
	switch kind {
	case "string":
		if literal, isLiteral := s.get("const"); isLiteral {
			// TypeBox reports a string literal's type failure and then its constant failure.
			ok := true
			if node.kind != jsonString {
				ok = fail("must be string")
			}
			if text, _ := literal.(string); node.kind != jsonString || node.text != text {
				ok = fail("must be equal to constant")
			}
			return ok
		}
		if node.kind != jsonString {
			return fail("must be string")
		}
		if minLength, ok := s.number("minLength"); ok && minLength > 0 {
			tooShort := false
			if minLength <= 1 {
				tooShort = len(node.text) == 0
			} else {
				tooShort = float64(len(utf16.Encode([]rune(node.text)))) < minLength
			}
			if tooShort {
				return fail("must not have fewer than " + strconv.FormatFloat(minLength, 'f', -1, 64) + " characters")
			}
		}
		if pat, ok := s.get("pattern"); ok {
			if expr, isStr := pat.(string); isStr {
				re, err := regexp.Compile(expr) //perf:ok cold config-schema validation compiles caller-supplied JSON Schema regex patterns
				if err != nil || !re.MatchString(node.text) {
					return fail("must match pattern " + expr)
				}
			}
		}
	case "number", "integer":
		if !isNumber {
			return fail("must be " + kind.(string))
		}
		// TypeBox checks the bounds of a number that is not an integer too: 0.5 for an integer of minimum 1 fails both.
		ok := true
		if kind == "integer" && node.number != math.Trunc(node.number) {
			ok = fail("must be integer")
		}
		if minimum, has := s.number("minimum"); has && node.number < minimum {
			ok = fail("must be >= " + strconv.FormatFloat(minimum, 'f', -1, 64))
		}
		if maximum, has := s.number("maximum"); has && node.number > maximum {
			ok = fail("must be <= " + strconv.FormatFloat(maximum, 'f', -1, 64))
		}
		if exclusive, has := s.number("exclusiveMinimum"); has && node.number <= exclusive {
			ok = fail("must be > " + strconv.FormatFloat(exclusive, 'f', -1, 64))
		}
		return ok
	case "boolean":
		if node.kind != jsonBool {
			return fail("must be boolean")
		}
	case "null":
		if node.kind != jsonNull {
			return fail("must be null")
		}
	case "array":
		if node.kind != jsonArray {
			return fail("must be array")
		}
		ok := true
		items := s.child("items")
		for i, item := range node.items {
			if !items.check(item, append(path[:len(path):len(path)], strconv.Itoa(i)), errs) {
				ok = false
			}
		}
		if maxItems, has := s.number("maxItems"); has && maxItems > 0 && float64(len(node.items)) > maxItems {
			ok = fail("must not have more than " + strconv.FormatFloat(maxItems, 'f', -1, 64) + " items")
		}
		if contains := s.child("contains"); contains != nil {
			matched := false
			for _, item := range node.items {
				var itemErrs []schemaError
				if contains.check(item, path, &itemErrs) {
					matched = true
					break
				}
			}
			if !matched {
				ok = fail("must contain at least 1 valid item(s)")
			}
		}
		return ok
	case "object":
		if node.kind != jsonObject {
			return fail("must be object")
		}
		ok := true
		var missing []string
		if rawReq, hasReq := s.get("required"); hasReq {
			reqItems, _ := rawReq.([]any)
			for _, item := range reqItems {
				name, _ := item.(string)
				if _, present := node.fields[name]; !present {
					missing = append(missing, name)
				}
			}
		}
		if len(missing) > 0 {
			*errs = append(*errs, schemaError{formatSchemaPath(path, missing[0]), "must have required properties " + strings.Join(missing, ", ")})
			ok = false
		}
		addl, hasAddl := s.get("additionalProperties")
		trackUnknown := false
		if hasAddl {
			switch a := addl.(type) {
			case bool:
				trackUnknown = !a
			case *Schema:
				trackUnknown = true
			}
		}
		var knownProps map[string]bool
		if properties := s.child("properties"); properties != nil {
			if trackUnknown {
				knownProps = make(map[string]bool, len(properties.kv))
			}
			for _, prop := range properties.kv {
				if trackUnknown {
					knownProps[prop.K] = true
				}
				if value, present := node.fields[prop.K]; present && !prop.V.(*Schema).check(value, append(path[:len(path):len(path)], prop.K), errs) {
					ok = false
				}
			}
		}
		var matchedPattern map[string]bool
		if pattern := s.child("patternProperties"); pattern != nil {
			if trackUnknown {
				matchedPattern = make(map[string]bool, len(node.keys))
			}
			for _, entry := range pattern.kv {
				elem := entry.V.(*Schema)
				if entry.K == "^.*$" {
					for _, key := range node.keys {
						if trackUnknown {
							matchedPattern[key] = true
						}
						if !elem.check(node.fields[key], append(path[:len(path):len(path)], key), errs) {
							ok = false
						}
					}
					continue
				}
				re, err := regexp.Compile(entry.K) //perf:ok cold config-schema validation compiles caller-supplied JSON Schema regex patterns
				if err != nil {
					ok = fail("invalid patternProperties " + entry.K)
					continue
				}
				for _, key := range node.keys {
					if re.MatchString(key) {
						if trackUnknown {
							matchedPattern[key] = true
						}
						if !elem.check(node.fields[key], append(path[:len(path):len(path)], key), errs) {
							ok = false
						}
					}
				}
			}
		}
		if trackUnknown {
			switch a := addl.(type) {
			case bool:
				for _, key := range node.keys {
					if !knownProps[key] && !matchedPattern[key] {
						*errs = append(*errs, schemaError{formatSchemaPath(path, key), "must NOT have additional properties"})
						ok = false
					}
				}
			case *Schema:
				for _, key := range node.keys {
					if !knownProps[key] && !matchedPattern[key] {
						if !a.check(node.fields[key], append(path[:len(path):len(path)], key), errs) {
							ok = false
						}
					}
				}
			}
		}
		return ok
	}
	return true
}
