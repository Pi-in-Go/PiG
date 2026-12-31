package data

import (
	"context"
	"math"
	"reflect"
	"runtime"
	"slices"
	"sync"
	"weak"

	chordctx "github.com/Pi-in-Go/PiG/chord/context"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/internal/chord/chordjson"
	"github.com/Pi-in-Go/PiG/internal/jsparity"
	"github.com/Pi-in-Go/PiG/internal/jsstring"
	"github.com/Pi-in-Go/PiG/telemetry"
)

// Ports packages/chord/src/data/principal.ts: the app's caller identities, and the keys Chord derives from them.

// Principal is an app's principal: plain JSON with a `kind`. Chord never persists it. It is a pointer so that a
// principal has the identity upstream's per-object cache is keyed by.
type Principal = *delta.JsonObject

// PrincipalKeyFunction is an app's own principal key function; it must be the same function on every host.
//
// Go forced difference: a Go func value has no identity to key a cache by (two closures of one literal compare
// equal by code pointer), so the function is held in a struct whose pointer is its identity and which owns the cache
// of the keys it computed. A live principal therefore never retains a dropped function, as upstream's
// WeakMap-of-WeakMaps guarantees, because the function's cache lives in the function.
type PrincipalKeyFunction struct {
	key  func(Principal) string
	keys principalKeys
}

// NewPrincipalKeyFunction wraps an app's key function; the result is the function's identity.
func NewPrincipalKeyFunction(key func(Principal) string) *PrincipalKeyFunction {
	return &PrincipalKeyFunction{key: key}
}

// PrincipalKey is the key of a principal: its canonical JSON, or customKey's result. Cached per principal object; a
// custom key's cache is owned by the function too, so a live principal never retains a dropped function. customKey nil
// is upstream's absent argument.
func PrincipalKey(principal Principal, ctx context.Context, customKey *PrincipalKeyFunction) string {
	cache := &defaultKeys
	if customKey != nil {
		cache = &customKey.keys
	}
	if key, ok := cache.get(principal); ok {
		return key
	}
	var key string
	if customKey == nil {
		key = CanonicalJson(principal, ctx)
	} else {
		key = customKey.key(principal)
	}
	cache.set(principal, key)
	return key
}

// SamePrincipal is whether principal is other: the same default key (canonical JSON), each computed once per principal
// object; no principal (nil, upstream's `undefined`) is none (Pi main de229e073).
func SamePrincipal(principal, other Principal, ctx context.Context) bool {
	return principal != nil && PrincipalKey(principal, ctx, nil) == PrincipalKey(other, ctx, nil)
}

// defaultKeys is the cache of default keys, by principal.
var defaultKeys principalKeys

// PrincipalJson is a principal's own JSON, as the wire carries it (its fields in insertion order): two principals give
// the same text only when they serialize equally. Cached per principal object, one walk counted per object (the caller
// part of the key under which the references of a host share one wire hold).
func PrincipalJson(principal Principal, ctx context.Context) string {
	if json, ok := wireJson.get(principal); ok {
		return json
	}
	chordctx.Telemetry(ctx).Metrics().Counter("chord.data.walks", telemetry.InstrumentOptions{}).Add(1, nil)
	encoded, err := chordjson.Marshal(principal)
	if err != nil {
		// Only a non-JSON value fails; a principal is plain JSON.
		panic("data: JSON of a non-JSON principal: " + err.Error())
	}
	json := string(encoded)
	wireJson.set(principal, json)
	return json
}

// wireJson is the cache of principals' own JSON, by principal.
var wireJson principalKeys

// principalKeys is a cache of principal keys that does not retain its principals: entries are keyed by weak pointer
// and removed once the principal is collected.
type principalKeys struct {
	mu      sync.Mutex
	entries map[weak.Pointer[delta.JsonObject]]string
}

func (cache *principalKeys) get(principal Principal) (string, bool) {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	key, ok := cache.entries[weak.Make(principal)]
	return key, ok
}

func (cache *principalKeys) set(principal Principal, key string) {
	ref := weak.Make(principal)
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if _, ok := cache.entries[ref]; ok {
		cache.entries[ref] = key
		return
	}
	if cache.entries == nil {
		cache.entries = map[weak.Pointer[delta.JsonObject]]string{}
	}
	cache.entries[ref] = key
	// The cleanup holds the cache weakly: a custom function's cache must be collectable while the principal lives.
	owner := weak.Make(cache)
	runtime.AddCleanup(principal, func(ref weak.Pointer[delta.JsonObject]) {
		if live := owner.Value(); live != nil {
			live.mu.Lock()
			delete(live.entries, ref)
			live.mu.Unlock()
		}
	}, ref)
}

// CanonicalJson is canonical JSON: sorted object keys (by UTF-16 code unit, as JavaScript's sort), `-0` written as `0`.
// Counts one walk.
func CanonicalJson(value delta.JsonValue, ctx context.Context) string {
	text, err := canonicalText(value, ctx, nil)
	if err != nil {
		panic("data: canonical JSON of a non-JSON value: " + err.Error())
	}
	return text
}

// CanonicalJsonOnly checks named query arguments during the canonical walk. Invalid arguments have no sharing key.
func CanonicalJsonOnly(value any, ctx context.Context) (string, error) {
	return canonicalText(value, ctx, make(map[canonicalVisit]bool))
}

// Only ancestors are active: siblings may share an object. Slices with the same first element but different lengths are distinct views.
type canonicalVisit struct {
	pointer uintptr
	length  int
}

type canonicalWriter struct {
	out    []byte
	active map[canonicalVisit]bool
}

func canonicalText(value any, ctx context.Context, active map[canonicalVisit]bool) (string, error) {
	chordctx.Telemetry(ctx).Metrics().Counter("chord.data.walks", telemetry.InstrumentOptions{}).Add(1, nil)
	w := canonicalWriter{active: active}
	if err := w.write(value); err != nil {
		return "", err
	}
	return string(w.out), nil
}

func nonJSONArgument(what string) error {
	return Invalid(ReasonArgs, "a query's arguments are JSON only, not "+what)
}

func (w *canonicalWriter) write(value any) error {
	switch v := value.(type) {
	case nil:
		w.out = append(w.out, "null"...)
	case bool:
		w.out = jsparity.AppendBool(w.out, v)
	case string:
		w.out = jsstring.AppendString(w.out, v)
	case float64:
		return w.number(v)
	case float32:
		return w.number(float64(v))
	case int, int8, int16, int32, int64:
		w.out = jsparity.AppendInt(w.out, reflect.ValueOf(v).Int())
	case uint, uint8, uint16, uint32, uint64:
		w.out = jsparity.AppendNumber(w.out, float64(reflect.ValueOf(v).Uint()))
	case []any, *delta.JsonObject, map[string]any:
		return w.container(v)
	default:
		if w.active != nil {
			if _, bytes := v.([]byte); bytes {
				return nonJSONArgument("bytes")
			}
			if reflect.TypeOf(v).Kind() == reflect.Func {
				return nonJSONArgument("a function")
			}
			return nonJSONArgument("an object of a class")
		}
		var err error
		w.out, err = jsstring.AppendMarshalJSON(w.out, value)
		return err
	}
	return nil
}

func (w *canonicalWriter) number(n float64) error {
	if w.active != nil {
		switch {
		case math.IsNaN(n):
			return nonJSONArgument("NaN")
		case math.IsInf(n, 1):
			return nonJSONArgument("Infinity")
		case math.IsInf(n, -1):
			return nonJSONArgument("-Infinity")
		}
	}
	w.out = jsparity.AppendNumber(w.out, n)
	return nil
}

func (w *canonicalWriter) container(value any) error {
	if w.active != nil {
		key := canonicalVisit{pointer: reflect.ValueOf(value).Pointer()}
		if items, ok := value.([]any); ok {
			key.length = len(items)
		} else if key.pointer == 0 {
			return nonJSONArgument("an object of a class")
		}
		if w.active[key] {
			return nonJSONArgument("a cycle")
		}
		w.active[key] = true
		defer delete(w.active, key)
	}
	switch v := value.(type) {
	case []any:
		w.out = append(w.out, '[')
		for i, item := range v {
			if i != 0 {
				w.out = append(w.out, ',')
			}
			if err := w.write(item); err != nil {
				return err
			}
		}
		w.out = append(w.out, ']')
	case *delta.JsonObject:
		return w.object(v.Keys(), v.Value)
	case map[string]any:
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		return w.object(keys, func(key string) any { return v[key] })
	}
	return nil
}

func (w *canonicalWriter) object(keys []string, member func(string) any) error {
	slices.SortFunc(keys, compareUTF16)
	w.out = append(w.out, '{')
	for i, key := range keys {
		if i != 0 {
			w.out = append(w.out, ',')
		}
		w.out = append(jsstring.AppendString(w.out, key), ':')
		if err := w.write(member(key)); err != nil {
			return err
		}
	}
	w.out = append(w.out, '}')
	return nil
}

// compareUTF16 orders strings by UTF-16 code unit, as JavaScript's default sort does.
func compareUTF16(left, right string) int {
	leftUnits, rightUnits := jsstring.ToUTF16(left), jsstring.ToUTF16(right)
	return slices.Compare(leftUnits, rightUnits)
}
