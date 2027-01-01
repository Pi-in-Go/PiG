package sortx

import "testing"

// TestShortInsertionSwapsEveryLayout checks that the short-slice insertion path moves every byte of elements of the
// layout classes it swaps (1, 8 and 24 byte elements), not only their comparison key.
func TestShortInsertionSwapsEveryLayout(t *testing.T) {
	type oddBytes struct {
		key, tag byte
		_        [5]byte
	}
	type words struct {
		key, tag int32
	}
	type wide struct {
		key, tag int64
		_        [8]byte
	}
	t.Run("odd size", func(t *testing.T) {
		items := []oddBytes{{key: 4, tag: 0xa4}, {key: 1, tag: 0xa1}, {key: 3, tag: 0xa3}, {key: 2, tag: 0xa2}}
		Func(items, func(a, b oddBytes) int { return int(a.key) - int(b.key) })
		for i, item := range items {
			if item.key != byte(i+1) || item.tag != item.key^0xa0 {
				t.Fatalf("odd size at %d = %+v", i, item)
			}
		}
	})
	t.Run("word size", func(t *testing.T) {
		items := []words{{key: 3, tag: 0x103}, {key: 1, tag: 0x101}, {key: 2, tag: 0x102}}
		Stable(items, func(a, b words) int { return int(a.key) - int(b.key) })
		for i, item := range items {
			if item.key != int32(i+1) || item.tag != item.key+0x100 {
				t.Fatalf("word size at %d = %+v", i, item)
			}
		}
	})
	t.Run("wide size", func(t *testing.T) {
		items := []wide{{key: 5, tag: 0x55}, {key: 2, tag: 0x52}, {key: 4, tag: 0x54}, {key: 1, tag: 0x51}, {key: 3, tag: 0x53}}
		Func(items, func(a, b wide) int { return int(a.key) - int(b.key) })
		for i, item := range items {
			if item.key != int64(i+1) || item.tag != item.key+0x50 {
				t.Fatalf("wide size at %d = %+v", i, item)
			}
		}
	})
}
