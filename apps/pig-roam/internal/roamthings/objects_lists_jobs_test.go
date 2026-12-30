package roamthings

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

type stubDefaultAppStore struct{ app *string }

func (s *stubDefaultAppStore) GetDefaultApp() *string { return s.app }
func (s *stubDefaultAppStore) SetDefaultApp(_ context.Context, app *string) error {
	s.app = app
	return nil
}

func TestEntityObjectsAdmissionsAndMutations(t *testing.T) {
	c := OpenCaches()
	c.PutPerson(PersonLine{Person: "owner1", Name: "Owner", Owner: 1})
	c.PutPerson(PersonLine{Person: "alice", Name: "Alice", Owner: 0})
	c.PutGroup(GroupLine{Group: "g1", Name: "Team", ManagedBy: things.ManagedByPeople()})

	ownerP := Principal{Kind: "person", Person: "owner1", Name: "Owner"}
	aliceP := Principal{Kind: "person", Person: "alice", Name: "Alice"}
	agentP := Principal{Kind: "worker", Session: "s1"}
	serverP := Principal{Kind: "server"}

	// OwnerAccess & AdmitOwner.
	if !AdmitOwner(c, ownerP).Allowed || AdmitOwner(c, aliceP).Allowed || AdmitOwner(c, agentP).Allowed || AdmitOwner(c, serverP).Allowed {
		t.Fatalf("AdmitOwner mismatch")
	}

	// DefaultAppObject.
	daStore := &stubDefaultAppStore{}
	if _, _, err := HoldDefaultApp(c, daStore, agentP); !IsCode(err, CodeForbidden) {
		t.Fatalf("agent should be denied DefaultApp")
	}
	daAlice, admAlice, err := HoldDefaultApp(c, daStore, aliceP)
	if err != nil || len(admAlice.Granted) != 0 {
		t.Fatalf("alice DefaultApp = %+v, %v", admAlice, err)
	}
	appName := "coding.app"
	if err := daAlice.SetApp(context.Background(), &appName); !IsCode(err, CodeForbidden) {
		t.Fatalf("non-owner SetApp should fail")
	}
	daOwner, admOwner, err := HoldDefaultApp(c, daStore, ownerP)
	if err != nil || !slices.Equal(admOwner.Granted, []string{"set"}) {
		t.Fatalf("owner DefaultApp = %+v, %v", admOwner, err)
	}
	if err := daOwner.SetApp(context.Background(), &appName); err != nil || daOwner.App() == nil || *daOwner.App() != appName {
		t.Fatalf("owner SetApp failed: %v", err)
	}

	// MeObject.
	if me, err := MeOf(c, ownerP); err != nil || me.Kind != "person" || !me.Owner || me.Name != "Owner" {
		t.Fatalf("MeOf owner = %+v, %v", me, err)
	}
	if me, err := MeOf(c, agentP); err != nil || me.Kind != "agent" || me.Session != "s1" {
		t.Fatalf("MeOf agent = %+v, %v", me, err)
	}
	if _, err := MeOf(c, serverP); !IsCode(err, CodeForbidden) {
		t.Fatalf("MeOf server should be forbidden")
	}

	// PersonObject.
	if _, adm, err := HoldPerson(c, nil, "alice", aliceP); err != nil || !slices.Equal(adm.Granted, []string{"rename"}) {
		t.Fatalf("self Person hold = %+v, %v", adm, err)
	}
	if _, adm, err := HoldPerson(c, nil, "alice", ownerP); err != nil || len(adm.Granted) != 0 {
		t.Fatalf("owner Person hold = %+v, %v", adm, err)
	}
	if _, _, err := HoldPerson(c, nil, "owner1", aliceP); !IsCode(err, CodeForbidden) {
		t.Fatalf("non-owner holding another person should be denied")
	}

	// GroupObject preserves last info when row disappears before denial lands.
	grp, admG, err := HoldGroup(c, nil, func(string, things.Caller) GroupAccessLevel { return GroupAccessSee }, "g1", aliceP)
	if err != nil || len(admG.Granted) != 0 || grp.Info().Name != "Team" {
		t.Fatalf("Group hold = %+v, %v", admG, err)
	}
	delete(c.Groups, "g1")
	if grp.Info().Name != "Team" {
		t.Fatalf("expected GroupObject.Info to preserve last seen info after delete, got %+v", grp.Info())
	}
}

type stubWSProvider struct {
	pi     string
	own    map[string]*WorkspaceOwnAnswer
	onPath map[string]bool
}

func (s stubWSProvider) ResolveWorkspaceID(named string) string {
	if named == "" {
		return s.pi
	}
	return named
}
func (s stubWSProvider) OwnAnswer(ws string, _ things.Caller) *WorkspaceOwnAnswer { return s.own[ws] }
func (s stubWSProvider) OnPath(ws string, _ things.Caller) bool                   { return s.onPath[ws] }

func TestWorkspaceObjectAndListObjectsAdmissions(t *testing.T) {
	prov := stubWSProvider{
		pi: "pi-id",
		own: map[string]*WorkspaceOwnAnswer{
			"pi-id": {Ticks: []string{"present", "share", "make"}, Makes: []string{"k.note"}},
		},
		onPath: map[string]bool{"inert-ws": true},
	}
	p := Principal{Kind: "person", Person: "u1"}

	// Pi resolves from "".
	adm := AdmitWorkspace(prov, "", p)
	if !adm.Allowed || adm.Workspace != "pi-id" || !slices.Contains(adm.Granted, "present") {
		t.Fatalf("AdmitWorkspace Pi = %+v", adm)
	}
	// Inert workspace gets empty ticks.
	admInert := AdmitWorkspace(prov, "inert-ws", p)
	if !admInert.Allowed || len(admInert.Granted) != 0 {
		t.Fatalf("AdmitWorkspace inert = %+v", admInert)
	}
	// Absent workspace denied.
	if AdmitWorkspace(prov, "hidden", p).Allowed {
		t.Fatalf("expected denied for hidden workspace")
	}

	// PresentInfo vs InertInfo.
	parent := "pi-id"
	li := &LineInfo{Name: "P", Kind: "k.proj", Parent: &parent, ShowsThings: true, Private: true, TouchedAt: 99, Attention: things.AttentionNeedsYou}
	pi := PresentInfo("p1", li)
	ii := InertInfo("p1", li)
	if !pi.Present || pi.TouchedAt != 99 || ii.Present || ii.TouchedAt != 0 || ii.Private {
		t.Fatalf("PresentInfo=%+v InertInfo=%+v", pi, ii)
	}

	// ListObjects admissions.
	if !AdmitPresent(prov, "pi-id", p).Allowed || AdmitPresent(prov, "inert-ws", p).Allowed {
		t.Fatalf("AdmitPresent mismatch")
	}
	if !AdmitSharer(prov, "pi-id", p).Allowed || AdmitSharer(prov, "inert-ws", p).Allowed {
		t.Fatalf("AdmitSharer mismatch")
	}
	if !AdmitPartyStanding(prov, "inert-ws", p).Allowed || AdmitPartyStanding(prov, "pi-id", Principal{Kind: "server"}).Allowed {
		t.Fatalf("AdmitPartyStanding mismatch")
	}
	if AdmitLocate(things.LocateAnswer{Kind: "denied"}).Allowed || !AdmitLocate(things.LocateAnswer{Kind: "ready"}).Allowed {
		t.Fatalf("AdmitLocate mismatch")
	}
	if AdmitThingPlace(PlacedDenied()).Allowed || !AdmitThingPlace(PlacedReady("w1")).Allowed {
		t.Fatalf("AdmitThingPlace mismatch")
	}
}

func TestRoleRowsRules(t *testing.T) {
	c := OpenCaches()
	c.PutWorkspace(WorkspaceLine{Workspace: "pi", Parent: NoParent, PathText: "pi/"})
	c.PutWorkspace(WorkspaceLine{Workspace: "p1", Parent: "pi", PathText: "pi/p1/"})
	c.PutWorkspace(WorkspaceLine{Workspace: "p2", Parent: "pi", PathText: "pi/p2/"})
	c.PutWorkspace(WorkspaceLine{Workspace: "s1", Parent: "p1", PathText: "pi/p1/s1/", Private: false})
	c.PutPerson(PersonLine{Person: "owner1", Name: "Owner", Owner: 1})
	c.PutGroup(GroupLine{Group: "g-p1", Name: "P1 Group", ManagedBy: things.ManagedByWorkspace("p1")})
	c.PutPlace(PlaceLine{Workspace: "p2", Thing: "t-p2", Kind: "k.doc"})

	rw := NewRoleWrites(c)
	// System rows.
	rw.SystemRow(SystemRowOf{Kind: "owner", Pi: "pi", Person: things.PersonParty("owner1")})
	rw.SystemRow(SystemRowOf{Kind: "own-agents", Session: "s1"})
	if c.Roles[RoleKey("pi", things.PersonParty("owner1"))].Role != RoleAdmin {
		t.Fatalf("expected owner Admin at pi")
	}
	if c.Roles[RoleKey("s1", things.AgentParty("s1"))].Role != RoleEditor || c.Workspaces["s1"].Private {
		t.Fatalf("own-agents row at s1 should not make s1 Private")
	}

	// Giving s1's agents a role outside s1 makes s1 Private and blocks OpenRefusal.
	rw.Put(RoleRowArgs{At: "p2", Party: things.AgentParty("s1"), Role: RoleViewer, Source: Source{Kind: "manual"}, By: Source{Kind: "person", Person: "owner1"}})
	if !c.Workspaces["s1"].Private {
		t.Fatalf("expected s1 to become Private when its agents get role at p2")
	}
	if err := OpenRefusal(c, "s1"); !IsCode(err, CodeInvalid) {
		t.Fatalf("expected OpenRefusal to reject opening s1, got %v", err)
	}
	rw.Remove("p2", things.AgentParty("s1"))
	if err := OpenRefusal(c, "s1"); err != nil {
		t.Fatalf("expected OpenRefusal ok after removing outside row, got %v", err)
	}

	// Refusal: workspace-managed group outside its subtree; owner's row at Pi.
	if err := RoleRowRefusal(c, RowAt{Kind: "workspace", Workspace: "p2"}, things.GroupParty("g-p1")); !IsCode(err, CodeInvalid) {
		t.Fatalf("expected outsideSubtree refusal, got %v", err)
	}
	if err := RoleRowRefusal(c, RowAt{Kind: "workspace", Workspace: "s1"}, things.GroupParty("g-p1")); err != nil {
		t.Fatalf("expected g-p1 usable inside p1 subtree, got %v", err)
	}
	if err := RoleRowRefusal(c, RowAt{Kind: "workspace", Workspace: "pi"}, things.PersonParty("owner1")); !IsCode(err, CodeInvalid) {
		t.Fatalf("expected ownerRow refusal at Pi, got %v", err)
	}
}

func TestListWatches(t *testing.T) {
	lw := NewListWatches()
	if !lw.Empty() {
		t.Fatalf("expected empty")
	}
	pathsAsked := 0
	archAsked := 0
	pw := &PathsWatch{Person: "u1", Parties: []string{"person/u1"}, Ask: func() { pathsAsked++ }}
	aw := &ArchivedWatch{
		PathsWatch: PathsWatch{Person: "u1", Parties: []string{"person/u1"}, Ask: func() { archAsked++ }},
		Workspace:  "p1",
		Depends:    map[string]struct{}{"t-dep": {}},
	}
	detachP := lw.Paths(pw)
	detachA := lw.ArchivedList(aw)

	above := func(ws string) []string {
		if ws == "p1" {
			return []string{"p1", "pi"}
		}
		if ws == "c1" {
			return []string{"c1", "p1", "pi"}
		}
		return []string{ws}
	}

	// Person change refiles party keys and wakes both watches once.
	lw.Apply(WatchedChanges{Persons: map[string]struct{}{"u1": {}}}, func(string) []string { return []string{"person/u1", "group/g1"} }, above)
	if pathsAsked != 1 || archAsked != 1 {
		t.Fatalf("after person change: paths=%d arch=%d", pathsAsked, archAsked)
	}
	// Now group/g1 triggers both.
	lw.Apply(WatchedChanges{
		Parties: map[string]struct{}{"group/g1": {}},
		Rows:    []ChangedRoleRow{{Party: "group/g1", Place: "c1"}},
	}, nil, above)
	if pathsAsked != 2 || archAsked != 2 {
		t.Fatalf("after group/g1 change: paths=%d arch=%d", pathsAsked, archAsked)
	}
	// Dependent thing change wakes archived watch only.
	lw.Apply(WatchedChanges{Things: map[string]struct{}{"t-dep": {}}}, nil, above)
	if pathsAsked != 2 || archAsked != 3 {
		t.Fatalf("after depend thing change: paths=%d arch=%d", pathsAsked, archAsked)
	}
	// Explicit Archived under c1 wakes p1 watch.
	lw.Archived(map[string]struct{}{"c1": {}}, above)
	if archAsked != 4 {
		t.Fatalf("after Archived(c1): arch=%d", archAsked)
	}
	detachP()
	detachA()
	if !lw.Empty() {
		t.Fatalf("expected empty after detaching all watches")
	}
}

// simpleRules implements ListAccessRules for testing archived_lists, role_places, and list_rows.
type simpleRules struct {
	c         *Caches
	tables    map[string]*RungTable
	ifaces    map[string]string
	makeRungs map[string]Rung
}

func (r *simpleRules) Who(caller things.Caller) WhoInfo {
	if caller.Kind == "agent" {
		key := things.PartyKey(things.AgentParty(caller.Session))
		return WhoInfo{Caller: caller, Audience: AudienceAgents, Parties: CallerParties{Own: key}}
	}
	key := things.PartyKey(things.PersonParty(caller.Person))
	pe := PersonOf(r.c, caller.Person)
	return WhoInfo{Caller: caller, Audience: AudiencePeople, Parties: CallerParties{Own: key, Groups: pe.Groups}, Entries: &pe}
}

func (r *simpleRules) PartiesOfKey(partyKey string) CallerParties {
	p := things.PartyOf(partyKey)
	if p.Kind == "person" {
		return CallerParties{Own: partyKey, Groups: GroupsOf(r.c, p.Person)}
	}
	return CallerParties{Own: partyKey}
}

func (r *simpleRules) WalkOf(ws string) ([]WalkStep, bool) {
	var walk []WalkStep
	for cur := ws; cur != NoParent; {
		line, ok := r.c.Workspaces[cur]
		if !ok {
			return nil, false
		}
		walk = append(walk, WalkStep{At: line.Workspace, Private: line.Private})
		cur = line.Parent
	}
	return walk, len(walk) > 0
}

func (r *simpleRules) RoleAt(who WhoInfo, ws string) RoleAnswer {
	walk, ok := r.WalkOf(ws)
	if !ok {
		return NoRole
	}
	return RoleAt(who.Parties, walk, func(at, key string) (RoleRowView, bool) {
		row, ok := r.c.Roles[RoleRowKey{At: at, PartyKey: key}]
		if !ok {
			return RoleRowView{}, false
		}
		return RoleRowView{Role: row.Role, Extras: row.Extras}, true
	})
}

func (r *simpleRules) PresentAt(ws string, who WhoInfo) bool {
	return r.RoleAt(who, ws).Role != RoleNone
}

func (r *simpleRules) Depths(ws string) map[string]int {
	walk, _ := r.WalkOf(ws)
	out := make(map[string]int, len(walk))
	for i, s := range walk {
		out[s.At] = i
	}
	return out
}

func (r *simpleRules) AccessOf(ws string) (*WorkspaceThingsView, bool) {
	walk, ok := r.WalkOf(ws)
	if !ok {
		return nil, false
	}
	view := &WorkspaceThingsView{Things: make(map[string]ThingPlacement)}
	for i := len(walk) - 1; i >= 0; i-- {
		w := walk[i].At
		for _, p := range r.c.PlacesHere(w) {
			view.Things[p.Thing] = ThingPlacement{At: w}
		}
		for _, sw := range r.c.SwitchesHere(w) {
			if !sw.Shown && strings.HasPrefix(sw.ItemKey, "thing/") {
				delete(view.Things, strings.TrimPrefix(sw.ItemKey, "thing/"))
			}
		}
	}
	return view, true
}

func (r *simpleRules) OwnAnswer(ws string, who WhoInfo) (*WorkspaceOwnAnswer, bool) {
	role := r.RoleAt(who, ws).Role
	if role == RoleNone {
		return nil, false
	}
	ticks := []string{"present"}
	if Reaches(Rung(role), RungEditor) {
		ticks = append(ticks, "move", "hide", "rename")
	}
	if role == RoleAdmin {
		ticks = append(ticks, "share")
	}
	return &WorkspaceOwnAnswer{Ticks: ticks}, true
}

func (r *simpleRules) ThingAnswer(ws, thing string, given ThingPlacement, _ map[string]int, who WhoInfo) []string {
	ans := r.RoleOn(who, ws, thing, given)
	if ans.Role == RoleNone {
		return nil
	}
	tRow := r.c.Things[thing]
	if tRow == nil {
		return nil
	}
	tbl := r.tables[tRow.Kind]
	set := TicksAt(tbl, Rung(ans.Role), who.Audience, ans.Extras...)
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func (r *simpleRules) RoleOn(who WhoInfo, ws, thing string, given ThingPlacement) RoleAnswer {
	placeWalk, ok := r.WalkOf(given.At)
	if !ok {
		return NoRole
	}
	rowOf := func(at, key string) (RoleRowView, bool) {
		row, ok := r.c.Roles[RoleRowKey{At: at, PartyKey: key}]
		if !ok {
			return RoleRowView{}, false
		}
		return RoleRowView{Role: row.Role, Extras: row.Extras}, true
	}
	home := RoleAt(who.Parties, HomeWalkOf(thing, placeWalk), rowOf)
	var thingRows []RoleRowView
	for _, k := range append([]string{who.Parties.Own}, who.Parties.Groups...) {
		if v, ok := rowOf(thing, k); ok {
			thingRows = append(thingRows, v)
		}
	}
	side := ThingSideOf(home, thingRows)
	if ws == given.At {
		return ThingRole(side, OpenedAtHome())
	}
	return ThingRole(side, OpenedBelow(r.RoleAt(who, ws)))
}

func (r *simpleRules) ShareRole(parties CallerParties, ws string, on *ThingOnTarget) RoleAnswer {
	walk, ok := r.WalkOf(ws)
	if !ok {
		return NoRole
	}
	if on != nil {
		walk = HomeWalkOf(on.Thing, walk)
	}
	return RoleAt(parties, walk, func(at, key string) (RoleRowView, bool) {
		row, ok := r.c.Roles[RoleRowKey{At: at, PartyKey: key}]
		if !ok {
			return RoleRowView{}, false
		}
		return RoleRowView{Role: row.Role, Extras: row.Extras}, true
	})
}

func (r *simpleRules) InheritedRole(parties CallerParties, ws string, on *ThingOnTarget) RoleAnswer {
	walk, ok := r.WalkOf(ws)
	if !ok {
		return NoRole
	}
	target := ws
	if on != nil {
		target = on.Thing
		walk = HomeWalkOf(on.Thing, walk)
	}
	return RoleAt(parties, walk, func(at, key string) (RoleRowView, bool) {
		if at == target && key == parties.Own {
			return RoleRowView{}, false
		}
		row, ok := r.c.Roles[RoleRowKey{At: at, PartyKey: key}]
		if !ok {
			return RoleRowView{}, false
		}
		return RoleRowView{Role: row.Role, Extras: row.Extras}, true
	})
}

func (r *simpleRules) WhenPrivateRole(parties CallerParties, ws string, _ *ThingOnTarget) RoleAnswer {
	walk, ok := r.WalkOf(ws)
	if !ok {
		return NoRole
	}
	walk[0].Private = true
	return RoleAt(parties, walk, func(at, key string) (RoleRowView, bool) {
		row, ok := r.c.Roles[RoleRowKey{At: at, PartyKey: key}]
		if !ok {
			return RoleRowView{}, false
		}
		return RoleRowView{Role: row.Role, Extras: row.Extras}, true
	})
}

func (r *simpleRules) GroupAccess(_ string, _ WhoInfo, _ bool) GroupAccessLevel {
	return GroupAccessSee
}

func (r *simpleRules) Offering(who WhoInfo, onRead func()) []*WorkspaceLine {
	var places []*WorkspaceLine
	seen := make(map[string]struct{})
	for _, key := range append([]string{who.Parties.Own}, who.Parties.Groups...) {
		for _, row := range r.c.RolesByParty(key) {
			if onRead != nil {
				onRead()
			}
			line, ok := r.c.Workspaces[row.At]
			if !ok {
				continue
			}
			if _, dup := seen[line.Workspace]; !dup && r.PresentAt(line.Workspace, who) {
				seen[line.Workspace] = struct{}{}
				places = append(places, line)
			}
		}
	}
	slices.SortFunc(places, func(a, b *WorkspaceLine) int {
		return strings.Compare(a.PathText, b.PathText)
	})
	return places
}

func (r *simpleRules) MayMakeKind(kindName string, role Role, _ Audience, containerHasChildren bool) bool {
	if !containerHasChildren {
		return false
	}
	minRung, ok := r.makeRungs[kindName]
	if !ok {
		return false
	}
	return role != RoleNone && Reaches(Rung(role), minRung)
}

func (r *simpleRules) InterfaceOf(kind string) string { return r.ifaces[kind] }
func (r *simpleRules) VersionOf(kind string) int {
	if _, ok := r.tables[kind]; ok {
		return 1
	}
	return 0
}
func (r *simpleRules) TableOf(kind string) *RungTable { return r.tables[kind] }

func TestArchivedListsAndRolePlacesAndListRows(t *testing.T) {
	c := OpenCaches()
	c.PutWorkspace(WorkspaceLine{Workspace: "pi", Kind: "pi.ws", Name: "Pi", Parent: NoParent, PathText: "pi/", ShowsThings: true})
	c.PutWorkspace(WorkspaceLine{Workspace: "p1", Kind: "pi.proj", Name: "Proj", Parent: "pi", PathText: "pi/p1/", ShowsThings: true})
	c.PutWorkspace(WorkspaceLine{Workspace: "priv", Kind: "pi.proj", Name: "Secret", Parent: "p1", PathText: "pi/p1/priv/", Private: true})
	c.PutWorkspace(WorkspaceLine{Workspace: "sub", Kind: "pi.proj", Name: "Sub", Parent: "priv", PathText: "pi/p1/priv/sub/"})
	c.PutPerson(PersonLine{Person: "u1", Name: "Alice"})
	c.PutRole(RoleLine{At: "p1", Party: things.PersonParty("u1"), Role: RoleEditor, Source: Source{Kind: "manual"}, By: Source{Kind: "person", Person: "u1"}})
	c.PutRole(RoleLine{At: "sub", Party: things.PersonParty("u1"), Role: RoleViewer, Source: Source{Kind: "manual"}, By: Source{Kind: "person", Person: "u1"}})

	readReach, _ := ReachOf(SharedAtLeast(SingleRung(RungViewer)), "read")
	tbl, _ := RungTableOf([]TableTick{{Name: "read", For: things.TickForAll, AtLeast: readReach}}, "k.doc")
	rules := &simpleRules{
		c:         c,
		tables:    map[string]*RungTable{"k.doc": tbl},
		ifaces:    map[string]string{"k.doc": "iface.doc"},
		makeRungs: map[string]Rung{"k.doc": RungEditor},
	}

	// ArchivedRows: skips nested archived child inside archived parent and handles closesSession.
	seeks := 0
	reads := ListReads{Rules: rules, C: c, Kinds: rules, ArchivedSeek: func() { seeks++ }}
	archStore := &MemoryArchivedStore{
		Workspaces: map[string]ArchivedWorkspaceRecord{
			"a1":        {Workspace: "a1", Kind: "pi.session", Name: "Arch1", Parent: "p1", PathText: "pi/p1/a1/", ArchivedAt: 500},
			"a1-nested": {Workspace: "a1-nested", Kind: "pi.session", Name: "Nested", Parent: "a1", PathText: "pi/p1/a1/a1-nested/", ArchivedAt: 500},
			"a2-closed": {Workspace: "a2-closed", Kind: "pi.session", Name: "ClosedByAgent", Parent: "p1", PathText: "pi/p1/a2-closed/", ArchivedAt: 600},
		},
		Roles: []ArchivedRoleRecord{
			// a2-closed's agents have a role at p1 (live) with same archive stamp -> closesSession makes a2-closed Private -> u1 (Editor at p1, not Admin) cannot see it.
			{At: "p1", PartyKey: AgentKeyPrefix + "a2-closed", Role: RoleViewer, ArchivedAt: 600},
		},
		Places: map[string]string{},
	}
	found := ArchivedRows(archStore, reads, ArchivedRead{Workspace: "pi", Caller: things.PersonCaller("u1")})
	if len(found.Rows) != 1 || found.Rows[0].Workspace != "a1" {
		t.Fatalf("ArchivedRows = %+v, want only a1", found.Rows)
	}
	if _, hasDep := found.Depends["p1"]; !hasDep || seeks == 0 {
		t.Fatalf("expected p1 in Depends and seeks>0, got deps=%v seeks=%d", found.Depends, seeks)
	}

	// RolePlacesView: under pi (u1 has no role at pi), finds roots p1 and sub (skipping priv).
	metrics := make(map[string]int)
	rpv := NewRolePlacesView(
		reads,
		RolePlacesSource{Under: "pi", Asker: things.PersonCaller("u1"), Makes: "k.doc"},
		func(string) bool { return false },
		func(m string, n int) { metrics[m] += n },
		nil,
	)
	rows := rpv.Start()
	// At p1 u1 is Editor (may make k.doc); at sub u1 is Viewer (cannot make k.doc).
	if len(rows) != 1 || rows[0].Workspace != "p1" || len(rows[0].Path) != 2 {
		t.Fatalf("RolePlacesView rows = %+v", rows)
	}
	// Rename p1 patches path incrementally.
	c.Workspaces["p1"].Name = "Proj Renamed"
	changed := rpv.Apply(RolePlacesChange{Renamed: map[string]struct{}{"p1": {}}})
	if !slices.Equal(changed, []string{"p1"}) || rpv.Rows()[0].Name != "Proj Renamed" || rpv.Rows()[0].Path[1].Name != "Proj Renamed" {
		t.Fatalf("after rename: changed=%v rows=%+v", changed, rpv.Rows())
	}

	// ListRows: ThingsList, ManagedList, ShareList.
	c.PutThing(ThingLine{Thing: "t1", Kind: "k.doc", Name: "Doc1"})
	c.PutPlace(PlaceLine{Workspace: "p1", Thing: "t1", Kind: "k.doc"})
	tl := ComputeThingsList(reads, "p1", things.PersonCaller("u1"), EveryThingFilter)
	if len(tl.Rows) != 1 || tl.Rows[0].Thing != "t1" || !tl.Rows[0].Available || tl.Rows[0].Implements != "iface.doc" {
		t.Fatalf("ComputeThingsList = %+v", tl.Rows)
	}
	sl := ComputeShareList(reads, "p1", things.PersonCaller("u1"), "")
	if len(sl.Rows) != 1 || sl.Rows[0].PartyKey != "person/u1" || !sl.Rows[0].RowHere {
		t.Fatalf("ComputeShareList = %+v", sl.Rows)
	}
}

type stubPendingStore struct {
	exists      map[string]bool
	live        map[string]bool
	madeNow     func(PendingMake, MadeAs) MadeNow
	retired     []RetireArgs
	counts      map[string]int
	errors      []string
	incarnation string
}

func (s *stubPendingStore) Exists(_ context.Context, thing string) (bool, error) {
	return s.exists[thing], nil
}
func (s *stubPendingStore) Live(ws string) bool                                  { return s.live[ws] }
func (s *stubPendingStore) MadeNow(m PendingMake, as MadeAs) MadeNow             { return s.madeNow(m, as) }
func (s *stubPendingStore) WaitChanged(ctx context.Context, _ PendingMake) error { return ctx.Err() }
func (s *stubPendingStore) Retire(_ context.Context, row RetireArgs) error {
	s.retired = append(s.retired, row)
	return nil
}
func (s *stubPendingStore) Incarnation() string             { return s.incarnation }
func (s *stubPendingStore) Count(m string)                  { s.counts[m]++ }
func (s *stubPendingStore) ReportError(msg string, _ error) { s.errors = append(s.errors, msg) }

func TestPendingMakesRemovalAndPersonsRemoved(t *testing.T) {
	// PendingMakesRun.
	st := &stubPendingStore{
		exists: map[string]bool{"t-committed": true},
		live:   map[string]bool{"w-new": true},
		counts: map[string]int{},
		madeNow: func(m PendingMake, _ MadeAs) MadeNow {
			return MadeNow{
				Kind: MadeNowReady,
				Made: func(_ context.Context, args MadeArgs) error {
					if args.Thing == "t-fail" {
						return errors.New("hook failed")
					}
					return nil
				},
			}
		},
	}
	pm := NewPendingMakesRun(st)
	pm.Begin("thing", PendingMake{Thing: "t-making", Workspace: "w1", Kind: "k.a"})
	if k, ok := pm.MakingThingKind("t-making"); !ok || k != "k.a" {
		t.Fatalf("MakingThingKind = %q, %v", k, ok)
	}
	if err := pm.Abandon(context.Background(), PendingMake{Thing: "t-making", Workspace: "w1", Kind: "k.a"}); err != nil {
		t.Fatalf("Abandon error: %v", err)
	}
	if len(st.retired) != 1 || st.retired[0].Thing != "t-making" || st.counts[MakingAbandonedMetric] != 1 {
		t.Fatalf("expected retired t-making on abandon, got %+v counts=%v", st.retired, st.counts)
	}
	// Committed make runs `made` hook and clears pending list.
	pm.Commit(PendingMake{Thing: "t-committed", Workspace: "w1", Kind: "k.a"}, MadeAs{Of: "thing", Input: "in"}, Source{Kind: "person", Person: "u1"})
	if !pm.MakingIn(map[string]struct{}{"w1": {}}, map[string]struct{}{}) {
		t.Fatalf("expected MakingIn true for w1")
	}
	if err := pm.RunMadeOnce(context.Background(), "t-committed"); err != nil {
		t.Fatalf("RunMadeOnce error: %v", err)
	}
	if len(pm.MadePending()) != 0 || st.counts[MadeTriesMetric] != 1 {
		t.Fatalf("expected empty pending after success")
	}

	// RemovalRunner deepest-first sweep and workspaceGone aggregate errors.
	var cleared []string
	remStore := &stubRemovalStore{
		children:    []string{"leaf2", "leaf1"},
		cleared:     &cleared,
		goneNames:   []string{"k.ok", "k.bad"},
		incarnation: "inc-1",
	}
	rr := NewRemovalRunner(remStore)
	if err := rr.RunRemove(context.Background(), RemoveArgs{Workspace: "root", Kind: "k.ws"}); err != nil {
		t.Fatalf("RunRemove error: %v", err)
	}
	if !slices.Equal(cleared, []string{"leaf2:", "leaf1:", "root:k.ws"}) {
		t.Fatalf("cleared order = %v", cleared)
	}
	if err := rr.RunGone(context.Background(), GoneArgs{Workspace: "root"}); err == nil || !strings.Contains(err.Error(), "1 workspaceGone hooks failed") {
		t.Fatalf("expected aggregate workspaceGone error, got %v", err)
	}
	// Crash gate blocks when CrashedIn == incarnation until cancelled.
	cctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := rr.RunRemove(cctx, RemoveArgs{Workspace: "root", Kind: "k.ws", CrashedIn: "inc-1"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected crash gate cancellation, got %v", err)
	}

	// PersonsRemovedRunner.
	var signedOut []string
	prStore := &stubPersonsRemovedStore{
		steps: ComposeStepsByContributor([]ContributorStep{
			{Plugin: "pi.signin", Step: func(_ context.Context, persons []string) error {
				signedOut = append(signedOut, persons...)
				return nil
			}},
		}),
		incarnation: "inc-1",
	}
	prr := NewPersonsRemovedRunner(prStore)
	if err := prr.Run(context.Background(), PersonsRemovedArgs{Persons: []string{"u1", "u2"}}); err != nil {
		t.Fatalf("PersonsRemovedRunner error: %v", err)
	}
	if !slices.Equal(signedOut, []string{"u1", "u2"}) {
		t.Fatalf("signedOut = %v", signedOut)
	}
}

type stubRemovalStore struct {
	children    []string
	cleared     *[]string
	goneNames   []string
	incarnation string
}

func (s *stubRemovalStore) Below(context.Context, string) (string, error) {
	if len(s.children) == 0 {
		return "", nil
	}
	next := s.children[0]
	s.children = s.children[1:]
	return next, nil
}
func (s *stubRemovalStore) Clear(_ context.Context, ws, kind string) error {
	*s.cleared = append(*s.cleared, ws+":"+kind)
	return nil
}
func (s *stubRemovalStore) WorkspaceGoneNames() []string { return s.goneNames }
func (s *stubRemovalStore) WorkspaceGoneOf(kind string) func(context.Context, string) error {
	if kind == "k.bad" {
		return func(context.Context, string) error { return errors.New("hook fail") }
	}
	return func(context.Context, string) error { return nil }
}
func (s *stubRemovalStore) Incarnation() string                      { return s.incarnation }
func (s *stubRemovalStore) WaitHookChange(ctx context.Context) error { return ctx.Err() }

type stubPersonsRemovedStore struct {
	steps       StepsByContributor
	incarnation string
}

func (s *stubPersonsRemovedStore) Steps() StepsByContributor                 { return s.steps }
func (s *stubPersonsRemovedStore) WaitStepsChange(ctx context.Context) error { return ctx.Err() }
func (s *stubPersonsRemovedStore) WaitHasSteps(ctx context.Context) error    { return ctx.Err() }
func (s *stubPersonsRemovedStore) Incarnation() string                       { return s.incarnation }
