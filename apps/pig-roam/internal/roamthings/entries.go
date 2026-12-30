package roamthings

import (
	"slices"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

// What the rules read about one workspace and one person from the store's caches.
// Upstream: apps/p4/src/things/entries.ts.

// WorkspaceEntries is a workspace's line, its living things, and its switches.
type WorkspaceEntries struct {
	Workspace   string
	Kind        string
	Parent      string
	ShowsThings bool
	Things      map[string]string // thing -> kind
	Switches    map[string]bool   // itemKey -> shown
}

// PersonEntries is a person's owner flag and the party keys of their existing groups.
type PersonEntries struct {
	Owner  bool
	Groups []string
}

// EntriesOf reads workspace's entries from c (nil if workspace does not exist).
func EntriesOf(c Reads, workspace string) *WorkspaceEntries {
	line, ok := c.Workspaces[workspace]
	if !ok {
		return nil
	}
	living := make(map[string]string)
	for _, place := range c.PlacesHere(workspace) {
		living[place.Thing] = place.Kind
	}
	switches := make(map[string]bool)
	for _, sw := range c.SwitchesHere(workspace) {
		switches[sw.ItemKey] = sw.Shown
	}
	return &WorkspaceEntries{
		Workspace:   workspace,
		Kind:        line.Kind,
		Parent:      line.Parent,
		ShowsThings: line.ShowsThings,
		Things:      living,
		Switches:    switches,
	}
}

// PersonOf reads person's entries from c: their owner flag and their existing groups' party keys.
func PersonOf(c Reads, person string) PersonEntries {
	owner := false
	if row, ok := c.Persons[person]; ok && row.Owner == 1 {
		owner = true
	}
	return PersonEntries{
		Owner:  owner,
		Groups: GroupsOf(c, person),
	}
}

// GroupsOf returns the party keys of every existing group that person is a member of, each once.
func GroupsOf(c Reads, person string) []string {
	seen := make(map[string]struct{})
	var groups []string
	for _, gm := range c.GroupMembersByPerson(person) {
		if _, exists := c.Groups[gm.Group]; !exists {
			continue
		}
		key := things.PartyKey(things.GroupParty(gm.Group))
		if _, dup := seen[key]; !dup {
			seen[key] = struct{}{}
			groups = append(groups, key)
		}
	}
	slices.Sort(groups)
	return groups
}
