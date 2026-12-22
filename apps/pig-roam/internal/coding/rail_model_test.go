package coding

import (
	"context"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"testing"
	"weak"
)

// Synthetic fixtures mirroring upstream apps/p4/plugins/coding/fixtures/rail.ts
// and tests mirroring upstream apps/p4/plugins/coding/test/rail-model.test.ts.

const (
	fixPi          = "pi-root"
	fixProject     = "ws-pi"
	fixWebshop     = "ws-webshop"
	fixExperiments = "ws-experiments"
	fixFixDeploy   = "ws-fix-deploy"
	fixRateLimit   = "ws-rate-limit"
	fixLoose       = "ws-loose"
	fixDefaults    = "th-defaults"
	fixTools       = "th-tools"
	fixPlan        = "th-plan"
	fixAnthropic   = "th-anthropic"
	fixOpenAI      = "th-openai"
	fixHiddenNotes = "th-hidden"
	fixAgent       = "th-agent"

	fixKindProject  = "pi.coding.project"
	fixKindSession  = SessionWorkspaceKind
	fixKindDefaults = "pi.sessions.defaults"
	fixKindTools    = "pi.tools.coding"
	fixKindNotes    = "pi.notes.notes"
	fixKindProvider = "pi.providers.anthropic"
	fixKindOpenAI   = "pi.providers.openai"
	fixKindAgent    = "pi.sessions.agent"
	fixKindBoard    = "acme.boards.board"
	fixKindRoom     = "acme.boards.room"

	fixProviderIface = "pi.providers.model-provider"

	fixAppCoding = "pi.coding.app"
	fixAppBoard  = "acme.boards.app"
)

type recordedCall struct {
	act string
	arg any
}

type railFixture struct {
	inputs RailInputs
	calls  *[]recordedCall
}

func fixtureApps() *RegisteredApps {
	codingApp := RegisteredApp{App: fixAppCoding, Title: Message("app"), Icon: "CodingIcon", Listed: true}
	boardApp := RegisteredApp{App: fixAppBoard, Title: Message("app"), Icon: "BoardIcon", Listed: true}
	return &RegisteredApps{
		ByID: map[string]RegisteredApp{
			fixAppCoding: codingApp,
			fixAppBoard:  boardApp,
		},
		First: &codingApp,
	}
}

func newFixtureGrouping() *KindGrouping {
	kinds := map[string]KindView{
		fixKindDefaults: {Name: fixKindDefaults, Override: true},
		fixKindTools:    {Name: fixKindTools, Override: true},
		fixKindNotes:    {Name: fixKindNotes},
		fixKindAgent:    {Name: fixKindAgent},
		fixKindProvider: {Name: fixKindProvider, Implements: fixProviderIface},
		fixKindOpenAI:   {Name: fixKindOpenAI, Implements: fixProviderIface},
	}
	heading := &InterfaceHeading{
		InterfaceName: fixProviderIface,
		Title:         Message("app"),
		Icon:          "ProviderIcon",
	}
	return NewKindGrouping(KindGroupingInputs{
		Kinds: kinds,
		HeadingOf: func(kind string) *InterfaceHeading {
			if kinds[kind].Implements == fixProviderIface {
				return heading
			}
			return nil
		},
		KindTitle: func(kind string) string { return kind },
		KindIcon:  func(string) ComponentRef { return "KindIcon" },
		Text:      func(m MessageData) string { return m.Key },
	})
}

var (
	fixtureGrouping = newFixtureGrouping()
	pinnedSection   = CodingRailSection{ID: "acme.pins.pinned", Title: ptrMsg(Message("app")), Order: 20, Section: "Stub"}
	placesSection   = CodingRailSection{ID: "pi.coding.places", Order: 50, Section: "Stub"}
	boardRowLook    = CodingRailRow{
		Kind: fixKindBoard,
		Icon: "BoardIcon",
		Actions: []RailAction{{
			ID:    "acme.boards.clear",
			Title: Message("open"),
			Order: 60,
		}},
	}
	sendToBoardAction = RailAction{
		ID:    "acme.boards.send",
		Title: Message("open"),
		Order: 55,
		AppliesTo: func(row RailRow) bool {
			return row.Kind == RowKindWorkspace && row.WorkspaceKind == fixKindSession
		},
	}
)

func ptrMsg(m MessageData) *MessageData { return &m }
func ptrStr(s string) *string           { return &s }

func makeLevel(workspace string, path []string, edit func(*HeldLevel)) *HeldLevel {
	kind := fixKindProject
	if workspace == fixPi {
		kind = PiWorkspaceKind
	}
	lvl := &HeldLevel{
		Path:           path,
		Kind:           kind,
		Name:           workspace,
		OpensWithKnown: true,
		OpensWith:      nil,
		Present:        true,
		HasMakes:       true,
		Makes:          []string{fixKindNotes, fixKindSession},
		May:            &LevelMay{Rename: true, Move: true, Hide: true, Share: true},
		HasChildren:    true,
		Children:       []ChildRow{},
	}
	if edit != nil {
		edit(lvl)
	}
	return lvl
}

func makePlaceChild(ws, name string) ChildRow {
	return ChildRow{Workspace: ws, Kind: fixKindProject, Name: name, Presence: ChildPresence{Kind: PresencePresent}}
}

func makeSessionChild(ws, name string, touched int64) ChildRow {
	return ChildRow{Workspace: ws, Kind: fixKindSession, Name: name, Presence: ChildPresence{Kind: PresencePresent, TouchedAt: touched}}
}

func makeInertChild(ws, kind, name string) ChildRow {
	return ChildRow{Workspace: ws, Kind: kind, Name: name, Presence: ChildPresence{Kind: PresenceInert}}
}

func makeThingRow(id, kind, name string, from *string, edit func(*ManagedRow)) ManagedRow {
	r := ManagedRow{
		Thing:     id,
		Kind:      kind,
		Name:      name,
		From:      from,
		LetIn:     true,
		Available: true,
	}
	if edit != nil {
		edit(&r)
	}
	return r
}

func treeLevels() []*HeldLevel {
	expChild := makePlaceChild(fixExperiments, "Experiments")
	expChild.Kind = fixKindRoom
	return []*HeldLevel{
		makeLevel(fixPi, []string{fixPi}, func(l *HeldLevel) {
			l.OpensWith = &OpensWith{Kind: OpensWithApp, App: fixAppCoding}
			l.Children = []ChildRow{
				makePlaceChild(fixProject, "pi"),
				makeSessionChild(fixLoose, "Loose ends", 30),
				makePlaceChild(fixWebshop, "webshop"),
				expChild,
			}
		}),
		makeLevel(fixProject, []string{fixPi, fixProject}, func(l *HeldLevel) {
			l.Children = []ChildRow{
				makeSessionChild(fixFixDeploy, "Fix deploy", 20),
				makeSessionChild(fixRateLimit, "Rate limit", 10),
			}
		}),
		makeLevel(fixWebshop, []string{fixPi, fixWebshop}, func(l *HeldLevel) {
			l.HasChildren = false
			l.Children = nil
		}),
		makeLevel(fixExperiments, []string{fixPi, fixExperiments}, func(l *HeldLevel) {
			l.Kind = fixKindRoom
			l.OpensWith = &OpensWith{Kind: OpensWithApp, App: fixAppBoard}
			l.Children = []ChildRow{makeSessionChild("ws-board-work", "Board work", 3)}
		}),
	}
}

func buildFixture(
	lvls []*HeldLevel,
	expanded []string,
	switches RailSwitches,
	things map[string]*WholeHold[ManagedRow],
	sections []CodingRailSection,
	rows []CodingRailRow,
	actions []RailAction,
) railFixture {
	calls := &[]recordedCall{}
	levelMap := map[string]*HeldLevel{}
	for _, l := range lvls {
		ws := l.Path[len(l.Path)-1]
		if th, ok := things[ws]; ok {
			cp := *l
			cp.Things = th
			levelMap[ws] = &cp
		} else {
			levelMap[ws] = l
		}
	}
	expSet := map[string]bool{}
	for _, id := range expanded {
		expSet[id] = true
	}
	if sections == nil {
		sections = []CodingRailSection{placesSection}
	}
	sortedSections := slices.Clone(sections)
	slices.SortStableFunc(sortedSections, func(a, b CodingRailSection) int { return a.Order - b.Order })
	if rows == nil {
		rows = []CodingRailRow{{Kind: fixKindSession, Icon: "SessionIcon", Line: "SessionLine"}}
	}
	rowMap := map[string]CodingRailRow{}
	for _, r := range rows {
		rowMap[r.Kind] = r
	}
	act := RailActs{
		SetSwitches: func(s RailSwitches) { *calls = append(*calls, recordedCall{"setSwitches", s}) },
		Toggle:      func(ws string, open bool) { *calls = append(*calls, recordedCall{"toggle", ws}) },
		OpenMenu:    func(r *RailRow) { *calls = append(*calls, recordedCall{"openMenu", r}) },
		Navigate:    func(p string) { *calls = append(*calls, recordedCall{"navigate", p}) },
		CopyLink:    func(p string) error { *calls = append(*calls, recordedCall{"copyLink", p}); return nil },
		Rename: func(_ context.Context, r RailRow, _ string) error {
			*calls = append(*calls, recordedCall{"rename", r})
			return nil
		},
		Hide: func(_ context.Context, r RailRow, _ bool) error {
			*calls = append(*calls, recordedCall{"hide", r})
			return nil
		},
		Archive: func(_ context.Context, r RailRow) error {
			*calls = append(*calls, recordedCall{"archive", r})
			return nil
		},
		Remove: func(_ context.Context, r RailRow) error {
			*calls = append(*calls, recordedCall{"remove", r})
			return nil
		},
	}
	return railFixture{
		calls: calls,
		inputs: RailInputs{
			Root:       fixPi,
			Choice:     AppChoice{App: fixAppCoding},
			Sections:   sortedSections,
			Rows:       rowMap,
			Actions:    actions,
			IconOf:     func(string) ComponentRef { return "KindIcon" },
			Apps:       fixtureApps(),
			ThingName:  func(_, name string) string { return name },
			Grouping:   fixtureGrouping,
			AppTitle:   func(m MessageData) string { return m.Key },
			Switches:   switches,
			Levels:     levelMap,
			Expanded:   func(ws string) bool { return expSet[ws] },
			MenuLevels: map[string]*HeldLevel{},
			LinkHref:   func(p string) string { return p },
			Act:        act,
		},
	}
}

func fixtureTree() railFixture {
	return buildFixture(treeLevels(), []string{fixProject}, RailSwitches{}, nil, nil, nil, nil)
}

func fixtureThings() railFixture {
	lvls := append(treeLevels(), makeLevel(fixFixDeploy, []string{fixPi, fixProject, fixFixDeploy}, func(l *HeldLevel) {
		l.Kind = fixKindSession
		l.HasChildren = false
		l.Children = nil
		l.Things = &WholeHold[ManagedRow]{
			Kind: WholeHoldReady,
			Rows: []ManagedRow{makeThingRow(fixAgent, fixKindAgent, "Agent", nil, func(r *ManagedRow) { r.Fixed = true })},
		}
	}))
	return buildFixture(lvls, []string{fixProject, fixFixDeploy}, RailSwitches{ShowThings: true}, map[string]*WholeHold[ManagedRow]{
		fixProject: {
			Kind: WholeHoldReady,
			Rows: []ManagedRow{
				makeThingRow(fixDefaults, fixKindDefaults, "Defaults", nil, func(r *ManagedRow) { r.Fixed = true }),
				makeThingRow(fixPlan, fixKindNotes, "Release plan", nil, nil),
				makeThingRow(fixTools, fixKindTools, "Coding tools", ptrStr(fixPi), nil),
				makeThingRow(fixAnthropic, fixKindProvider, "Anthropic", ptrStr(fixPi), nil),
				makeThingRow(fixOpenAI, fixKindOpenAI, "OpenAI", ptrStr(fixPi), nil),
				makeThingRow(fixHiddenNotes, fixKindNotes, "Old notes", ptrStr(fixPi), func(r *ManagedRow) { r.Hidden = true }),
			},
		},
	}, nil, nil, nil)
}

func fixtureManagedRow() railFixture {
	return buildFixture(treeLevels(), []string{fixProject}, RailSwitches{ShowThings: true}, map[string]*WholeHold[ManagedRow]{
		fixProject: {
			Kind: WholeHoldReady,
			Rows: []ManagedRow{makeThingRow(fixPlan, fixKindNotes, "Release plan", nil, func(r *ManagedRow) { r.LetIn = false })},
		},
	}, nil, nil, nil)
}

func fixturePluginSection() railFixture {
	return buildFixture(
		treeLevels(),
		[]string{fixProject},
		RailSwitches{},
		nil,
		[]CodingRailSection{placesSection, pinnedSection},
		[]CodingRailRow{{Kind: fixKindSession, Icon: "SessionIcon", Line: "SessionLine"}, boardRowLook},
		[]RailAction{sendToBoardAction},
	)
}

func allLevelRows(l *LevelModel) []RailRow {
	out := make([]RailRow, 0, len(l.Sessions)+len(l.Older)+len(l.Places))
	out = append(out, l.Sessions...)
	out = append(out, l.Older...)
	out = append(out, l.Places...)
	return out
}

func levelIDs(m *RailModel, ws string) []string {
	rows := allLevelRows(m.Level(ws))
	ids := make([]string, len(rows))
	for i, r := range rows {
		if r.Kind == RowKindWorkspace {
			ids[i] = r.Workspace
		} else {
			ids[i] = r.Thing
		}
	}
	return ids
}

func rowAt(m *RailModel, at, ws string) RailRow {
	for _, r := range allLevelRows(m.Level(at)) {
		if r.Kind == RowKindWorkspace && r.Workspace == ws {
			return r
		}
	}
	panic("row not found: " + ws)
}

func menuIDs(m *RailModel, row RailRow) ([]string, bool) {
	menu := m.Menu(row)
	if menu.Kind == RowMenuLoading {
		return nil, false
	}
	out := make([]string, len(menu.Items))
	for i, item := range menu.Items {
		out[i] = item.ID
	}
	return out, true
}

func groupRowsFlat(groups []ThingGroup) []RailRow {
	var out []RailRow
	for _, g := range groups {
		out = append(out, g.Rows...)
	}
	return out
}

func TestRailModelLevels(t *testing.T) {
	t.Run("lists sessions newest first then places by name; empty root and fresh Pi", func(t *testing.T) {
		m := RailModelOf(fixtureTree().inputs)
		if !slices.Equal(levelIDs(m, fixPi), []string{fixLoose, fixExperiments, fixProject, fixWebshop}) {
			t.Fatalf("pi ids = %v", levelIDs(m, fixPi))
		}
		if !slices.Equal(levelIDs(m, fixProject), []string{fixFixDeploy, fixRateLimit}) {
			t.Fatalf("project ids = %v", levelIDs(m, fixProject))
		}
		if len(allLevelRows(m.Level(fixWebshop))) != 0 {
			t.Fatalf("webshop should have 0 rows")
		}

		empty := RailModelOf(buildFixture([]*HeldLevel{makeLevel(fixPi, []string{fixPi}, nil)}, nil, RailSwitches{}, nil, nil, nil, nil).inputs)
		if len(levelIDs(empty, fixPi)) != 0 {
			t.Fatalf("empty root should have 0 rows")
		}

		fresh := RailModelOf(buildFixture([]*HeldLevel{makeLevel(fixPi, []string{fixPi}, func(l *HeldLevel) {
			l.Children = []ChildRow{makeSessionChild(fixLoose, "Session", 1)}
		})}, nil, RailSwitches{}, nil, nil, nil, nil).inputs)
		if !slices.Equal(levelIDs(fresh, fixPi), []string{fixLoose}) {
			t.Fatalf("freshPi ids = %v", levelIDs(fresh, fixPi))
		}
	})

	t.Run("keeps level object identity while held level is unchanged", func(t *testing.T) {
		fx := fixtureTree()
		first := RailModelOf(fx.inputs).Level(fixProject)
		inputs2 := fx.inputs
		inputs2.Selected = fixFixDeploy
		second := RailModelOf(inputs2).Level(fixProject)
		if first != second {
			t.Fatalf("expected identical cached *LevelModel pointer")
		}
	})

	t.Run("many rows split into 5 recent + 35 older; inert row has no fold or menu", func(t *testing.T) {
		children := make([]ChildRow, 40)
		for i := range children {
			children[i] = makeSessionChild(fmt.Sprintf("ws-s%d", i), fmt.Sprintf("Session %d", i), int64(1000+i))
		}
		many := RailModelOf(buildFixture([]*HeldLevel{makeLevel(fixPi, []string{fixPi}, func(l *HeldLevel) {
			l.Children = children
		})}, nil, RailSwitches{}, nil, nil, nil, nil).inputs)
		lvl := many.Level(fixPi)
		if len(lvl.Sessions) != RecentSessions || len(lvl.Older) != 35 || lvl.Sessions[0].Workspace != "ws-s39" {
			t.Fatalf("many rows: recent=%d older=%d first=%s", len(lvl.Sessions), len(lvl.Older), lvl.Sessions[0].Workspace)
		}

		inert := RailModelOf(buildFixture([]*HeldLevel{
			makeLevel(fixPi, []string{fixPi}, func(l *HeldLevel) {
				l.Present = false
				l.Makes = []string{}
				l.Children = []ChildRow{makeInertChild(fixProject, fixKindProject, "pi")}
			}),
		}, nil, RailSwitches{}, nil, nil, nil, nil).inputs)
		way := rowAt(inert, fixPi, fixProject)
		if way.Presence.Kind != PresenceInert || inert.Folds(way) || inert.NewIn(way) {
			t.Fatalf("inert row checks failed")
		}
		if _, ok := inert.SettingsOf(way); ok {
			t.Fatalf("inert row should have no settings")
		}
		if ids, ready := menuIDs(inert, way); !ready || len(ids) != 0 {
			t.Fatalf("inert row menu = (%v, %v), want empty ready", ids, ready)
		}
	})
}

func TestRailModelThingsSectionsLooks(t *testing.T) {
	t.Run("groups things here and from above (override first, interface heading), counts above, separates hidden", func(t *testing.T) {
		m := RailModelOf(fixtureThings().inputs)
		th := m.Level(fixProject).Things
		if th == nil || th.Kind != LevelThingsReady {
			t.Fatalf("expected ready things, got %+v", th)
		}
		if len(th.Here) != 2 || th.Here[0].Group.Key != fixKindDefaults || th.Here[1].Group.Key != fixKindNotes {
			t.Fatalf("unexpected here groups: %+v", th.Here)
		}
		if len(th.Above) != 2 || th.Above[0].Group.Key != fixKindTools || th.Above[1].Group.Key != fixProviderIface || th.Above[1].Group.Kind != KindGroupKindInterface {
			t.Fatalf("unexpected above groups: %+v", th.Above)
		}
		if len(th.Above[1].Rows) != 2 || th.Above[1].Rows[0].Thing != fixAnthropic || th.Above[1].Rows[1].Thing != fixOpenAI {
			t.Fatalf("unexpected provider rows: %+v", th.Above[1].Rows)
		}
		if th.AboveCount != 3 {
			t.Fatalf("aboveCount = %d, want 3", th.AboveCount)
		}
		if len(th.Hidden) != 1 || th.Hidden[0].Thing != fixHiddenNotes {
			t.Fatalf("hidden = %+v", th.Hidden)
		}
	})

	t.Run("loading states, per-grouping cache, session folding with things switch", func(t *testing.T) {
		fx := fixtureThings()
		inputsNoGrouping := fx.inputs
		inputsNoGrouping.Grouping = nil
		if RailModelOf(inputsNoGrouping).Level(fixProject).Things.Kind != LevelThingsLoading {
			t.Fatalf("nil grouping should be loading")
		}
		if RailModelOf(fixtureTree().inputs).Level(fixProject).Things != nil {
			t.Fatalf("things off should give nil Things")
		}

		first := RailModelOf(fx.inputs).Level(fixProject)
		if RailModelOf(fx.inputs).Level(fixProject) != first {
			t.Fatalf("same grouping should hit cache")
		}
		inputsNewGrouping := fx.inputs
		inputsNewGrouping.Grouping = newFixtureGrouping()
		if RailModelOf(inputsNewGrouping).Level(fixProject) == first {
			t.Fatalf("new grouping pointer should rebuild level")
		}

		off := RailModelOf(fixtureTree().inputs)
		if off.Folds(rowAt(off, fixProject, fixFixDeploy)) || !off.Folds(rowAt(off, fixPi, fixProject)) {
			t.Fatalf("fold rules with things off failed")
		}
		on := RailModelOf(fx.inputs)
		if !on.Folds(rowAt(on, fixProject, fixFixDeploy)) {
			t.Fatalf("session should fold with things on")
		}
		own := on.Level(fixFixDeploy).Things
		if own == nil || own.Kind != LevelThingsReady || !own.Here[0].Rows[0].Fixed {
			t.Fatalf("expected fixed agent thing in session")
		}
	})

	t.Run("sections order, switch callback, and row looks", func(t *testing.T) {
		fx := fixturePluginSection()
		m := RailModelOf(fx.inputs)
		if len(m.Sections) != 2 || m.Sections[0].ID != pinnedSection.ID || m.Sections[1].ID != "pi.coding.places" {
			t.Fatalf("sections = %+v", m.Sections)
		}
		m.SetShowThings(true)
		if len(*fx.calls) != 1 || (*fx.calls)[0].act != "setSwitches" {
			t.Fatalf("calls = %+v", *fx.calls)
		}

		sessionLook := m.Look(rowAt(m, fixProject, fixFixDeploy))
		if sessionLook.IconKind != RowIconRow || sessionLook.Line == "" {
			t.Fatalf("session look = %+v", sessionLook)
		}
		projLook := m.Look(rowAt(m, fixPi, fixProject))
		if projLook.IconKind != RowIconKindDefault {
			t.Fatalf("project look = %+v", projLook)
		}
	})
}

func TestRailModelLinksAndOpensWith(t *testing.T) {
	t.Run("linkOf applies linkHref; unknown opensWith or tree-held missing level returns ok=false", func(t *testing.T) {
		fx := fixtureTree()
		fx.inputs.LinkHref = func(p string) string { return "https://shell.test/pi" + p }
		based := RailModelOf(fx.inputs)
		exp := rowAt(based, fixPi, fixExperiments)
		href, ok := based.HrefOf(exp)
		link, ok2 := based.LinkOf(exp)
		if !ok || !ok2 || link != "https://shell.test/pi"+href {
			t.Fatalf("linkOf mismatch: href=%q link=%q", href, link)
		}

		// Unknown opensWith -> no link, menu loading.
		cp := *fx.inputs.Levels[fixExperiments]
		cp.OpensWithKnown = false
		fx.inputs.Levels[fixExperiments] = &cp
		loading := RailModelOf(fx.inputs)
		if _, ok := loading.HrefOf(rowAt(loading, fixPi, fixExperiments)); ok {
			t.Fatalf("expected no href while opensWith unknown")
		}
		if _, ready := menuIDs(loading, rowAt(loading, fixPi, fixExperiments)); ready {
			t.Fatalf("expected loading menu while opensWith unknown")
		}

		// Deleted level that tree holds -> no link.
		delete(fx.inputs.Levels, fixExperiments)
		coming := RailModelOf(fx.inputs)
		if _, ok := coming.LinkOf(rowAt(coming, fixPi, fixExperiments)); ok {
			t.Fatalf("expected no link while tree is about to hold level")
		}
	})

	t.Run("Board place opens in Board; session, thing, and plain nested place below stay in coding", func(t *testing.T) {
		m := RailModelOf(fixtureTree().inputs)
		exp := rowAt(m, fixPi, fixExperiments)
		if href, _ := m.HrefOf(exp); href != "/w/pi-root/ws-experiments?app=acme.boards.app" {
			t.Fatalf("experiments href = %q", href)
		}
		if oi := m.OpensIn(exp); oi == nil || oi.App != fixAppBoard {
			t.Fatalf("experiments opensIn = %+v", oi)
		}

		belowSess := m.Level(fixExperiments).Sessions[0]
		if href, _ := m.HrefOf(belowSess); href != "/w/pi-root/ws-experiments/ws-board-work?app=pi.coding.app" || m.OpensIn(belowSess) != nil {
			t.Fatalf("session below Board should stay in coding: href=%q", href)
		}

		thingBelow := RailRow{
			Kind: RowKindThing, Workspace: "ws-board-work", Thing: "th-pinned", ThingKind: fixKindNotes,
			Name: "Pinned", LetIn: true, Path: []string{fixPi, fixExperiments, "ws-board-work"},
		}
		if href, _ := m.HrefOf(thingBelow); href != "/w/pi-root/ws-experiments/ws-board-work/t/th-pinned?app=pi.coding.app" || m.OpensIn(thingBelow) != nil {
			t.Fatalf("thing below Board should stay in coding: href=%q", href)
		}

		// View opensWith or unregistered app falls back to coding.
		for _, ow := range []*OpensWith{
			{Kind: OpensWithView, View: "pi.notes.notes"},
			{Kind: OpensWithApp, App: "gone.app"},
		} {
			fx := fixtureTree()
			cp := *fx.inputs.Levels[fixExperiments]
			cp.OpensWith = ow
			fx.inputs.Levels[fixExperiments] = &cp
			other := RailModelOf(fx.inputs)
			href, ok := other.HrefOf(exp)
			if !ok || !strings.HasSuffix(href, "?app=pi.coding.app") || other.OpensIn(exp) != nil {
				t.Fatalf("opensWith %+v should fall back to coding: href=%q", ow, href)
			}
		}

		// Held only in menuLevels still draws icon & link.
		fx := fixtureTree()
		heldExp := fx.inputs.Levels[fixExperiments]
		delete(fx.inputs.Levels, fixExperiments)
		fx.inputs.MenuLevels[fixExperiments] = heldExp
		menuM := RailModelOf(fx.inputs)
		if href, _ := menuM.HrefOf(exp); href != "/w/pi-root/ws-experiments?app=acme.boards.app" || menuM.OpensIn(exp) == nil {
			t.Fatalf("menuLevels row should use its opensWith")
		}
	})

	t.Run("one-shot Open in <App> and managed-only thing settings href", func(t *testing.T) {
		fx := fixtureTree()
		m := RailModelOf(fx.inputs)
		exp := rowAt(m, fixPi, fixExperiments)
		expMenu := m.Menu(exp)
		if expMenu.Kind != RowMenuReady || expMenu.Items[0].ID != "pi.coding.open-in" {
			t.Fatalf("expected Open in Coding on Board place, got %+v", expMenu)
		}
		// Project stays in coding -> no open-in.
		projIDs, _ := menuIDs(m, rowAt(m, fixPi, fixProject))
		if slices.Contains(projIDs, "pi.coding.open-in") {
			t.Fatalf("project should not have open-in")
		}

		// Session below Board -> Open in Board navigates with ?app=acme.boards.app.
		sess := m.Level(fixExperiments).Sessions[0]
		fx.inputs.MenuLevels["ws-board-work"] = makeLevel("ws-board-work", sess.Path, func(l *HeldLevel) {
			l.Kind = fixKindSession
			l.Makes = []string{}
		})
		opened := RailModelOf(fx.inputs)
		sm := opened.Menu(sess)
		if sm.Kind != RowMenuReady || sm.Items[0].ID != "pi.coding.open-in" {
			t.Fatalf("expected Open in Board on session below Board, got %+v", sm)
		}
		_ = sm.Items[0].Run(context.Background())
		lastCall := (*fx.calls)[len(*fx.calls)-1]
		if lastCall.act != "navigate" || lastCall.arg != "/w/pi-root/ws-experiments/ws-board-work?app=acme.boards.app" {
			t.Fatalf("unexpected navigate call: %+v", lastCall)
		}

		// Managed-only thing opens settings; let-in thing opens normally.
		managed := RailModelOf(fixtureManagedRow().inputs)
		mRow := groupRowsFlat(managed.Level(fixProject).Things.Here)[0]
		if href, _ := managed.HrefOf(mRow); href != "/w/pi-root/ws-pi/t/th-plan/-/~settings?app=pi.coding.app" {
			t.Fatalf("managed thing href = %q", href)
		}
		letIn := RailModelOf(fixtureThings().inputs)
		lRow := groupRowsFlat(letIn.Level(fixProject).Things.Here)[1]
		if href, _ := letIn.HrefOf(lRow); href != "/w/pi-root/ws-pi/t/th-plan?app=pi.coding.app" {
			t.Fatalf("letIn thing href = %q", href)
		}
	})
}

func TestRailModelMenusAndGC(t *testing.T) {
	t.Run("place menu, restricted ticks, session menu, root menu", func(t *testing.T) {
		fx := fixtureTree()
		m := RailModelOf(fx.inputs)
		got, ok := menuIDs(m, rowAt(m, fixPi, fixProject))
		want := []string{
			"pi.coding.new", "pi.coding.settings", "pi.coding.rename",
			"pi.coding.copy-link", "pi.coding.share", "pi.coding.move",
			"pi.coding.archive", "pi.coding.remove",
		}
		if !ok || !slices.Equal(got, want) {
			t.Fatalf("place menu = %v, want %v", got, want)
		}

		// Restricted ticks.
		projCP := *fx.inputs.Levels[fixProject]
		projCP.Makes = []string{}
		projCP.May = &LevelMay{Rename: false, Move: true, Hide: true, Share: false}
		piCP := *fx.inputs.Levels[fixPi]
		piCP.May = &LevelMay{Rename: true, Move: false, Hide: true, Share: true}
		fx.inputs.Levels[fixProject] = &projCP
		fx.inputs.Levels[fixPi] = &piCP
		restricted := RailModelOf(fx.inputs)
		got, _ = menuIDs(restricted, rowAt(restricted, fixPi, fixProject))
		if !slices.Equal(got, []string{"pi.coding.settings", "pi.coding.copy-link"}) {
			t.Fatalf("restricted menu = %v", got)
		}

		// Session waits for menuLevels.
		fx2 := fixtureTree()
		m2 := RailModelOf(fx2.inputs)
		sessRow := rowAt(m2, fixProject, fixFixDeploy)
		if _, ready := menuIDs(m2, sessRow); ready {
			t.Fatalf("session menu should be loading before menuLevels")
		}
		fx2.inputs.MenuLevels[fixFixDeploy] = makeLevel(fixFixDeploy, []string{fixPi, fixProject, fixFixDeploy}, func(l *HeldLevel) {
			l.Kind = fixKindSession
			l.Makes = []string{}
		})
		m2Open := RailModelOf(fx2.inputs)
		got, _ = menuIDs(m2Open, sessRow)
		wantSess := []string{"pi.coding.rename", "pi.coding.copy-link", "pi.coding.share", "pi.coding.move", "pi.coding.archive", "pi.coding.remove"}
		if !slices.Equal(got, wantSess) {
			t.Fatalf("session menu = %v, want %v", got, wantSess)
		}

		// Pi root: no Rename, no Share, no Move/Archive/Remove.
		rootRow := RailRow{
			Kind: RowKindWorkspace, Workspace: fixPi, WorkspaceKind: PiWorkspaceKind,
			Name: "Global", Path: []string{fixPi}, Presence: ChildPresence{Kind: PresencePresent},
		}
		got, _ = menuIDs(m2, rootRow)
		if !slices.Equal(got, []string{"pi.coding.new", "pi.coding.settings", "pi.coding.copy-link"}) {
			t.Fatalf("root menu = %v", got)
		}
	})

	t.Run("things menus, managed-only row, plugin actions order, and base item execution", func(t *testing.T) {
		m := RailModelOf(fixtureThings().inputs)
		th := m.Level(fixProject).Things
		hereRows := groupRowsFlat(th.Here)
		aboveRows := groupRowsFlat(th.Above)
		defaults, plan := hereRows[0], hereRows[1]
		tools, anthropic := aboveRows[0], aboveRows[1]
		hidden := th.Hidden[0]

		if got, _ := menuIDs(m, plan); !slices.Equal(got, []string{"pi.coding.settings", "pi.coding.rename", "pi.coding.move", "pi.coding.remove"}) {
			t.Fatalf("plan menu = %v", got)
		}
		if got, _ := menuIDs(m, defaults); !slices.Equal(got, []string{"pi.coding.settings", "pi.coding.rename"}) {
			t.Fatalf("fixed defaults menu = %v", got)
		}
		if got, _ := menuIDs(m, anthropic); !slices.Equal(got, []string{"pi.coding.settings", "pi.coding.hide"}) {
			t.Fatalf("anthropic menu = %v", got)
		}
		if got, _ := menuIDs(m, tools); !slices.Equal(got, []string{"pi.coding.settings", "pi.coding.hide"}) {
			t.Fatalf("override tools menu = %v", got)
		}
		hiddenMenu := m.Menu(hidden)
		if hiddenMenu.Kind != RowMenuReady || hiddenMenu.Items[1].Title.Key != "show" {
			t.Fatalf("hidden thing should show 'show' action, got %+v", hiddenMenu)
		}

		// Managed-only row: no move, still remove.
		managed := RailModelOf(fixtureManagedRow().inputs)
		mRow := groupRowsFlat(managed.Level(fixProject).Things.Here)[0]
		mIDs, _ := menuIDs(managed, mRow)
		if slices.Contains(mIDs, "pi.coding.move") || !slices.Contains(mIDs, "pi.coding.remove") {
			t.Fatalf("managed row menu = %v", mIDs)
		}

		// Plugin action sits before Delete on sessions only.
		fxP := fixturePluginSection()
		fxP.inputs.MenuLevels[fixFixDeploy] = makeLevel(fixFixDeploy, []string{fixPi, fixProject, fixFixDeploy}, func(l *HeldLevel) {
			l.Kind = fixKindSession
			l.Makes = []string{}
		})
		mP := RailModelOf(fxP.inputs)
		sessIDs, _ := menuIDs(mP, rowAt(mP, fixProject, fixFixDeploy))
		if slices.Index(sessIDs, sendToBoardAction.ID) != slices.Index(sessIDs, "pi.coding.remove")-1 {
			t.Fatalf("plugin action order wrong: %v", sessIDs)
		}
		projIDs, _ := menuIDs(mP, rowAt(mP, fixPi, fixProject))
		if slices.Contains(projIDs, sendToBoardAction.ID) {
			t.Fatalf("session-only plugin action should not appear on project")
		}

		// Running base items invokes RailActs.
		fxRun := fixtureTree()
		mRun := RailModelOf(fxRun.inputs)
		menu := mRun.Menu(rowAt(mRun, fixPi, fixProject))
		for _, item := range menu.Items {
			if item.ID == "pi.coding.archive" || item.ID == "pi.coding.settings" {
				_ = item.Run(context.Background())
			}
		}
		if len(*fxRun.calls) != 2 || (*fxRun.calls)[0].act != "navigate" || (*fxRun.calls)[1].act != "archive" {
			t.Fatalf("unexpected run calls: %+v", *fxRun.calls)
		}

		// newIn and settingsOf.
		if !mRun.NewIn(rowAt(mRun, fixPi, fixProject)) || mRun.NewIn(rowAt(mRun, fixProject, fixFixDeploy)) {
			t.Fatalf("newIn rules failed")
		}
		if got, ok := mRun.SettingsOf(rowAt(mRun, fixPi, fixProject)); !ok || got != "/w/pi-root/ws-pi/-/~settings?app=pi.coding.app" {
			t.Fatalf("settingsOf project = (%q, %v)", got, ok)
		}
		if _, ok := mRun.SettingsOf(rowAt(mRun, fixProject, fixFixDeploy)); ok {
			t.Fatalf("session should have no settingsOf")
		}
	})

	t.Run("level cache does not retain dropped HeldLevels", func(t *testing.T) {
		var wp weak.Pointer[HeldLevel]
		func() {
			fx := fixtureThings()
			m := RailModelOf(fx.inputs)
			m.Level(fixProject)
			wp = weak.Make(fx.inputs.Levels[fixProject])
		}()
		for i := 0; i < 10 && wp.Value() != nil; i++ {
			runtime.GC()
		}
		if wp.Value() != nil {
			t.Fatalf("expected cached HeldLevel to be collectible by GC")
		}
	})
}
