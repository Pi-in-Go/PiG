// Package roamharness ports the remaining 25 modules of upstream apps/p4/plugins/harness
// alongside internal/harness: plugin naming, messages catalog, sender blocks, waits/given-waits,
// watch following & pair holding, registry composition, tool naming & allowlists, reply extension,
// thing-harness & thing-tools registries/collector, getThing & agent-make, open/remove/rename
// tools & cards, agent tools extension, and the worker facet.
package roamharness

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

// PluginName is the harness plugin's declared name (apps/p4/plugins/harness/plugin.ts:7).
// Matches internal/harness.PluginNamespace ("p4.harness").
const PluginName = "p4.harness"

// ThingsPluginName is the things plugin's declared name, matching internal/things.ThingsPlugin.
const ThingsPluginName = things.ThingsPlugin

// WorkspaceKindName is the Workspace contract's kind name, matching internal/things.WorkspaceKindName.
const WorkspaceKindName = things.WorkspaceKindName

// Contract names used by the harness's worker-side Chord calls.
const (
	ContractLocate     = things.ContractLocate
	ContractThingsList = things.ContractThingsList
	ContractKinds      = things.ContractKinds
	ContractThingPlace = ThingsPluginName + ".thing-place"
	ContractRolePlaces = ThingsPluginName + ".role-places"
)

// PiWorkspace is the root workspace ID sentinel.
const PiWorkspace = base.PiWorkspace

// PluginNamespace is the validated PluginNamespace for p4.harness.
var PluginNamespace = mustPluginNamespace(PluginName)

func mustPluginNamespace(name string) base.PluginNamespace {
	ns, err := base.NewPluginNamespace(name)
	if err != nil {
		panic(fmt.Sprintf("roamharness: plugin namespace %q: %v", name, err))
	}
	return ns
}

// PluginID returns "p4.harness.<short>", panicking if short is not a valid kebab-case segment.
func PluginID(short string) string {
	id, err := PluginNamespace.ID(short)
	if err != nil {
		panic(fmt.Sprintf("roamharness: %v", err))
	}
	return id
}
