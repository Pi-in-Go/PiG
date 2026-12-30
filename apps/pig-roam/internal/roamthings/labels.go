package roamthings

import "github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"

// Party labels under the hidden-names rule: a person's or group's name, or a session
// agent's session name only when the reader is present in that session (else unnamed).
// Upstream: apps/p4/src/things/labels.ts.

// Label is a party's resolved label, whether it is unnamed, and its folded sort key.
type Label struct {
	Label   string
	Unnamed bool
	Sort    string
}

var unnamedLabel = Label{Label: "", Unnamed: true, Sort: ""}

// PresenceChecker reports whether a reader is present at a workspace.
type PresenceChecker interface {
	PresentAt(workspace string) bool
}

// PresenceFunc adapts a function to PresenceChecker.
type PresenceFunc func(workspace string) bool

func (f PresenceFunc) PresentAt(workspace string) bool { return f(workspace) }

// LabelOf returns party's label for a reader (using present for agent presence checks).
// Returns (Label{}, false) when the party does not exist.
func LabelOf(c *Caches, present PresenceChecker, party things.Party) (Label, bool) {
	switch party.Kind {
	case "person":
		row, ok := c.Persons[party.Person]
		if !ok {
			return Label{}, false
		}
		return Labelled(row.Name, row.Sort), true
	case "group":
		row, ok := c.Groups[party.Group]
		if !ok {
			return Label{}, false
		}
		return Labelled(row.Name, row.Sort), true
	case "agent":
		line, ok := c.Workspaces[party.Session]
		if !ok {
			return Label{}, false
		}
		if present != nil && present.PresentAt(party.Session) {
			return Labelled(line.Name, line.Sort), true
		}
		return unnamedLabel, true
	default:
		return Label{}, false
	}
}

// Labelled builds a named Label from a row's name and folded sort text.
func Labelled(name, sort string) Label {
	if sort == "" && name != "" {
		sort = things.FoldName(name)
	}
	return Label{Label: name, Unnamed: false, Sort: sort}
}
