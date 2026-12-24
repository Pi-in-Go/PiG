package things

import (
	"slices"
	"strings"

	"github.com/Pi-in-Go/PiG/chord/sqlite"
)

// Read-side remote contracts and query projections:
// - Workspace.info / Workspace.makes / Workspace.children
// - ThingsList.list / ManagedThingsList.list / LinkableList.list / DescendantsList.list
// - PeopleList.list / PickerList.list / AgentsPicker.agents / ArchivedList.list
// - SelectionList.list
// - Locate.located
// - WhoMay.ticks / WhoMay.lines
// - Me.me / Person.info / Person.groups / Group.info / Group.members / ThingKindsView
// - SecretRecordWrites (fenced two-phase secret reservation/commit/recovery)

// WorkspaceInfo is the state returned by Workspace.info (apps/p4/plugins/things/workspace.ts:125).
type WorkspaceInfo struct {
	Present     bool      `json:"present"`
	Workspace   string    `json:"workspace"`
	Name        string    `json:"name"`
	Kind        string    `json:"kind"`
	Parent      string    `json:"parent"`
	View        string    `json:"view,omitempty"`
	ShowsThings bool      `json:"showsThings,omitempty"`
	ShowsPeople bool      `json:"showsPeople,omitempty"`
	TouchedAt   int64     `json:"touchedAt,omitempty"`
	Attention   Attention `json:"attention,omitempty"`
	Summary     any       `json:"summary,omitempty"`
}

// WorkspaceInfo returns Workspace.info for caller (present -> full info; inert on-path -> minimal; else denied).
func (w *World) WorkspaceInfo(caller Caller, workspace string) (*WorkspaceInfo, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	ws := w.workspaces[workspace]
	if ws == nil {
		return nil, Denied("things: workspace not available", Message(MsgNotGiven))
	}
	if w.isPresentLocked(workspace, caller) {
		return &WorkspaceInfo{
			Present:     true,
			Workspace:   ws.Workspace,
			Name:        ws.Name,
			Kind:        ws.Kind,
			Parent:      ws.Parent,
			View:        ws.View,
			ShowsThings: ws.ShowsThings,
			ShowsPeople: ws.ShowsPeople,
			TouchedAt:   ws.TouchedAt,
			Attention:   ws.Attention,
			Summary:     ws.Summary,
		}, nil
	}
	if w.onPathLocked(workspace, caller) {
		return &WorkspaceInfo{
			Present:   false,
			Workspace: ws.Workspace,
			Name:      ws.Name,
			Kind:      ws.Kind,
			Parent:    ws.Parent,
		}, nil
	}
	return nil, Denied("things: workspace not available", Message(MsgNotGiven))
}

// ChildRow is one row of Workspace.children.
type ChildRow struct {
	Workspace string `json:"workspace"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Present   bool   `json:"present"`
}

// WorkspaceChildren returns Workspace.children for caller (present or inert-on-path children, sorted by folded name).
func (w *World) WorkspaceChildren(caller Caller, workspace string) ([]ChildRow, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.onPathLocked(workspace, caller) {
		return nil, Denied("things: workspace not available", Message(MsgNotGiven))
	}
	var out []ChildRow
	for _, ws := range w.workspaces {
		if ws.Parent != workspace {
			continue
		}
		if w.isPresentLocked(ws.Workspace, caller) {
			out = append(out, ChildRow{Workspace: ws.Workspace, Kind: ws.Kind, Name: ws.Name, Present: true})
		} else if w.onPathLocked(ws.Workspace, caller) {
			out = append(out, ChildRow{Workspace: ws.Workspace, Kind: ws.Kind, Name: ws.Name, Present: false})
		}
	}
	slices.SortFunc(out, func(a, b ChildRow) int {
		return CompareNames(a.Name, a.Workspace, b.Name, b.Workspace)
	})
	return out, nil
}

// PlaceOfKind is one live workspace of a kind, and whether a caller is present there.
type PlaceOfKind struct {
	Workspace string
	Name      string
	Parent    string
	Summary   any
	Present   bool
	// Member is whether caller is present as more than a guest: by a row of their own, or through a group that is not the
	// place's guests.
	Member bool
}

// PlacesOfKind lists every live workspace of kind, all read at one moment. It also names places caller is not present
// in: for server code that decides what a caller may read, never an answer to that caller.
func (w *World) PlacesOfKind(caller Caller, kind string) []PlaceOfKind {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []PlaceOfKind
	for _, ws := range w.workspaces {
		if ws.Kind == kind {
			out = append(out, PlaceOfKind{ws.Workspace, ws.Name, ws.Parent, ws.Summary, w.isPresentLocked(ws.Workspace, caller), w.isMemberLocked(ws.Workspace, caller)})
		}
	}
	slices.SortFunc(out, func(a, b PlaceOfKind) int {
		return CompareNames(a.Name, a.Workspace, b.Name, b.Workspace)
	})
	return out
}

// ThingListRow is one row of ThingsList.list and LinkableList.list.
type ThingListRow struct {
	Thing      string    `json:"thing"`
	Kind       string    `json:"kind"`
	Implements string    `json:"implements"`
	Name       string    `json:"name"`
	View       string    `json:"view"`
	Here       bool      `json:"here"`
	Hidden     bool      `json:"hidden"`
	Depth      int       `json:"depth"`
	Ticks      []string  `json:"ticks"`
	TouchedAt  int64     `json:"touchedAt"`
	Attention  Attention `json:"attention"`
	Summary    any       `json:"summary"`
}

// ThingsList returns ThingsList.list for caller in workspace, filtered by optional kind and from ("here"|"above"|"").
func (w *World) ThingsList(caller Caller, workspace, kindFilter, fromFilter string) ([]ThingListRow, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.isPresentLocked(workspace, caller) {
		return nil, Denied("things: not present", Message(MsgNotGiven))
	}
	answers := w.answersLocked(workspace, caller)
	var rows []ThingListRow
	for thingID, ans := range answers {
		if thingID == workspace {
			continue
		}
		th := w.things[thingID]
		if th == nil {
			continue
		}
		if kindFilter != NoKind && th.Kind != kindFilter && ans.Implements != kindFilter {
			continue
		}
		here := ans.Depth == 0
		if fromFilter == "here" && !here {
			continue
		}
		if fromFilter == "above" && here {
			continue
		}
		rows = append(rows, ThingListRow{
			Thing:      th.Thing,
			Kind:       th.Kind,
			Implements: ans.Implements,
			Name:       th.Name,
			View:       th.View,
			Here:       here,
			Hidden:     false,
			Depth:      ans.Depth,
			Ticks:      ans.Ticks,
			TouchedAt:  th.TouchedAt,
			Attention:  th.Attention,
			Summary:    th.Summary,
		})
	}
	slices.SortFunc(rows, func(a, b ThingListRow) int {
		return CompareNames(a.Name, a.Thing, b.Name, b.Thing)
	})
	return rows, nil
}

// ManagedRow is one row of ManagedThingsList.list (incl. bare letIn=false rows for Hide/Link/ManageTicks holders).
type ManagedRow struct {
	Thing    string `json:"thing"`
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	Here     bool   `json:"here"`
	LetIn    bool   `json:"letIn"`
	OnlyHere bool   `json:"onlyHere,omitempty"`
}

// ManagedThingsList returns ManagedThingsList.list for caller in workspace.
func (w *World) ManagedThingsList(caller Caller, workspace string) ([]ManagedRow, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.isPresentLocked(workspace, caller) {
		return nil, Denied("things: not present", Message(MsgNotGiven))
	}
	answers := w.answersLocked(workspace, caller)
	ownAns := answers[workspace]
	canList := ownAns != nil && GetsListing(ownAns.Ticks)
	hasLink := ownAns != nil && slices.Contains(ownAns.Ticks, TickLink)
	acc := w.accessOfLocked(workspace)

	var rows []ManagedRow
	for thingID, th := range acc.Things {
		thingRow := w.things[thingID]
		if thingRow == nil {
			continue
		}
		letIn := answers[thingID] != nil
		if !letIn && !canList {
			continue
		}
		here := th.At == workspace
		onlyHere := hasLink && here && thingRow.LinkCount == 1
		rows = append(rows, ManagedRow{
			Thing:    thingID,
			Kind:     thingRow.Kind,
			Name:     thingRow.Name,
			Here:     here,
			LetIn:    letIn,
			OnlyHere: onlyHere,
		})
	}
	slices.SortFunc(rows, func(a, b ManagedRow) int {
		return CompareNames(a.Name, a.Thing, b.Name, b.Thing)
	})
	return rows, nil
}

// PartyRow is one row of PeopleList.list.
type PartyRow struct {
	PartyKey string `json:"partyKey"`
	Party    Party  `json:"party"`
	Name     string `json:"name"`
	Owner    bool   `json:"owner,omitempty"`
	Guests   bool   `json:"guests,omitempty"`
	// Only a manager with the full list can preview the effect of turning off ShowsPeople.
	Local            bool  `json:"local,omitempty"`
	LeavingIfPrivate *bool `json:"leavingIfPrivate,omitempty"`
}

// PeopleList returns PeopleList.list for caller in workspace.
// Guests see only owners and themselves (seesPeople rule).
func (w *World) PeopleList(caller Caller, workspace string) ([]PartyRow, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.isPresentLocked(workspace, caller) {
		return nil, Denied("things: not present", Message(MsgNotGiven))
	}
	acc := w.accessOfLocked(workspace)
	canSeeAll := true
	if caller.Kind == "person" {
		entries := w.personEntriesLocked(caller.Person)
		if !entries.Owner {
			counted := PersonCounts(acc, PartyKey(PersonParty(caller.Person)), entries)
			canSeeAll = SeesPeople(counted)
		}
	}

	var out []PartyRow
	for pk := range acc.Present {
		p := PartyOf(pk)
		switch p.Kind {
		case "person":
			pr := w.persons[p.Person]
			if pr == nil {
				continue
			}
			if !canSeeAll && !pr.Owner && (caller.Kind != "person" || caller.Person != pr.Person) {
				continue
			}
			out = append(out, PartyRow{PartyKey: pk, Party: p, Name: pr.Name, Owner: pr.Owner})
		case "group":
			if !canSeeAll {
				continue
			}
			gr := w.groups[p.Group]
			if gr == nil {
				continue
			}
			out = append(out, PartyRow{
				PartyKey: pk,
				Party:    p,
				Name:     gr.Name,
				Guests:   gr.Outside && gr.ManagedBy.Kind == "workspace",
			})
		case "agent":
			if !canSeeAll {
				continue
			}
			name := RenderMessage(Message(MsgAnAgent))
			if ws := w.workspaces[p.Session]; ws != nil {
				name = ws.Name
			}
			out = append(out, PartyRow{PartyKey: pk, Party: p, Name: name})
		}
	}
	if canSeeAll && (caller.Kind == "server" || w.hasWorkspaceTickLocked(workspace, caller, TickManagePeople)) {
		// An empty complete preview is different from unavailable membership data.
		if out == nil {
			out = []PartyRow{}
		}
		w.previewPrivateLocked(workspace, out)
	}
	slices.SortFunc(out, func(a, b PartyRow) int {
		return CompareNames(a.Name, a.PartyKey, b.Name, b.PartyKey)
	})
	return out, nil
}

// The rows are already present. With inheritance off, local memberships and
// explicit Show switches survive (partiesHere). Owners remain present even
// without a membership, and a person can still enter through a surviving group.
func (w *World) previewPrivateLocked(workspace string, rows []PartyRow) {
	var retained map[string]bool
	for i := range rows {
		row := &rows[i]
		row.Local = w.workspaceMembers[workspace][row.PartyKey] != nil
		sw := w.switches[workspace][PartyItemKey(row.PartyKey)]
		leaves := !row.Local && !row.Owner && (sw == nil || !sw.Shown)
		row.LeavingIfPrivate = &leaves
		if row.Party.Kind != "group" || leaves {
			continue
		}
		for id, sources := range w.groupMembers[row.Party.Group] {
			if len(sources) > 0 {
				if retained == nil {
					retained = make(map[string]bool)
				}
				retained[id] = true
			}
		}
	}
	if retained != nil {
		for i := range rows {
			if retained[rows[i].Party.Person] {
				*rows[i].LeavingIfPrivate = false
			}
		}
	}
}

// WhoMayColumn describes one tick column in WhoMay.ticks.
type WhoMayColumn struct {
	Tick string  `json:"tick"`
	For  TickFor `json:"for"`
	Kind string  `json:"kind,omitempty"` // "make" for @make:* / @make:<name>, "" for regular ticks
	Of   string  `json:"of,omitempty"`   // "" for @make:*, kind/interface name for @make:<name>
}

// WhoMayCell describes one cell in WhoMay.lines.
type WhoMayCell struct {
	Tick      string `json:"tick"`
	Local     string `json:"local"` // "none", "given", "withheld"
	Effective bool   `json:"effective"`
}

// WhoMayLine describes one party line in WhoMay.lines.
type WhoMayLine struct {
	PartyKey string       `json:"partyKey"`
	Party    Party        `json:"party"`
	Name     string       `json:"name"`
	Cells    []WhoMayCell `json:"cells"`
}

// WhoMay computes the WhoMay ticks and lines for thingID in workspace.
func (w *World) WhoMay(caller Caller, workspace, thingID string) ([]WhoMayColumn, []WhoMayLine, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	answers := w.answersLocked(workspace, caller)
	ownAns := answers[workspace]
	canManage := ownAns != nil && slices.Contains(ownAns.Ticks, TickManageTicks)
	if answers[thingID] == nil && !canManage {
		return nil, nil, Denied("things: not allowed to inspect WhoMay", Message(MsgNotGiven))
	}

	own := thingID == workspace
	var kind string
	var th *ThingHere
	acc := w.accessOfLocked(workspace)
	if own {
		if acc.Own == nil {
			return nil, nil, Denied("things: workspace unavailable", Message(MsgNotGiven))
		}
		kind = WorkspaceKindName
		th = &acc.Own.ThingHere
	} else {
		th = acc.Things[thingID]
		if th == nil {
			return nil, nil, Denied("things: thing unavailable", Message(MsgNotGiven))
		}
		kind = th.Kind
	}

	var cols []WhoMayColumn
	for _, t := range w.lookup.TicksOf(kind) {
		aud, _ := w.lookup.TickFor(kind, t)
		cols = append(cols, WhoMayColumn{Tick: t, For: aud})
	}
	if own {
		// Include @make:* and per-interface / per-kind make columns (upstream apps/p4/plugins/things/who-may.ts, share-and-ticks.tsx:303-393).
		cols = append(cols, WhoMayColumn{Tick: MakeAny, For: TickForAll, Kind: "make", Of: ""})
		seenMake := map[string]bool{MakeAny: true}
		var ifaceNames []string
		for name := range w.interfaceOwner {
			ifaceNames = append(ifaceNames, name)
		}
		slices.Sort(ifaceNames)
		for _, name := range ifaceNames {
			mt := MakeTick(name)
			if !seenMake[mt] {
				seenMake[mt] = true
				cols = append(cols, WhoMayColumn{Tick: mt, For: TickForAll, Kind: "make", Of: name})
			}
		}
		var kindNames []string
		for name := range w.kinds {
			kindNames = append(kindNames, name)
		}
		for name := range w.workspaceKinds {
			if name != WorkspaceKindPi {
				kindNames = append(kindNames, name)
			}
		}
		slices.Sort(kindNames)
		for _, name := range kindNames {
			mt := MakeTick(name)
			if !seenMake[mt] {
				seenMake[mt] = true
				cols = append(cols, WhoMayColumn{Tick: mt, For: TickForAll, Kind: "make", Of: name})
			}
		}
	}

	// Build lines for Everyone, Agents, and present parties.
	parties := []Party{EveryoneParty(), AgentsParty()}
	for pk := range acc.Present {
		parties = append(parties, PartyOf(pk))
	}

	lines := make([]WhoMayLine, 0, len(parties))
	for _, p := range parties {
		pk := PartyKey(p)
		name := pk
		switch p.Kind {
		case "everyone":
			name = "Everyone"
		case "agents":
			name = "Agents"
		case "person":
			if pr := w.persons[p.Person]; pr != nil {
				name = pr.Name
			}
		case "group":
			if gr := w.groups[p.Group]; gr != nil {
				name = gr.Name
			}
		case "agent":
			if ws := w.workspaces[p.Session]; ws != nil {
				name = ws.Name
			}
		}
		eff := EffectiveTicks(kind, th.Ticks[pk], w.lookup)
		cells := make([]WhoMayCell, len(cols))
		for i, col := range cols {
			local := "none"
			for _, tr := range w.ticks[workspace] {
				if tr.Thing == thingID && tr.PartyKey == pk && tr.Tick == col.Tick && tr.SourceKey == SourceKey(ManualSource()) {
					if tr.Gives {
						local = "given"
					} else {
						local = "withheld"
					}
					break
				}
			}
			effVal := eff[col.Tick]
			if col.Kind == "make" {
				if m := th.Ticks[pk]; m != nil {
					if v, ok := m[col.Tick]; ok {
						effVal = v
					} else if col.Of != "" && m[MakeAny] {
						effVal = true
					}
				}
			}
			cells[i] = WhoMayCell{
				Tick:      col.Tick,
				Local:     local,
				Effective: effVal,
			}
		}
		lines = append(lines, WhoMayLine{PartyKey: pk, Party: p, Name: name, Cells: cells})
	}
	return cols, lines, nil
}

// MeInfo is the state returned by Me.me (apps/p4/plugins/things/me.ts:21).
type MeInfo struct {
	Kind    string `json:"kind"` // "person" or "agent"
	Person  string `json:"person,omitempty"`
	Name    string `json:"name,omitempty"`
	Owner   bool   `json:"owner,omitempty"`
	Session string `json:"session,omitempty"`
}

// Me returns Me.me for caller (persons and agents only; server forbidden).
func (w *World) Me(caller Caller) (*MeInfo, error) {
	w.mu.RLock()
	defer w.mu.RUnlock()
	switch caller.Kind {
	case "person":
		p := w.persons[caller.Person]
		if p == nil {
			return nil, Denied("things: unknown person", Message(MsgNotGiven))
		}
		return &MeInfo{Kind: "person", Person: p.Person, Name: p.Name, Owner: p.Owner}, nil
	case "agent":
		return &MeInfo{Kind: "agent", Session: caller.Session}, nil
	default:
		return nil, Denied("things: server has no Me", Message(MsgNotGiven))
	}
}

// PersonInfo is the state returned by Person.info.
type PersonInfo struct {
	Person string `json:"person"`
	Name   string `json:"name"`
	Owner  bool   `json:"owner"`
}

// PersonDetails returns Person.info (auth: self or live owner while person exists).
func (w *World) PersonDetails(caller Caller, personID string) (*PersonInfo, error) {
	w.mu.RLock()
	defer w.mu.RUnlock()
	target := w.persons[personID]
	if target == nil {
		return nil, Denied("things: not available", Message(MsgNotGiven))
	}
	if caller.Kind != "person" {
		return nil, Denied("things: not available", Message(MsgNotGiven))
	}
	self := w.persons[caller.Person]
	if self == nil || (caller.Person != personID && !self.Owner) {
		return nil, Denied("things: not available", Message(MsgNotGiven))
	}
	return &PersonInfo{Person: target.Person, Name: target.Name, Owner: target.Owner}, nil
}

// GroupMemberInfo is one member row of Group.members (apps/p4/plugins/things/group.ts:36).
type GroupMemberInfo struct {
	Person    string `json:"person"`
	Name      string `json:"name"`
	Source    Source `json:"source"`
	Removable bool   `json:"removable"`
}

// GroupInfo is the state returned by Group.info + Group.members (apps/p4/plugins/things/group.ts:28-44).
type GroupInfo struct {
	Group     string            `json:"group"`
	Name      string            `json:"name"`
	ManagedBy ManagedBy         `json:"managedBy"`
	Outside   bool              `json:"outside"`
	Access    string            `json:"access"` // "change" or "see"
	Members   []GroupMemberInfo `json:"members"`
}

// GroupMemberIDs returns the distinct person IDs currently in groupID.
func (w *World) GroupMemberIDs(groupID string) []string {
	w.mu.RLock()
	defer w.mu.RUnlock()
	byPerson := w.groupMembers[groupID]
	out := make([]string, 0, len(byPerson))
	for pid := range byPerson {
		out = append(out, pid)
	}
	return out
}

// GroupDetails returns Group.info and Group.members for caller (auth: GroupAccess != "none").
// Upstream: apps/p4/plugins/things/group.ts:28-44, group-object.ts:26-80, access-rules.ts:340-374:
// "a person who is an owner, a member, or one it is present for where they meet and who sees
// people there `see` (a guest sees no group's members), else `none`."
// A non-owner caller who does not manage the group and does not hold seesPeople in any workspace
// where the group is present (i.e. a guest, whether in the Guests group or any ordinary group)
// cannot list other members and sees only owners and themselves.
func (w *World) GroupDetails(caller Caller, groupID string) (*GroupInfo, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	g := w.groups[groupID]
	if g == nil {
		return nil, Denied("things: not available", Message(MsgNotGiven))
	}
	access := w.groupAccessLocked(groupID, caller)
	if access == "none" {
		return nil, Denied("things: not available", Message(MsgNotGiven))
	}
	canSeeAllMembers := true
	if caller.Kind == "person" && access != "change" {
		entries := w.personEntriesLocked(caller.Person)
		if !entries.Owner {
			canSeeAllMembers = false
			gKey := PartyKey(GroupParty(groupID))
			pKey := PartyKey(PersonParty(caller.Person))
			for wsID := range w.workspaces {
				acc := w.accessOfLocked(wsID)
				if acc.Present[gKey] && SeesPeople(PersonCounts(acc, pKey, entries)) {
					canSeeAllMembers = true
					break
				}
			}
		}
	}
	members := make([]GroupMemberInfo, 0)
	for pid, bySrc := range w.groupMembers[groupID] {
		pr := w.persons[pid]
		if !canSeeAllMembers && (pr == nil || !pr.Owner) && (caller.Kind != "person" || caller.Person != pid) {
			continue
		}
		name := pid
		if pr != nil && pr.Name != "" {
			name = pr.Name
		}
		for _, row := range bySrc {
			removable := access == "change" && row.Source.Kind != "provider" && row.Source.Kind != "thing"
			members = append(members, GroupMemberInfo{
				Person:    pid,
				Name:      name,
				Source:    row.Source,
				Removable: removable,
			})
		}
	}
	slices.SortFunc(members, func(a, b GroupMemberInfo) int {
		if c := CompareNames(a.Name, a.Person, b.Name, b.Person); c != 0 {
			return c
		}
		return strings.Compare(SourceKey(a.Source), SourceKey(b.Source))
	})
	return &GroupInfo{
		Group:     g.Group,
		Name:      g.Name,
		ManagedBy: g.ManagedBy,
		Outside:   g.Outside,
		Access:    access,
		Members:   members,
	}, nil
}

// InviteSummary is one outstanding invite row (never exposes hash or secret).
type InviteSummary struct {
	Invite    string `json:"invite"`
	Workspace string `json:"workspace"`
	Role      string `json:"role"`
	Note      string `json:"note"`
	ExpiresAt int64  `json:"expiresAt"`
	Several   bool   `json:"several"`
	Group     string `json:"group,omitempty"`
}

// ListInvites lists non-expired outstanding invites for workspace (gated on managePeople).
func (w *World) ListInvites(caller Caller, workspace string) ([]InviteSummary, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if caller.Kind != "server" && !w.hasWorkspaceTickLocked(workspace, caller, TickManagePeople) {
		return nil, Denied("things: needs managePeople tick", Message(MsgNotGiven))
	}
	if w.workspaces[workspace] == nil {
		return nil, InvalidArgs("things: no such workspace", Message(MsgNotHere))
	}
	now := w.now()
	rows, err := w.db.All(
		`SELECT "invite","workspace","role","note","expiresAt","several","group" FROM "p4.things.invites" WHERE "workspace" = ? AND "expiresAt" > ? ORDER BY "expiresAt" ASC`,
		workspace, now,
	)
	if err != nil {
		return nil, err
	}
	out := make([]InviteSummary, 0, len(rows))
	for _, r := range rows {
		out = append(out, InviteSummary{
			Invite:    asString(r["invite"]),
			Workspace: asString(r["workspace"]),
			Role:      asString(r["role"]),
			Note:      asString(r["note"]),
			ExpiresAt: asInt64(r["expiresAt"]),
			Several:   asInt64(r["several"]) != 0,
			Group:     asString(r["group"]),
		})
	}
	return out, nil
}

// RevokeInvite deletes an outstanding invite by ID (gated on managePeople in the invite's workspace).
func (w *World) RevokeInvite(caller Caller, inviteID string) (bool, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	row, err := w.db.Get(`SELECT "workspace" FROM "p4.things.invites" WHERE "invite" = ?`, inviteID)
	if err != nil {
		return false, err
	}
	if row == nil {
		return false, nil
	}
	ws := asString(row["workspace"])
	if caller.Kind != "server" && !w.hasWorkspaceTickLocked(ws, caller, TickManagePeople) {
		return false, Denied("things: needs managePeople tick", Message(MsgNotGiven))
	}
	if err := w.db.Run(`DELETE FROM "p4.things.invites" WHERE "invite" = ?`, inviteID); err != nil {
		return false, err
	}
	return true, nil
}

// PersonHasAnyPresence reports whether personID is still present in at least one live workspace.
func (w *World) PersonHasAnyPresence(personID string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if p := w.persons[personID]; p == nil {
		return false
	} else if p.Owner {
		return true
	}
	caller := PersonCaller(personID)
	for wsID := range w.workspaces {
		if w.isPresentLocked(wsID, caller) {
			return true
		}
	}
	return false
}

// SelectionList returns rows matching a registered SelectionSpec under workspace.
func (w *World) SelectionList(caller Caller, workspace, selectionName string) ([]ThingListRow, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	spec := w.selections[selectionName]
	if spec == nil {
		return nil, Denied("things: unknown selection", Message(MsgSelectionUnknown))
	}
	if caller.Kind != "server" {
		if !w.isPresentLocked(workspace, caller) {
			return nil, Denied("things: not present", Message(MsgNotGiven))
		}
		if spec.OwnersOnly {
			if caller.Kind != "person" || w.persons[caller.Person] == nil || !w.persons[caller.Person].Owner {
				return nil, Denied("things: owners only", Message(MsgSelectionOwners))
			}
		}
	}
	ws := w.workspaces[workspace]
	if ws == nil {
		return nil, Denied("things: workspace unavailable", Message(MsgNotGiven))
	}
	// Collect candidate workspaces according to spec.Depth ("here", "below", "everything").
	var targetWS []string
	switch spec.Depth {
	case "here", "":
		targetWS = []string{workspace}
	case "below", "everything":
		for id, row := range w.workspaces {
			if !strings.HasPrefix(row.PathText, ws.PathText) {
				continue
			}
			if spec.Depth == "below" && id != workspace {
				if wk := w.workspaceKinds[row.Kind]; wk != nil && wk.Leaf {
					continue
				}
			}
			targetWS = append(targetWS, id)
		}
	}

	seen := make(map[string]bool)
	var rows []ThingListRow
	for _, wsID := range targetWS {
		answers := w.answersLocked(wsID, caller)
		for thingID, ans := range answers {
			if thingID == wsID || seen[thingID] {
				continue
			}
			th := w.things[thingID]
			if th == nil {
				continue
			}
			if len(spec.ThingKinds) > 0 && !slices.Contains(spec.ThingKinds, th.Kind) {
				continue
			}
			if spec.Interface != "" && ans.Implements != spec.Interface {
				continue
			}
			seen[thingID] = true
			rows = append(rows, ThingListRow{
				Thing:      th.Thing,
				Kind:       th.Kind,
				Implements: ans.Implements,
				Name:       th.Name,
				View:       th.View,
				Here:       ans.Depth == 0,
				Depth:      ans.Depth,
				Ticks:      ans.Ticks,
				TouchedAt:  th.TouchedAt,
				Attention:  th.Attention,
				Summary:    th.Summary,
			})
		}
	}
	slices.SortFunc(rows, func(a, b ThingListRow) int {
		return CompareNames(a.Name, a.Thing, b.Name, b.Thing)
	})
	return rows, nil
}

// SecretRecordWrites implements fenced two-phase Thing-owned secret routing records
// (apps/p4/plugins/things/secret-records.ts:52-183).
func (w *World) ClaimSecretWriter(writer string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.db.Transaction(func(tx sqlite.SqliteExecutor) error {
		return tx.Run(`INSERT OR REPLACE INTO "p4.things.secret-writer" ("row","writer") VALUES ('writer', ?)`, writer)
	})
}

func (w *World) ReserveSecret(writer, tokenHash, thingID, vault, reference, revision string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.things[thingID] == nil {
		return InvalidArgs("things: secret owner thing does not exist")
	}
	return w.db.Transaction(func(tx sqlite.SqliteExecutor) error {
		row, err := tx.Get(`SELECT "writer" FROM "p4.things.secret-writer" WHERE "row" = 'writer'`)
		if err != nil {
			return err
		}
		if row == nil || row["writer"].(string) != writer {
			return InvalidArgs("things: stale secret writer fenced")
		}
		existing, err := tx.Get(`SELECT 1 FROM "p4.things.secrets" WHERE "tokenHash" = ?`, tokenHash)
		if err != nil {
			return err
		}
		if existing != nil {
			return InvalidArgs("things: secret tokenHash collision")
		}
		return tx.Run(
			`INSERT INTO "p4.things.pending-secrets" ("writer","tokenHash","thing","vault","reference","revision") VALUES (?,?,?,?,?,?)`,
			writer, tokenHash, thingID, vault, reference, revision,
		)
	})
}

func (w *World) CommitSecret(writer, tokenHash string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.db.Transaction(func(tx sqlite.SqliteExecutor) error {
		wRow, err := tx.Get(`SELECT "writer" FROM "p4.things.secret-writer" WHERE "row" = 'writer'`)
		if err != nil {
			return err
		}
		if wRow == nil || wRow["writer"].(string) != writer {
			return InvalidArgs("things: stale secret writer fenced")
		}
		pRow, err := tx.Get(`SELECT "thing","vault","reference" FROM "p4.things.pending-secrets" WHERE "tokenHash" = ? AND "writer" = ?`, tokenHash, writer)
		if err != nil {
			return err
		}
		if pRow == nil {
			return InvalidArgs("things: no pending secret for tokenHash")
		}
		if err := tx.Run(
			`INSERT INTO "p4.things.secrets" ("tokenHash","thing","vault","reference") VALUES (?,?,?,?)`,
			tokenHash, pRow["thing"].(string), pRow["vault"].(string), pRow["reference"].(string),
		); err != nil {
			return err
		}
		return tx.Run(`DELETE FROM "p4.things.pending-secrets" WHERE "tokenHash" = ?`, tokenHash)
	})
}
