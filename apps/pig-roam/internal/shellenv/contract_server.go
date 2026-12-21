package shellenv

import (
	"context"
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
)

// ShellVariableFollower receives updates when a followed login-shell variable
// changes or can no longer be followed.
// Upstream: apps/p4/plugins/shell-env/contract.server.ts:17-21.
type ShellVariableFollower struct {
	Follower    string
	Changed     func(ctx context.Context, name string, value *string) error
	NotFollowed func(ctx context.Context, names []string) error
}

// TableItem pairs a registry entry with its contributing plugin name.
type TableItem[T any] struct {
	Value  T
	Plugin string
}

// OrderedMap preserves insertion order alongside key lookup.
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

// Keys returns keys in insertion order.
func (m *OrderedMap[K, V]) Keys() []K {
	if m == nil {
		return nil
	}
	out := make([]K, len(m.keys))
	copy(out, m.keys)
	return out
}

func (m *OrderedMap[K, V]) set(key K, val V) {
	if _, exists := m.values[key]; !exists {
		m.keys = append(m.keys, key)
	}
	m.values[key] = val
}

// ShellVariableFollowers is the registry `p4.shell-env.followers` v1 of
// server-side variable followers keyed by follower name.
// Upstream: apps/p4/plugins/shell-env/contract.server.ts:24-27.
var ShellVariableFollowers = mustRegistry[[]ShellVariableFollower, *OrderedMap[string, TableItem[ShellVariableFollower]]](
	PluginID("followers"),
	1,
)

func mustRegistry[C, V any](name string, version int) registries.Registry[C, V] {
	reg, err := registries.DefineRegistry[C, V](name, registries.DefineRegistryOptions{Version: version})
	if err != nil {
		panic(fmt.Sprintf("shellenv: define registry %s: %v", name, err))
	}
	return reg
}

// ShellEnv is the local server contract `p4.shell-env.env` v1 for reading and
// following login-shell environment variables.
// Upstream: apps/p4/plugins/shell-env/contract.server.ts:38-45.
var ShellEnv = mustLocalContract(PluginID("env"), contracts.LocalDeclaration{
	Version: 1,
	Params:  contracts.Params{},
	Members: []contracts.LocalEntry{
		contracts.Mem("read", contracts.NewMethod(
			contracts.Obj(contracts.Prop("names", contracts.Arr(contracts.Str()))),
			contracts.Map(contracts.Str()),
		)),
		contracts.Mem("follow", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("follower", contracts.Str()),
				contracts.Prop("names", contracts.Arr(contracts.Str())),
			),
		)),
	},
})

func mustLocalContract(name string, decl contracts.LocalDeclaration) *contracts.Contract {
	c, err := contracts.Local(name, decl)
	if err != nil {
		panic(fmt.Sprintf("shellenv: declare local contract %s: %v", name, err))
	}
	return c
}
