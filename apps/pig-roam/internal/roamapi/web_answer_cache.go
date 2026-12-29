package roamapi

import (
	"reflect"
	"sync"
)

// AnswerCache builds one answer object per source identity and comparable/identical
// input tuple (apps/p4/src/api/v1/web/answer-cache.ts).
type AnswerCache[S comparable, T any] struct {
	mu    sync.Mutex
	build func(source S, inputs ...any) T
	kept  map[S]cachedAnswer[T]
}

type cachedAnswer[T any] struct {
	inputs []any
	answer T
}

// NewAnswerCache creates an AnswerCache wrapping build.
func NewAnswerCache[S comparable, T any](build func(source S, inputs ...any) T) *AnswerCache[S, T] {
	return &AnswerCache[S, T]{
		build: build,
		kept:  make(map[S]cachedAnswer[T]),
	}
}

// Get returns the cached answer for (source, inputs) when every input matches
// the previously cached inputs by identity/equality, or calls build and caches it.
func (c *AnswerCache[S, T]) Get(source S, inputs ...any) T {
	c.mu.Lock()
	defer c.mu.Unlock()
	if prev, ok := c.kept[source]; ok && len(prev.inputs) == len(inputs) {
		same := true
		for i := range inputs {
			if !sameInput(prev.inputs[i], inputs[i]) {
				same = false
				break
			}
		}
		if same {
			return prev.answer
		}
	}
	ans := c.build(source, inputs...)
	copied := make([]any, len(inputs))
	copy(copied, inputs)
	c.kept[source] = cachedAnswer[T]{inputs: copied, answer: ans}
	return ans
}

// Forget removes source from the cache.
func (c *AnswerCache[S, T]) Forget(source S) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.kept, source)
}

func sameInput(a, b any) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	va, vb := reflect.ValueOf(a), reflect.ValueOf(b)
	if va.Type() != vb.Type() || !va.Comparable() || !vb.Comparable() {
		return false
	}
	return a == b
}
