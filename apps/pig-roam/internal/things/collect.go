package things

import (
	"fmt"
	"sync"

	"github.com/Pi-in-Go/PiG/chord/next/registries"
)

// Setup-scoped registry collector and key/plugin composers.
// Ported from apps/p4/plugins/things/collect.ts.

// Collector aggregates multiple calls per facet setup into one slice per registry.
type Collector struct {
	mu         sync.Mutex
	byRegistry map[string][]any
}

// NewCollector creates a setup-scoped Collector.
func NewCollector() *Collector {
	return &Collector{byRegistry: make(map[string][]any)}
}

// Collect appends entries to the setup's contribution for registryName.
// Returns true on the first call for registryName (when the caller should register the contribution).
func (c *Collector) Collect(registryName string, entries ...any) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if existing, ok := c.byRegistry[registryName]; ok {
		c.byRegistry[registryName] = append(existing, entries...)
		return false
	}
	copied := make([]any, len(entries))
	copy(copied, entries)
	c.byRegistry[registryName] = copied
	return true
}

// Entries returns the collected entries for registryName.
func (c *Collector) Entries(registryName string) []any {
	c.mu.Lock()
	defer c.mu.Unlock()
	src := c.byRegistry[registryName]
	out := make([]any, len(src))
	copy(out, src)
	return out
}

// TableItem is a composed registry entry with its contributing plugin and optional object type.
type TableItem[T any] struct {
	Value  T
	Plugin string
	Type   string
}

// CollectedByKey composes a RegistryTable of slices into a map keyed by keyOf(entry).
// Duplicate keys (from another plugin or the same setup) are reported via report and the first wins
// (apps/p4/plugins/things/collect.ts:38).
func CollectedByKey[T any](
	table registries.RegistryTable[[]T],
	keyOf func(entry T) string,
	report func(conflict registries.RegistryConflict),
) map[string]TableItem[T] {
	byKey := make(map[string]TableItem[T])
	for _, row := range table {
		for _, entry := range row.Value {
			key := keyOf(entry)
			if taken, exists := byKey[key]; exists {
				if report != nil {
					report(registries.RegistryConflict{
						Message: fmt.Sprintf(`"%s" is contributed twice`, key),
						Plugins: []string{taken.Plugin, row.Plugin},
					})
				}
				continue
			}
			byKey[key] = TableItem[T]{Value: entry, Plugin: row.Plugin, Type: row.Type}
		}
	}
	return byKey
}

// CollectedByPlugin composes a RegistryTable of slices keeping one entry per plugin per key in plugin order.
// A plugin's second entry for the same key is reported and its first is kept
// (apps/p4/plugins/things/collect.ts:63).
func CollectedByPlugin[T any](
	table registries.RegistryTable[[]T],
	keyOf func(entry T) string,
	report func(conflict registries.RegistryConflict),
) map[string][]TableItem[T] {
	byKey := make(map[string][]TableItem[T])
	for _, row := range table {
		for _, entry := range row.Value {
			key := keyOf(entry)
			entries := byKey[key]
			if len(entries) > 0 && entries[len(entries)-1].Plugin == row.Plugin {
				if report != nil {
					report(registries.RegistryConflict{
						Message: fmt.Sprintf(`"%s" is contributed twice`, key),
						Plugins: []string{row.Plugin, row.Plugin},
					})
				}
				continue
			}
			entries = append(entries, TableItem[T]{Value: entry, Plugin: row.Plugin, Type: row.Type})
			byKey[key] = entries
		}
	}
	return byKey
}
