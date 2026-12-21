package things

import (
	"slices"
	"sort"
	"strings"

	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/sqlite"
)

// Remaining read lists, reports, and catalog views ported from upstream:
// - LinkableList (list-rows.ts:159)
// - DescendantsList (world.ts:450, list-objects.ts:252)
// - PickerList & offers (picker.ts:39-156)
// - AgentsPicker (picker.ts:163-270)
// - ArchivedList (archived-lists.ts:35-113)
// - Locate (locate.ts:69, located.ts:42-83)
// - MoveReport (move-report.ts:31-101, moves.ts)
// - PersonGroups (person.ts:36)
// - ThingKindsView (kinds-view.ts:47-153)
// - Paging helpers for WhoMay, ArchivedList, SelectionList (50-row page window)

const DefaultPageSize = 50

// DescendantRow is one row of DescendantsList.list (apps/p4/plugins/things/lists.ts:121).
type DescendantRow struct {
	Workspace string   `json:"workspace"`
	Kind      string   `json:"kind"`
	Name      string   `json:"name"`
	Path      []string `json:"path"`
}

// PickerRow is one row of PickerList.list and AgentsPicker.agents (apps/p4/plugins/things/lists.ts).
type PickerRow struct {
	PartyKey string `json:"partyKey"`
	Party    Party  `json:"party"`
	Name     string `json:"name"`
	Unnamed  bool   `json:"unnamed"`
	Rank     int64  `json:"rank"`
}

// PickCursor is the pagination cursor for AgentsPicker.agents (apps/p4/plugins/things/picker.ts:69).
type PickCursor struct {
	Workspace string `json:"workspace"`
	Sort      string `json:"sort"`
	TouchedAt int64  `json:"touchedAt"`
}

// AgentsPage is the result of AgentsPicker.agents (apps/p4/plugins/things/lists.ts:276).
type AgentsPage struct {
	Rows []PickerRow `json:"rows"`
	Next *PickCursor `json:"next"`
}

// ArchivedRow is one row of ArchivedList.list (apps/p4/plugins/things/archived-lists.ts:59).
type ArchivedRow struct {
	Workspace string `json:"workspace"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Sort      string `json:"sort"`
}

// PathRow is one workspace on a Locate path (apps/p4/plugins/things/locate.ts:36).
type PathRow struct {
	Workspace string `json:"workspace"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Present   bool   `json:"present"`
}

// LocateGroupInfo is the group metadata returned by Locate when placement == "group" (ERNDL-1723).
type LocateGroupInfo struct {
	Group     string    `json:"group"`
	Name      string    `json:"name"`
	ManagedBy ManagedBy `json:"managedBy"`
}

// LocateAnswer is the state returned by Locate.located (apps/p4/plugins/things/locate.ts:49).
type LocateAnswer struct {
	Kind      string           `json:"kind"` // "denied" | "ready"
	Placement string           `json:"placement,omitempty"`
	Path      []PathRow        `json:"path,omitempty"`
	ThingRow  *ManagedRow      `json:"thingRow,omitempty"`
	PartyRow  *PartyRow        `json:"partyRow,omitempty"`
	GroupRow  *LocateGroupInfo `json:"groupRow,omitempty"`
	PathRow   *PathRow         `json:"pathRow,omitempty"`
	Through   *string          `json:"through,omitempty"`
}

// PersonGroup is one row of Person.groups (apps/p4/plugins/things/person.ts:36).
type PersonGroup struct {
	Group     string    `json:"group"`
	Name      string    `json:"name"`
	ManagedBy ManagedBy `json:"managedBy"`
	Source    Source    `json:"source"`
}

// LostThing describes one thing lost from above during a workspace move (move-report.ts:85).
type LostThing struct {
	Thing string `json:"thing"`
	Kind  string `json:"kind"`
	Name  string `json:"name"`
}

// LostParty describes one party losing access during a workspace move (move-report.ts:96).
type LostParty struct {
	PartyKey string `json:"partyKey"`
	Party    Party  `json:"party"`
	Name     string `json:"name"`
	Guests   bool   `json:"guests,omitempty"`
}

// ThingReference describes a plugin-reported stored reference to a thing (thing-references.ts).
type ThingReference struct {
	Plugin string `json:"plugin"`
	Thing  string `json:"thing"`
	Label  string `json:"label"`
}

// ReferenceReporter reports stored references to lost things under a workspace subtree.
type ReferenceReporter func(workspace string, lostThings []string) []ThingReference

// MoveReport is the read-only preview returned by Workspace.moveReport (moves.ts / move-report.ts).
type MoveReport struct {
	Things          []LostThing      `json:"things"`
	UnseenThings    int              `json:"unseenThings"`
	Parties         []LostParty      `json:"parties"`
	UnseenParties   int              `json:"unseenParties"`
	GroupUses       MovedUses        `json:"groupUses"`
	References      []ThingReference `json:"references,omitempty"`
	ArchivedLeftOut bool             `json:"archivedLeftOut"`
}

// KindTickView is one tick entry inside KindView (kinds-view.ts:53).
type KindTickView struct {
	Name  string                `json:"name"`
	Label contracts.MessageData `json:"label"`
	For   TickFor               `json:"for"`
	Gives []string              `json:"gives"`
}

// BindingView is one served binding identity inside KindView (kinds-view.ts:44).
type BindingView struct {
	Version     int                `json:"version"`
	Fingerprint string             `json:"fingerprint"`
	Implements  *InterfaceIdentity `json:"implements,omitempty"`
}

// KindView is plain data describing a registered thing kind (kinds-view.ts:47).
type KindView struct {
	Name         string         `json:"name"`
	Plugin       string         `json:"plugin"`
	Version      int            `json:"version"`
	Ticks        []KindTickView `json:"ticks"`
	DefaultTicks DefaultTicks   `json:"defaultTicks"`
	Makers       Makers         `json:"makers"`
	Workspaces   Workspaces     `json:"workspaces"`
	Stacking     Stacking       `json:"stacking"`
	Implements   string         `json:"implements"`
	Served       []BindingView  `json:"served"`
}

// WorkspaceKindView is plain data describing a registered workspace kind (kinds-view.ts:71).
type WorkspaceKindView struct {
	Name         string       `json:"name"`
	Plugin       string       `json:"plugin"`
	Leaf         bool         `json:"leaf"`
	Agent        bool         `json:"agent"`
	Makers       Makers       `json:"makers"`
	MadeIn       []string     `json:"madeIn,omitempty"`
	DefaultTicks DefaultTicks `json:"defaultTicks"`
	ShowsPeople  bool         `json:"showsPeople"`
	ShowsThings  bool         `json:"showsThings"`
}

// InterfaceOwnerView is plain data describing an installed interface owner (kinds-view.ts:101).
type InterfaceOwnerView struct {
	Plugin   string              `json:"plugin"`
	Versions []InterfaceIdentity `json:"versions"`
}

// KindsViewSnapshot is the full state of ThingKindsView (kinds-view.ts:90).
type KindsViewSnapshot struct {
	Kinds          map[string]KindView           `json:"kinds"`
	WorkspaceKinds map[string]WorkspaceKindView  `json:"workspaceKinds"`
	Interfaces     map[string]InterfaceOwnerView `json:"interfaces"`
}

// RegisterReferenceReporter registers a plugin ThingReferencesRegistry reporter.
func (w *World) RegisterReferenceReporter(fn ReferenceReporter) {
	if fn == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.refReporters = append(w.refReporters, fn)
}

// KindsView returns ThingKindsView state (open to any connected caller; kinds-view.ts:90).
func (w *World) KindsView() KindsViewSnapshot {
	w.mu.RLock()
	defer w.mu.RUnlock()

	kinds := make(map[string]KindView, len(w.kinds))
	for name, info := range w.kinds {
		ticks := make([]KindTickView, 0, len(info.Ticks))
		for _, tDecl := range info.Ticks {
			aud := info.For[tDecl.Name]
			if aud == "" {
				aud = TickForAll
			}
			var lbl contracts.MessageData
			if tDecl.Label != nil {
				lbl = *tDecl.Label
			}
			gives := append([]string(nil), tDecl.Gives...)
			if gives == nil {
				gives = []string{}
			}
			ticks = append(ticks, KindTickView{
				Name:  tDecl.Name,
				Label: lbl,
				For:   aud,
				Gives: gives,
			})
		}
		slices.SortFunc(ticks, func(a, b KindTickView) int {
			return strings.Compare(a.Name, b.Name)
		})
		implName := ""
		var implID *InterfaceIdentity
		if info.Interface != nil {
			implName = ImplementedName(info.Interface, w.interfaceOwner)
			idCopy := info.Interface.Identity
			implID = &idCopy
		}
		version := 1
		fingerprint := ""
		if info.Contract != nil {
			version = info.Contract.Version
			fingerprint = info.Contract.Fingerprint
		}
		served := []BindingView{
			{
				Version:     version,
				Fingerprint: fingerprint,
				Implements:  implID,
			},
		}
		kinds[name] = KindView{
			Name:         info.Name,
			Plugin:       PluginOfName(info.Name),
			Version:      version,
			Ticks:        ticks,
			DefaultTicks: info.DefaultTicks,
			Makers:       info.Makers,
			Workspaces:   info.Workspaces,
			Stacking:     info.Stacking,
			Implements:   implName,
			Served:       served,
		}
	}

	wsKinds := make(map[string]WorkspaceKindView, len(w.workspaceKinds))
	for name, info := range w.workspaceKinds {
		showsPeople := true
		if info.ShowsPeople != nil {
			showsPeople = *info.ShowsPeople
		}
		showsThings := true
		if info.ShowsThings != nil {
			showsThings = *info.ShowsThings
		}
		wsKinds[name] = WorkspaceKindView{
			Name:         info.Name,
			Plugin:       PluginOfName(info.Name),
			Leaf:         info.Leaf,
			Agent:        info.Agent,
			Makers:       info.Makers,
			MadeIn:       append([]string(nil), info.MadeIn...),
			DefaultTicks: info.DefaultTicks,
			ShowsPeople:  showsPeople,
			ShowsThings:  showsThings,
		}
	}

	ifaces := make(map[string]InterfaceOwnerView, len(w.interfaceOwner))
	for name, hist := range w.interfaceOwner {
		versions := make([]InterfaceIdentity, 0, len(hist))
		for _, id := range hist {
			versions = append(versions, id)
		}
		slices.SortFunc(versions, func(a, b InterfaceIdentity) int {
			if a.Version != b.Version {
				return a.Version - b.Version
			}
			return strings.Compare(a.Fingerprint, b.Fingerprint)
		})
		ifaces[name] = InterfaceOwnerView{
			Plugin:   PluginOfName(name),
			Versions: versions,
		}
	}

	return KindsViewSnapshot{
		Kinds:          kinds,
		WorkspaceKinds: wsKinds,
		Interfaces:     ifaces,
	}
}

// LinkableList returns LinkableList.list for caller in workspace (apps/p4/plugins/things/list-rows.ts:159).
// Caller must be present in workspace; returns empty if caller lacks Link here.
// Includes ancestor things available here (not hidden on the way), not linked here, not fixed,
// where caller has Link and access at the ancestor workspace where the thing is linked.
func (w *World) LinkableList(caller Caller, workspace, kindFilter string) ([]ThingListRow, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.isPresentLocked(workspace, caller) {
		return nil, Denied("things: not present", Message(MsgNotGiven))
	}
	hereAnswers := w.answersLocked(workspace, caller)
	ownAns := hereAnswers[workspace]
	if ownAns == nil || !slices.Contains(ownAns.Ticks, TickLink) {
		return []ThingListRow{}, nil
	}
	acc := w.accessOfLocked(workspace)
	linkAt := make(map[string]bool)
	rows := make([]ThingListRow, 0)
	for thingID, th := range acc.Things {
		if th.At == workspace {
			continue
		}
		if kindFilter != NoKind && th.Kind != kindFilter && w.lookup.InterfaceOf(th.Kind) != kindFilter {
			continue
		}
		hasLink, checked := linkAt[th.At]
		if !checked {
			hasLink = w.hasWorkspaceTickLocked(th.At, caller, TickLink)
			linkAt[th.At] = hasLink
		}
		if !hasLink {
			continue
		}
		atAnswers := w.answersLocked(th.At, caller)
		atAns := atAnswers[thingID]
		if atAns == nil {
			continue
		}
		row := w.things[thingID]
		if row == nil || row.Fixed {
			continue
		}
		if info := w.kinds[row.Kind]; info != nil && info.Workspaces == WorkspacesOne {
			continue
		}
		rows = append(rows, ThingListRow{
			Thing:      row.Thing,
			Kind:       row.Kind,
			Implements: atAns.Implements,
			Name:       row.Name,
			View:       row.View,
			Here:       false,
			Hidden:     false,
			Depth:      w.depthOfLocked(workspace, th.At),
			Ticks:      atAns.Ticks,
			TouchedAt:  row.TouchedAt,
			Attention:  row.Attention,
			Summary:    w.readSummaryLocked(row.Kind, row.Summary, int(row.SummaryVersion)),
		})
	}
	slices.SortFunc(rows, func(a, b ThingListRow) int {
		return CompareNames(a.Name, a.Thing, b.Name, b.Thing)
	})
	return rows, nil
}

// DescendantsList returns DescendantsList.list for a person present in workspace
// (apps/p4/plugins/things/lists.ts:237, list-objects.ts:252).
// Kinds is a comma-joined list of workspace kind names. Excludes workspaces inside leaf workspaces.
func (w *World) DescendantsList(caller Caller, workspace, kindsCSV string) ([]DescendantRow, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if caller.Kind != "person" {
		return nil, Denied("things: descendants list is for persons only", Message(MsgNotGiven))
	}
	if !w.isPresentLocked(workspace, caller) {
		return nil, Denied("things: not present", Message(MsgNotGiven))
	}
	root := w.workspaces[workspace]
	if root == nil {
		return nil, Denied("things: workspace unavailable", Message(MsgNotGiven))
	}
	wanted := make(map[string]bool)
	for _, k := range strings.Split(kindsCSV, ",") {
		k = strings.TrimSpace(k)
		if k != "" {
			wanted[k] = true
		}
	}
	if len(wanted) == 0 {
		return []DescendantRow{}, nil
	}

	rows := make([]DescendantRow, 0)
	for id, ws := range w.workspaces {
		if id == workspace || !strings.HasPrefix(ws.PathText, root.PathText) {
			continue
		}
		if !wanted[ws.Kind] {
			continue
		}
		// Exclude workspaces inside a leaf ancestor (a leaf itself may be listed if wanted).
		if w.insideLeafBelowLocked(ws, workspace) {
			continue
		}
		if !w.isPresentLocked(id, caller) {
			continue
		}
		rows = append(rows, DescendantRow{
			Workspace: ws.Workspace,
			Kind:      ws.Kind,
			Name:      ws.Name,
			Path:      splitPathText(ws.PathText),
		})
	}
	slices.SortFunc(rows, func(a, b DescendantRow) int {
		return strings.Compare(a.Workspace, b.Workspace)
	})
	return rows, nil
}

func (w *World) insideLeafBelowLocked(ws *WorkspaceRow, stopAt string) bool {
	for cur := ws.Parent; cur != NoParent && cur != stopAt; {
		parent := w.workspaces[cur]
		if parent == nil {
			break
		}
		if wk := w.workspaceKinds[parent.Kind]; wk != nil && wk.Leaf {
			return true
		}
		cur = parent.Parent
	}
	return false
}

func splitPathText(pathText string) []string {
	trimmed := strings.Trim(pathText, "/")
	if trimmed == "" {
		return []string{}
	}
	return strings.Split(trimmed, "/")
}

// PersonGroups returns Person.groups for caller (auth: self or live owner while person exists; person.ts:36).
func (w *World) PersonGroups(caller Caller, personID string) ([]PersonGroup, error) {
	w.mu.RLock()
	defer w.mu.RUnlock()
	if w.persons[personID] == nil {
		return nil, Denied("things: not available", Message(MsgNotGiven))
	}
	if caller.Kind != "server" {
		if caller.Kind != "person" {
			return nil, Denied("things: not available", Message(MsgNotGiven))
		}
		self := w.persons[caller.Person]
		if self == nil || (caller.Person != personID && !self.Owner) {
			return nil, Denied("things: not available", Message(MsgNotGiven))
		}
	}
	out := make([]PersonGroup, 0)
	for gid, byPerson := range w.groupMembers {
		sources := byPerson[personID]
		if len(sources) == 0 {
			continue
		}
		g := w.groups[gid]
		if g == nil {
			continue
		}
		for _, row := range sources {
			out = append(out, PersonGroup{
				Group:     g.Group,
				Name:      g.Name,
				ManagedBy: g.ManagedBy,
				Source:    row.Source,
			})
		}
	}
	slices.SortFunc(out, func(a, b PersonGroup) int {
		if c := CompareNames(a.Name, a.Group, b.Name, b.Group); c != 0 {
			return c
		}
		return strings.Compare(SourceKey(a.Source), SourceKey(b.Source))
	})
	return out, nil
}

// offersLocked reports whether the picker offers party to caller in workspace (optional workspace == "" for group page)
// (apps/p4/plugins/things/picker.ts:39, access-rules.ts:245).
func (w *World) offersLocked(caller Caller, workspace string, party Party) bool {
	if caller.Kind == "server" {
		switch party.Kind {
		case "person":
			return w.persons[party.Person] != nil
		case "group":
			return w.groups[party.Group] != nil
		case "agent":
			return w.workspaces[party.Session] != nil
		default:
			return false
		}
	}
	if caller.Kind == "person" {
		if p := w.persons[caller.Person]; p != nil && p.Owner {
			switch party.Kind {
			case "person":
				return w.persons[party.Person] != nil
			case "group":
				return w.groups[party.Group] != nil
			}
		}
	}
	pk := PartyKey(party)
	if !IsNamedParty(pk) {
		return false
	}
	if workspace != "" && party.Kind == "group" {
		if g := w.groups[party.Group]; g != nil && g.ManagedBy.Kind == "workspace" && g.ManagedBy.Workspace == workspace {
			return true
		}
	}
	for wsID := range w.workspaces {
		if !w.callerSeesPeopleLocked(wsID, caller) {
			continue
		}
		acc := w.accessOfLocked(wsID)
		if acc.Present[pk] && !acc.Hidden[pk] {
			return true
		}
	}
	return false
}

// Offers reports whether the picker offers party to caller in workspace (optional workspace == "" for group page).
func (w *World) Offers(caller Caller, workspace string, party Party) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.offersLocked(caller, workspace, party)
}

func (w *World) callerSeesPeopleLocked(workspace string, caller Caller) bool {
	acc := w.accessOfLocked(workspace)
	if acc.Gone {
		return false
	}
	switch caller.Kind {
	case "server":
		return true
	case "person":
		entries := w.personEntriesLocked(caller.Person)
		if entries.Owner {
			return true
		}
		counted := PersonCounts(acc, PartyKey(PersonParty(caller.Person)), entries)
		return len(counted.Parties) > 0 && SeesPeople(counted)
	case "agent":
		counted := AgentCounts(acc, PartyKey(AgentParty(caller.Session)))
		return len(counted.Parties) > 0
	default:
		return false
	}
}

func (w *World) admitManagerLocked(caller Caller, workspace string) error {
	if caller.Kind == "server" {
		if w.workspaces[workspace] == nil {
			return Denied("things: workspace unavailable", Message(MsgNotGiven))
		}
		return nil
	}
	ans := w.answersLocked(workspace, caller)[workspace]
	if ans == nil {
		return Denied("things: not present", Message(MsgNotGiven))
	}
	if !slices.Contains(ans.Ticks, TickManagePeople) && !slices.Contains(ans.Ticks, TickManageTicks) {
		return Denied("things: manager permission required", Message(MsgNotGiven))
	}
	return nil
}

// PickerList returns PickerList.list for purpose="people"|"inviteGroup"
// (apps/p4/plugins/things/picker.ts:78-130).
func (w *World) PickerList(caller Caller, workspace, purpose string) ([]PickerRow, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.admitManagerLocked(caller, workspace); err != nil {
		return nil, err
	}
	switch purpose {
	case "inviteGroup":
		rows := w.inviteGroupRowsLocked(caller, workspace)
		slices.SortFunc(rows, comparePickerRows)
		return rows, nil
	case "people":
		rows := make([]PickerRow, 0)
		for _, p := range w.persons {
			party := PersonParty(p.Person)
			if w.offersLocked(caller, workspace, party) {
				rows = append(rows, PickerRow{
					PartyKey: PartyKey(party),
					Party:    party,
					Name:     p.Name,
					Unnamed:  false,
					Rank:     0,
				})
			}
		}
		for _, g := range w.groups {
			party := GroupParty(g.Group)
			if w.offersLocked(caller, workspace, party) {
				rows = append(rows, PickerRow{
					PartyKey: PartyKey(party),
					Party:    party,
					Name:     g.Name,
					Unnamed:  false,
					Rank:     0,
				})
			}
		}
		slices.SortFunc(rows, comparePickerRows)
		return rows, nil
	default:
		return nil, InvalidArgs("things: invalid picker purpose " + purpose)
	}
}

func (w *World) inviteGroupRowsLocked(caller Caller, workspace string) []PickerRow {
	managers := make(map[string]bool)
	for at := workspace; at != NoParent; {
		ws := w.workspaces[at]
		if ws == nil {
			break
		}
		by := ManagedBy{Kind: "workspace", Workspace: at}
		if w.managesGroupLocked(&GroupRow{ManagedBy: by}, caller) {
			managers[ManagedByKey(by)] = true
		}
		at = ws.Parent
	}
	if caller.Kind == "server" || (caller.Kind == "person" && w.persons[caller.Person] != nil && w.persons[caller.Person].Owner) {
		managers[ManagedByKey(ManagedBy{Kind: "people"})] = true
	}
	rows := make([]PickerRow, 0)
	for _, g := range w.groups {
		if !managers[g.ManagedByKey] {
			continue
		}
		party := GroupParty(g.Group)
		rows = append(rows, PickerRow{
			PartyKey: PartyKey(party),
			Party:    party,
			Name:     g.Name,
			Unnamed:  false,
			Rank:     0,
		})
	}
	return rows
}

func comparePickerRows(a, b PickerRow) int {
	if a.Rank != b.Rank {
		if a.Rank < b.Rank {
			return -1
		}
		return 1
	}
	return CompareNames(a.Name, a.PartyKey, b.Name, b.PartyKey)
}

// AgentsPickerPage implements AgentsPicker.agents(query, after?) -> AgentsPage
// (apps/p4/plugins/things/picker.ts:163-270).
// Walks session-agent workspace lines newest-first (empty query) or by folded name prefix (non-empty query).
// Search matches only agents the caller may name (on-path or present at the session workspace).
func (w *World) AgentsPickerPage(caller Caller, workspace, query string, after *PickCursor, limit int) (*AgentsPage, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.admitManagerLocked(caller, workspace); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = DefaultPageSize
	}

	prefix := FoldName(strings.TrimSpace(query))
	byName := prefix != ""

	var lines []*WorkspaceRow
	for _, ws := range w.workspaces {
		wk := w.workspaceKinds[ws.Kind]
		if wk == nil || !wk.Agent {
			continue
		}
		if byName && !strings.HasPrefix(ws.Sort, prefix) {
			continue
		}
		lines = append(lines, ws)
	}

	compareCursor := func(a, b PickCursor) int {
		if byName {
			if a.Sort != b.Sort {
				return strings.Compare(a.Sort, b.Sort)
			}
			return strings.Compare(a.Workspace, b.Workspace)
		}
		if a.TouchedAt != b.TouchedAt {
			if a.TouchedAt > b.TouchedAt {
				return -1
			}
			return 1
		}
		return strings.Compare(b.Workspace, a.Workspace)
	}

	slices.SortFunc(lines, func(a, b *WorkspaceRow) int {
		ca := PickCursor{Workspace: a.Workspace, Sort: a.Sort, TouchedAt: a.TouchedAt}
		cb := PickCursor{Workspace: b.Workspace, Sort: b.Sort, TouchedAt: b.TouchedAt}
		return compareCursor(ca, cb)
	})

	start := 0
	if after != nil {
		for start < len(lines) {
			cur := PickCursor{Workspace: lines[start].Workspace, Sort: lines[start].Sort, TouchedAt: lines[start].TouchedAt}
			if compareCursor(cur, *after) > 0 {
				break
			}
			start++
		}
	}

	rows := make([]PickerRow, 0, min(limit, len(lines)-start))
	var last *WorkspaceRow
	for i := start; i < len(lines); i++ {
		line := lines[i]
		if len(rows) == limit {
			next := PickCursor{Workspace: last.Workspace}
			if byName {
				next.Sort = last.Sort
			} else {
				next.TouchedAt = last.TouchedAt
			}
			return &AgentsPage{Rows: rows, Next: &next}, nil
		}
		last = line
		party := AgentParty(line.Workspace)
		if !w.offersLocked(caller, workspace, party) {
			continue
		}
		canName := w.onPathLocked(line.Workspace, caller)
		if byName && !canName {
			// Hidden-names rule: search matches only agents the caller may name.
			continue
		}
		label := ""
		unnamed := !canName
		if canName {
			label = line.Name
		}
		rank := int64(0)
		if !byName {
			rank = -line.TouchedAt
		}
		rows = append(rows, PickerRow{
			PartyKey: PartyKey(party),
			Party:    party,
			Name:     label,
			Unnamed:  unnamed,
			Rank:     rank,
		})
	}
	return &AgentsPage{Rows: rows, Next: nil}, nil
}

// ArchivedList returns ArchivedList.list for a person standing (present or inert on-path) in workspace
// (apps/p4/plugins/things/archived-lists.ts:35-113).
// Supports 50-row paging via limit (0 -> DefaultPageSize). Returns (rows, hasMore, err).
func (w *World) ArchivedList(caller Caller, workspace string, limit int) ([]ArchivedRow, bool, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if caller.Kind != "person" {
		return nil, false, Denied("things: archived list is for persons only", Message(MsgNotGiven))
	}
	if w.workspaces[workspace] == nil || !w.onPathLocked(workspace, caller) {
		return nil, false, Denied("things: not standing in workspace", Message(MsgNotGiven))
	}
	if limit <= 0 {
		limit = DefaultPageSize
	}

	type archivedLine struct {
		workspace   string
		kind        string
		name        string
		sort        string
		showsPeople bool
	}
	var lines []archivedLine
	rawRows, err := w.db.All(
		`SELECT "workspace","kind","name","sort","showsPeople" FROM "p4.things.workspaces" WHERE "parent" = ? AND "archivedAt" > 0`,
		workspace,
	)
	if err != nil {
		return nil, false, err
	}
	for _, row := range rawRows {
		lines = append(lines, archivedLine{
			workspace:   asString(row["workspace"]),
			kind:        asString(row["kind"]),
			name:        asString(row["name"]),
			sort:        asString(row["sort"]),
			showsPeople: asBool(row["showsPeople"]),
		})
	}

	entries := w.personEntriesLocked(caller.Person)
	var visible []ArchivedRow
	if entries.Owner {
		for _, l := range lines {
			visible = append(visible, ArchivedRow{Workspace: l.workspace, Kind: l.kind, Name: l.name, Sort: l.sort})
		}
	} else if len(lines) > 0 {
		pKey := PartyKey(PersonParty(caller.Person))
		parties := []string{pKey}
		for _, g := range entries.Groups {
			parties = append(parties, g.PartyKey)
		}
		above := w.accessOfLocked(workspace)
		for _, l := range lines {
			members := make(map[string]bool)
			mRows, mErr := w.db.All(
				`SELECT "partyKey" FROM "p4.things.workspace-members" WHERE "workspace" = ?`,
				l.workspace,
			)
			if mErr != nil {
				return nil, false, mErr
			}
			for _, mr := range mRows {
				members[asString(mr["partyKey"])] = true
			}
			switches := make(map[string]bool)
			sRows, sErr := w.db.All(
				`SELECT "itemKey","shown" FROM "p4.things.switches" WHERE "workspace" = ?`,
				l.workspace,
			)
			if sErr != nil {
				return nil, false, sErr
			}
			for _, sr := range sRows {
				ik := asString(sr["itemKey"])
				if strings.HasPrefix(ik, "party/") {
					switches[strings.TrimPrefix(ik, "party/")] = asBool(sr["shown"])
				}
			}
			if sw, ok := switches[pKey]; ok && !sw && !members[pKey] {
				continue
			}
			if above.Hidden[pKey] && !members[pKey] {
				continue
			}
			counts := false
			for _, pk := range parties {
				if members[pk] {
					counts = true
					break
				}
				if above.Present[pk] {
					shown := l.showsPeople
					if sw, ok := switches[pk]; ok {
						shown = sw
					}
					if shown {
						counts = true
						break
					}
				}
			}
			if counts {
				visible = append(visible, ArchivedRow{Workspace: l.workspace, Kind: l.kind, Name: l.name, Sort: l.sort})
			}
		}
	}

	slices.SortFunc(visible, func(a, b ArchivedRow) int {
		if a.Sort != b.Sort {
			return strings.Compare(a.Sort, b.Sort)
		}
		return strings.Compare(a.Workspace, b.Workspace)
	})
	hasMore := len(visible) > limit
	if hasMore {
		visible = visible[:limit]
	}
	return visible, hasMore, nil
}

// groupAccessNoMeetingLocked checks if caller sees group at its home without meeting
// in another workspace: manager, member, or owner (ERNDL-1723, list-rows.ts:591-604).
func (w *World) groupAccessNoMeetingLocked(g *GroupRow, caller Caller) bool {
	if g == nil {
		return false
	}
	if caller.Kind == "server" {
		return true
	}
	if w.managesGroupLocked(g, caller) {
		return true
	}
	if caller.Kind == "person" {
		if p := w.persons[caller.Person]; p != nil && p.Owner {
			return true
		}
		if len(w.groupMembers[g.Group][caller.Person]) > 0 {
			return true
		}
	}
	return false
}

// groupAtHomeLocked returns g's info when workspace is its home (managing workspace, or Pi for
// people/provider/plugin-managed groups) and caller is its manager, a member, or an owner.
func (w *World) groupAtHomeLocked(workspace, groupID string, caller Caller) (*LocateGroupInfo, bool) {
	g := w.groups[groupID]
	ws := w.workspaces[workspace]
	if g == nil || ws == nil {
		return nil, false
	}
	var home bool
	if g.ManagedBy.Kind == "workspace" {
		home = g.ManagedBy.Workspace == workspace
	} else {
		home = ws.Parent == NoParent
	}
	if !home || !w.groupAccessNoMeetingLocked(g, caller) {
		return nil, false
	}
	return &LocateGroupInfo{
		Group:     g.Group,
		Name:      g.Name,
		ManagedBy: g.ManagedBy,
	}, true
}

// Locate implements Locate.located (apps/p4/plugins/things/locate.ts, located.ts:42-83).
// Non-oracle: returns {Kind: "denied"} for every case no list would show.
func (w *World) Locate(caller Caller, workspace, thingID, personID, groupID, under string) LocateAnswer {
	w.mu.Lock()
	defer w.mu.Unlock()
	denied := LocateAnswer{Kind: "denied"}
	path := w.pathRowsLocked(caller, workspace, under)
	if path == nil {
		return denied
	}
	if !w.isPresentLocked(workspace, caller) {
		// ERNDL-1723: a roleless group at its home opens as itself for its manager, members, or owners
		// even when the caller is not present at that workspace.
		if groupID != "" && thingID == "" && personID == "" {
			if gi, ok := w.groupAtHomeLocked(workspace, groupID, caller); ok {
				return LocateAnswer{
					Kind:      "ready",
					Placement: "group",
					Path:      path,
					GroupRow:  gi,
				}
			}
		}
		return denied
	}
	if thingID != "" {
		row, placement, ok := w.locateThingLocked(caller, workspace, thingID)
		if !ok {
			return denied
		}
		return LocateAnswer{
			Kind:      "ready",
			Placement: placement,
			Path:      path,
			ThingRow:  &row,
		}
	}
	if personID != "" || groupID != "" {
		party := GroupParty(groupID)
		if personID != "" {
			party = PersonParty(personID)
		}
		pk := PartyKey(party)
		people, err := w.peopleListLocked(caller, workspace)
		if err == nil {
			for i := range people {
				if people[i].PartyKey == pk {
					row := people[i]
					return LocateAnswer{
						Kind:      "ready",
						Placement: "people",
						Path:      path,
						PartyRow:  &row,
						Through:   nil,
					}
				}
			}
		}
		if groupID != "" && personID == "" {
			if gi, ok := w.groupAtHomeLocked(workspace, groupID, caller); ok {
				return LocateAnswer{
					Kind:      "ready",
					Placement: "group",
					Path:      path,
					GroupRow:  gi,
				}
			}
			return denied
		}
		if err != nil {
			return denied
		}
		if personID != "" {
			if pr := w.persons[personID]; pr != nil && w.callerSeesPeopleLocked(workspace, caller) {
				acc := w.accessOfLocked(workspace)
				for _, pRow := range people {
					if pRow.Party.Kind != "group" {
						continue
					}
					gid := pRow.Party.Group
					if len(w.groupMembers[gid][personID]) == 0 {
						continue
					}
					if acc.Hidden[pk] {
						continue
					}
					if w.groupAccessLocked(gid, caller) == "none" {
						continue
					}
					through := gid
					row := PartyRow{
						PartyKey: pk,
						Party:    party,
						Name:     pr.Name,
						Owner:    pr.Owner,
					}
					return LocateAnswer{
						Kind:      "ready",
						Placement: "people",
						Path:      path,
						PartyRow:  &row,
						Through:   &through,
					}
				}
			}
		}
		return denied
	}
	last := path[len(path)-1]
	return LocateAnswer{
		Kind:      "ready",
		Placement: "workspace",
		Path:      path,
		PathRow:   &last,
	}
}

func (w *World) pathRowsLocked(caller Caller, workspace, under string) []PathRow {
	var rows []PathRow
	for at := workspace; at != NoParent; {
		ws := w.workspaces[at]
		if ws == nil {
			return nil
		}
		rows = append(rows, PathRow{
			Workspace: at,
			Kind:      ws.Kind,
			Name:      ws.Name,
			Present:   w.isPresentLocked(at, caller),
		})
		at = ws.Parent
	}
	slices.Reverse(rows)
	if under != "" {
		found := false
		for _, r := range rows {
			if r.Workspace == under && r.Present {
				found = true
				break
			}
		}
		if !found {
			return nil
		}
	}
	return rows
}

func (w *World) locateThingLocked(caller Caller, workspace, thingID string) (ManagedRow, string, bool) {
	answers := w.answersLocked(workspace, caller)
	ownAns := answers[workspace]
	canList := ownAns != nil && GetsListing(ownAns.Ticks)
	hasLink := ownAns != nil && slices.Contains(ownAns.Ticks, TickLink)
	hasHide := ownAns != nil && slices.Contains(ownAns.Ticks, TickHide)
	acc := w.accessOfLocked(workspace)

	if th, ok := acc.Things[thingID]; ok {
		thingRow := w.things[thingID]
		if thingRow == nil {
			return ManagedRow{}, "", false
		}
		letIn := answers[thingID] != nil
		if !letIn && !canList {
			return ManagedRow{}, "", false
		}
		here := th.At == workspace
		placement := "above"
		if here {
			placement = "here"
		}
		return ManagedRow{
			Thing:    thingID,
			Kind:     thingRow.Kind,
			Name:     thingRow.Name,
			Here:     here,
			LetIn:    letIn,
			OnlyHere: hasLink && here && thingRow.LinkCount == 1,
		}, placement, true
	}

	if hasHide {
		ws := w.workspaces[workspace]
		if ws != nil && ws.Parent != NoParent {
			above := w.accessOfLocked(ws.Parent)
			if th, ok := above.Things[thingID]; ok {
				droppedByNearest := false
				if w.lookup.StackingOf(th.Kind) == StackingNearest {
					for _, lk := range w.links[workspace] {
						if lk.Kind == th.Kind {
							droppedByNearest = true
							break
						}
					}
				}
				if !droppedByNearest {
					thingRow := w.things[thingID]
					if thingRow != nil {
						aboveAns := w.answersLocked(ws.Parent, caller)[thingID]
						letIn := aboveAns != nil
						if letIn || canList {
							return ManagedRow{
								Thing:    thingID,
								Kind:     thingRow.Kind,
								Name:     thingRow.Name,
								Here:     false,
								LetIn:    letIn,
								OnlyHere: false,
							}, "hidden", true
						}
					}
				}
			}
		}
	}
	return ManagedRow{}, "", false
}

func (w *World) peopleListLocked(caller Caller, workspace string) ([]PartyRow, error) {
	if !w.isPresentLocked(workspace, caller) {
		return nil, Denied("things: not present", Message(MsgNotGiven))
	}
	acc := w.accessOfLocked(workspace)
	canSeeAll := w.callerSeesPeopleLocked(workspace, caller)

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
				Guests:   gr.Outside && gr.ManagedBy.Kind == "workspace" && gr.ManagedBy.Workspace == workspace,
			})
		case "agent":
			if !canSeeAll {
				continue
			}
			name := RenderMessage(Message(MsgAnAgent))
			if ws := w.workspaces[p.Session]; ws != nil && w.onPathLocked(p.Session, caller) {
				name = ws.Name
			}
			out = append(out, PartyRow{PartyKey: pk, Party: p, Name: name})
		}
	}
	slices.SortFunc(out, func(a, b PartyRow) int {
		return CompareNames(a.Name, a.PartyKey, b.Name, b.PartyKey)
	})
	return out, nil
}

// MoveReport implements Workspace.moveReport(workspace, to) -> MoveReport
// (apps/p4/plugins/things/move-report.ts:31-101, workspace.ts:178).
func (w *World) MoveReport(caller Caller, parent, workspace, to string) (*MoveReport, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if caller.Kind != "server" {
		if !w.hasWorkspaceTickLocked(parent, caller, TickLink) || !w.hasWorkspaceTickLocked(to, caller, TickLink) {
			return nil, Denied("things: may not move workspace", Message(MsgMayNotMoveWorkspace))
		}
	}
	ws := w.workspaces[workspace]
	if ws == nil || ws.Parent != parent || workspace == w.piID {
		return nil, InvalidArgs("things: workspace not live below parent", Message(MsgNotWorkspaceBelow))
	}
	dst := w.workspaces[to]
	if dst == nil {
		return nil, InvalidArgs("things: destination workspace not found", Message(MsgNotHere))
	}
	if to == workspace || strings.HasPrefix(dst.PathText, ws.PathText) {
		return nil, InvalidArgs("things: cannot move workspace into itself", Message(MsgMoveIntoItself))
	}
	if dstKind := w.workspaceKinds[dst.Kind]; dstKind != nil && dstKind.Leaf {
		return nil, InvalidArgs("things: leaf workspace holds no workspaces", Message(MsgLeafHoldsNoWorkspaces))
	}
	wsKind := w.workspaceKinds[ws.Kind]
	if wsKind != nil && len(wsKind.MadeIn) > 0 && !slices.Contains(wsKind.MadeIn, dst.Kind) {
		return nil, InvalidArgs("things: workspace kind not allowed here", Message(MsgNotMovedHere))
	}

	nowAcc := w.accessOfLocked(workspace)
	afterAcc := w.accessOfLocked(to)
	agentsCounted := Counted{Parties: []string{AgentsKey}, Plain: []string{AgentsKey}, Agent: true}

	replaced := make(map[string]bool)
	for _, th := range afterAcc.Things {
		if w.lookup.StackingOf(th.Kind) == StackingNearest &&
			AnswerOf(th, agentsCounted, w.lookup, 0, "") != nil {
			replaced[th.Kind] = true
		}
	}

	var lostThingIDs []string
	for thingID, th := range nowAcc.Things {
		if replaced[th.Kind] {
			continue
		}
		if _, linkedHere := w.links[workspace][thingID]; linkedHere {
			continue
		}
		if AnswerOf(th, agentsCounted, w.lookup, 0, "") == nil {
			continue
		}
		afterTh := afterAcc.Things[thingID]
		if afterTh == nil || AnswerOf(afterTh, agentsCounted, w.lookup, 0, "") == nil {
			lostThingIDs = append(lostThingIDs, thingID)
		}
	}

	var lostPartyKeys []string
	for pk := range nowAcc.Present {
		if afterAcc.Present[pk] {
			continue
		}
		p := PartyOf(pk)
		if p.Kind == "person" {
			if pr := w.persons[p.Person]; pr != nil && pr.Owner {
				continue
			}
		}
		if _, ownEntry := w.workspaceMembers[workspace][pk]; ownEntry {
			continue
		}
		lostPartyKeys = append(lostPartyKeys, pk)
	}

	groupUses := w.countOutsideGroupUsesLocked(ws, dst)

	archivedLeftOut := false
	if rows, err := w.db.All(
		`SELECT 1 FROM "p4.things.workspaces" WHERE "pathText" LIKE ? AND "archivedAt" > 0 LIMIT 1`,
		ws.PathText+"%",
	); err == nil && len(rows) > 0 {
		archivedLeftOut = true
	}

	parentAnswers := w.answersLocked(parent, caller)
	lostThings := make([]LostThing, 0)
	unseenThings := 0
	for _, tid := range lostThingIDs {
		row := w.things[tid]
		if row == nil || parentAnswers[tid] == nil {
			unseenThings++
			continue
		}
		lostThings = append(lostThings, LostThing{Thing: tid, Kind: row.Kind, Name: row.Name})
	}
	slices.SortFunc(lostThings, func(a, b LostThing) int {
		return CompareNames(a.Name, a.Thing, b.Name, b.Thing)
	})

	peopleAtParent, _ := w.peopleListLocked(caller, parent)
	peopleByKey := make(map[string]PartyRow, len(peopleAtParent))
	for _, pr := range peopleAtParent {
		peopleByKey[pr.PartyKey] = pr
	}
	lostParties := make([]LostParty, 0)
	unseenParties := 0
	for _, pk := range lostPartyKeys {
		pr, ok := peopleByKey[pk]
		if !ok {
			unseenParties++
			continue
		}
		lostParties = append(lostParties, LostParty{
			PartyKey: pr.PartyKey,
			Party:    pr.Party,
			Name:     pr.Name,
			Guests:   pr.Guests,
		})
	}
	slices.SortFunc(lostParties, func(a, b LostParty) int {
		return CompareNames(a.Name, a.PartyKey, b.Name, b.PartyKey)
	})

	var refs []ThingReference
	if len(lostThingIDs) > 0 && len(w.refReporters) > 0 {
		sort.Strings(lostThingIDs)
		for _, rep := range w.refReporters {
			refs = append(refs, rep(workspace, lostThingIDs)...)
		}
	}

	return &MoveReport{
		Things:          lostThings,
		UnseenThings:    unseenThings,
		Parties:         lostParties,
		UnseenParties:   unseenParties,
		GroupUses:       groupUses,
		References:      refs,
		ArchivedLeftOut: archivedLeftOut,
	}, nil
}

func (w *World) countOutsideGroupUsesLocked(movedWS, dstWS *WorkspaceRow) MovedUses {
	var uses MovedUses
	outsideGroups := make(map[string]bool)
	for gid, g := range w.groups {
		if g.ManagedBy.Kind != "workspace" {
			continue
		}
		mgr := w.workspaces[g.ManagedBy.Workspace]
		if mgr == nil {
			continue
		}
		if strings.HasPrefix(mgr.PathText, movedWS.PathText) {
			continue
		}
		if strings.HasPrefix(dstWS.PathText, mgr.PathText) {
			continue
		}
		outsideGroups[gid] = true
	}
	if len(outsideGroups) == 0 {
		return uses
	}
	for wsID, ws := range w.workspaces {
		if !strings.HasPrefix(ws.PathText, movedWS.PathText) {
			continue
		}
		for pk := range w.workspaceMembers[wsID] {
			p := PartyOf(pk)
			if p.Kind == "group" && outsideGroups[p.Group] {
				uses.Members++
			}
		}
		for _, tr := range w.ticks[wsID] {
			if tr.Party.Kind == "group" && outsideGroups[tr.Party.Group] {
				uses.Ticks++
			}
		}
	}
	if rows, err := w.db.All(`SELECT "workspace","group" FROM "p4.things.invites"`); err == nil {
		for _, r := range rows {
			gid := asString(r["group"])
			wsID := asString(r["workspace"])
			if !outsideGroups[gid] {
				continue
			}
			if ws := w.workspaces[wsID]; ws != nil && strings.HasPrefix(ws.PathText, movedWS.PathText) {
				uses.Invites++
			}
		}
	}
	return uses
}

// WhoMayPaged returns WhoMay ticks and a paged window of lines (default 50 per page; who-may.ts:126-127).
func (w *World) WhoMayPaged(caller Caller, workspace, thingID string, limit int) ([]WhoMayColumn, []WhoMayLine, bool, error) {
	if limit <= 0 {
		limit = DefaultPageSize
	}
	cols, lines, err := w.WhoMay(caller, workspace, thingID)
	if err != nil {
		return nil, nil, false, err
	}
	hasMore := len(lines) > limit
	if hasMore {
		lines = lines[:limit]
	}
	return cols, lines, hasMore, nil
}

func asString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func asBool(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case int64:
		return x != 0
	case int:
		return x != 0
	case float64:
		return x != 0
	default:
		return false
	}
}

func asInt64(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case int:
		return int64(x)
	case float64:
		return int64(x)
	default:
		return 0
	}
}

var _ sqlite.SqliteDatabase
