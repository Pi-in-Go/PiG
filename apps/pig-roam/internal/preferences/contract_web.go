package preferences

import (
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
)

// PreferenceView describes a personal preference editor entry contributed to /me.
// Ported from apps/p4/plugins/preferences/contract.web.ts:20-24 (UI component
// rendering stays in the web shell; Go holds the registry contract and metadata).
type PreferenceView struct {
	Preference PreferenceDeclaration
	Title      contracts.MessageData
	ViewID     string
}

// PreferenceViews is the registry `p4.preferences.views` v1 of /me preference editors
// in plugin and contribution order.
// Upstream: apps/p4/plugins/preferences/contract.web.ts:27-30.
var PreferenceViews = mustRegistry[[]PreferenceView, []PreferenceView](PluginID("views"), 1)

// ComposePreferenceViews composes contributed PreferenceViews, keeping the first
// contribution per preference name and reporting conflicts.
// Upstream: apps/p4/plugins/preferences/web.tsx:9-12.
func ComposePreferenceViews(table registries.RegistryTable[[]PreferenceView], ctx registries.ComposeContext) ([]PreferenceView, error) {
	seen := make(map[string]string)
	var out []PreferenceView
	for _, contrib := range table {
		for _, entry := range contrib.Value {
			if firstPlugin, exists := seen[entry.Preference.Name]; exists {
				if ctx.Report != nil {
					ctx.Report(registries.RegistryConflict{
						Message: entry.Preference.Name + " is contributed twice",
						Plugins: []string{firstPlugin, contrib.Plugin},
					})
				}
				continue
			}
			seen[entry.Preference.Name] = contrib.Plugin
			out = append(out, entry)
		}
	}
	return out, nil
}

// ServeViewsFacet serves the PreferenceViews registry on h.
// Upstream: apps/p4/plugins/preferences/web.tsx:7-13.
func ServeViewsFacet(h host.FacetHost) error {
	return h.Serve(
		base.EraseRegistry(PreferenceViews),
		registries.RegistryProvider[[]PreferenceView, []PreferenceView]{
			Compose: ComposePreferenceViews,
		}.Erase(),
		host.ServeOptions{},
	)
}
