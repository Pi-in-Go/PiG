package roamthings

import "fmt"

// Page holds (`pageHold`): components a plugin contributes to hold objects for the page's life.
// Upstream: apps/p4/src/things/page-holds.ts.

// PageHoldsRegistryName is the page registry name `pi.things.page-holds`.
var PageHoldsRegistryName = PluginID("page-holds")

// PageHoldContribution is one plugin's list of hold component identifiers.
type PageHoldContribution struct {
	Plugin string
	Holds  []string
}

// PageHoldEntry is one flattened page hold with its `<plugin>:<index>` key.
type PageHoldEntry struct {
	Key    string
	Plugin string
	Hold   string
}

// ComposePageHolds flattens every contribution's holds in table order, keying each as `<plugin>:<place>`.
func ComposePageHolds(table []PageHoldContribution) []PageHoldEntry {
	var out []PageHoldEntry
	for _, item := range table {
		for place, hold := range item.Holds {
			out = append(out, PageHoldEntry{
				Key:    fmt.Sprintf("%s:%d", item.Plugin, place),
				Plugin: item.Plugin,
				Hold:   hold,
			})
		}
	}
	return out
}
