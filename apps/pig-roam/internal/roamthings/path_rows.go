package roamthings

import "github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"

// A target's path rows on the page: workspaces from Pi down to the target's workspace,
// plus the target's own name (`End`) when it is a thing, person, or group.
// Upstream: apps/p4/src/things/path-rows.ts.

// Target identifies a workspace, thing, person, or group addressed on the page.
type Target struct {
	Kind      string `json:"kind"` // "workspace" | "thing" | "person" | "group"
	Workspace string `json:"workspace"`
	Thing     string `json:"thing,omitempty"`
	Person    string `json:"person,omitempty"`
	Group     string `json:"group,omitempty"`
}

// PathRows is the resolved path-rows state for a target.
type PathRows struct {
	Kind string // "loading" | "denied" | "ready"
	Rows []things.PathRow
	End  *string // nil for a workspace
}

// LocateQuery is the parameter tuple passed to Locate for a Target.
type LocateQuery struct {
	Workspace string
	Thing     string
	Person    string
	Group     string
	Under     string
}

// PathRowsOf projects a LocateAnswer into PathRows.
func PathRowsOf(located things.LocateAnswer) PathRows {
	switch located.Kind {
	case "denied":
		return PathRows{Kind: "denied"}
	case "ready":
		var end *string
		switch located.Placement {
		case "workspace":
			end = nil
		case "thing":
			if located.ThingRow != nil {
				n := located.ThingRow.Name
				end = &n
			}
		case "person":
			if located.PartyRow != nil {
				n := located.PartyRow.Name
				end = &n
			}
		case "group":
			if located.GroupRow != nil {
				n := located.GroupRow.Name
				end = &n
			} else if located.PartyRow != nil {
				n := located.PartyRow.Name
				end = &n
			}
		}
		return PathRows{Kind: "ready", Rows: located.Path, End: end}
	default:
		return PathRows{Kind: "loading"}
	}
}

// IsPathOf reports whether rows name the exact workspace IDs in path, index by index.
func IsPathOf(rows []things.PathRow, path []string) bool {
	if len(rows) != len(path) {
		return false
	}
	for i, r := range rows {
		if r.Workspace != path[i] {
			return false
		}
	}
	return true
}

// LocateOf builds the LocateQuery for target.
func LocateOf(target Target) LocateQuery {
	switch target.Kind {
	case "thing":
		return LocateQuery{Workspace: target.Workspace, Thing: target.Thing}
	case "person":
		return LocateQuery{Workspace: target.Workspace, Person: target.Person}
	case "group":
		return LocateQuery{Workspace: target.Workspace, Group: target.Group}
	default:
		return LocateQuery{Workspace: target.Workspace}
	}
}
