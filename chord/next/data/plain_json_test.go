// SPDX-License-Identifier: MIT

package data_test

import (
	"math"
	"runtime/debug"
	"slices"
	"testing"

	chordctx "github.com/Pi-in-Go/PiG/chord/context"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
)

// Tests of plain JSON compared without text (`plain_json.go`): equal exactly when canonical JSON's texts are (random
// plain values and their remixes: other objects, keys in another order, -0 for 0), with a skipped key, nested any
// depth; a comparison of equal values allocates no text (cost guard).
// Ports packages/chord/test/data/plain-json.test.ts.

func seededPlainJSON(seed int64) func() float64 {
	return func() float64 {
		seed = (seed*1_103_515_245 + 12_345) % 2_147_483_648
		return float64(seed) / 2_147_483_648
	}
}

func randomPlainJSON(next func() float64, depth int) any {
	negZero := math.Copysign(0, -1)
	tokens := []any{float64(0), negZero, float64(1), "a", "", true, false, nil, "b"}
	extra := 2
	if depth > 2 {
		extra = 0
	}
	pick := int(math.Floor(next() * float64(len(tokens)+extra)))
	if pick < len(tokens) {
		return tokens[pick]
	}
	if pick == len(tokens) {
		length := int(math.Floor(next() * 3))
		items := make([]any, length)
		for i := range length {
			items[i] = randomPlainJSON(next, depth+1)
		}
		return items
	}
	object := delta.NewJsonObject(3)
	for _, key := range []string{"a", "b", "granted"} {
		if next() < 0.5 {
			object.Set(key, randomPlainJSON(next, depth+1))
		}
	}
	return object
}

func remixPlainJSON(value any, next func() float64) any {
	if n, ok := value.(float64); ok && n == 0 {
		if next() < 0.5 {
			return float64(0)
		}
		return math.Copysign(0, -1)
	}
	if items, ok := value.([]any); ok {
		copyItems := make([]any, len(items))
		for i, item := range items {
			copyItems[i] = remixPlainJSON(item, next)
		}
		return copyItems
	}
	object, ok := value.(*delta.JsonObject)
	if !ok {
		return value
	}
	keys := object.Keys()
	slices.SortFunc(keys, func(_, _ string) int {
		if next() < 0.5 {
			return -1
		}
		return 1
	})
	copied := delta.NewJsonObject(len(keys))
	for _, key := range keys {
		copied.Set(key, remixPlainJSON(object.Value(key), next))
	}
	return copied
}

func omitPlainJSONKey(object *delta.JsonObject, skip string) *delta.JsonObject {
	copied := delta.NewJsonObject(object.Len())
	for key, val := range object.All() {
		if key == skip {
			continue
		}
		copied.Set(key, val)
	}
	return copied
}

func deepNestedPlainJSON(depth int, bottom any) *delta.JsonObject {
	value := bottom
	for level := range depth {
		if level%2 == 0 {
			value = delta.JsonObjectOf("value", value, "other", []any{float64(level)})
		} else {
			value = []any{float64(1), value}
		}
	}
	return delta.JsonObjectOf("granted", []any{"a"}, "value", value)
}

// pi: packages/chord/src/data/plain-json.ts
func TestSameJson(t *testing.T) {
	ctx := chordctx.Background()
	text := func(value any) string { return data.CanonicalJson(value, ctx) }

	t.Run("is equal exactly when canonical JSON's texts are, with and without a skipped key (20,000 random pairs)", func(t *testing.T) {
		next := seededPlainJSON(7)
		equal := 0
		for round := range 20_000 {
			a := randomPlainJSON(next, 0)
			var b any
			if next() < 0.6 {
				b = remixPlainJSON(a, next)
			} else {
				b = randomPlainJSON(next, 0)
			}
			same := text(a) == text(b)
			if got := data.SameJson(a, b, ""); got != same {
				t.Fatalf("round %d: SameJson(a, b, \"\") = %v, want %v", round, got, same)
			}
			if same {
				equal++
			}
			objA, okA := a.(*delta.JsonObject)
			objB, okB := b.(*delta.JsonObject)
			if okA && okB {
				skipped := text(omitPlainJSONKey(objA, "granted")) == text(omitPlainJSONKey(objB, "granted"))
				if got := data.SameJson(objA, objB, "granted"); got != skipped {
					t.Fatalf("round %d: SameJson(a, b, \"granted\") = %v, want %v", round, got, skipped)
				}
			}
		}
		if equal <= 5_000 {
			t.Fatalf("equal = %d, want > 5000", equal)
		}
	})

	t.Run("tells an object from a list, key order apart, and -0 from nothing but 0", func(t *testing.T) {
		negZero := math.Copysign(0, -1)
		got := []bool{
			data.SameJson(delta.JsonObjectOf(), delta.JsonObjectOf("a", nil), ""),
			data.SameJson(delta.JsonObjectOf("a", nil), delta.JsonObjectOf("a", nil), ""),
			data.SameJson(delta.JsonObjectOf(), []any{}, ""),
			data.SameJson([]any{[]any{float64(1), delta.JsonObjectOf("b", negZero)}}, []any{[]any{float64(1), delta.JsonObjectOf("b", float64(0))}}, ""),
			data.SameJson(delta.JsonObjectOf("a", float64(1), "b", float64(2)), delta.JsonObjectOf("b", float64(2), "a", float64(1)), ""),
		}
		want := []bool{false, true, false, true, true}
		if !slices.Equal(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	})

	t.Run("compares values nested 100,000 deep, in objects and lists, without overflowing the stack", func(t *testing.T) {
		negZero := math.Copysign(0, -1)
		got := []bool{
			data.SameJson(deepNestedPlainJSON(100_000, float64(0)), deepNestedPlainJSON(100_000, negZero), ""),
			data.SameJson(deepNestedPlainJSON(100_000, float64(0)), deepNestedPlainJSON(100_000, float64(1)), ""),
			data.SameJson(deepNestedPlainJSON(100_000, delta.JsonObjectOf("a", float64(1))), deepNestedPlainJSON(100_000, delta.JsonObjectOf()), ""),
			data.SameJson(deepNestedPlainJSON(100_000, float64(0)), deepNestedPlainJSON(99_999, float64(0)), ""),
			data.SameJson(
				delta.JsonObjectOf("granted", []any{"b"}, "value", deepNestedPlainJSON(100_000, float64(0)).Value("value")),
				deepNestedPlainJSON(100_000, float64(0)),
				"granted",
			),
		}
		want := []bool{true, false, false, false, true}
		if !slices.Equal(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}

		// Bound goroutine stack growth on a fresh goroutine: recursive traversal on
		// 5,000-deep values overflows 1 MiB, whereas the pending-pair loop past
		// recursionDepth=256 stays well under 1 MiB (even under -race).
		a := deepNestedPlainJSON(5_000, float64(0))
		b := deepNestedPlainJSON(5_000, negZero)
		prev := debug.SetMaxStack(1 << 20)
		defer debug.SetMaxStack(prev)
		done := make(chan bool, 1)
		go func() {
			done <- data.SameJson(a, b, "")
		}()
		if !<-done {
			t.Fatal("expected 5,000-deep equal values to match under bounded stack")
		}
	})

	t.Run("makes no text for equal values of other objects (cost guard)", func(t *testing.T) {
		a := delta.JsonObjectOf(
			"mode", "write",
			"level", float64(3),
			"tags", []any{"x", "y"},
			"nested", delta.JsonObjectOf("on", true, "at", []any{float64(1), float64(2), float64(3)}),
		)
		b := delta.JsonObjectOf(
			"nested", delta.JsonObjectOf("at", []any{float64(1), float64(2), float64(3)}, "on", true),
			"tags", []any{"x", "y"},
			"level", float64(3),
			"mode", "write",
		)
		allocs := testing.AllocsPerRun(1_000, func() {
			if !data.SameJson(a, b, "granted") {
				t.Fatal("expected equal values")
			}
		})
		if allocs != 0 {
			t.Fatalf("SameJson allocated %.2f times per call on shallow equal values, want 0", allocs)
		}
	})
}
