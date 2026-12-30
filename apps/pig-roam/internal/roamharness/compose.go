package roamharness

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/durable"
)

// RunSettings aliases internal/harness.RunSettings (Durable HarnessSettings minus extensions).
type RunSettings = harness.RunSettings

// PluginsByName composes HarnessPlugins extensions by name in table order; a name taken
// already (by another plugin or within the same contribution) is reported and the first keeps it
// (apps/p4/plugins/harness/compose.ts:13).
func PluginsByName(
	table registries.RegistryTable[[]*durable.Extension],
	ctx registries.ComposeContext,
) (map[string]registries.TableItem[*durable.Extension], error) {
	byName := make(map[string]registries.TableItem[*durable.Extension])
	for _, entry := range table {
		for _, ext := range entry.Value {
			if ext == nil {
				continue
			}
			if taken, exists := byName[ext.Name]; exists {
				if ctx.Report != nil {
					ctx.Report(registries.RegistryConflict{
						Message: fmt.Sprintf("the extension %q is contributed twice", ext.Name),
						Plugins: []string{taken.Plugin, entry.Plugin},
					})
				}
				continue
			}
			byName[ext.Name] = registries.TableItem[*durable.Extension]{
				Value:  ext,
				Plugin: entry.Plugin,
				Type:   entry.Type,
			}
		}
	}
	return byName, nil
}

// ComposeRunSettings composes HarnessSettings with first-owner-per-top-level-field,
// reporting duplicates (apps/p4/plugins/harness/compose.ts:38).
func ComposeRunSettings(
	table registries.RegistryTable[RunSettings],
	ctx registries.ComposeContext,
) (RunSettings, error) {
	return harness.ComposeRunSettings(table, ctx)
}

// OnlyContribution composes a singleton session input registry (HeldThings, SessionSettings):
// returns (zero, false) when empty, the first contribution when present, and reports a conflict
// when more than one plugin contributes (apps/p4/plugins/harness/compose.ts:61).
func OnlyContribution[T any](
	table registries.RegistryTable[T],
	ctx registries.ComposeContext,
) (T, bool, error) {
	if len(table) == 0 {
		var zero T
		return zero, false, nil
	}
	if len(table) > 1 && ctx.Report != nil {
		plugins := make([]string, len(table))
		for i, entry := range table {
			plugins[i] = entry.Plugin
		}
		ctx.Report(registries.RegistryConflict{
			Message: "only one plugin gives this",
			Plugins: plugins,
		})
	}
	return table[0].Value, true, nil
}
