package roamthings

// Resolution of embedded kind parts (`ThingPart`) and make forms (`KindMake`).
// Upstream: apps/p4/src/things/thing-part.ts.

// ResolvedThingPart identifies the resolved part component or embedded view for a thing.
type ResolvedThingPart struct {
	Kind      string // "" (nothing) | "settings" | "status" | "view"
	Component string
	View      *HostedViewEntry
	ReadOnly  bool
}

// ResolveThingPart resolves which part renders for a located thing row (nil or !LetIn -> empty).
// part is "Settings", "Status", or one of the kind's declared view IDs.
func ResolveThingPart(
	row *ThingListRow,
	pages map[string]*ThingPage,
	part string,
	readOnly bool,
) ResolvedThingPart {
	if row == nil || !row.LetIn || pages == nil {
		return ResolvedThingPart{}
	}
	entry := pages[row.Kind]
	if entry == nil {
		return ResolvedThingPart{}
	}
	switch part {
	case "Settings":
		if entry.Settings == "" {
			return ResolvedThingPart{}
		}
		return ResolvedThingPart{Kind: "settings", Component: entry.Settings, ReadOnly: readOnly}
	case "Status":
		if entry.Status == "" {
			return ResolvedThingPart{}
		}
		return ResolvedThingPart{Kind: "status", Component: entry.Status, ReadOnly: readOnly}
	default:
		for i := range entry.Views {
			if entry.Views[i].View == part {
				v := entry.Views[i]
				return ResolvedThingPart{Kind: "view", View: &v}
			}
		}
		return ResolvedThingPart{}
	}
}

// ResolveKindMake looks up the registered make component for kind across ThingPages then WorkspacePages.
// Returns "" if the kind has no custom make form (asks only a name).
func ResolveKindMake(kind string, thingPages map[string]*ThingPage, workspacePages map[string]*WorkspacePage) string {
	if p := thingPages[kind]; p != nil && p.Make != "" {
		return p.Make
	}
	if wp := workspacePages[kind]; wp != nil && wp.Make != "" {
		return wp.Make
	}
	return ""
}
