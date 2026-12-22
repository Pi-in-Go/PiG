package things

import (
	"slices"
	"testing"

	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

func buildTestLookup(t *testing.T) (*RegistryKindsLookup, *ThingKind, *ThingKind, *ThingKind) {
	t.Helper()
	board := mustDefineThing(t, "test.board", ThingDeclaration{
		Version: 1,
		Makers:  MakersAnyone,
		State:   map[string]contracts.Schema{"title": contracts.Str()},
		Ticks: map[string]TickDeclaration{
			"read":  {Label: testLabel("read")},
			"write": {Label: testLabel("write"), Gives: []string{"read"}},
			"draw":  {Label: testLabel("draw")},
			"bash":  {Label: testLabel("bash"), For: TickForAgents},
		},
		DefaultTicks: DefaultTicks{
			Everyone: []string{"read"},
			Agents:   []string{"read"},
			Guests:   []string{"read"},
		},
	})
	nearest := mustDefineThing(t, "test.config", ThingDeclaration{
		Version:  1,
		Makers:   MakersPeople,
		Stacking: StackingNearest,
		Ticks: map[string]TickDeclaration{
			"use": {Label: testLabel("use")},
		},
		DefaultTicks: DefaultTicks{Everyone: []string{"use"}},
	})
	agentOnly := mustDefineThing(t, "test.bot", ThingDeclaration{
		Version: 1,
		Makers:  MakersPlugin,
		Ticks: map[string]TickDeclaration{
			"run": {Label: testLabel("run"), For: TickForAgents},
		},
	})
	lookup := &RegistryKindsLookup{
		Kinds: map[string]*KindInfo{
			board.Name:     &board.Info,
			nearest.Name:   &nearest.Info,
			agentOnly.Name: &agentOnly.Info,
		},
	}
	return lookup, board, nearest, agentOnly
}

// Ports apps/p4/plugins/things/test/rules.test.ts.
func TestAccessRulesAndTicks(t *testing.T) {
	lookup, board, nearest, agentOnly := buildTestLookup(t)

	t.Run("GONE propagation", func(t *testing.T) {
		own := WorkspaceEntries{Workspace: "w1", Kind: WorkspaceKindPlain, Name: "W1", Parent: "missing", ShowsThings: true, ShowsPeople: true}
		acc := AccessHere(GoneAccess, own, lookup, OwnHereOf("w1", nil, lookup))
		if !acc.Gone || len(acc.Things) != 0 || len(acc.Present) != 0 || acc.Own != nil {
			t.Fatalf("expected GONE propagation, got %+v", acc)
		}
	})

	t.Run("giving below link ignored, withholding applies at and below", func(t *testing.T) {
		pi := WorkspaceEntries{
			Workspace:   "pi",
			Kind:        WorkspaceKindPi,
			Name:        "Pi",
			ShowsThings: true,
			ShowsPeople: true,
			Links:       map[string]string{"t1": board.Name},
			Members:     map[string]bool{"person/ada": true},
			Ticks: []TickEntry{
				{Thing: "t1", PartyKey: EveryoneKey, Audience: AudiencePeople, Tick: "write", Gives: true},
				{Thing: "t1", PartyKey: AgentsKey, Audience: AudienceAgents, Tick: "bash", Gives: true},
			},
		}
		piAcc := AccessHere(AboveTheRoot, pi, lookup, OwnHereOf("pi", nil, lookup))

		// Child tries to give draw below link (ignored) and withholds bash on Agents (vetoes).
		child := WorkspaceEntries{
			Workspace:   "c1",
			Kind:        WorkspaceKindPlain,
			Name:        "Child",
			Parent:      "pi",
			ShowsThings: true,
			ShowsPeople: true,
			Members:     map[string]bool{"agent/s1": true},
			Ticks: []TickEntry{
				{Thing: "t1", PartyKey: EveryoneKey, Audience: AudiencePeople, Tick: "draw", Gives: true},
				{Thing: "t1", PartyKey: AgentsKey, Audience: AudienceAgents, Tick: "bash", Gives: false},
			},
		}
		childAcc := AccessHere(piAcc, child, lookup, OwnHereOf("c1", nil, lookup))

		// Ada gets write + read (closure of write -> read), NOT draw.
		adaCounted := PersonCounts(childAcc, "person/ada", PersonEntries{})
		ans := AnswerOf(childAcc.Things["t1"], adaCounted, lookup, 1, "Board")
		if ans == nil || !slices.Equal(ans.Ticks, []string{"read", "write"}) {
			t.Fatalf("ada ticks = %+v", ans)
		}

		// Agent s1 has bash vetoed by Agents row -> no ticks left -> nil (Decision 146).
		agCounted := AgentCounts(childAcc, "agent/s1")
		if ans := AnswerOf(childAcc.Things["t1"], agCounted, lookup, 1, "Board"); ans != nil {
			t.Fatalf("expected nil after Agents veto, got %+v", ans)
		}
	})

	t.Run("person hidden by switch hides across all routes until re-added below", func(t *testing.T) {
		pi := WorkspaceEntries{
			Workspace:   "pi",
			Kind:        WorkspaceKindPi,
			ShowsThings: true,
			ShowsPeople: true,
			Members:     map[string]bool{"person/ada": true, "group/g1": true},
		}
		piAcc := AccessHere(AboveTheRoot, pi, lookup, OwnHereOf("pi", nil, lookup))

		hide := WorkspaceEntries{
			Workspace:   "w1",
			Kind:        WorkspaceKindPlain,
			Parent:      "pi",
			ShowsThings: true,
			ShowsPeople: true,
			Switches:    map[string]bool{"person/ada": false},
		}
		hideAcc := AccessHere(piAcc, hide, lookup, OwnHereOf("w1", nil, lookup))
		adaEntries := PersonEntries{Groups: []PersonGroupEntry{{PartyKey: "group/g1"}}}
		if c := PersonCounts(hideAcc, "person/ada", adaEntries); len(c.Parties) != 0 {
			t.Fatalf("hidden person should count as Nobody even with group, got %+v", c)
		}

		// Re-added in descendant un-hides Ada.
		readd := WorkspaceEntries{
			Workspace:   "w2",
			Kind:        WorkspaceKindPlain,
			Parent:      "w1",
			ShowsThings: true,
			ShowsPeople: true,
			Members:     map[string]bool{"person/ada": true},
		}
		readdAcc := AccessHere(hideAcc, readd, lookup, OwnHereOf("w2", nil, lookup))
		if c := PersonCounts(readdAcc, "person/ada", adaEntries); len(c.Parties) == 0 {
			t.Fatal("re-added person should be present again")
		}
	})

	t.Run("Guests group capped by Everyone and does not see people", func(t *testing.T) {
		ws := WorkspaceEntries{
			Workspace:   "w1",
			Kind:        WorkspaceKindPlain,
			ShowsThings: true,
			ShowsPeople: true,
			Links:       map[string]string{"t1": board.Name},
			Members:     map[string]bool{"group/guests": true},
			Ticks: []TickEntry{
				// Everyone gets write (which implies read via closure).
				{Thing: "t1", PartyKey: EveryoneKey, Audience: AudiencePeople, Tick: "write", Gives: true},
				// Guests explicitly given draw (not in Everyone -> capped out!).
				{Thing: "t1", PartyKey: "group/guests", Audience: AudiencePeople, Tick: "draw", Gives: true},
			},
		}
		acc := AccessHere(AboveTheRoot, ws, lookup, OwnHereOf("w1", nil, lookup))
		guestEntries := PersonEntries{Groups: []PersonGroupEntry{{PartyKey: "group/guests", Outside: true, Guests: true}}}
		counted := PersonCounts(acc, "person/guest1", guestEntries)
		if SeesPeople(counted) {
			t.Fatal("guest should not see people")
		}
		ans := AnswerOf(acc.Things["t1"], counted, lookup, 0, "Board")
		if ans == nil || !slices.Equal(ans.Ticks, []string{"read"}) {
			t.Fatalf("guest ticks should be capped to [read], got %+v", ans)
		}
	})

	t.Run("nearest stacking hides ancestor things of same kind", func(t *testing.T) {
		pi := WorkspaceEntries{
			Workspace:   "pi",
			Kind:        WorkspaceKindPi,
			ShowsThings: true,
			ShowsPeople: true,
			Links:       map[string]string{"cfg1": nearest.Name},
		}
		piAcc := AccessHere(AboveTheRoot, pi, lookup, OwnHereOf("pi", nil, lookup))
		child := WorkspaceEntries{
			Workspace:   "c1",
			Kind:        WorkspaceKindPlain,
			Parent:      "pi",
			ShowsThings: true,
			ShowsPeople: true,
			Links:       map[string]string{"cfg2": nearest.Name},
		}
		childAcc := AccessHere(piAcc, child, lookup, OwnHereOf("c1", nil, lookup))
		if _, hasOld := childAcc.Things["cfg1"]; hasOld {
			t.Fatal("nearest stacking should drop ancestor cfg1")
		}
		if _, hasNew := childAcc.Things["cfg2"]; !hasNew {
			t.Fatal("nearest stacking should keep local cfg2")
		}
	})

	t.Run("owner routes: people ticks only, manageTicks never withheld from owner", func(t *testing.T) {
		// Agent-only kind gives owner nil.
		if ans := OwnerAnswer(agentOnly.Name, lookup, 0, "Bot", nil); ans != nil {
			t.Fatalf("owner should not get agent-only kind, got %+v", ans)
		}
		// Board gives owner all people/all ticks (draw, read, write), excluding bash (agents-only).
		ans := OwnerAnswer(board.Name, lookup, 0, "Board", map[string]bool{"draw": true})
		if ans == nil || !slices.Equal(ans.Ticks, []string{"read", "write"}) {
			t.Fatalf("owner board ticks = %+v", ans)
		}
		// Workspace own answer: withholding manageTicks from owner has no effect.
		ownAns := OwnerOwnAnswer(WorkspaceKindName, lookup, "Pi", map[string]bool{TickManageTicks: true, TickHide: true})
		if !slices.Contains(ownAns.Ticks, TickManageTicks) || slices.Contains(ownAns.Ticks, TickHide) {
			t.Fatalf("owner workspace ticks = %v", ownAns.Ticks)
		}
	})

	t.Run("workspace own presence admits counted caller with zero ticks", func(t *testing.T) {
		ws := WorkspaceEntries{
			Workspace:   "w1",
			Kind:        WorkspaceKindPlain,
			ShowsThings: true,
			ShowsPeople: true,
			Members:     map[string]bool{"person/ada": true},
		}
		acc := AccessHere(AboveTheRoot, ws, lookup, OwnHereOf("w1", nil, lookup))
		counted := PersonCounts(acc, "person/ada", PersonEntries{})
		ans := OwnAnswerOf(acc.Own, counted, lookup, nil, "W1")
		if ans == nil || len(ans.Ticks) != 0 {
			t.Fatalf("expected admitted with zero ticks, got %+v", ans)
		}
	})
}

// Ports apps/p4/plugins/things/test/makes.test.ts.
func TestMakesRules(t *testing.T) {
	machine := mustDefineInterface(t, "test.machine", InterfaceDeclaration{
		Version: 1,
		State:   map[string]contracts.Schema{"status": contracts.OneOf("ready", "unavailable")},
		Ticks:   map[string]TickDeclaration{"use": {Label: testLabel("use"), For: TickForAgents}},
	})
	device := mustDefineThing(t, "test.device", ThingDeclaration{Implements: machine, Version: 1, Makers: MakersAnyone})
	ssh := mustDefineThing(t, "test.ssh", ThingDeclaration{Implements: machine, Version: 1, Makers: MakersPeople})
	board := mustDefineThing(t, "test.board", ThingDeclaration{
		Version: 1,
		Makers:  MakersAnyone,
		Ticks:   map[string]TickDeclaration{"read": {Label: testLabel("read")}},
	})
	tools := mustDefineThing(t, "test.tools", ThingDeclaration{
		Version: 1,
		Makers:  MakersPlugin,
		Ticks:   map[string]TickDeclaration{"use": {Label: testLabel("use")}},
	})
	leafKind, err := DefineWorkspace("test.leaf", WorkspaceKindInfo{Leaf: true, Makers: MakersAnyone})
	if err != nil {
		t.Fatal(err)
	}
	areaKind, err := DefineWorkspace("test.area", WorkspaceKindInfo{Leaf: false, Makers: MakersPeople, MadeIn: []string{WorkspaceKindPi}})
	if err != nil {
		t.Fatal(err)
	}

	kinds := map[string]*KindInfo{
		device.Name: &device.Info,
		ssh.Name:    &ssh.Info,
		board.Name:  &board.Info,
		tools.Name:  &tools.Info,
	}
	wsKinds := DefaultWorkspaceKinds()
	wsKinds[leafKind.Name] = leafKind
	wsKinds[areaKind.Name] = areaKind
	cat := CatalogOf(kinds, wsKinds, OwnerHistories{})

	ada := Counted{Parties: []string{"person/ada", EveryoneKey}, Plain: []string{"person/ada", EveryoneKey}, Named: "person/ada"}

	// Interface Make tick covers both implementing kinds.
	got := MakesOf(MakeRows{
		Given: map[string]map[string]bool{EveryoneKey: {MakeTick(machine.Name): true}},
	}, ada, MakerPerson, WorkspaceKindPlain, cat, nil)
	if !slices.Equal(got, []string{device.Name, ssh.Name}) {
		t.Fatalf("interface make tick = %v", got)
	}

	// Exact kind withheld under interface drops only that kind.
	got = MakesOf(MakeRows{
		Given:    map[string]map[string]bool{EveryoneKey: {MakeTick(machine.Name): true}},
		Withheld: map[string]map[string]bool{EveryoneKey: {MakeTick(ssh.Name): true}},
	}, ada, MakerPerson, WorkspaceKindPlain, cat, nil)
	if !slices.Equal(got, []string{device.Name}) {
		t.Fatalf("withheld exact under interface = %v", got)
	}

	// Named withholding blocks across all routes.
	got = MakesOf(MakeRows{
		Given:    map[string]map[string]bool{EveryoneKey: {MakeAny: true}},
		Withheld: map[string]map[string]bool{"person/ada": {MakeAny: true}},
	}, ada, MakerPerson, WorkspaceKindPlain, cat, nil)
	if len(got) != 0 {
		t.Fatalf("named withholding should block all, got %v", got)
	}

	// Leaf workspace holds no workspaces (neither plain nor leaf).
	got = MakesOf(MakeRows{
		Given: map[string]map[string]bool{EveryoneKey: {MakeAny: true}},
	}, ada, MakerPerson, leafKind.Name, cat, nil)
	if MayMake(got, WorkspaceKindPlain) || MayMake(got, leafKind.Name) {
		t.Fatalf("leaf workspace should not offer workspace kinds, got %v", got)
	}

	// madeIn restricts areaKind to Pi only.
	if !MayMake(cat.OwnerMakes(WorkspaceKindPi), areaKind.Name) {
		t.Fatal("areaKind should be creatable in Pi")
	}
	if MayMake(cat.OwnerMakes(WorkspaceKindPlain), areaKind.Name) {
		t.Fatal("areaKind should not be creatable in Plain")
	}

	// Agent cannot make MakersPeople kinds (ssh, plain, area) or MakersPlugin kinds (tools, pi).
	agent := Counted{Parties: []string{"agent/s1", AgentsKey}, Plain: []string{"agent/s1", AgentsKey}, Named: "agent/s1", Agent: true}
	got = MakesOf(MakeRows{
		Given: map[string]map[string]bool{AgentsKey: {MakeAny: true}},
	}, agent, MakerAgent, WorkspaceKindPlain, cat, nil)
	if !slices.Equal(got, []string{board.Name, device.Name, leafKind.Name}) {
		t.Fatalf("agent makes = %v", got)
	}
}
