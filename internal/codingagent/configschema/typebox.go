// Package configschema renders the JSON Schema artifacts of Pi's configuration files (models.json, settings.json, keybindings.json and
// themes) from Go schema trees. The trees mirror the TypeBox schemas of Pi's coding-agent and ai packages, and Render mirrors
// packages/coding-agent/scripts/generate-schemas.ts: node order, annotation placement and $defs extraction follow the TypeScript output.
package configschema

import (
	"bytes"
	"encoding/json"
	"strings"
)

// Schema is one JSON Schema node whose keys keep their insertion order, the order in which JSON.stringify writes a TypeBox schema.
type Schema struct{ kv []Opt }

// Opt is one schema keyword, in the order the TypeScript options object lists it.
type Opt struct {
	K string
	V any
}

// Prop is one object property.
type Prop struct {
	Name     string
	Schema   *Schema
	Optional bool
}

// P is a required property and Optional an optional one (Type.Optional).
func P(name string, s *Schema) Prop        { return Prop{Name: name, Schema: s} }
func Optional(name string, s *Schema) Prop { return Prop{Name: name, Schema: s, Optional: true} }

// D is the description option and Default the default option.
func D(text string) Opt      { return Opt{"description", text} }
func Default(v any) Opt      { return Opt{"default", v} }
func node(kv ...Opt) *Schema { return &Schema{kv: kv} }

func nodeWithOpts(opts []Opt, base ...Opt) *Schema {
	kv := make([]Opt, len(base), len(base)+len(opts))
	copy(kv, base)
	return withOpts(&Schema{kv: kv}, opts)
}

func withOpts(s *Schema, opts []Opt) *Schema {
	if len(opts) == 0 {
		return s
	}
	for _, o := range opts {
		s.set(o.K, o.V)
	}
	return s
}

func (s *Schema) set(key string, value any) {
	for i := range s.kv {
		if s.kv[i].K == key {
			s.kv[i].V = value
			return
		}
	}
	s.kv = append(s.kv, Opt{key, value})
}

func (s *Schema) get(key string) (any, bool) {
	for _, o := range s.kv {
		if o.K == key {
			return o.V, true
		}
	}
	return nil, false
}

func (s *Schema) clone() *Schema { return &Schema{kv: append([]Opt(nil), s.kv...)} }

// With returns a copy of the schema with the options set (Type options passed as the last TypeBox argument).
func (s *Schema) With(opts ...Opt) *Schema { return withOpts(s.clone(), opts) }

func String(opts ...Opt) *Schema  { return nodeWithOpts(opts, Opt{"type", "string"}) }
func Number(opts ...Opt) *Schema  { return nodeWithOpts(opts, Opt{"type", "number"}) }
func Integer(opts ...Opt) *Schema { return nodeWithOpts(opts, Opt{"type", "integer"}) }
func Boolean(opts ...Opt) *Schema { return nodeWithOpts(opts, Opt{"type", "boolean"}) }
func Null(opts ...Opt) *Schema    { return nodeWithOpts(opts, Opt{"type", "null"}) }

// Literal is Type.Literal of a string, a boolean or a number.
func Literal(value any, opts ...Opt) *Schema {
	kind := "string"
	switch value.(type) {
	case bool:
		kind = "boolean"
	case int, float64:
		kind = "number"
	}
	return nodeWithOpts(opts, Opt{"type", kind}, Opt{"const", value})
}

// Union is Type.Union.
func Union(alternatives []*Schema, opts ...Opt) *Schema {
	list := make([]any, len(alternatives))
	for i, a := range alternatives {
		list[i] = a
	}
	return nodeWithOpts(opts, Opt{"anyOf", list})
}

func Array(items *Schema, opts ...Opt) *Schema {
	return nodeWithOpts(opts, Opt{"type", "array"}, Opt{"items", items})
}

// Unknown is Type.Unknown, which accepts any value.
func Unknown(opts ...Opt) *Schema { return nodeWithOpts(opts) }

// Record is Type.Record(Type.String(), value): an object whose every property matches value.
func Record(value *Schema, opts ...Opt) *Schema {
	return nodeWithOpts(opts, Opt{"type", "object"}, Opt{"patternProperties", node(Opt{"^.*$", value})})
}

// Object is Type.Object: the required list holds the properties that are not Optional.
func Object(props []Prop, opts ...Opt) *Schema {
	var required []any
	properties := &Schema{kv: make([]Opt, len(props))}
	for i, p := range props {
		if !p.Optional {
			required = append(required, p.Name)
		}
		properties.kv[i] = Opt{p.Name, p.Schema}
	}
	kv := make([]Opt, 0, 3+len(opts))
	kv = append(kv, Opt{"type", "object"})
	if required != nil {
		kv = append(kv, Opt{"required", required})
	}
	kv = append(kv, Opt{"properties", properties})
	return withOpts(&Schema{kv: kv}, opts)
}

// Ref is a local reference to a $defs entry; annotations follow the $ref like the generator's output.
func ref(name string, annotations []Opt) *Schema {
	return nodeWithOpts(annotations, Opt{"$ref", "#/$defs/" + name})
}

// marshal writes JSON.stringify(value, null, 2) for a schema tree.
func marshal(v any, indent string, buf *bytes.Buffer) {
	switch t := v.(type) {
	case *Schema:
		if len(t.kv) == 0 {
			buf.WriteString("{}")
			return
		}
		buf.WriteString("{\n")
		for i, o := range t.kv {
			buf.WriteString(indent + "  ")
			writeString(buf, o.K)
			buf.WriteString(": ")
			marshal(o.V, indent+"  ", buf)
			if i < len(t.kv)-1 {
				buf.WriteString(",")
			}
			buf.WriteString("\n")
		}
		buf.WriteString(indent + "}")
	case []any:
		if len(t) == 0 {
			buf.WriteString("[]")
			return
		}
		buf.WriteString("[\n")
		for i, item := range t {
			buf.WriteString(indent + "  ")
			marshal(item, indent+"  ", buf)
			if i < len(t)-1 {
				buf.WriteString(",")
			}
			buf.WriteString("\n")
		}
		buf.WriteString(indent + "]")
	case string:
		writeString(buf, t)
	case nil:
		buf.WriteString("null")
	default:
		data, err := json.Marshal(t)
		if err != nil {
			panic(err)
		}
		buf.Write(data)
	}
}

// writeString writes a JSON string without the HTML escaping encoding/json applies, as JSON.stringify does.
func writeString(buf *bytes.Buffer, s string) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(s); err != nil {
		panic(err)
	}
	buf.WriteString(strings.TrimSuffix(b.String(), "\n"))
}
