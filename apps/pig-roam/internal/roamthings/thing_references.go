package roamthings

import (
	"context"
	"slices"

	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// Plugin-reported stored references to things for workspace move reports.
// Upstream: apps/p4/src/things/thing-references.ts.

// ThingReferencesRegistryName is the registry name for ThingReferences contributions.
var ThingReferencesRegistryName = PluginID("thing-references")

// Subtree is one snapshot of all live workspaces at and below a moved workspace
// and all things living in them.
type Subtree struct {
	Workspaces   map[string]struct{}
	Things       map[string]struct{}
	ThingsOfKind map[string][]string
}

// ChoiceCount counts stored choices of a plugin referencing a lost thing.
type ChoiceCount struct {
	Thing string                `json:"thing"`
	What  contracts.MessageData `json:"what"`
	Count int                   `json:"count"`
}

// ThingReferences is one plugin's stored-choice counter for move reports.
type ThingReferences struct {
	Name       string
	References func(ctx context.Context, lostThings []string, under Subtree) ([]ChoiceCount, error)
}

// ThingReferencesRegistry keeps registered ThingReferences contributors in plugin order.
type ThingReferencesRegistry struct {
	entries []ThingReferences
}

// Register adds a ThingReferences contributor.
func (r *ThingReferencesRegistry) Register(ref ThingReferences) {
	r.entries = append(r.entries, ref)
}

// Entries returns all registered contributors in order.
func (r *ThingReferencesRegistry) Entries() []ThingReferences {
	return slices.Clone(r.entries)
}

// Collect queries every registered contributor for lostThings under under.
func (r *ThingReferencesRegistry) Collect(ctx context.Context, lostThings []string, under Subtree) ([]ChoiceCount, error) {
	var all []ChoiceCount
	for _, entry := range r.entries {
		if entry.References == nil {
			continue
		}
		counts, err := entry.References(ctx, lostThings, under)
		if err != nil {
			return nil, err
		}
		all = append(all, counts...)
	}
	return all, nil
}

// SubtreeOf snapshots all live workspaces at and below workspace and all things living in them.
// Returns an empty Subtree when workspace is not live in c.
func SubtreeOf(c *Caches, workspace string) Subtree {
	sub := Subtree{
		Workspaces:   make(map[string]struct{}),
		Things:       make(map[string]struct{}),
		ThingsOfKind: make(map[string][]string),
	}
	root, ok := c.Workspaces[workspace]
	if !ok {
		return sub
	}
	for _, line := range c.WorkspacesUnder(root.PathText) {
		sub.Workspaces[line.Workspace] = struct{}{}
		for _, place := range c.PlacesHere(line.Workspace) {
			sub.Things[place.Thing] = struct{}{}
			sub.ThingsOfKind[place.Kind] = append(sub.ThingsOfKind[place.Kind], place.Thing)
		}
	}
	return sub
}
