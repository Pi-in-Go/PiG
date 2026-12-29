package roamthings

// The `MakeElsewhere` registry: kinds whose "+ New" opens elsewhere than their make step.
// Upstream: apps/p4/src/things/make-elsewhere.ts.

// MakeElsewhereRegistryName is the page registry name `pi.things.make-elsewhere`.
var MakeElsewhereRegistryName = PluginID("make-elsewhere")

// MakeElsewhereEntry maps a kind to an alternate open handler at a place.
type MakeElsewhereEntry struct {
	Kind string
	Open func(place string)
}

// ByKind indexes MakeElsewhere entries by kind, with the first entry in plugin order winning.
func ByKind(entries []MakeElsewhereEntry) map[string]MakeElsewhereEntry {
	kinds := make(map[string]MakeElsewhereEntry, len(entries))
	for _, entry := range entries {
		if _, exists := kinds[entry.Kind]; !exists {
			kinds[entry.Kind] = entry
		}
	}
	return kinds
}
