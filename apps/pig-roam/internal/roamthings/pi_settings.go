package roamthings

import (
	"slices"
	"strings"
)

// The `PiSettings` registry: rows of Pi's "This Pi" owner settings group, sorted by order then key.
// Upstream: apps/p4/src/things/pi-settings.ts.

// PiSettingsRegistryName is the page registry name `pi.things.pi-settings`.
var PiSettingsRegistryName = PluginID("pi-settings")

// PiSetting describes one contributed row of "This Pi".
type PiSetting struct {
	Key   string
	Order int
	Row   string // component identifier or renderer token
}

// PiSettingsOf returns a sorted copy of rows ordered by Order ascending, then Key ascending.
func PiSettingsOf(rows []PiSetting) []PiSetting {
	out := slices.Clone(rows)
	slices.SortFunc(out, func(a, b PiSetting) int {
		if a.Order != b.Order {
			if a.Order < b.Order {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Key, b.Key)
	})
	return out
}
