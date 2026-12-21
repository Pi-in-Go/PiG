package transcript

import "testing"

func TestRowCache(t *testing.T) {
	type box struct{ n int }
	cache := NewRowCache[*box]()
	input := &box{n: 1}
	built := 0
	build := func() *box {
		built++
		return &box{n: built}
	}
	first := cache.Row("a", []any{input}, build)
	cache.Sweep()
	if got := cache.Row("a", []any{input}, build); got != first {
		t.Fatalf("expected cached row %p, got %p", first, got)
	}
	if got := cache.Row("b", []any{&box{n: 1}}, build); got == first {
		t.Fatalf("expected new row for key b")
	}
	cache.Sweep()
	cache.Sweep()
	if got := cache.Row("a", []any{input}, build); got == first {
		t.Fatalf("expected dropped row after pass that did not ask for a")
	}
	if built != 3 {
		t.Fatalf("built = %d, want 3", built)
	}
}
