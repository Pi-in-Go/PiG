package preferences

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
)

// TableItem pairs a registry entry with its contributing plugin name.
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

// Keys returns keys in insertion order.
func (m *OrderedMap[K, V]) Keys() []K {
	if m == nil {
		return nil
	}
	out := make([]K, len(m.keys))
	copy(out, m.keys)
	return out
}

// Values returns values in insertion order.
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

// Preferences is the server registry `p4.preferences.declarations` v1 through
// which plugins declare their preferences.
// Upstream: apps/p4/plugins/preferences/contract.server.ts:8-11.
var Preferences = mustRegistry[[]PreferenceDeclaration, *OrderedMap[string, TableItem[PreferenceDeclaration]]](
	PluginID("declarations"),
	1,
)

func mustRegistry[C, V any](name string, version int) registries.Registry[C, V] {
	reg, err := registries.DefineRegistry[C, V](name, registries.DefineRegistryOptions{Version: version})
	if err != nil {
		panic(fmt.Sprintf("preferences: define registry %s: %v", name, err))
	}
	return reg
}

// PreferenceStore is the local contract `p4.preferences.store` v1 for internal
// preference writes and single-row reads.
// Upstream: apps/p4/plugins/preferences/store.ts:29-36.
var PreferenceStore = mustLocalContract(PluginID("store"), contracts.LocalDeclaration{
	Version: 1,
	Params:  contracts.Params{},
	Members: []contracts.LocalEntry{
		contracts.Mem("values", contracts.Queries(
			contracts.Obj(
				contracts.Prop("version", contracts.Int()),
				contracts.Prop("value", contracts.Unknown()),
			),
			[]contracts.Property{
				contracts.Prop("one", contracts.Obj(
					contracts.Prop("person", contracts.Str()),
					contracts.Prop("key", contracts.Str()),
				)),
			},
		)),
		contracts.Mem("set", contracts.NewMethod(contracts.Obj(
			contracts.Prop("person", contracts.Str()),
			contracts.Prop("key", contracts.Str()),
			contracts.Prop("version", contracts.Int()),
			contracts.Prop("value", contracts.Unknown()),
		))),
	},
})

func mustLocalContract(name string, decl contracts.LocalDeclaration) *contracts.Contract {
	c, err := contracts.Local(name, decl)
	if err != nil {
		panic(fmt.Sprintf("preferences: declare local contract %s: %v", name, err))
	}
	return c
}
