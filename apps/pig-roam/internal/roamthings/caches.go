package roamthings

import (
	"slices"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

// Cached live tables of the things store in memory.
// Upstream: apps/p4/src/things/caches.ts.

// ThingLine is a cached live row of the things table (with folded Sort name).
type ThingLine struct {
	Thing          string           `json:"thing"`
	Kind           string           `json:"kind"`
	Name           string           `json:"name"`
	Sort           string           `json:"sort"`
	View           string           `json:"view"`
	MadeByKey      string           `json:"madeByKey"`
	MadeAt         int64            `json:"madeAt"`
	Fixed          bool             `json:"fixed"`
	TouchedAt      int64            `json:"touchedAt"`
	Attention      things.Attention `json:"attention"`
	Summary        any              `json:"summary"`
	SummaryVersion int              `json:"summaryVersion"`
}

// WorkspaceLine is a cached live row of the workspaces table.
type WorkspaceLine struct {
	Workspace      string           `json:"workspace"`
	Kind           string           `json:"kind"`
	Name           string           `json:"name"`
	Sort           string           `json:"sort"`
	View           string           `json:"view"`
	OpensApp       string           `json:"opensApp"`
	MadeByKey      string           `json:"madeByKey"`
	MadeAt         int64            `json:"madeAt"`
	Parent         string           `json:"parent"`
	Private        bool             `json:"private"`
	ShowsThings    bool             `json:"showsThings"`
	PathText       string           `json:"pathText"`
	TouchedAt      int64            `json:"touchedAt"`
	Attention      things.Attention `json:"attention"`
	Summary        any              `json:"summary"`
	SummaryVersion int              `json:"summaryVersion"`
}

// PlaceLine is a cached live row of the places table (where each thing lives).
type PlaceLine struct {
	Workspace string `json:"workspace"`
	Thing     string `json:"thing"`
	Kind      string `json:"kind"`
}

// RoleLine is a cached live row of the roles table.
type RoleLine struct {
	At        string       `json:"at"`
	PartyKey  string       `json:"partyKey"`
	Party     things.Party `json:"party"`
	Role      Role         `json:"role"`
	Extras    []string     `json:"extras"`
	Source    Source       `json:"source"`
	SourceKey string       `json:"sourceKey"`
	By        Source       `json:"by"`
}

// SwitchLine is a cached live row of the switches table.
type SwitchLine struct {
	Workspace string `json:"workspace"`
	ItemKey   string `json:"itemKey"`
	Shown     bool   `json:"shown"`
}

// PersonLine is a cached row of the persons table (with folded Sort name).
type PersonLine struct {
	Person    string `json:"person"`
	Name      string `json:"name"`
	Sort      string `json:"sort"`
	Owner     int    `json:"owner"` // 1 for owner, 0 otherwise
	MadeByKey string `json:"madeByKey"`
}

// GroupLine is a cached row of the groups table (with folded Sort name).
type GroupLine struct {
	Group        string           `json:"group"`
	Name         string           `json:"name"`
	Sort         string           `json:"sort"`
	ManagedBy    things.ManagedBy `json:"managedBy"`
	ManagedByKey string           `json:"managedByKey"`
}

// GroupMemberLine is a cached row of the group_members table.
type GroupMemberLine struct {
	Group     string `json:"group"`
	Person    string `json:"person"`
	SourceKey string `json:"sourceKey"`
}

// MarkLine is a cached live row of the marks table.
type MarkLine struct {
	Person string `json:"person"`
	Row    string `json:"row"`
	Mark   string `json:"mark"`
	Value  any    `json:"value"`
}

// InviteLine is a cached row of the invites table (every column shown; no secret hash).
type InviteLine struct {
	Invite     string `json:"invite"`
	Workspace  string `json:"workspace"`
	Target     string `json:"target"`
	Role       Role   `json:"role"`
	Note       string `json:"note"`
	ExpiresAt  int64  `json:"expiresAt"`
	Uses       int    `json:"uses"`
	Used       int    `json:"used"`
	Group      string `json:"group"`
	By         Source `json:"by"`
	RedeemedBy string `json:"redeemedBy"`
}

// RecordedTicks is a kind's recorded ticks snapshot in kind_forms.
type RecordedTicks struct {
	Version  int         `json:"version"`
	Ticks    []TableTick `json:"ticks"`
	Override bool        `json:"override"`
}

// KindForm is a cached row of the kind_forms table.
type KindForm struct {
	Kind    string              `json:"kind"`
	Summary *things.SummaryForm `json:"summary,omitempty"`
	Ticks   *RecordedTicks      `json:"ticks,omitempty"`
}

// RoleRowKey uniquely identifies a role row by place/thing and partyKey.
type RoleRowKey struct {
	At       string
	PartyKey string
}

// SwitchKey uniquely identifies a switch row by workspace and itemKey.
type SwitchKey struct {
	Workspace string
	ItemKey   string
}

// GroupMemberKey uniquely identifies a group membership row.
type GroupMemberKey struct {
	Group     string
	Person    string
	SourceKey string
}

// MarkKey uniquely identifies a mark row.
type MarkKey struct {
	Person string
	Row    string
	Mark   string
}

// Caches holds all in-memory cached live tables of the things store with their
// primary keys and secondary indexes.
type Caches struct {
	Things       map[string]*ThingLine
	Workspaces   map[string]*WorkspaceLine
	Places       map[string]*PlaceLine // keyed by thing
	Roles        map[RoleRowKey]*RoleLine
	Switches     map[SwitchKey]*SwitchLine
	Persons      map[string]*PersonLine
	Groups       map[string]*GroupLine
	GroupMembers map[GroupMemberKey]*GroupMemberLine
	Marks        map[MarkKey]*MarkLine
	Invites      map[string]*InviteLine
	Forms        map[string]*KindForm
}

// OpenCaches initializes empty in-memory Caches.
func OpenCaches() *Caches {
	return &Caches{
		Things:       make(map[string]*ThingLine),
		Workspaces:   make(map[string]*WorkspaceLine),
		Places:       make(map[string]*PlaceLine),
		Roles:        make(map[RoleRowKey]*RoleLine),
		Switches:     make(map[SwitchKey]*SwitchLine),
		Persons:      make(map[string]*PersonLine),
		Groups:       make(map[string]*GroupLine),
		GroupMembers: make(map[GroupMemberKey]*GroupMemberLine),
		Marks:        make(map[MarkKey]*MarkLine),
		Invites:      make(map[string]*InviteLine),
		Forms:        make(map[string]*KindForm),
	}
}

// Clone creates a shallow-copied snapshot of Caches (used by step-check overlays).
func (c *Caches) Clone() *Caches {
	out := OpenCaches()
	for k, v := range c.Things {
		cp := *v
		out.Things[k] = &cp
	}
	for k, v := range c.Workspaces {
		cp := *v
		out.Workspaces[k] = &cp
	}
	for k, v := range c.Places {
		cp := *v
		out.Places[k] = &cp
	}
	for k, v := range c.Roles {
		cp := *v
		cp.Extras = slices.Clone(v.Extras)
		out.Roles[k] = &cp
	}
	for k, v := range c.Switches {
		cp := *v
		out.Switches[k] = &cp
	}
	for k, v := range c.Persons {
		cp := *v
		out.Persons[k] = &cp
	}
	for k, v := range c.Groups {
		cp := *v
		out.Groups[k] = &cp
	}
	for k, v := range c.GroupMembers {
		cp := *v
		out.GroupMembers[k] = &cp
	}
	for k, v := range c.Marks {
		cp := *v
		out.Marks[k] = &cp
	}
	for k, v := range c.Invites {
		cp := *v
		out.Invites[k] = &cp
	}
	for k, v := range c.Forms {
		cp := *v
		out.Forms[k] = &cp
	}
	return out
}

// PutThing inserts or replaces a thing line, populating its folded Sort name.
func (c *Caches) PutThing(line ThingLine) {
	if line.Sort == "" {
		line.Sort = things.FoldName(line.Name)
	}
	cp := line
	c.Things[line.Thing] = &cp
}

// PutWorkspace inserts or replaces a workspace line, populating its folded Sort name.
func (c *Caches) PutWorkspace(line WorkspaceLine) {
	if line.Sort == "" {
		line.Sort = things.FoldName(line.Name)
	}
	cp := line
	c.Workspaces[line.Workspace] = &cp
}

// PutPlace inserts or replaces a place line.
func (c *Caches) PutPlace(line PlaceLine) {
	cp := line
	c.Places[line.Thing] = &cp
}

// PutRole inserts or replaces a role line.
func (c *Caches) PutRole(line RoleLine) {
	if line.PartyKey == "" {
		line.PartyKey = things.PartyKey(line.Party)
	}
	if line.SourceKey == "" {
		line.SourceKey = SourceKey(line.Source)
	}
	cp := line
	cp.Extras = slices.Clone(line.Extras)
	c.Roles[RoleRowKey{At: line.At, PartyKey: line.PartyKey}] = &cp
}

// PutSwitch inserts or replaces a switch line.
func (c *Caches) PutSwitch(line SwitchLine) {
	cp := line
	c.Switches[SwitchKey{Workspace: line.Workspace, ItemKey: line.ItemKey}] = &cp
}

// PutPerson inserts or replaces a person line, populating its folded Sort name.
func (c *Caches) PutPerson(line PersonLine) {
	if line.Sort == "" {
		line.Sort = things.FoldName(line.Name)
	}
	cp := line
	c.Persons[line.Person] = &cp
}

// PutGroup inserts or replaces a group line, populating its folded Sort name.
func (c *Caches) PutGroup(line GroupLine) {
	if line.Sort == "" {
		line.Sort = things.FoldName(line.Name)
	}
	if line.ManagedByKey == "" {
		line.ManagedByKey = things.ManagedByKey(line.ManagedBy)
	}
	cp := line
	c.Groups[line.Group] = &cp
}

// PutGroupMember inserts or replaces a group membership line.
func (c *Caches) PutGroupMember(line GroupMemberLine) {
	cp := line
	c.GroupMembers[GroupMemberKey{Group: line.Group, Person: line.Person, SourceKey: line.SourceKey}] = &cp
}

// PutMark inserts or replaces a mark line.
func (c *Caches) PutMark(line MarkLine) {
	cp := line
	c.Marks[MarkKey{Person: line.Person, Row: line.Row, Mark: line.Mark}] = &cp
}

// PutInvite inserts or replaces an invite line.
func (c *Caches) PutInvite(line InviteLine) {
	cp := line
	c.Invites[line.Invite] = &cp
}

// PutForm inserts or replaces a kind form line.
func (c *Caches) PutForm(form KindForm) {
	cp := form
	c.Forms[form.Kind] = &cp
}

// Index queries matching upstream caches.ts specs.

// PlacesHere returns all live places in workspace (`places.index("here")`).
func (c *Caches) PlacesHere(workspace string) []*PlaceLine {
	var out []*PlaceLine
	for _, p := range c.Places {
		if p.Workspace == workspace {
			out = append(out, p)
		}
	}
	return out
}

// PlacesOfKind returns all live places in workspace of kind (`places.index("ofKind")`).
func (c *Caches) PlacesOfKind(workspace, kind string) []*PlaceLine {
	var out []*PlaceLine
	for _, p := range c.Places {
		if p.Workspace == workspace && p.Kind == kind {
			out = append(out, p)
		}
	}
	return out
}

// SwitchesHere returns all live switches in workspace (`switches.index("here")`).
func (c *Caches) SwitchesHere(workspace string) []*SwitchLine {
	var out []*SwitchLine
	for _, s := range c.Switches {
		if s.Workspace == workspace {
			out = append(out, s)
		}
	}
	return out
}

// RolesHere returns all live role rows at workspace or thing (`roles.index("here")`).
func (c *Caches) RolesHere(at string) []*RoleLine {
	var out []*RoleLine
	for _, r := range c.Roles {
		if r.At == at {
			out = append(out, r)
		}
	}
	return out
}

// RolesByParty returns all live role rows for partyKey (`roles.index("byParty")`).
func (c *Caches) RolesByParty(partyKey string) []*RoleLine {
	var out []*RoleLine
	for _, r := range c.Roles {
		if r.PartyKey == partyKey {
			out = append(out, r)
		}
	}
	return out
}

// RolesBySource returns all live role rows for sourceKey (`roles.index("bySource")`).
func (c *Caches) RolesBySource(sourceKey string) []*RoleLine {
	var out []*RoleLine
	for _, r := range c.Roles {
		if r.SourceKey == sourceKey {
			out = append(out, r)
		}
	}
	return out
}

// WorkspaceChildren returns direct child workspaces of parent (`workspaces.index("children")`).
func (c *Caches) WorkspaceChildren(parent string) []*WorkspaceLine {
	var out []*WorkspaceLine
	for _, ws := range c.Workspaces {
		if ws.Parent == parent {
			out = append(out, ws)
		}
	}
	slices.SortFunc(out, func(a, b *WorkspaceLine) int {
		return strings.Compare(a.Workspace, b.Workspace)
	})
	return out
}

// WorkspacesUnder returns all live workspaces whose pathText starts with prefix (`workspaces.index("under")`).
func (c *Caches) WorkspacesUnder(pathText string) []*WorkspaceLine {
	var out []*WorkspaceLine
	for _, ws := range c.Workspaces {
		if strings.HasPrefix(ws.PathText, pathText) {
			out = append(out, ws)
		}
	}
	slices.SortFunc(out, func(a, b *WorkspaceLine) int {
		return strings.Compare(a.PathText, b.PathText)
	})
	return out
}

// GroupMembersByPerson returns all group memberships for person (`groupMembers.index("byPerson")`).
func (c *Caches) GroupMembersByPerson(person string) []*GroupMemberLine {
	var out []*GroupMemberLine
	for _, gm := range c.GroupMembers {
		if gm.Person == person {
			out = append(out, gm)
		}
	}
	return out
}

// GroupMembersByGroup returns all memberships of group (`groupMembers.index("byGroup")`).
func (c *Caches) GroupMembersByGroup(group string) []*GroupMemberLine {
	var out []*GroupMemberLine
	for _, gm := range c.GroupMembers {
		if gm.Group == group {
			out = append(out, gm)
		}
	}
	return out
}

// InvitesHere returns all open invites of workspace (`invites.index("here")`).
func (c *Caches) InvitesHere(workspace string) []*InviteLine {
	var out []*InviteLine
	for _, inv := range c.Invites {
		if inv.Workspace == workspace {
			out = append(out, inv)
		}
	}
	return out
}

// OwnerPersons returns all persons with owner == 1 (`persons.index("owners")`).
func (c *Caches) OwnerPersons() []*PersonLine {
	var out []*PersonLine
	for _, p := range c.Persons {
		if p.Owner == 1 {
			out = append(out, p)
		}
	}
	return out
}

// Reads is the read view over Caches (matches upstream caches.ts `Reads`).
type Reads = *Caches

// ReadsOf returns a read view over c (with optional overlay function applied).
func ReadsOf(c *Caches, overlay func(*Caches)) Reads {
	if overlay == nil {
		return c
	}
	snap := c.Clone()
	overlay(snap)
	return snap
}
