package roamthings

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

func TestPluginIDAndKeyedSets(t *testing.T) {
	if got := PluginID("pages"); got != "pi.things.pages" {
		t.Fatalf("PluginID = %q, want pi.things.pages", got)
	}
	sets := make(map[string]map[string]struct{})
	AddTo(sets, "k1", "a")
	AddTo(sets, "k1", "b")
	if len(sets["k1"]) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(sets["k1"]))
	}
	RemoveFrom(sets, "k1", "a")
	if len(sets["k1"]) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(sets["k1"]))
	}
	RemoveFrom(sets, "k1", "b")
	if _, exists := sets["k1"]; exists {
		t.Fatalf("expected key k1 deleted after removing last value")
	}
	// Removing missing key is a no-op.
	RemoveFrom(sets, "missing", "x")
}

func TestRungsAndReachOf(t *testing.T) {
	// Viewer < Participant < Editor < Admin
	for i, a := range Rungs {
		for j, b := range Rungs {
			if got := Reaches(a, b); got != (i >= j) {
				t.Fatalf("Reaches(%s, %s) = %v, want %v", a, b, got, i >= j)
			}
		}
	}
	if HigherRole(RoleNone, RoleViewer) != RoleViewer {
		t.Fatalf("expected viewer > none")
	}
	if LowerRole(RoleEditor, RoleParticipant) != RoleParticipant {
		t.Fatalf("expected participant < editor")
	}
	if LowerRole(RoleNone, RoleViewer) != RoleNone {
		t.Fatalf("expected none < viewer")
	}

	// Default nil reach -> Admin for both.
	r, err := ReachOf(nil, "test.tick")
	if err != nil || !SameReach(r, AdminReach) {
		t.Fatalf("ReachOf(nil) = %+v, %v; want AdminReach", r, err)
	}

	// Plugin roles + rungs.
	customRole := NewPluginRole("my.plugin.reviewer", contracts.MessageData{Key: "reviewer"})
	r, err = ReachOf(SharedAtLeast(EntryList(RungEntry(RungEditor), RungEntry(RungParticipant), PluginRoleEntry(customRole))), "k.t")
	if err != nil {
		t.Fatalf("ReachOf error: %v", err)
	}
	if r.People.Rung != RungParticipant || r.Agents.Rung != RungParticipant {
		t.Fatalf("expected lowest rung participant, got %+v", r)
	}
	if !slices.Equal(r.People.Roles, []string{"my.plugin.reviewer"}) {
		t.Fatalf("expected plugin role, got %+v", r.People.Roles)
	}

	// Only plugin role -> rung stays admin.
	r, err = ReachOf(SharedAtLeast(EntryList(PluginRoleEntry(customRole))), "k.t")
	if err != nil || r.People.Rung != RungAdmin || len(r.People.Roles) != 1 {
		t.Fatalf("plugin-role-only reach = %+v, %v", r, err)
	}

	// Per-party reach.
	r, err = ReachOf(PerPartyAtLeast(SingleRung(RungEditor), SingleRung(RungAdmin)), "k.t")
	if err != nil || r.People.Rung != RungEditor || r.Agents.Rung != RungAdmin {
		t.Fatalf("per-party reach = %+v, %v", r, err)
	}

	// Invalid rung rejected.
	if _, err := ReachOf(SharedAtLeast(SingleRung("boss")), "k.t"); err == nil || !strings.Contains(err.Error(), "no rung") {
		t.Fatalf("expected invalid rung error, got %v", err)
	}

	// PartyRungsOf.
	pr, err := PartyRungsOf(RungAtLeast{Shared: RungEditor}, "k.make")
	if err != nil || pr.People != RungEditor || pr.Agents != RungEditor {
		t.Fatalf("PartyRungsOf shared = %+v, %v", pr, err)
	}
	pr, err = PartyRungsOf(RungAtLeast{Per: &PartyRungs{People: RungEditor, Agents: RungAdmin}}, "k.make")
	if err != nil || pr.People != RungEditor || pr.Agents != RungAdmin {
		t.Fatalf("PartyRungsOf per = %+v, %v", pr, err)
	}
	if _, err := PartyRungsOf(RungAtLeast{Shared: "bogus"}, "k.make"); err == nil {
		t.Fatalf("expected invalid make rung error")
	}

	// RolesOf & MergedRoles.
	roleA := NewPluginRole("p.a", contracts.MessageData{Key: "a1"})
	roleA2 := NewPluginRole("p.a", contracts.MessageData{Key: "a2"})
	roleB := NewPluginRole("p.b", contracts.MessageData{Key: "b1"})
	collected := RolesOf([]*AtLeast{
		SharedAtLeast(EntryList(PluginRoleEntry(roleA))),
		PerPartyAtLeast(EntryList(PluginRoleEntry(roleB)), EntryList(PluginRoleEntry(roleA2))),
	})
	if len(collected) != 2 || collected[0].Name != "p.a" || collected[0].Label.Key != "a2" || collected[1].Name != "p.b" {
		t.Fatalf("RolesOf = %+v", collected)
	}
	merged := MergedRoles(
		[]RoleValue{{Name: "p.a", Label: contracts.MessageData{Key: "old"}}},
		[]RoleValue{{Name: "p.a", Label: contracts.MessageData{Key: "new"}}, {Name: "p.c", Label: contracts.MessageData{Key: "c"}}},
	)
	if len(merged) != 2 || merged[0].Label.Key != "new" || merged[1].Name != "p.c" {
		t.Fatalf("MergedRoles = %+v", merged)
	}
}

func TestRungTable(t *testing.T) {
	extraRole := NewPluginRole("acme.ops", contracts.MessageData{Key: "ops"})
	readReach, _ := ReachOf(SharedAtLeast(SingleRung(RungViewer)), "read")
	writeReach, _ := ReachOf(SharedAtLeast(SingleRung(RungParticipant)), "write")
	cfgReach, _ := ReachOf(PerPartyAtLeast(EntryList(RungEntry(RungEditor), PluginRoleEntry(extraRole)), SingleRung(RungAdmin)), "cfg")
	peopleOnlyBadReach, _ := ReachOf(PerPartyAtLeast(SingleRung(RungViewer), SingleRung(RungAdmin)), "bad")

	ticks := []TableTick{
		{Name: "read", For: things.TickForAll, AtLeast: readReach},
		{Name: "write", For: things.TickForAll, AtLeast: writeReach, Gives: []string{"read", "someMethod"}},
		{Name: "cfg", For: things.TickForAll, AtLeast: cfgReach, Gives: []string{"write"}},
	}
	table, err := RungTableOf(ticks, "acme.doc")
	if err != nil {
		t.Fatalf("RungTableOf error: %v", err)
	}
	// Viewer gets read only.
	if got := TicksAt(table, RungViewer, AudiencePeople); len(got) != 1 || !hasKey(got, "read") {
		t.Fatalf("viewer people ticks = %v", got)
	}
	// Participant gets write + closed read.
	if got := TicksAt(table, RungParticipant, AudienceAgents); len(got) != 2 || !hasKey(got, "write") || !hasKey(got, "read") {
		t.Fatalf("participant agents ticks = %v", got)
	}
	// Viewer with plugin role acme.ops gets cfg + write + read for people, NOT for agents.
	if got := TicksAt(table, RungViewer, AudiencePeople, "acme.ops"); len(got) != 3 || !hasKey(got, "cfg") || !hasKey(got, "write") {
		t.Fatalf("viewer+ops people ticks = %v", got)
	}
	if got := TicksAt(table, RungViewer, AudienceAgents, "acme.ops"); len(got) != 1 || hasKey(got, "cfg") {
		t.Fatalf("viewer+ops agents ticks = %v", got)
	}

	// Refuses one-audience tick with split atLeast.
	_, err = RungTableOf([]TableTick{
		{Name: "onlyPeople", For: things.TickForPeople, AtLeast: peopleOnlyBadReach},
	}, "acme.doc")
	if err == nil || !strings.Contains(err.Error(), "for people only") {
		t.Fatalf("expected one-audience error, got %v", err)
	}

	// Refuses tick giving a higher-rung tick (closure violation).
	_, err = RungTableOf([]TableTick{
		{Name: "read", For: things.TickForAll, AtLeast: readReach, Gives: []string{"write"}},
		{Name: "write", For: things.TickForAll, AtLeast: writeReach},
	}, "acme.doc")
	if err == nil || !strings.Contains(err.Error(), "a rung's ticks are closed") {
		t.Fatalf("expected closure error, got %v", err)
	}
}

func TestRoleAtWhoWins(t *testing.T) {
	type rowSpec struct {
		at, key string
		role    Role
		extras  []string
	}
	cases := []struct {
		name      string
		walk      []WalkStep
		rows      []rowSpec
		wantRole  Role
		wantAt    string
		wantKey   string
		wantExtra []string
	}{
		{
			name:     "own row at place",
			walk:     []WalkStep{{At: "child"}, {At: "pi"}},
			rows:     []rowSpec{{at: "child", key: "person/a", role: RoleEditor, extras: []string{"x"}}},
			wantRole: RoleEditor, wantAt: "child", wantKey: "person/a", wantExtra: []string{"x"},
		},
		{
			name: "own row overrides higher group above",
			walk: []WalkStep{{At: "child"}, {At: "pi"}},
			rows: []rowSpec{
				{at: "child", key: "person/a", role: RoleViewer},
				{at: "pi", key: "group/g1", role: RoleEditor},
			},
			wantRole: RoleViewer, wantAt: "child", wantKey: "person/a",
		},
		{
			name: "nearer group raises own row above and unions extras",
			walk: []WalkStep{{At: "child"}, {At: "pi"}},
			rows: []rowSpec{
				{at: "child", key: "group/g1", role: RoleEditor, extras: []string{"g-extra"}},
				{at: "pi", key: "person/a", role: RoleViewer, extras: []string{"own-extra"}},
			},
			wantRole: RoleEditor, wantAt: "child", wantKey: "group/g1", wantExtra: []string{"own-extra", "g-extra"},
		},
		{
			name: "nearer group never lowers own row above",
			walk: []WalkStep{{At: "child"}, {At: "pi"}},
			rows: []rowSpec{
				{at: "child", key: "group/g1", role: RoleViewer, extras: []string{"g-extra"}},
				{at: "pi", key: "person/a", role: RoleEditor, extras: []string{"own-extra"}},
			},
			wantRole: RoleEditor, wantAt: "pi", wantKey: "person/a", wantExtra: []string{"own-extra", "g-extra"},
		},
		{
			name: "own None blocks group rows below and above",
			walk: []WalkStep{{At: "leaf"}, {At: "mid"}, {At: "pi"}},
			rows: []rowSpec{
				{at: "leaf", key: "group/g1", role: RoleEditor},
				{at: "mid", key: "person/a", role: RoleNone},
				{at: "pi", key: "person/a", role: RoleEditor},
			},
			wantRole: RoleNone,
		},
		{
			name: "group None ends only that group",
			walk: []WalkStep{{At: "child"}, {At: "pi"}},
			rows: []rowSpec{
				{at: "child", key: "group/g1", role: RoleNone},
				{at: "pi", key: "group/g1", role: RoleEditor},
				{at: "pi", key: "group/g2", role: RoleParticipant},
			},
			wantRole: RoleParticipant, wantAt: "pi", wantKey: "group/g2",
		},
		{
			name: "Private stops non-admin rows above",
			walk: []WalkStep{{At: "priv", Private: true}, {At: "pi"}},
			rows: []rowSpec{
				{at: "pi", key: "person/a", role: RoleEditor},
			},
			wantRole: RoleNone,
		},
		{
			name: "Admin passes Private and None and carries no extras",
			walk: []WalkStep{{At: "priv", Private: true}, {At: "pi"}},
			rows: []rowSpec{
				{at: "priv", key: "person/a", role: RoleNone},
				{at: "pi", key: "group/g1", role: RoleAdmin, extras: []string{"ignored"}},
			},
			wantRole: RoleAdmin, wantAt: "pi", wantKey: "group/g1",
		},
		{
			name: "two groups at same step pick highest role and union extras",
			walk: []WalkStep{{At: "child"}, {At: "pi"}},
			rows: []rowSpec{
				{at: "child", key: "group/g1", role: RoleViewer, extras: []string{"e1"}},
				{at: "child", key: "group/g2", role: RoleEditor, extras: []string{"e2"}},
			},
			wantRole: RoleEditor, wantAt: "child", wantKey: "group/g2", wantExtra: []string{"e1", "e2"},
		},
	}

	parties := CallerParties{Own: "person/a", Groups: []string{"group/g1", "group/g2"}}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			table := make(map[RoleRowKey]RoleRowView)
			for _, r := range tc.rows {
				table[RoleRowKey{At: r.at, PartyKey: r.key}] = RoleRowView{Role: r.role, Extras: r.extras}
			}
			got := RoleAt(parties, tc.walk, func(at, partyKey string) (RoleRowView, bool) {
				v, ok := table[RoleRowKey{At: at, PartyKey: partyKey}]
				return v, ok
			})
			if got.Role != tc.wantRole {
				t.Fatalf("role = %s, want %s", got.Role, tc.wantRole)
			}
			if tc.wantAt != "" {
				if got.Decided == nil || got.Decided.At != tc.wantAt || got.Decided.PartyKey != tc.wantKey {
					t.Fatalf("decided = %+v, want {%s %s}", got.Decided, tc.wantAt, tc.wantKey)
				}
			}
			if !slices.Equal(got.Extras, tc.wantExtra) {
				t.Fatalf("extras = %v, want %v", got.Extras, tc.wantExtra)
			}
		})
	}
}

func TestThingRungRuleC(t *testing.T) {
	walk := HomeWalkOf("thg1", []WalkStep{{At: "ws1", Private: true}, {At: "pi"}})
	if len(walk) != 3 || walk[0].At != "thg1" || walk[0].Private {
		t.Fatalf("HomeWalkOf = %+v", walk)
	}

	// Home opening returns home answer verbatim.
	home := RoleAnswer{Role: RoleEditor, Extras: []string{"e1"}, Decided: &DecidingRow{At: "ws1", PartyKey: "person/a"}}
	side := ThingSideOf(home, nil)
	if got := ThingRole(side, OpenedAtHome()); got.Role != RoleEditor || !slices.Equal(got.Extras, []string{"e1"}) {
		t.Fatalf("home open = %+v", got)
	}

	// Below opening caps through at Participant and takes max with home.
	throughAdmin := RoleAnswer{Role: RoleAdmin, Extras: []string{"below-extra"}, Decided: &DecidingRow{At: "child", PartyKey: "person/a"}}
	sideViewer := ThingSideOf(RoleAnswer{Role: RoleViewer, Extras: []string{"home-extra"}, Decided: &DecidingRow{At: "ws1", PartyKey: "person/a"}}, nil)
	got := ThingRole(sideViewer, OpenedBelow(throughAdmin))
	if got.Role != RoleParticipant || !slices.Equal(got.Extras, []string{"home-extra"}) || got.Decided.At != "child" {
		t.Fatalf("below open capped = %+v", got)
	}

	// Home Editor beats capped Participant.
	got = ThingRole(side, OpenedBelow(throughAdmin))
	if got.Role != RoleEditor || got.Decided.At != "ws1" {
		t.Fatalf("home editor should beat below cap: %+v", got)
	}

	// thingNone removes access from below even when caller is Admin at child.
	noneSide := ThingSideOf(NoRole, []RoleRowView{{Role: RoleNone}})
	if !noneSide.ThingNone {
		t.Fatalf("expected ThingNone = true")
	}
	if got := ThingRole(noneSide, OpenedBelow(throughAdmin)); got.Role != RoleNone {
		t.Fatalf("expected RoleNone on thingNone, got %+v", got)
	}

	// No presence at child yields RoleNone even if home has Viewer.
	if got := ThingRole(sideViewer, OpenedBelow(NoRole)); got.Role != RoleNone {
		t.Fatalf("expected RoleNone without presence at child, got %+v", got)
	}
}

func TestCachesEntriesFiledBelowLabelsReadAll(t *testing.T) {
	c := OpenCaches()
	c.PutWorkspace(WorkspaceLine{Workspace: "pi", Kind: "pi.ws", Name: "Pi", Parent: NoParent, PathText: "pi/", ShowsThings: true})
	c.PutWorkspace(WorkspaceLine{Workspace: "p1", Kind: "pi.ws", Name: "Project", Parent: "pi", PathText: "pi/p1/", ShowsThings: true})
	c.PutWorkspace(WorkspaceLine{Workspace: "s1", Kind: "pi.session", Name: "Session One", Parent: "p1", PathText: "pi/p1/s1/", ShowsThings: true})
	c.PutPlace(PlaceLine{Workspace: "p1", Thing: "t1", Kind: "k.note"})
	c.PutSwitch(SwitchLine{Workspace: "p1", ItemKey: "thing/t2", Shown: false})
	c.PutPerson(PersonLine{Person: "u1", Name: "Alice", Owner: 1})
	c.PutGroup(GroupLine{Group: "g1", Name: "Team", ManagedBy: things.ManagedByPeople()})
	c.PutGroupMember(GroupMemberLine{Group: "g1", Person: "u1", SourceKey: "manual"})
	c.PutGroupMember(GroupMemberLine{Group: "g-missing", Person: "u1", SourceKey: "manual"})

	// EntriesOf & PersonOf.
	ent := EntriesOf(c, "p1")
	if ent == nil || ent.Things["t1"] != "k.note" || ent.Switches["thing/t2"] != false {
		t.Fatalf("EntriesOf = %+v", ent)
	}
	if EntriesOf(c, "missing") != nil {
		t.Fatalf("expected nil for missing workspace")
	}
	pe := PersonOf(c, "u1")
	if !pe.Owner || !slices.Equal(pe.Groups, []string{"group/g1"}) {
		t.Fatalf("PersonOf = %+v", pe)
	}

	// FiledBelow.
	fb := NewFiledBelow()
	fb.File("s1", c)
	if fb.Size() != 1 || !fb.Has("s1") || !fb.Within("s1", "pi") || !fb.Within("s1", "p1") || !fb.Within("s1", "s1") {
		t.Fatalf("FiledBelow state unexpected")
	}
	if _, ok := fb.Under("pi")["s1"]; !ok {
		t.Fatalf("expected s1 under pi")
	}
	fb.Unfile("s1")
	if fb.Size() != 0 || len(fb.Under("pi")) != 0 {
		t.Fatalf("expected empty after Unfile")
	}

	// Labels hidden-names rule.
	if lbl, ok := LabelOf(c, nil, things.PersonParty("u1")); !ok || lbl.Label != "Alice" || lbl.Unnamed {
		t.Fatalf("person label = %+v, %v", lbl, ok)
	}
	if lbl, ok := LabelOf(c, PresenceFunc(func(ws string) bool { return false }), things.AgentParty("s1")); !ok || !lbl.Unnamed || lbl.Label != "" {
		t.Fatalf("hidden agent label = %+v, %v", lbl, ok)
	}
	if lbl, ok := LabelOf(c, PresenceFunc(func(ws string) bool { return ws == "s1" }), things.AgentParty("s1")); !ok || lbl.Unnamed || lbl.Label != "Session One" {
		t.Fatalf("present agent label = %+v, %v", lbl, ok)
	}
	if _, ok := LabelOf(c, nil, things.PersonParty("gone")); ok {
		t.Fatalf("expected missing person to return ok=false")
	}

	// ReadAll pagination.
	pages := 0
	q := NamedQueryFunc[int, string](func(_ context.Context, _ string, _ int, after *string) (QueryPage[int], error) {
		pages++
		if after == nil {
			next := "p2"
			return QueryPage[int]{Items: []int{1, 2}, Next: &next}, nil
		}
		return QueryPage[int]{Items: []int{3}}, nil
	})
	all, err := ReadAll[int, string](context.Background(), q, "arg")
	if err != nil || pages != 2 || !slices.Equal(all, []int{1, 2, 3}) {
		t.Fatalf("ReadAll = %v, pages=%d, err=%v", all, pages, err)
	}
}

func hasKey(m map[string]struct{}, k string) bool {
	_, ok := m[k]
	return ok
}
