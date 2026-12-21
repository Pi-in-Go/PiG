package environments

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
)

// MachineSettingsPartProps describes the props a machine's Settings part hands each added part.
// Upstream: apps/p4/plugins/environments/machine-settings-parts.ts (`MachineSettingsPartProps`).
type MachineSettingsPartProps struct {
	Workspace base.WorkspaceId
	Machine   MachineId
	ReadOnly  bool
}

// MachineSettingsPart is one plugin's part added to every machine's Settings:
// its name (`<plugin>.<short>`) and its renderer/descriptor (data-only in Go, no React DOM).
// Upstream: apps/p4/plugins/environments/machine-settings-parts.ts (`MachineSettingsPart`).
type MachineSettingsPart struct {
	Part     string
	Settings any
}

// MachineSettingsParts is the web registry `pi.environments.machine-settings-parts` v1
// of parts added to every machine's Settings, in plugin order.
// Upstream: apps/p4/plugins/environments/machine-settings-parts.ts (`MachineSettingsParts`).
var MachineSettingsParts = mustRegistry[MachineSettingsPart, []MachineSettingsPart](PluginID("machine-settings-parts"), 1)

// ComposeMachineSettingsParts composes MachineSettingsParts in plugin order;
// a part name given twice reports a RegistryConflict and keeps the first.
// Upstream: apps/p4/plugins/environments/machine-settings-parts.ts (`composeMachineSettingsParts`).
func ComposeMachineSettingsParts(
	table registries.RegistryTable[MachineSettingsPart],
	ctx registries.ComposeContext,
) ([]MachineSettingsPart, error) {
	parts := make([]MachineSettingsPart, 0, len(table))
	taken := make(map[string]string, len(table))
	for _, entry := range table {
		if first, exists := taken[entry.Value.Part]; exists {
			if ctx.Report != nil {
				ctx.Report(registries.RegistryConflict{
					Message: fmt.Sprintf("machine settings part %q is contributed twice", entry.Value.Part),
					Plugins: []string{first, entry.Plugin},
				})
			}
			continue
		}
		taken[entry.Value.Part] = entry.Plugin
		parts = append(parts, entry.Value)
	}
	return parts, nil
}

// MachineSettingsExtraItem is one entry produced by MachineSettingsExtras:
// the part name (`data-machine-settings-part`), its Settings descriptor, and the forwarded props.
type MachineSettingsExtraItem struct {
	Part     string
	Settings any
	Props    MachineSettingsPartProps
}

// MachineSettingsExtras binds props to every composed MachineSettingsPart in order.
// Upstream: apps/p4/plugins/environments/machine-settings-parts.ts (`MachineSettingsExtras`).
func MachineSettingsExtras(parts []MachineSettingsPart, props MachineSettingsPartProps) []MachineSettingsExtraItem {
	if len(parts) == 0 {
		return []MachineSettingsExtraItem{}
	}
	items := make([]MachineSettingsExtraItem, len(parts))
	for i, part := range parts {
		items[i] = MachineSettingsExtraItem{
			Part:     part.Part,
			Settings: part.Settings,
			Props:    props,
		}
	}
	return items
}
