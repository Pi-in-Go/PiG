package roamthings

import "slices"

// The `Recommended` registry: what "+ New" puts first at a place, per place kind and optional app.
// Upstream: apps/p4/src/things/recommended.ts.

// RecommendedRegistryName is the page registry name `pi.things.recommended`.
var RecommendedRegistryName = PluginID("recommended")

// RecommendedEntry recommends an ordered list of kinds at workspaces of Place kind
// (optionally restricted to App; empty App applies in every app).
type RecommendedEntry struct {
	Place string
	App   string // empty means any app
	Kinds []string
}

// RecommendedByPlace maps place workspace kind name -> ordered entries in plugin order.
type RecommendedByPlace map[string][]RecommendedEntry

// ByPlace groups entries by their place workspace kind name, preserving plugin order.
func ByPlace(entries []RecommendedEntry) RecommendedByPlace {
	places := make(RecommendedByPlace)
	for _, entry := range entries {
		places[entry.Place] = append(places[entry.Place], entry)
	}
	return places
}

// RecommendedAt returns the recommended kind names at place drawn by app ("" for no app),
// in plugin order and each entry's order, deduplicated at first occurrence, filtered to makes.
func RecommendedAt(places RecommendedByPlace, place, app string, makes []string) []string {
	var kinds []string
	for _, entry := range places[place] {
		if entry.App != "" && entry.App != app {
			continue
		}
		for _, name := range entry.Kinds {
			if slices.Contains(makes, name) && !slices.Contains(kinds, name) {
				kinds = append(kinds, name)
			}
		}
	}
	return kinds
}
