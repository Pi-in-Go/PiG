package data_test

import (
	"context"
	"math"
	"runtime"
	"testing"
	"time"
	"weak"

	chordctx "github.com/Pi-in-Go/PiG/chord/context"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/internal/nexttest"
)

// Ports packages/chord/test/data/principal.test.ts.

func user(id string) data.Principal { return delta.JsonObjectOf("kind", "user", "id", id) }

func TestCanonicalJson(t *testing.T) {
	t.Run("sorts object keys and writes -0 as 0", func(t *testing.T) {
		value := delta.JsonObjectOf("b", 1.0, "a", []any{delta.JsonObjectOf("d", math.Copysign(0, -1), "c", nil)})
		if got, want := data.CanonicalJson(value, chordctx.Background()), `{"a":[{"c":null,"d":0}],"b":1}`; got != want {
			t.Fatalf("CanonicalJson = %s, want %s", got, want)
		}
		if got := data.CanonicalJson("x", chordctx.Background()); got != `"x"` {
			t.Fatalf("CanonicalJson(x) = %s", got)
		}
	})

	t.Run("orders keys by UTF-16 code units, as Array.prototype.sort does", func(t *testing.T) {
		// U+FFFF (one unit, 0xFFFF) sorts after U+10000 (units 0xD800 0xDC00), unlike byte order.
		value := delta.JsonObjectOf("\uffff", 1.0, "\U00010000", 2.0)
		if got, want := data.CanonicalJson(value, chordctx.Background()), "{\"\U00010000\":2,\"\uffff\":1}"; got != want {
			t.Fatalf("CanonicalJson = %s, want %s", got, want)
		}
	})

	t.Run("writes non-finite numbers as null and handles empty containers and null", func(t *testing.T) {
		bg := chordctx.Background()
		odd := delta.JsonObjectOf("inf", math.Inf(1), "list", []any{1.0, math.NaN(), nil}, "nan", math.NaN(), "negInf", math.Inf(-1))
		if got, want := data.CanonicalJson(odd, bg), `{"inf":null,"list":[1,null,null],"nan":null,"negInf":null}`; got != want {
			t.Fatalf("CanonicalJson(odd) = %s, want %s", got, want)
		}
		for _, c := range []struct {
			name  string
			value delta.JsonValue
			want  string
		}{
			{"NaN", math.NaN(), "null"},
			{"+Inf", math.Inf(1), "null"},
			{"-Inf", math.Inf(-1), "null"},
			{"empty slice", []any{}, "[]"},
			{"empty JsonObject", delta.NewJsonObject(0), "{}"},
			{"empty map", map[string]any{}, "{}"},
			{"null", nil, "null"},
		} {
			if got := data.CanonicalJson(c.value, bg); got != c.want {
				t.Fatalf("CanonicalJson(%s) = %s, want %s", c.name, got, c.want)
			}
		}
	})

	t.Run("counts one walk", func(t *testing.T) {
		got := nexttest.Counted(t, func(ctx context.Context) {
			data.CanonicalJson(delta.JsonObjectOf("a", []any{1.0, 2.0}), ctx)
		})
		if want := (nexttest.Counts{Walks: 1}); got != want {
			t.Fatalf("counts = %+v, want %+v", got, want)
		}
	})
}

func TestCanonicalJsonOnly(t *testing.T) {
	bg := chordctx.Background()
	requireInvalidArgs := func(t *testing.T, err error, wantMsg string) {
		t.Helper()
		chordErr, ok := data.IsChordError(err)
		if !ok || chordErr.Code != data.CodeInvalid || chordErr.Reason != data.ReasonArgs || chordErr.Message != wantMsg {
			t.Fatalf("err = %#v, want invalid/args %q", err, wantMsg)
		}
	}

	t.Run("writes valid JSON, null, negative zero, and equivalent sorted maps and objects", func(t *testing.T) {
		obj := delta.JsonObjectOf("b", 1.0, "a", []any{delta.JsonObjectOf("d", math.Copysign(0, -1), "c", nil)})
		mapped := map[string]any{"b": 1.0, "a": []any{map[string]any{"d": math.Copysign(0, -1), "c": nil}}}
		want := data.CanonicalJson(obj, bg)
		for _, c := range []struct {
			name  string
			value any
			want  string
		}{
			{"JsonObject with -0", obj, want},
			{"equivalent map", mapped, want},
			{"UTF-16 sorted map", map[string]any{"\uffff": 1.0, "\U00010000": 2.0}, "{\"\U00010000\":2,\"\uffff\":1}"},
			{"UTF-16 sorted JsonObject", delta.JsonObjectOf("\uffff", 1.0, "\U00010000", 2.0), "{\"\U00010000\":2,\"\uffff\":1}"},
			{"null", nil, "null"},
			{"-0", math.Copysign(0, -1), "0"},
			{"valid nested", delta.JsonObjectOf("fine", []any{1.0, "a", true, nil, delta.NewJsonObject(0)}), `{"fine":[1,"a",true,null,{}]}`},
		} {
			got, err := data.CanonicalJsonOnly(c.value, bg)
			if err != nil || got != c.want {
				t.Fatalf("CanonicalJsonOnly(%s) = %q, %v; want %q, nil", c.name, got, err, c.want)
			}
		}
	})

	t.Run("allows repeated shared siblings", func(t *testing.T) {
		sharedObj := delta.JsonObjectOf("x", 1.0)
		sharedMap := map[string]any{"x": 1.0}
		sharedSlice := []any{1.0}
		prefix := []any{1.0, nil}
		prefix[1] = prefix[:1]
		for _, c := range []struct {
			name  string
			value any
			want  string
		}{
			{"JsonObject", delta.JsonObjectOf("a", sharedObj, "b", []any{sharedObj}), `{"a":{"x":1},"b":[{"x":1}]}`},
			{"map", map[string]any{"a": sharedMap, "b": []any{sharedMap}}, `{"a":{"x":1},"b":[{"x":1}]}`},
			{"slice", delta.JsonObjectOf("a", sharedSlice, "b", []any{sharedSlice}), `{"a":[1],"b":[[1]]}`},
			{"shorter slice of the same array", prefix, `[1,[1]]`},
		} {
			got, err := data.CanonicalJsonOnly(c.value, bg)
			if err != nil || got != c.want {
				t.Fatalf("CanonicalJsonOnly(shared %s) = %q, %v; want %q, nil", c.name, got, err, c.want)
			}
		}
	})

	t.Run("refuses malformed leaves with invalid/args and exact upstream message", func(t *testing.T) {
		for _, c := range []struct {
			name  string
			value any
			want  string
		}{
			{"bytes", []byte{7}, "a query's arguments are JSON only, not bytes"},
			{"nested bytes", delta.JsonObjectOf("deep", []any{1.0, []byte{7}}), "a query's arguments are JSON only, not bytes"},
			{"first in canonical order", delta.JsonObjectOf("z", math.NaN(), "a", []byte{7}), "a query's arguments are JSON only, not bytes"},
			{"function", delta.JsonObjectOf("f", func() {}), "a query's arguments are JSON only, not a function"},
			{"NaN", delta.JsonObjectOf("n", math.NaN()), "a query's arguments are JSON only, not NaN"},
			{"+Inf", delta.JsonObjectOf("p", math.Inf(1)), "a query's arguments are JSON only, not Infinity"},
			{"-Inf", delta.JsonObjectOf("m", math.Inf(-1)), "a query's arguments are JSON only, not -Infinity"},
			{"class", delta.JsonObjectOf("at", time.Unix(0, 0).UTC()), "a query's arguments are JSON only, not an object of a class"},
		} {
			got, err := data.CanonicalJsonOnly(c.value, bg)
			if got != "" {
				t.Fatalf("%s: CanonicalJsonOnly returned %q on error", c.name, got)
			}
			requireInvalidArgs(t, err, c.want)
		}
	})

	t.Run("counts one walk on success and on error", func(t *testing.T) {
		var okErr, badErr error
		okCounts := nexttest.Counted(t, func(ctx context.Context) {
			_, okErr = data.CanonicalJsonOnly(delta.JsonObjectOf("a", []any{1.0, 2.0}), ctx)
		})
		badCounts := nexttest.Counted(t, func(ctx context.Context) {
			_, badErr = data.CanonicalJsonOnly(delta.JsonObjectOf("deep", []any{1.0, []byte{7}}), ctx)
		})
		if want := (nexttest.Counts{Walks: 1}); okErr != nil || okCounts != want || badCounts != want {
			t.Fatalf("counts = %+v (err=%v), %+v; want %+v each", okCounts, okErr, badCounts, want)
		}
		requireInvalidArgs(t, badErr, "a query's arguments are JSON only, not bytes")
	})

	t.Run("cycle/map", func(t *testing.T) {
		cyclic := map[string]any{}
		cyclic["self"] = map[string]any{"back": cyclic}
		_, err := data.CanonicalJsonOnly(cyclic, bg)
		requireInvalidArgs(t, err, "a query's arguments are JSON only, not a cycle")
	})

	t.Run("cycle/slice", func(t *testing.T) {
		cyclic := []any{nil}
		cyclic[0] = cyclic
		_, err := data.CanonicalJsonOnly(cyclic, bg)
		requireInvalidArgs(t, err, "a query's arguments are JSON only, not a cycle")
	})

	t.Run("cycle/JsonObject", func(t *testing.T) {
		cyclic := delta.NewJsonObject(1)
		cyclic.Set("self", delta.JsonObjectOf("back", cyclic))
		_, err := data.CanonicalJsonOnly(cyclic, bg)
		requireInvalidArgs(t, err, "a query's arguments are JSON only, not a cycle")
	})
}

func TestPrincipalKey(t *testing.T) {
	bg := chordctx.Background()

	t.Run("defaults to the canonical JSON, whatever the property order", func(t *testing.T) {
		if got, want := data.PrincipalKey(user("u1"), bg, nil), `{"id":"u1","kind":"user"}`; got != want {
			t.Fatalf("PrincipalKey = %s, want %s", got, want)
		}
		swapped := delta.JsonObjectOf("id", "u1", "kind", "user")
		if data.PrincipalKey(swapped, bg, nil) != data.PrincipalKey(user("u1"), bg, nil) {
			t.Fatal("property order changed the key")
		}
	})

	t.Run("uses a custom key function when given", func(t *testing.T) {
		byID := data.NewPrincipalKeyFunction(func(principal data.Principal) string {
			kind, _ := principal.Get("kind")
			id, _ := principal.Get("id")
			return kind.(string) + ":" + id.(string)
		})
		if got := data.PrincipalKey(user("u1"), bg, byID); got != "user:u1" {
			t.Fatalf("PrincipalKey = %s", got)
		}
	})

	t.Run("caches per principal object: no second walk", func(t *testing.T) {
		principal := user("u1")
		first := nexttest.Counted(t, func(ctx context.Context) { data.PrincipalKey(principal, ctx, nil) })
		second := nexttest.Counted(t, func(ctx context.Context) { data.PrincipalKey(principal, ctx, nil) })
		if first.Walks != 1 || second.Walks != 0 {
			t.Fatalf("walks = %d, %d, want 1, 0", first.Walks, second.Walks)
		}
	})

	t.Run("caches custom keys per function", func(t *testing.T) {
		principal := user("u1")
		calls := 0
		custom := data.NewPrincipalKeyFunction(func(data.Principal) string {
			calls++
			return "key" + string(rune('0'+calls))
		})
		if first, second := data.PrincipalKey(principal, bg, custom), data.PrincipalKey(principal, bg, custom); first != "key1" || second != "key1" {
			t.Fatalf("keys = %s, %s, want key1, key1", first, second)
		}
		if got := data.PrincipalKey(principal, bg, data.NewPrincipalKeyFunction(func(data.Principal) string { return "other" })); got != "other" {
			t.Fatalf("other = %s", got)
		}
		if got := data.PrincipalKey(principal, bg, nil); got != `{"id":"u1","kind":"user"}` {
			t.Fatalf("default = %s", got)
		}
	})

	t.Run("two closures of one literal with different state are different functions", func(t *testing.T) {
		principal := user("u1")
		keyed := func(key string) *data.PrincipalKeyFunction {
			return data.NewPrincipalKeyFunction(func(data.Principal) string { return key })
		}
		if first, second := data.PrincipalKey(principal, bg, keyed("a")), data.PrincipalKey(principal, bg, keyed("b")); first != "a" || second != "b" {
			t.Fatalf("keys = %s, %s, want a, b", first, second)
		}
	})

	t.Run("never retains a dropped custom key function while its principal lives", func(t *testing.T) {
		principal := user("u1")
		ref := func() weak.Pointer[data.PrincipalKeyFunction] {
			custom := data.NewPrincipalKeyFunction(func(data.Principal) string { return "k" })
			data.PrincipalKey(principal, bg, custom)
			return weak.Make(custom)
		}()
		nexttest.ExpectCollected(t, ref)
		if got := data.PrincipalKey(principal, bg, nil); got == "" {
			t.Fatal("empty key")
		}
		runtime.KeepAlive(principal)
	})

	t.Run("does not retain dropped principals", func(t *testing.T) {
		custom := data.NewPrincipalKeyFunction(func(data.Principal) string { return "k" })
		ref := func() weak.Pointer[delta.JsonObject] {
			principal := user("gone")
			data.PrincipalKey(principal, bg, nil)
			data.PrincipalKey(principal, bg, custom)
			return weak.Make(principal)
		}()
		nexttest.ExpectCollected(t, ref)
		runtime.KeepAlive(custom)
	})
}

// Ports packages/chord/test/data/principal.test.ts, "samePrincipal" (Pi main de229e073): the kit's owner is a principal the
// app chooses, recognized by canonical JSON.
func TestSamePrincipal(t *testing.T) {
	bg := chordctx.Background()
	ada := user("u1")

	t.Run("matches the same canonical JSON, whatever the property order; nothing else", func(t *testing.T) {
		for _, c := range []struct {
			name      string
			principal data.Principal
			want      bool
		}{
			{"the same members in another order", delta.JsonObjectOf("id", "u1", "kind", "user"), true},
			{"an extra member", delta.JsonObjectOf("kind", "user", "id", "u1", "name", "Ada"), false},
			{"another kind", delta.JsonObjectOf("kind", "guest", "id", "u1"), false},
			{"no principal", nil, false},
		} {
			if got := data.SamePrincipal(c.principal, ada, bg); got != c.want {
				t.Fatalf("%s: SamePrincipal = %v, want %v", c.name, got, c.want)
			}
		}
	})

	t.Run("computes each principal's key once (cost guard)", func(t *testing.T) {
		owner := user("owner")
		caller := user("owner")
		walks := func(work func(ctx context.Context)) int { return nexttest.Counted(t, work).Walks }
		if got := walks(func(ctx context.Context) {
			data.SamePrincipal(caller, owner, ctx)
			data.SamePrincipal(caller, owner, ctx)
		}); got != 2 {
			t.Fatalf("walks = %d, want 2 (the owner's and the caller's key, once each)", got)
		}
		if got := walks(func(ctx context.Context) { data.SamePrincipal(user("owner"), owner, ctx) }); got != 1 {
			t.Fatalf("walks for a new principal object = %d, want 1", got)
		}
	})
}

// Ports packages/chord/test/data/principal.test.ts, "principalJson" (Pi main 47e9d74f9): the caller part of the key under
// which the references of a host share one wire hold.
func TestPrincipalJson(t *testing.T) {
	bg := chordctx.Background()

	t.Run("is the principal's own JSON, its fields in insertion order: equal only when they serialize equally", func(t *testing.T) {
		if got, want := data.PrincipalJson(user("u1"), bg), `{"kind":"user","id":"u1"}`; got != want {
			t.Fatalf("PrincipalJson = %s, want %s", got, want)
		}
		if data.PrincipalJson(delta.JsonObjectOf("id", "u1", "kind", "user"), bg) == data.PrincipalJson(user("u1"), bg) {
			t.Fatal("another property order gave the same JSON")
		}
		if first, second := data.PrincipalJson(user("u1"), bg), data.PrincipalJson(user("u1"), bg); first != second {
			t.Fatalf("two principals that serialize equally gave different JSON: %s, %s", first, second)
		}
	})

	t.Run("caches per principal object: one walk per object (cost guard)", func(t *testing.T) {
		principal := user("u1")
		walks := nexttest.Counted(t, func(ctx context.Context) {
			data.PrincipalJson(principal, ctx)
			data.PrincipalJson(principal, ctx)
		}).Walks
		if walks != 1 {
			t.Fatalf("walks = %d, want 1", walks)
		}
		walks += nexttest.Counted(t, func(ctx context.Context) { data.PrincipalJson(user("u1"), ctx) }).Walks
		if walks != 2 {
			t.Fatalf("walks = %d, want 2", walks)
		}
	})

	t.Run("does not retain dropped principals", func(t *testing.T) {
		ref := func() weak.Pointer[delta.JsonObject] {
			principal := user("dropped")
			data.PrincipalJson(principal, bg)
			return weak.Make(principal)
		}()
		nexttest.ExpectCollected(t, ref)
	})
}
