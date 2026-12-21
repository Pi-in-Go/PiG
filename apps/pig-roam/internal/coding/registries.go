package coding

import (
	"fmt"
	"sort"
)

// Upstream apps/p4/plugins/coding/registries.ts: how the coding app's
// registries compose. Each facet contributes one slice in plugin order;
// sections and menu actions sort stably by `Order` (ties in plugin order),
// duplicate IDs reported and first kept; row looks map by kind, first in
// plugin order winning and duplicates reported.

// RegistryContribution is one plugin's contribution to a registry table.
type RegistryContribution[T any] struct {
	Plugin  string
	Version int
	Value   T
}

// RegistryConflict records a duplicate registration between two plugins.
type RegistryConflict struct {
	Message string
	Plugins []string
}

// ComposeContext reports conflicts during registry composition.
type ComposeContext struct {
	Report func(RegistryConflict)
}

func (c ComposeContext) report(conflict RegistryConflict) {
	if c.Report != nil {
		c.Report(conflict)
	}
}

// ComposeSections composes CodingRailSections sorted stably by Order,
// reporting duplicate IDs and keeping the first.
func ComposeSections(table []RegistryContribution[[]CodingRailSection], ctx ComposeContext) []CodingRailSection {
	return orderedByID(table, func(s CodingRailSection) string { return s.ID }, func(s CodingRailSection) int { return s.Order }, ctx)
}

// ComposeActions composes CodingRailActions sorted stably by Order,
// reporting duplicate IDs and keeping the first.
func ComposeActions(table []RegistryContribution[[]RailAction], ctx ComposeContext) []RailAction {
	return orderedByID(table, func(a RailAction) string { return a.ID }, func(a RailAction) int { return a.Order }, ctx)
}

// ComposeRows composes CodingRailRows into a map keyed by Kind, keeping the
// first in plugin order and reporting duplicates.
func ComposeRows(table []RegistryContribution[[]CodingRailRow], ctx ComposeContext) map[string]CodingRailRow {
	type takenEntry struct {
		row    CodingRailRow
		plugin string
	}
	byKind := make(map[string]takenEntry)
	for _, contrib := range table {
		for _, row := range contrib.Value {
			if taken, exists := byKind[row.Kind]; exists {
				ctx.report(RegistryConflict{
					Message: fmt.Sprintf(`rail rows of %q are contributed twice`, row.Kind),
					Plugins: []string{taken.plugin, contrib.Plugin},
				})
			} else {
				byKind[row.Kind] = takenEntry{row: row, plugin: contrib.Plugin}
			}
		}
	}
	out := make(map[string]CodingRailRow, len(byKind))
	for kind, entry := range byKind {
		out[kind] = entry.row
	}
	return out
}

func orderedByID[T any](
	table []RegistryContribution[[]T],
	idOf func(T) string,
	orderOf func(T) int,
	ctx ComposeContext,
) []T {
	type takenEntry struct {
		entry  T
		plugin string
	}
	byID := make(map[string]takenEntry)
	order := make([]string, 0)
	for _, contrib := range table {
		for _, entry := range contrib.Value {
			id := idOf(entry)
			if taken, exists := byID[id]; exists {
				ctx.report(RegistryConflict{
					Message: fmt.Sprintf(`%q is contributed twice`, id),
					Plugins: []string{taken.plugin, contrib.Plugin},
				})
			} else {
				byID[id] = takenEntry{entry: entry, plugin: contrib.Plugin}
				order = append(order, id)
			}
		}
	}
	out := make([]T, len(order))
	for i, id := range order {
		out[i] = byID[id].entry
	}
	sort.SliceStable(out, func(i, j int) bool {
		return orderOf(out[i]) < orderOf(out[j])
	})
	return out
}
