package roamthings

import (
	"slices"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

// Computed list rows for ThingsList, ManagedThingsList, ShareList, and helpers
// (`memberThrough`, `opensHere`, `groupAtHome`, `setterOf`, `shareByOf`).
// Upstream: apps/p4/src/things/list-rows.ts.

// ThingListRow is one row of ThingsList and ManagedThingsList in the pi.things model.
type ThingListRow struct {
	Thing      string   `json:"thing"`
	Kind       string   `json:"kind"`
	Implements string   `json:"implements"`
	Name       string   `json:"name"`
	View       *string  `json:"view"`
	From       *string  `json:"from"` // nil for here, workspace ID for above
	Level      int      `json:"level"`
	Hidden     bool     `json:"hidden"`
	Available  bool     `json:"available"`
	LetIn      bool     `json:"letIn"`
	Fixed      bool     `json:"fixed"`
	Shares     bool     `json:"shares"`
	Ticks      []string `json:"ticks"`
}

// ManagedRow is an alias for ThingListRow (bare rows have LetIn=false and empty Ticks).
type ManagedRow = ThingListRow

// ShareSetter names who set a role row or created an invite link.
type ShareSetter struct {
	Kind    string        `json:"kind"` // "person" | "agent" | "system" | "plugin" | "removed"
	Person  string        `json:"person,omitempty"`
	Session string        `json:"session,omitempty"`
	Name    string        `json:"name,omitempty"`
	Unnamed bool          `json:"unnamed,omitempty"`
	As      SystemRowKind `json:"as,omitempty"`
	Plugin  string        `json:"plugin,omitempty"`
}

// ShareBy describes why a role row exists (a direct setter or via an invite link).
type ShareBy struct {
	Kind    string        `json:"kind"` // "person" | "agent" | "system" | "plugin" | "removed" | "link"
	Person  string        `json:"person,omitempty"`
	Session string        `json:"session,omitempty"`
	Name    string        `json:"name,omitempty"`
	Unnamed bool          `json:"unnamed,omitempty"`
	As      SystemRowKind `json:"as,omitempty"`
	Plugin  string        `json:"plugin,omitempty"`
	Maker   *ShareSetter  `json:"maker,omitempty"` // kind == "link"
}

// InheritedRoleInfo describes what role a party would inherit without its own row on the target.
type InheritedRoleInfo struct {
	Role Role   `json:"role"`
	From string `json:"from"`
}

// ShareRow is one row of ShareList.
type ShareRow struct {
	PartyKey    string             `json:"partyKey"`
	Party       things.Party       `json:"party"`
	Name        string             `json:"name"`
	Unnamed     bool               `json:"unnamed"`
	Role        Role               `json:"role"`
	Extras      []string           `json:"extras"`
	From        *string            `json:"from"` // nil when set on target itself
	By          ShareBy            `json:"by"`
	Set         Role               `json:"set"`
	RowHere     bool               `json:"rowHere"`
	Inherited   *InheritedRoleInfo `json:"inherited"`
	WhenPrivate *Role              `json:"whenPrivate"` // nil for a thing's ShareList
	Opens       bool               `json:"opens"`
	Owner       bool               `json:"owner"`
}

// ThingsFilter selects things by kind/interface and origin ("" | "here" | "above").
type ThingsFilter struct {
	Kind string
	From string // "" | "here" | "above"
}

// EveryThingFilter matches every thing from anywhere.
var EveryThingFilter = ThingsFilter{Kind: NoKind, From: ""}

// ThingPlacement records where a visible thing lives in a workspace's access view.
type ThingPlacement struct {
	At string // living workspace
}

// WorkspaceThingsView maps every thing available in a workspace to its living workspace.
type WorkspaceThingsView struct {
	Things map[string]ThingPlacement
}

// ListKindsLookup provides kind metadata needed by list-rows.
type ListKindsLookup interface {
	InterfaceOf(kind string) string
	VersionOf(kind string) int
	TableOf(kind string) *RungTable
}

// WhoInfo is a resolved caller with party keys, audience, and person entries.
type WhoInfo struct {
	Caller   things.Caller
	Audience Audience
	Parties  CallerParties
	Entries  *PersonEntries
}

// ListAccessRules is the World access-rule surface queried by list-rows, archived-lists, and role-places.
type ListAccessRules interface {
	Who(caller things.Caller) WhoInfo
	PartiesOfKey(partyKey string) CallerParties
	AccessOf(workspace string) (*WorkspaceThingsView, bool)
	OwnAnswer(workspace string, who WhoInfo) (*WorkspaceOwnAnswer, bool)
	Depths(workspace string) map[string]int
	WalkOf(workspace string) ([]WalkStep, bool)
	PresentAt(workspace string, who WhoInfo) bool
	RoleAt(who WhoInfo, workspace string) RoleAnswer
	ThingAnswer(workspace, thing string, given ThingPlacement, depths map[string]int, who WhoInfo) []string
	RoleOn(who WhoInfo, workspace, thing string, given ThingPlacement) RoleAnswer
	ShareRole(parties CallerParties, workspace string, on *ThingOnTarget) RoleAnswer
	InheritedRole(parties CallerParties, workspace string, on *ThingOnTarget) RoleAnswer
	WhenPrivateRole(parties CallerParties, workspace string, on *ThingOnTarget) RoleAnswer
	GroupAccess(group string, who WhoInfo, met bool) GroupAccessLevel
	Offering(who WhoInfo, onRead func()) []*WorkspaceLine
	MayMakeKind(kindName string, role Role, audience Audience, containerHasChildren bool) bool
}

// ThingOnTarget pairs a thing ID with its living placement in a workspace.
type ThingOnTarget struct {
	Thing string
	Given ThingPlacement
}

// ListReads bundles the dependencies for computing list rows.
type ListReads struct {
	Rules        ListAccessRules
	C            *Caches
	Kinds        ListKindsLookup
	PickerRead   func()
	ArchivedSeek func()
	Now          func() int64
}

// Here captures a caller's resolved standing in one workspace.
type Here struct {
	Workspace string
	Access    *WorkspaceThingsView
	Who       WhoInfo
	Own       WorkspaceOwnAnswer
	Depths    map[string]int
}

// HereOf resolves caller in workspace; returns nil when caller is not present there.
func HereOf(r ListReads, workspace string, caller things.Caller) *Here {
	return HereAs(r, workspace, r.Rules.Who(caller))
}

// HereAs resolves a pre-computed WhoInfo in workspace; returns nil when not present.
func HereAs(r ListReads, workspace string, who WhoInfo) *Here {
	access, ok := r.Rules.AccessOf(workspace)
	if !ok || access == nil {
		return nil
	}
	own, ok := r.Rules.OwnAnswer(workspace, who)
	if !ok || own == nil {
		return nil
	}
	return &Here{
		Workspace: workspace,
		Access:    access,
		Who:       who,
		Own:       *own,
		Depths:    r.Rules.Depths(workspace),
	}
}

// ThingAt describes one thing resolved for a caller in a workspace.
type ThingAt struct {
	Row    *ThingLine
	At     string
	Hidden bool
	Ticks  []string
}

// ComputedList holds computed rows along with keyed re-row lookup and optional named-party tracking.
type ComputedList[R any] struct {
	Rows    []R
	RowOf   func(key string) (R, bool)
	NamedOf func(key string) []string
}

// ComputeThingsList computes ThingsList rows for caller in workspace under filter.
func ComputeThingsList(r ListReads, workspace string, caller things.Caller, filter ThingsFilter) ComputedList[ThingListRow] {
	here := HereOf(r, workspace, caller)
	if here == nil {
		return ComputedList[ThingListRow]{
			RowOf: func(string) (ThingListRow, bool) { return ThingListRow{}, false },
		}
	}
	rowOf := func(at *ThingAt) (ThingListRow, bool) {
		if at == nil {
			return ThingListRow{}, false
		}
		return ThingRowOf(r, here, at, sharesHere(r, here, at.Row.Thing), at.Ticks), true
	}
	var rows []ThingListRow
	for thing := range here.Access.Things {
		if row, ok := rowOf(ThingAtOf(r, here, thing, filter)); ok {
			rows = append(rows, row)
		}
	}
	if above, ok := hiddenAbove(r, here); ok {
		for thing := range above.Things {
			if row, ok := rowOf(hiddenThingAt(r, here, above, thing, filter)); ok {
				rows = append(rows, row)
			}
		}
	}
	return ComputedList[ThingListRow]{
		Rows:  rows,
		RowOf: func(key string) (ThingListRow, bool) { return rowOf(ThingAtOf(r, here, key, filter)) },
	}
}

// ThingAtOf resolves thing in here under filter (available or hidden for a Hide holder).
func ThingAtOf(r ListReads, here *Here, thing string, filter ThingsFilter) *ThingAt {
	given, ok := here.Access.Things[thing]
	if !ok {
		if above, hasAbove := hiddenAbove(r, here); hasAbove {
			return hiddenThingAt(r, here, above, thing, filter)
		}
		return nil
	}
	row, ok := r.C.Things[thing]
	if !ok || !showsThing(r, here, filter, row.Kind, given.At) {
		return nil
	}
	ticks := r.Rules.ThingAnswer(here.Workspace, thing, given, here.Depths, here.Who)
	if len(ticks) == 0 {
		return nil
	}
	return &ThingAt{Row: row, At: given.At, Hidden: false, Ticks: ticks}
}

func hiddenAbove(r ListReads, here *Here) (*WorkspaceThingsView, bool) {
	if !slices.Contains(here.Own.Ticks, "hide") {
		return nil, false
	}
	line, ok := r.C.Workspaces[here.Workspace]
	if !ok || line.Parent == NoParent {
		return nil, false
	}
	return r.Rules.AccessOf(line.Parent)
}

func hiddenThingAt(r ListReads, here *Here, above *WorkspaceThingsView, thing string, filter ThingsFilter) *ThingAt {
	given, ok := above.Things[thing]
	if !ok {
		return nil
	}
	if _, visible := here.Access.Things[thing]; visible {
		return nil
	}
	row, ok := r.C.Things[thing]
	if !ok || !showsThing(r, here, filter, row.Kind, given.At) {
		return nil
	}
	ticks := r.Rules.ThingAnswer(here.Workspace, thing, given, here.Depths, here.Who)
	if len(ticks) == 0 {
		return nil
	}
	return &ThingAt{Row: row, At: given.At, Hidden: true, Ticks: ticks}
}

func showsThing(r ListReads, here *Here, filter ThingsFilter, kind, at string) bool {
	if !selectsKind(r.Kinds, kind, filter.Kind) {
		return false
	}
	if filter.From == "" {
		return true
	}
	return (filter.From == "here") == (at == here.Workspace)
}

func selectsKind(kinds ListKindsLookup, kind, wanted string) bool {
	if wanted == NoKind || kind == wanted {
		return true
	}
	return kinds != nil && kinds.InterfaceOf(kind) == wanted
}

// ThingRowOf builds a ThingListRow from a resolved ThingAt.
func ThingRowOf(r ListReads, here *Here, at *ThingAt, shares bool, ticks []string) ThingListRow {
	var view *string
	if at.Row.View != "" {
		v := at.Row.View
		view = &v
	}
	var from *string
	if at.At != here.Workspace {
		f := at.At
		from = &f
	}
	iface := ""
	avail := false
	if r.Kinds != nil {
		iface = r.Kinds.InterfaceOf(at.Row.Kind)
		avail = r.Kinds.VersionOf(at.Row.Kind) > 0
	}
	if ticks == nil {
		ticks = []string{}
	}
	return ThingListRow{
		Thing:      at.Row.Thing,
		Kind:       at.Row.Kind,
		Implements: iface,
		Name:       at.Row.Name,
		View:       view,
		From:       from,
		Level:      len(here.Depths) - 1 - here.Depths[at.At],
		Hidden:     at.Hidden,
		Available:  avail,
		LetIn:      true,
		Fixed:      at.Row.Fixed,
		Shares:     shares,
		Ticks:      ticks,
	}
}

// ComputeManagedList computes ManagedThingsList rows (let-in rows plus bare rows for Move/Hide/Share holders).
func ComputeManagedList(r ListReads, workspace string, caller things.Caller, filter ThingsFilter) ComputedList[ManagedRow] {
	here := HereOf(r, workspace, caller)
	if here == nil {
		return ComputedList[ManagedRow]{
			RowOf: func(string) (ManagedRow, bool) { return ManagedRow{}, false },
		}
	}
	rowOf := func(thing string) (ManagedRow, bool) { return ManagedRowOf(r, here, thing, filter) }
	var rows []ManagedRow
	for thing := range here.Access.Things {
		if row, ok := rowOf(thing); ok {
			rows = append(rows, row)
		}
	}
	if above, ok := hiddenAbove(r, here); ok {
		for thing := range above.Things {
			if _, visible := here.Access.Things[thing]; visible {
				continue
			}
			if row, ok := rowOf(thing); ok {
				rows = append(rows, row)
			}
		}
	}
	return ComputedList[ManagedRow]{Rows: rows, RowOf: rowOf}
}

// ManagedRowOf computes one thing's management row (let-in or bare) in here.
func ManagedRowOf(r ListReads, here *Here, thing string, filter ThingsFilter) (ManagedRow, bool) {
	if at := ThingAtOf(r, here, thing, filter); at != nil {
		return ThingRowOf(r, here, at, sharesHere(r, here, thing), at.Ticks), true
	}
	bare := bareThingAt(r, here, thing, filter)
	if bare == nil {
		return ManagedRow{}, false
	}
	row := ThingRowOf(r, here, bare, sharesHere(r, here, thing), []string{})
	row.LetIn = false
	return row, true
}

func bareThingAt(r ListReads, here *Here, thing string, filter ThingsFilter) *ThingAt {
	shown, hasShown := here.Access.Things[thing]
	given := shown
	hidden := false
	if !hasShown {
		line := r.C.Workspaces[here.Workspace]
		if line == nil || line.Parent == NoParent {
			return nil
		}
		above, ok := r.Rules.AccessOf(line.Parent)
		if !ok || above == nil {
			return nil
		}
		g, ok := above.Things[thing]
		if !ok {
			return nil
		}
		given = g
		hidden = true
	}
	if hidden && !slices.Contains(here.Own.Ticks, "hide") {
		return nil
	}
	row, ok := r.C.Things[thing]
	if !ok || !showsThing(r, here, filter, row.Kind, given.At) {
		return nil
	}
	if r.Kinds == nil {
		return nil
	}
	table := r.Kinds.TableOf(row.Kind)
	if table == nil || (len(table.Rungs[AudiencePeople][RungAdmin]) == 0 && len(table.Rungs[AudienceAgents][RungAdmin]) == 0) {
		return nil
	}
	move := given.At == here.Workspace && !row.Fixed && slices.Contains(here.Own.Ticks, "move")
	hide := given.At != here.Workspace && slices.Contains(here.Own.Ticks, "hide")
	share := !move && !hide && !hidden && sharesThing(r, here, thing, given)
	if !move && !hide && !share {
		return nil
	}
	return &ThingAt{Row: row, At: given.At, Hidden: hidden}
}

func sharesHere(r ListReads, here *Here, thing string) bool {
	given, ok := here.Access.Things[thing]
	return ok && sharesThing(r, here, thing, given)
}

func sharesThing(r ListReads, here *Here, thing string, given ThingPlacement) bool {
	return slices.Contains(here.Own.Ticks, "share") &&
		r.Rules.RoleOn(here.Who, here.Workspace, thing, given).Role == RoleAdmin
}

// ComputeShareList computes ShareList rows for workspace (and optional thing).
func ComputeShareList(r ListReads, workspace string, caller things.Caller, thing string) ComputedList[ShareRow] {
	here := HereOf(r, workspace, caller)
	if here == nil {
		return ComputedList[ShareRow]{
			RowOf:   func(string) (ShareRow, bool) { return ShareRow{}, false },
			NamedOf: func(string) []string { return nil },
		}
	}
	var on *ThingOnTarget
	if thing != "" {
		on = onThingTarget(r, here, thing)
		if on == nil {
			return ComputedList[ShareRow]{
				RowOf:   func(string) (ShareRow, bool) { return ShareRow{}, false },
				NamedOf: func(string) []string { return nil },
			}
		}
	}
	keys := make(map[string]struct{})
	for at := range here.Depths {
		for _, rl := range r.C.RolesHere(at) {
			keys[rl.PartyKey] = struct{}{}
		}
	}
	if on != nil {
		for _, rl := range r.C.RolesHere(on.Thing) {
			keys[rl.PartyKey] = struct{}{}
		}
	}
	named := make(map[string][]string)
	rowOf := func(key string) (ShareRow, bool) {
		if _, ok := keys[key]; !ok {
			delete(named, key)
			return ShareRow{}, false
		}
		row, namedParties, ok := ShareEntryOf(r, here, key, on)
		if !ok {
			delete(named, key)
			return ShareRow{}, false
		}
		named[key] = namedParties
		return row, true
	}
	var rows []ShareRow
	for key := range keys {
		if row, ok := rowOf(key); ok {
			rows = append(rows, row)
		}
	}
	return ComputedList[ShareRow]{
		Rows:    rows,
		RowOf:   rowOf,
		NamedOf: func(key string) []string { return named[key] },
	}
}

func onThingTarget(r ListReads, here *Here, thing string) *ThingOnTarget {
	given, ok := here.Access.Things[thing]
	if !ok {
		return nil
	}
	letIn := len(r.Rules.ThingAnswer(here.Workspace, thing, given, here.Depths, here.Who)) > 0
	if !letIn && !sharesThing(r, here, thing, given) {
		return nil
	}
	return &ThingOnTarget{Thing: thing, Given: given}
}

// ShareEntryOf builds party key's ShareRow and the party keys it names (the setter).
func ShareEntryOf(r ListReads, here *Here, key string, on *ThingOnTarget) (ShareRow, []string, bool) {
	parties := r.Rules.PartiesOfKey(key)
	roleAns := r.Rules.ShareRole(parties, here.Workspace, on)
	if roleAns.Role == RoleNone || roleAns.Decided == nil {
		return ShareRow{}, nil, false
	}
	party := things.PartyOf(key)
	var person *PersonLine
	var label Label
	var hasLabel bool
	if party.Kind == "person" {
		person = r.C.Persons[party.Person]
		if person != nil {
			label = Labelled(person.Name, person.Sort)
			hasLabel = true
		}
	} else {
		present := PresenceFunc(func(ws string) bool { return r.Rules.PresentAt(ws, here.Who) })
		label, hasLabel = LabelOf(r.C, present, party)
	}
	if !hasLabel {
		return ShareRow{}, nil, false
	}
	target := here.Workspace
	if on != nil {
		target = on.Thing
	}
	decided := r.C.Roles[RoleRowKey{At: roleAns.Decided.At, PartyKey: roleAns.Decided.PartyKey}]
	setRole := roleAns.Role
	if decided != nil && decided.Role != RoleNone {
		setRole = decided.Role
	}
	var from *string
	if roleAns.Decided.At != target {
		f := roleAns.Decided.At
		from = &f
	}
	var whenPrivate *Role
	if on == nil {
		wp := r.Rules.WhenPrivateRole(parties, here.Workspace, nil).Role
		whenPrivate = &wp
	}
	_, rowHere := r.C.Roles[RoleRowKey{At: target, PartyKey: key}]
	row := ShareRow{
		PartyKey:    key,
		Party:       party,
		Name:        label.Label,
		Unnamed:     label.Unnamed,
		Role:        roleAns.Role,
		Extras:      slices.Clone(roleAns.Extras),
		From:        from,
		By:          whyOf(r, decided, here.Who),
		Set:         setRole,
		RowHere:     rowHere,
		Inherited:   inheritedRowOf(r.Rules.InheritedRole(parties, here.Workspace, on)),
		WhenPrivate: whenPrivate,
		Opens:       party.Kind != "agent" && (on == nil || OpensHere(r, here, party)),
		Owner:       person != nil && person.Owner == 1,
	}
	var by *Source
	if decided != nil {
		by = &decided.By
	}
	return row, SetterOf(by), true
}

func inheritedRowOf(ans RoleAnswer) *InheritedRoleInfo {
	if ans.Role == RoleNone || ans.Decided == nil {
		return nil
	}
	return &InheritedRoleInfo{Role: ans.Role, From: ans.Decided.At}
}

// SetterOf returns the party key of who set a role row or invite link (person or agent), if any.
func SetterOf(by *Source) []string {
	if by == nil {
		return nil
	}
	switch by.Kind {
	case "person":
		return []string{things.PartyKey(things.PersonParty(by.Person))}
	case "agent":
		return []string{things.PartyKey(things.AgentParty(by.Session))}
	default:
		return nil
	}
}

func whyOf(r ListReads, row *RoleLine, who WhoInfo) ShareBy {
	var by *Source
	if row != nil {
		by = &row.By
	}
	setter := ShareByOf(r, by, who)
	if row != nil && row.Source.Kind == "invite" {
		return ShareBy{Kind: "link", Maker: &setter}
	}
	return ShareBy{
		Kind:    setter.Kind,
		Person:  setter.Person,
		Session: setter.Session,
		Name:    setter.Name,
		Unnamed: setter.Unnamed,
		As:      setter.As,
		Plugin:  setter.Plugin,
	}
}

// ShareByOf formats who set a role row or invite link for Share's "Why?" line.
func ShareByOf(r ListReads, by *Source, who WhoInfo) ShareSetter {
	if by == nil {
		return ShareSetter{Kind: "removed"}
	}
	switch by.Kind {
	case "person":
		person, ok := r.C.Persons[by.Person]
		if !ok {
			return ShareSetter{Kind: "removed"}
		}
		return ShareSetter{Kind: "person", Person: by.Person, Name: person.Name}
	case "agent":
		present := PresenceFunc(func(ws string) bool { return r.Rules.PresentAt(ws, who) })
		label, ok := LabelOf(r.C, present, things.AgentParty(by.Session))
		if !ok {
			return ShareSetter{Kind: "removed"}
		}
		return ShareSetter{Kind: "agent", Session: by.Session, Name: label.Label, Unnamed: label.Unnamed}
	case "system":
		return ShareSetter{Kind: "system", As: by.As}
	case "plugin":
		return ShareSetter{Kind: "plugin", Plugin: by.Plugin}
	default:
		return ShareSetter{Kind: "removed"}
	}
}

// MemberThrough locates person through the nearest group with a share row here whose members
// the caller may see, breaking ties by party key.
func MemberThrough(r ListReads, here *Here, person string) (ShareRow, string, []string, bool) {
	member := r.Rules.Who(things.PersonCaller(person))
	roleAns := r.Rules.RoleAt(member, here.Workspace)
	if roleAns.Role == RoleNone || member.Entries == nil {
		return ShareRow{}, "", nil, false
	}
	type candidate struct {
		row   ShareRow
		named []string
		group string
		depth int
	}
	var best *candidate
	for _, key := range member.Entries.Groups {
		row, named, ok := ShareEntryOf(r, here, key, nil)
		if !ok {
			continue
		}
		depth := 0
		if row.From != nil {
			depth = here.Depths[*row.From]
		}
		if best != nil && (depth > best.depth || (depth == best.depth && key > best.row.PartyKey)) {
			continue
		}
		grpParty := things.PartyOf(key)
		if r.Rules.GroupAccess(grpParty.Group, here.Who, true) == GroupAccessNone {
			continue
		}
		best = &candidate{row: row, named: named, group: grpParty.Group, depth: depth}
	}
	if best == nil {
		return ShareRow{}, "", nil, false
	}
	pRow, ok := r.C.Persons[person]
	if !ok {
		return ShareRow{}, "", nil, false
	}
	party := things.PersonParty(person)
	key := things.PartyKey(party)
	parties := r.Rules.PartiesOfKey(key)
	wp := r.Rules.WhenPrivateRole(parties, here.Workspace, nil).Role
	out := best.row
	out.PartyKey = key
	out.Party = party
	out.Name = pRow.Name
	out.Unnamed = false
	out.RowHere = false
	out.Inherited = inheritedRowOf(roleAns)
	out.WhenPrivate = &wp
	out.Opens = true
	out.Owner = false
	return out, best.group, best.named, true
}

// OpensHere reports whether party's page opens for the caller of here from its workspace.
func OpensHere(r ListReads, here *Here, party things.Party) bool {
	if party.Kind == "agent" {
		return false
	}
	key := things.PartyKey(party)
	for at := range here.Depths {
		if _, ok := r.C.Roles[RoleRowKey{At: at, PartyKey: key}]; !ok {
			continue
		}
		if r.Rules.ShareRole(r.Rules.PartiesOfKey(key), here.Workspace, nil).Role != RoleNone {
			return true
		}
		break
	}
	if party.Kind == "person" {
		_, _, _, ok := MemberThrough(r, here, party.Person)
		return ok
	}
	return GroupAtHome(r, here.Workspace, party.Group, here.Who) != nil
}

// GroupAtHome returns group's row when workspace is its home (its managing workspace,
// or Pi for non-workspace-managed groups) and who sees it as manager, member, or owner.
func GroupAtHome(r ListReads, workspace, group string, who WhoInfo) *GroupLine {
	row, ok := r.C.Groups[group]
	if !ok {
		return nil
	}
	home := false
	if row.ManagedBy.Kind == "workspace" {
		home = row.ManagedBy.Workspace == workspace
	} else if ws, ok := r.C.Workspaces[workspace]; ok {
		home = ws.Parent == NoParent
	}
	if !home || r.Rules.GroupAccess(group, who, false) == GroupAccessNone {
		return nil
	}
	return row
}
