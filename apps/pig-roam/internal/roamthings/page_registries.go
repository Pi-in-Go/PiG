package roamthings

import (
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
)

// The things layer's page registries (`servePageRegistries`), composing every kind's
// page entry, workspace page, plugin titles, move options, interface headings/views,
// page holds, recommended kinds, make-elsewhere entries, and Pi settings.
// Upstream: apps/p4/src/things/page-registries.ts.

// PageRegistries holds the composed page-side registries of the things layer.
type PageRegistries struct {
	ThingPages        map[string]things.TableItem[ThingPage]
	WorkspacePages    map[string]things.TableItem[WorkspacePage]
	PluginTitles      map[string]PluginTitle
	MoveOptions       []MoveOption
	InterfaceHeadings map[string][]things.TableItem[InterfaceHeading]
	InterfaceViews    map[string][]things.TableItem[InterfaceViewSet]
	PageHolds         []PageHoldEntry
	Recommended       RecommendedByPlace
	MakeElsewhere     map[string]MakeElsewhereEntry
	PiSettings        []PiSetting
}

// PageRegistryInputs holds raw contributions collected from page facets before composition.
type PageRegistryInputs struct {
	ThingPages        registries.RegistryTable[[]ThingPage]
	WorkspacePages    registries.RegistryTable[[]WorkspacePage]
	PluginTitles      []PluginTitle
	MoveOptions       []MoveOption
	InterfaceHeadings registries.RegistryTable[[]InterfaceHeading]
	InterfaceViews    registries.RegistryTable[[]InterfaceViewSet]
	PageHolds         []PageHoldContribution
	Recommended       []RecommendedEntry
	MakeElsewhere     []MakeElsewhereEntry
	PiSettings        []PiSetting
}

// ComposePageRegistries composes all page registries using upstream's exact conflict/order rules,
// and seeds the things layer's built-in plugin title and Pi workspace page defaults.
func ComposePageRegistries(in PageRegistryInputs, report func(conflict registries.RegistryConflict)) *PageRegistries {
	thingPages := things.CollectedByKey(in.ThingPages, func(p ThingPage) string { return p.Kind }, report)
	workspacePages := things.CollectedByKey(in.WorkspacePages, func(p WorkspacePage) string { return p.Kind }, report)

	titles := make(map[string]PluginTitle, len(in.PluginTitles)+1)
	titles[PluginName] = PluginTitle{
		Plugin: PluginName,
		Title:  things.Message(things.MessageKey("workspaces")),
		Icon:   "FolderIcon",
	}
	for _, t := range in.PluginTitles {
		titles[t.Plugin] = t
	}

	if _, hasPi := workspacePages[things.WorkspaceKindName]; !hasPi {
		workspacePages[things.WorkspaceKindName] = things.TableItem[WorkspacePage]{
			Plugin: PluginName,
			Value: WorkspacePage{
				Kind:  things.WorkspaceKindName,
				Title: things.Message(things.MessageKey("root")),
				Icon:  "FolderIcon",
			},
		}
	}

	return &PageRegistries{
		ThingPages:        thingPages,
		WorkspacePages:    workspacePages,
		PluginTitles:      titles,
		MoveOptions:       append([]MoveOption(nil), in.MoveOptions...),
		InterfaceHeadings: things.CollectedByPlugin(in.InterfaceHeadings, func(h InterfaceHeading) string { return h.Interface.Name }, report),
		InterfaceViews:    things.CollectedByPlugin(in.InterfaceViews, func(v InterfaceViewSet) string { return v.Interface.Name }, report),
		PageHolds:         ComposePageHolds(in.PageHolds),
		Recommended:       ByPlace(in.Recommended),
		MakeElsewhere:     ByKind(in.MakeElsewhere),
		PiSettings:        PiSettingsOf(in.PiSettings),
	}
}
