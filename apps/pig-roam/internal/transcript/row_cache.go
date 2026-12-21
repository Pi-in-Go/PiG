package transcript

// The rows' identity cache (apps/p4/plugins/transcript/row-cache.ts): a row is kept by its key with the inputs it
// was built from, compared one by one by identity, and built again only when one of them changed. Keys not seen in a
// pass are dropped at its end, so the cache holds what the transcript holds.

import "reflect"

type cachedRow[R any] struct {
	inputs []any
	row    R
}

// RowCache keeps rows by key with the inputs they were built from.
type RowCache[R any] struct {
	rows map[string]cachedRow[R]
	seen map[string]cachedRow[R]
}

// NewRowCache creates an empty RowCache.
func NewRowCache[R any]() *RowCache[R] {
	return &RowCache[R]{
		rows: make(map[string]cachedRow[R]),
		seen: make(map[string]cachedRow[R]),
	}
}

// Row returns the row of `key` built from `inputs`: the kept one when every input matches by identity, else `build()`'s.
func (c *RowCache[R]) Row(key string, inputs []any, build func() R) R {
	kept, ok := c.rows[key]
	if !ok {
		kept, ok = c.seen[key]
	}
	if ok && len(kept.inputs) == len(inputs) && allSameInputs(kept.inputs, inputs) {
		c.seen[key] = kept
		return kept.row
	}
	row := build()
	copied := make([]any, len(inputs))
	copy(copied, inputs)
	c.seen[key] = cachedRow[R]{inputs: copied, row: row}
	return row
}

// Sweep ends a pass: keeps only the rows it asked for.
func (c *RowCache[R]) Sweep() {
	c.rows = c.seen
	c.seen = make(map[string]cachedRow[R])
}

func allSameInputs(a, b []any) bool {
	for i := range a {
		if !sameInput(a[i], b[i]) {
			return false
		}
	}
	return true
}

func sameInput(a, b any) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	ta, tb := reflect.TypeOf(a), reflect.TypeOf(b)
	if ta != tb {
		return false
	}
	if ta.Comparable() {
		return a == b
	}
	switch ta.Kind() {
	case reflect.Map, reflect.Slice, reflect.Func:
		return reflect.ValueOf(a).Pointer() == reflect.ValueOf(b).Pointer()
	default:
		return reflect.DeepEqual(a, b)
	}
}
