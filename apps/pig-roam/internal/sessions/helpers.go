package sessions

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/store"
	"github.com/Pi-in-Go/PiG/durable"
	durableharness "github.com/Pi-in-Go/PiG/durable/harness"
)

func mustLocalContract(name string, decl contracts.LocalDeclaration) *contracts.Contract {
	c, err := contracts.Local(name, decl)
	if err != nil {
		panic(fmt.Sprintf("sessions: declare local contract %s: %v", name, err))
	}
	return c
}

func mustRemoteContract(name string, decl contracts.RemoteDeclaration) *contracts.Contract {
	c, err := contracts.Remote(name, decl)
	if err != nil {
		panic(fmt.Sprintf("sessions: declare remote contract %s: %v", name, err))
	}
	return c
}

func mustDefineTable(name string, opts store.TableOptions) *store.TableDefinition {
	def, err := store.DefineTable(name, opts)
	if err != nil {
		panic(fmt.Sprintf("sessions: define table %s: %v", name, err))
	}
	return def
}

func invalidArgs(detail string, msg ...contracts.MessageData) error {
	if len(msg) > 0 {
		return data.Invalid(data.ReasonArgs, detail, messageDataToJSON(msg[0]))
	}
	return data.Invalid(data.ReasonArgs, detail)
}

func forbiddenErr(detail string, msg ...contracts.MessageData) error {
	if len(msg) > 0 {
		return data.Forbidden(detail, messageDataToJSON(msg[0]))
	}
	return data.Forbidden(detail)
}

func messageDataToJSON(m contracts.MessageData) *delta.JsonObject {
	params := m.Params
	if params == nil {
		params = []any{}
	}
	return delta.JsonObjectOf(
		"namespace", m.Namespace,
		"key", m.Key,
		"params", params,
	)
}

func incarnationFromContext(ctx context.Context) string {
	if c, ok := ctx.(host.Ctx); ok {
		return c.Incarnation()
	}
	return ""
}

func principalFromContext(ctx context.Context) data.Principal {
	if c, ok := ctx.(host.Ctx); ok {
		return c.Principal()
	}
	return nil
}

func jsonStr(obj *delta.JsonObject, key string) string {
	if obj == nil {
		return ""
	}
	v, _ := obj.Value(key).(string)
	return v
}

func jsonOptStr(obj *delta.JsonObject, key string) (string, bool) {
	if obj == nil {
		return "", false
	}
	v, ok := obj.Get(key)
	if !ok || v == nil {
		return "", false
	}
	s, ok := v.(string)
	return s, ok
}

func jsonInt64(obj *delta.JsonObject, key string) int64 {
	if obj == nil {
		return 0
	}
	return anyToInt64(obj.Value(key))
}

func jsonBool(obj *delta.JsonObject, key string) bool {
	if obj == nil {
		return false
	}
	b, _ := obj.Value(key).(bool)
	return b
}

func anyToInt64(v any) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case int:
		return int64(n)
	case int32:
		return int64(n)
	case float64:
		return int64(n)
	case float32:
		return int64(n)
	default:
		return 0
	}
}

func rowStr(row store.Row, key string) string {
	if row == nil {
		return ""
	}
	s, _ := row[key].(string)
	return s
}

func rowInt64(row store.Row, key string) int64 {
	if row == nil {
		return 0
	}
	return anyToInt64(row[key])
}

func cloneJSONObject(obj *delta.JsonObject) *delta.JsonObject {
	if obj == nil {
		return nil
	}
	out := delta.NewJsonObject(obj.Len())
	for _, k := range obj.Keys() {
		out.Set(k, obj.Value(k))
	}
	return out
}

func cloneJSONObjectWithout(obj *delta.JsonObject, drop string) *delta.JsonObject {
	if obj == nil {
		return nil
	}
	out := delta.NewJsonObject(obj.Len())
	for _, k := range obj.Keys() {
		if k == drop {
			continue
		}
		out.Set(k, obj.Value(k))
	}
	return out
}

func anyToDeltaJSON(v any) (delta.JsonValue, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return nil, err
	}
	return convertToDelta(decoded), nil
}

func convertToDelta(v any) delta.JsonValue {
	switch x := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		obj := delta.NewJsonObject(len(keys))
		for _, k := range keys {
			obj.Set(k, convertToDelta(x[k]))
		}
		return obj
	case []any:
		arr := make([]any, len(x))
		for i, item := range x {
			arr[i] = convertToDelta(item)
		}
		return arr
	default:
		return x
	}
}

func entryRecordToJSON(rec durable.EntryRecord) (*delta.JsonObject, error) {
	val, err := anyToDeltaJSON(rec)
	if err != nil {
		return nil, err
	}
	obj, _ := val.(*delta.JsonObject)
	return obj, nil
}

func conversationViewToJSON(view durableharness.ConversationView) (*delta.JsonObject, error) {
	val, err := anyToDeltaJSON(view)
	if err != nil {
		return nil, err
	}
	obj, _ := val.(*delta.JsonObject)
	return obj, nil
}

func refQuery(ref *host.Reference, member, name string) (*host.ReferenceQuery, error) {
	if ref == nil {
		return nil, invalidArgs("sessions: nil reference")
	}
	qs := ref.Queries(member)
	q := qs[name]
	if q == nil {
		return nil, invalidArgs(fmt.Sprintf("sessions: missing query %s.%s", member, name))
	}
	return q, nil
}
