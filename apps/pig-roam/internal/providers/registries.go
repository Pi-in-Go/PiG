package providers

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/next/registries"
)

// TableItem is one entry kept by FirstByKey, paired with its contributing plugin name.
type TableItem[T any] struct {
	Value  T
	Plugin string
}

// OrderedMap preserves insertion order alongside key lookup (matching JS ReadonlyMap iteration order).
type OrderedMap[K comparable, V any] struct {
	keys   []K
	values map[K]V
}

// NewOrderedMap creates an empty OrderedMap.
func NewOrderedMap[K comparable, V any]() *OrderedMap[K, V] {
	return &OrderedMap[K, V]{values: make(map[K]V)}
}

// Get looks up key.
func (m *OrderedMap[K, V]) Get(key K) (V, bool) {
	if m == nil {
		var zero V
		return zero, false
	}
	v, ok := m.values[key]
	return v, ok
}

// Has reports whether key is present.
func (m *OrderedMap[K, V]) Has(key K) bool {
	if m == nil {
		return false
	}
	_, ok := m.values[key]
	return ok
}

// Len returns the number of entries.
func (m *OrderedMap[K, V]) Len() int {
	if m == nil {
		return 0
	}
	return len(m.keys)
}

// Keys returns the keys in insertion order.
func (m *OrderedMap[K, V]) Keys() []K {
	if m == nil {
		return nil
	}
	out := make([]K, len(m.keys))
	copy(out, m.keys)
	return out
}

// Values returns the values in insertion order.
func (m *OrderedMap[K, V]) Values() []V {
	if m == nil {
		return nil
	}
	out := make([]V, len(m.keys))
	for i, k := range m.keys {
		out[i] = m.values[k]
	}
	return out
}

func (m *OrderedMap[K, V]) set(key K, val V) {
	if _, exists := m.values[key]; !exists {
		m.keys = append(m.keys, key)
	}
	m.values[key] = val
}

// FirstByKey composes a registry table of []T into an OrderedMap keyed by keyOf.
// The first entry in table order (sorted by plugin name) keeps each key; any
// duplicate is reported naming both plugins.
// Upstream: apps/p4/plugins/providers/registries.ts:11-29.
func FirstByKey[T any, K ~string](
	keyOf func(T) K,
) func(table registries.RegistryTable[[]T], ctx registries.ComposeContext) (*OrderedMap[K, TableItem[T]], error) {
	return func(table registries.RegistryTable[[]T], ctx registries.ComposeContext) (*OrderedMap[K, TableItem[T]], error) {
		byKey := NewOrderedMap[K, TableItem[T]]()
		for _, contrib := range table {
			for _, entry := range contrib.Value {
				key := keyOf(entry)
				if taken, exists := byKey.Get(key); exists {
					if ctx.Report != nil {
						ctx.Report(registries.RegistryConflict{
							Message: fmt.Sprintf("%q is contributed twice", string(key)),
							Plugins: []string{taken.Plugin, contrib.Plugin},
						})
					}
					continue
				}
				byKey.set(key, TableItem[T]{Value: entry, Plugin: contrib.Plugin})
			}
		}
		return byKey, nil
	}
}
