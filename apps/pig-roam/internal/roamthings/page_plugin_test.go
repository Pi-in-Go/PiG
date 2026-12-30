package roamthings

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
)

func strPtr(s string) *string { return &s }
func boolPtr(b bool) *bool    { return &b }
func rolePtr(r Role) *Role    { return &r }

func TestMoveOptionsAndMoveRead(t *testing.T) {
	opts := []MoveOption{
		{
			Kinds: []string{"pi.session"},
			Offer: func(_ context.Context, args MoveOfferArgs) (*MoveOffer, error) {
				return &MoveOffer{Label: contracts.MessageData{Key: "moveDir"}, ByDefault: true}, nil
			},
		},
		{
			Kinds: []string{"pi.other"},
			Offer: func(_ context.Context, _ MoveOfferArgs) (*MoveOffer, error) {
				t.Fatalf("should not call non-matching kind")
				return nil, nil
			},
		},
	}

	released := false
	opener := func(_ context.Context, _ string) (MoveWorkspaceHandle, error) {
		return MoveWorkspaceHandle{
			HasMove: true,
			MoveReport: func(_ context.Context, _, _ string) (MoveReportSummary, error) {
				return MoveReportSummary{}, nil
			},
			MoveWorkspace: func(_ context.Context, _, _ string) error { return nil },
			MoveThing:     func(_ context.Context, _, _ string) error { return nil },
			Release:       func() { released = true },
		}, nil
	}
	res, err := ReadMoveReport(context.Background(), opener, opts, MoveTarget{Parent: "p1", Workspace: "s1", Kind: "pi.session", To: "p2"})
	if err != nil || !released || len(res.Offers) != 1 || !TakesNothing(res.Report) {
		t.Fatalf("ReadMoveReport = %+v, released=%v, err=%v", res, released, err)
	}
	// Without Move tick -> forbidden.
	if _, err := MoveIn(MoveWorkspaceHandle{HasMove: false}); !IsCode(err, CodeForbidden) {
		t.Fatalf("expected forbidden without Move tick, got %v", err)
	}
	// MayGo checks registered moved kind, dest Move, dest != parent, dest non-leaf.
	kinds := map[string]WorkspaceKindLeafView{
		"pi.proj":    {Leaf: false},
		"pi.session": {Leaf: true},
	}
	if !MayGo(kinds, MovedWorkspaceInfo{Kind: "pi.session", Parent: "p1"}, MoveDestinationInfo{Workspace: "p2", Kind: "pi.proj", Move: true}) {
		t.Fatalf("expected MayGo true")
	}
	if MayGo(kinds, MovedWorkspaceInfo{Kind: "pi.session", Parent: "p1"}, MoveDestinationInfo{Workspace: "p1", Kind: "pi.proj", Move: true}) {
		t.Fatalf("expected MayGo false for same parent")
	}
	if MayGo(kinds, MovedWorkspaceInfo{Kind: "pi.session", Parent: "p1"}, MoveDestinationInfo{Workspace: "s2", Kind: "pi.session", Move: true}) {
		t.Fatalf("expected MayGo false for leaf destination")
	}
}

func TestOnePerPlaceAndOverrideStatesAndTrackers(t *testing.T) {
	// OnePerPlaceStateOf.
	rows := []ThingListRow{
		{Thing: "t-pi", Kind: "k.agents", From: strPtr("pi"), LetIn: true},
		{Thing: "t-hid", Kind: "k.agents", From: strPtr("p1"), Hidden: true, LetIn: true},
		{Thing: "t-here", Kind: "k.agents", From: nil, LetIn: true},
	}
	opp := OnePerPlaceStateOf(rows, "k.agents", []string{"k.agents"}, PlaceActionFlags{Move: true, Hide: true})
	if opp.Here == nil || opp.Here.Thing != "t-here" || len(opp.Above) != 1 || len(opp.HiddenAbove) != 1 || opp.Add || !opp.Remove || !opp.Hide {
		t.Fatalf("OnePerPlaceStateOf = %+v", opp)
	}
	oppEmpty := OnePerPlaceStateOf(nil, "k.agents", []string{"k.agents"}, PlaceActionFlags{})
	if !oppEmpty.Add || oppEmpty.Remove {
		t.Fatalf("empty OnePerPlaceStateOf = %+v", oppEmpty)
	}

	// OverrideStateOf: from above -> prefilled from nearest shown; managed-only here still allows UseAbove while readable above applies.
	ovRows := []ThingListRow{
		{Thing: "d-pi", Kind: "k.def", From: strPtr("pi"), LetIn: true},
		{Thing: "d-p1-hid", Kind: "k.def", From: strPtr("p1"), Hidden: true, LetIn: true},
		{Thing: "d-here-bare", Kind: "k.def", From: nil, LetIn: false},
	}
	ov := OverrideStateOf(ovRows, "k.def", []string{"k.def"}, PlaceActionFlags{Move: true, Hide: true})
	if ov.InEffect == nil || ov.InEffect.Thing != "d-pi" || ov.Here || ov.Overrides == nil || *ov.Overrides != "d-pi" {
		t.Fatalf("OverrideStateOf inEffect = %+v", ov)
	}
	if ov.Mine == nil || ov.Mine.Thing != "d-here-bare" || !ov.UseAbove || ov.ChangeHere || len(ov.HiddenAbove) != 1 || ov.After.Thing != "d-pi" {
		t.Fatalf("OverrideStateOf actions = %+v", ov)
	}

	// OverriddenStartTracker: latches first ready value, stays fixed on later denial; initial denial falls back to first.
	tr := NewOverriddenStartTracker("default")
	if s := tr.Update(OverriddenSourceLoading, nil); s.HasStart {
		t.Fatalf("loading should not latch")
	}
	v := "loaded-from-above"
	if s := tr.Update(OverriddenSourceReady, &v); !s.HasStart || *s.Start != "loaded-from-above" {
		t.Fatalf("ready should latch value: %+v", s)
	}
	if s := tr.Update(OverriddenSourceDenied, nil); !s.HasStart || *s.Start != "loaded-from-above" {
		t.Fatalf("subsequent denial must preserve latched start: %+v", s)
	}
	trDenied := NewOverriddenStartTracker("fallback")
	if s := trDenied.Update(OverriddenSourceDenied, nil); !s.HasStart || *s.Start != "fallback" {
		t.Fatalf("initial denial must latch fallback: %+v", s)
	}

	// MakeStateTracker.
	calls := 0
	mst := NewMakeStateTracker(func(MakeState[string]) { calls++ })
	mst.Update(func() MakeState[string] { return MakeState[string]{Ready: true, Input: "a"} }, "a", 1)
	mst.Update(func() MakeState[string] { return MakeState[string]{Ready: true, Input: "a"} }, "a", 1)
	mst.Update(func() MakeState[string] { return MakeState[string]{Ready: true, Input: "b"} }, "b", 1)
	if calls != 2 {
		t.Fatalf("MakeStateTracker calls = %d, want 2", calls)
	}
}

func TestRecommendedPiSettingsMakeElsewhereKindGroupsAndRegistries(t *testing.T) {
	// Recommended.
	byPlace := ByPlace([]RecommendedEntry{
		{Place: "pi.proj", App: "coding.app", Kinds: []string{"pi.session", "k.mcp"}},
		{Place: "pi.proj", Kinds: []string{"k.mcp", "k.note"}},
	})
	got := RecommendedAt(byPlace, "pi.proj", "coding.app", []string{"pi.session", "k.note", "k.mcp"})
	if !slices.Equal(got, []string{"pi.session", "k.mcp", "k.note"}) {
		t.Fatalf("RecommendedAt coding.app = %v", got)
	}
	gotOther := RecommendedAt(byPlace, "pi.proj", "other.app", []string{"pi.session", "k.note", "k.mcp"})
	if !slices.Equal(gotOther, []string{"k.mcp", "k.note"}) {
		t.Fatalf("RecommendedAt other.app = %v", gotOther)
	}

	// PiSettingsOf.
	ps := PiSettingsOf([]PiSetting{{Key: "b", Order: 10}, {Key: "a", Order: 10}, {Key: "z", Order: 1}})
	if ps[0].Key != "z" || ps[1].Key != "a" || ps[2].Key != "b" {
		t.Fatalf("PiSettingsOf = %+v", ps)
	}

	// MakeElsewhere ByKind: first wins.
	me := ByKind([]MakeElsewhereEntry{{Kind: "pi.session"}, {Kind: "pi.session"}})
	if len(me) != 1 {
		t.Fatalf("ByKind = %+v", me)
	}

	// KindGrouping & GroupRows: override (0) < onePerPlace (1) < other (2), then by title.
	modelHeading := &InterfaceHeading{Interface: things.InterfaceIdentity{Name: "pi.model"}, Title: contracts.MessageData{Key: "Models"}, Icon: "M"}
	grouping := NewKindGrouping(KindGroupingInputs{
		Kinds: map[string]AdvertisedKindView{
			"k.def":  {Override: true},
			"k.opp":  {OnePerPlace: true},
			"k.llm1": {},
			"k.llm2": {},
		},
		HeadingOf: func(kind string) *InterfaceHeading {
			if kind == "k.llm1" || kind == "k.llm2" {
				return modelHeading
			}
			return nil
		},
		KindTitle: func(kind string) string { return kind },
		Text:      func(m contracts.MessageData) string { return m.Key },
	})
	grouped := GroupRows([]string{"k.llm1", "k.opp", "k.llm2", "k.def"}, func(s string) string { return s }, grouping)
	if len(grouped) != 3 || grouped[0].Group.Key != "k.def" || grouped[1].Group.Key != "k.opp" || grouped[2].Group.Key != "pi.model" || len(grouped[2].Rows) != 2 {
		t.Fatalf("GroupRows = %+v", grouped)
	}

	// PageHolds & PageRegistries.
	var conflicts []registries.RegistryConflict
	pr := ComposePageRegistries(PageRegistryInputs{
		ThingPages: registries.RegistryTable[[]ThingPage]{
			{Plugin: "p1", Value: []ThingPage{{Kind: "k.a"}}},
			{Plugin: "p2", Value: []ThingPage{{Kind: "k.a"}}},
		},
		PageHolds: []PageHoldContribution{{Plugin: "p1", Holds: []string{"HoldA", "HoldB"}}},
	}, func(c registries.RegistryConflict) { conflicts = append(conflicts, c) })
	if len(conflicts) != 1 || pr.ThingPages["k.a"].Plugin != "p1" || len(pr.PageHolds) != 2 || pr.PageHolds[1].Key != "p1:1" {
		t.Fatalf("ComposePageRegistries unexpected: conflicts=%+v holds=%+v", conflicts, pr.PageHolds)
	}
	if _, hasPi := pr.WorkspacePages[things.WorkspaceKindName]; !hasPi {
		t.Fatalf("expected Pi workspace page seeded")
	}
}

func TestThingPageAsPagePartPathListsDialogScope(t *testing.T) {
	// ThingFaceOf & WorkspaceFaceOf & CheckViews.
	face := ThingFaceOf(&ThingPage{DeclaredViews: []string{"v1"}}, nil)
	if !face.Share || !slices.Equal(face.Manage, []ThingManage{ManageMove, ManageDelete}) {
		t.Fatalf("ThingFaceOf with views = %+v", face)
	}
	faceOv := ThingFaceOf(&ThingPage{Override: true}, nil)
	if faceOv.Share || !slices.Equal(faceOv.Manage, []ThingManage{ManageDelete}) {
		t.Fatalf("ThingFaceOf override = %+v", faceOv)
	}
	if err := CheckViews("k.a", "thingPage", []string{"v1", "v2"}, []string{"v1"}); err == nil {
		t.Fatalf("expected CheckViews error on mismatch")
	}
	wsFace := WorkspaceFaceOf(&WorkspacePage{Face: &WorkspaceFace{Share: boolPtr(false)}})
	if wsFace.Share || len(wsFace.Manage) != len(EveryManage) {
		t.Fatalf("WorkspaceFaceOf = %+v", wsFace)
	}

	// ThingPart & KindMake.
	pages := map[string]*ThingPage{
		"k.a": {Kind: "k.a", Settings: "SettingsComp", Status: "StatusComp", Make: "MakeComp", Views: []HostedViewEntry{{View: "k.a.main"}}},
	}
	if p := ResolveThingPart(&ThingListRow{Kind: "k.a", LetIn: false}, pages, "Settings", false); p.Kind != "" {
		t.Fatalf("bare row should render nothing in ThingPart")
	}
	if p := ResolveThingPart(&ThingListRow{Kind: "k.a", LetIn: true}, pages, "Settings", true); p.Kind != "settings" || !p.ReadOnly {
		t.Fatalf("ResolveThingPart Settings = %+v", p)
	}
	if p := ResolveThingPart(&ThingListRow{Kind: "k.a", LetIn: true}, pages, "k.a.main", false); p.Kind != "view" || p.View.View != "k.a.main" {
		t.Fatalf("ResolveThingPart view = %+v", p)
	}
	if ResolveKindMake("k.a", pages, nil) != "MakeComp" {
		t.Fatalf("ResolveKindMake failed")
	}

	// PageBindingReporter reports INTERFACE_VERSION once per registration, never UNINSTALLED.
	var reported int
	rep := NewPageBindingReporter(func(string, *PluginError) { reported++ })
	v1 := things.InterfaceIdentity{Name: "acme.i", Version: 1, Fingerprint: "fp1"}
	pg := pages["k.a"]
	rep.ReportOnce(pg, v1, &PluginError{Code: CodeUninstalled})
	rep.ReportOnce(pg, v1, &PluginError{Code: CodeInterfaceVersion})
	rep.ReportOnce(pg, v1, &PluginError{Code: CodeInterfaceVersion})
	if reported != 1 {
		t.Fatalf("expected 1 deduplicated report, got %d", reported)
	}

	// PathRows & IsPathOf & LocateOf.
	pr := PathRowsOf(things.LocateAnswer{
		Kind:      "ready",
		Placement: "thing",
		Path:      []things.PathRow{{Workspace: "pi"}, {Workspace: "w1"}},
		ThingRow:  &things.ManagedRow{Name: "Doc"},
	})
	if pr.Kind != "ready" || pr.End == nil || *pr.End != "Doc" || !IsPathOf(pr.Rows, []string{"pi", "w1"}) {
		t.Fatalf("PathRowsOf = %+v", pr)
	}
	if q := LocateOf(Target{Kind: "group", Workspace: "w1", Group: "g1"}); q.Group != "g1" || q.Workspace != "w1" {
		t.Fatalf("LocateOf = %+v", q)
	}

	// PagedHold empty window with MoreAfter stays loading; AppendedPickerRows deduplicates.
	ph := PagedHoldFrom(HoldAnswer[struct{}]{Kind: HoldReady}, &PagedValue[int]{Rows: nil, MoreAfter: true}, nil, nil)
	if ph.Kind != ListHoldLoading {
		t.Fatalf("empty window with MoreAfter should be loading, got %s", ph.Kind)
	}
	merged := AppendedPickerRows(
		[]things.PickerRow{{PartyKey: "agent/s1"}, {PartyKey: "agent/s2"}},
		[]things.PickerRow{{PartyKey: "agent/s2"}, {PartyKey: "agent/s3"}},
	)
	if len(merged) != 3 || merged[2].PartyKey != "agent/s3" {
		t.Fatalf("AppendedPickerRows = %+v", merged)
	}

	// HostedViewScope & DialogController & ActionRunner.
	if IsHostedView(context.Background()) || !IsHostedView(WithHostedView(context.Background())) {
		t.Fatalf("HostedViewScope mismatch")
	}
	closedCount := 0
	var endFn func()
	dlg := OpenDialog(&stubSheetHost{onOpen: func(id string, ended func()) {
		if id != DialogSheetID {
			t.Fatalf("unexpected sheet id %q", id)
		}
		endFn = ended
	}}, func() { closedCount++ })
	endFn()
	endFn()
	dlg.Unmount()
	if closedCount != 1 {
		t.Fatalf("expected onClose once, got %d", closedCount)
	}

	ar := NewActionRunner(nil)
	ar.Run(context.Background(), func(context.Context) error { return errors.New("boom") })
	if snap := ar.Snapshot(); snap.Pending || snap.Error != "boom" {
		t.Fatalf("ActionRunner snapshot = %+v", snap)
	}
}

type stubSheetHost struct {
	onOpen func(id string, ended func())
}

func (s *stubSheetHost) Open(id string, onEnded func()) func() {
	if s.onOpen != nil {
		s.onOpen(id, onEnded)
	}
	return func() {}
}
func (s *stubSheetHost) IsOpen(string) bool { return true }

func TestPageViewAndViewHost(t *testing.T) {
	apps := &RegisteredApps{
		ByID: map[string]RegisteredAppView{
			"coding.app": {App: "coding.app", Settings: []string{"settings"}},
		},
	}
	// Home replaces when ?app= missing.
	dec := DecidePageView(
		PageRoute{Kind: "home", Piece: []string{"x"}},
		PathRows{}, false, false, apps,
		AppPick{Kind: "app", App: apps.ByID["coding.app"], Apps: apps},
		ViewPick{},
	)
	if dec.Kind != "replace" || dec.Path != "/x?app=coding.app" {
		t.Fatalf("home replace = %+v", dec)
	}

	// Target settings redirects into app's settings piece.
	wsRoute := PageRoute{Kind: "target", Path: []string{"pi", "p1"}, Target: Target{Kind: "workspace", Workspace: "p1"}, Face: FaceSettings()}
	dec = DecidePageView(
		wsRoute,
		PathRows{Kind: "ready", Rows: []things.PathRow{{Workspace: "pi"}, {Workspace: "p1"}}},
		true, false, apps,
		AppPick{Kind: "app", App: apps.ByID["coding.app"], Apps: apps},
		ViewPick{Kind: "view", View: "v1"},
	)
	if dec.Kind != "replace" || dec.Path != "/w/pi/w/p1/settings?app=coding.app" {
		t.Fatalf("settings app replace = %+v", dec)
	}

	// Moved target follows new path.
	dec = DecidePageView(
		PageRoute{Kind: "target", Path: []string{"pi", "old"}, Target: Target{Kind: "workspace", Workspace: "old"}, Face: FaceApp("coding.app")},
		PathRows{Kind: "ready", Rows: []things.PathRow{{Workspace: "pi"}, {Workspace: "p2"}, {Workspace: "old"}}},
		false, true, apps, AppPick{}, ViewPick{},
	)
	if dec.Kind != "replace" || dec.Path != "/w/pi/w/p2/w/old?app=coding.app" {
		t.Fatalf("followed replace = %+v", dec)
	}

	// WayUpStartIndex.
	if WayUpStartIndex(wsRoute) != 0 {
		t.Fatalf("WayUpStartIndex workspace = %d, want 0", WayUpStartIndex(wsRoute))
	}
	if WayUpStartIndex(PageRoute{Kind: "target", Path: []string{"pi", "p1"}, Target: Target{Kind: "thing", Workspace: "p1", Thing: "t1"}}) != 1 {
		t.Fatalf("WayUpStartIndex thing want 1")
	}

	// PageHost fast-path prefix navigation + async refusal cleared on screen change.
	var navs []string
	var mu sync.Mutex
	refusedCh := make(chan struct{}, 1)
	host := NewPageHost(
		func(_ context.Context, _ Target) ([]things.PathRow, error) { return nil, nil },
		func(addr string) {
			mu.Lock()
			navs = append(navs, addr)
			mu.Unlock()
		},
		nil,
		nil,
	)
	host.Subscribe(func() {
		if host.RefusedOn() == "scr1" {
			select {
			case refusedCh <- struct{}{}:
			default:
			}
		}
	})
	host.Show(ShownPage{
		Path:   []things.PathRow{{Workspace: "pi"}, {Workspace: "p1"}},
		Screen: "scr1",
	})
	host.OpenTarget(Target{Kind: "workspace", Workspace: "pi"})
	if len(navs) != 1 || navs[0] != "/w/pi" {
		t.Fatalf("prefix nav = %v", navs)
	}
	// Off-path target denied -> RefusedOn becomes scr1, then clears on scr2.
	host.OpenTarget(Target{Kind: "workspace", Workspace: "secret"})
	select {
	case <-refusedCh:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for refusal")
	}
	host.Show(ShownPage{Screen: "scr2"})
	if host.RefusedOn() != "" {
		t.Fatalf("expected refusal cleared on screen change")
	}
}

func TestPluginModulesAddOffersInvitePreviewShareOrderShareMessagesDebounced(t *testing.T) {
	// PageMessages & RungWord.
	if PageMessage(RungWord[RungAdmin]) != "Admin" || PageMessage("days", 1) != "1 day" || PageMessage("days", 3) != "3 days" {
		t.Fatalf("PageMessage formatting mismatch")
	}
	if !strings.Contains(PageMessage("deleteGroupText", "Team", 1), "Its member leaves Team") {
		t.Fatalf("deleteGroupText singular mismatch")
	}
	if PageMessageCatalog["general"]() != "General" {
		t.Fatalf("PageMessageCatalog alias mismatch")
	}

	// AddOffers: OffersFrom + AddOffersOf.
	read := KindsRead{
		Kinds: map[string]AdvertisedKindView{
			"k.llm1": {Kind: "k.llm1", Plugin: "p1", Implements: "pi.model"},
			"k.llm2": {Kind: "k.llm2", Plugin: "p2", Implements: "pi.model"},
			"k.def":  {Kind: "k.def", Plugin: "p1", Override: true},
		},
		WorkspaceKinds: map[string]WorkspaceKindPluginView{
			"pi.proj": {Plugin: "pi.things"},
		},
	}
	above := Above{Known: true, Rows: []ThingListRow{{Thing: "d-pi", Kind: "k.def", From: strPtr("pi"), LetIn: true}}}
	offers := OffersFrom([]string{"pi.proj", "k.llm1", "k.llm2", "k.def", "k.not-yet"}, read, "", above, func(k string) string {
		switch k {
		case "pi.proj":
			return "Project"
		case "k.llm1":
			return "Anthropic"
		case "k.llm2":
			return "OpenAI"
		case "k.def":
			return "Defaults"
		default:
			return k
		}
	})
	if len(offers) != 4 {
		t.Fatalf("OffersFrom len = %d, want 4", len(offers))
	}
	// Unknown above omits override kind.
	offersUnknown := OffersFrom([]string{"k.def"}, read, "", Above{Known: false}, nil)
	if len(offersUnknown) != 0 {
		t.Fatalf("unknown above should omit override kind, got %+v", offersUnknown)
	}
	offered := AddOffersOf(offers, []string{"pi.proj"}, "", func(string) string { return "Model provider" })
	if len(offered.Recommended) != 1 || offered.Recommended[0].Kind != "pi.proj" || len(offered.Places) != 0 {
		t.Fatalf("recommended/places = %+v", offered)
	}
	if len(offered.Things) != 2 || offered.Things[0].Kind != "offer" || !offered.Things[0].Offer.Overriding ||
		offered.Things[1].Kind != "interface" || len(offered.Things[1].Offers) != 2 {
		t.Fatalf("grouped things = %+v", offered.Things)
	}
	// Search query expands matching individual kinds.
	searched := AddOffersOf(offers, []string{"pi.proj"}, "open", func(string) string { return "Model provider" })
	if len(searched.Things) != 1 || searched.Things[0].Kind != "offer" || searched.Things[0].Offer.Kind != "k.llm2" {
		t.Fatalf("searched things = %+v", searched.Things)
	}

	// InvitePreview: orders ticks lowest people rung first.
	rView, _ := ReachOf(SharedAtLeast(SingleRung(RungViewer)), "read")
	rEdit, _ := ReachOf(SharedAtLeast(SingleRung(RungEditor)), "edit")
	lines := PreviewLines(
		[]ThingListRow{{Thing: "t1", Kind: "k.doc", Name: "Plan"}},
		map[string]AdvertisedKindView{
			"k.doc": {Ticks: []TableTick{
				{Name: "edit", For: things.TickForAll, AtLeast: rEdit},
				{Name: "read", For: things.TickForAll, AtLeast: rView},
			}},
		},
		[]PreviewedThing{{Thing: "t1", Ticks: []string{"edit", "read"}}},
	)
	if len(lines) != 1 || lines[0].Ticks[0].Name != "read" || lines[0].Ticks[1].Name != "edit" {
		t.Fatalf("PreviewLines = %+v", lines)
	}

	// ShareOrder, HereFirst, LeavingOnPrivate, InheritedChoice.
	sRows := []ShareRow{
		{PartyKey: "agent/s1", Party: things.AgentParty("s1"), Name: "", Unnamed: true, Role: RoleViewer, WhenPrivate: rolePtr(RoleNone)},
		{PartyKey: "person/b", Party: things.PersonParty("b"), Name: "Bob", Role: RoleEditor, RowHere: true, Inherited: &InheritedRoleInfo{Role: RoleViewer, From: "pi"}, WhenPrivate: rolePtr(RoleEditor)},
		{PartyKey: "person/o", Party: things.PersonParty("o"), Name: "Zed", Owner: true, Role: RoleAdmin, WhenPrivate: rolePtr(RoleAdmin)},
		{PartyKey: "person/a", Party: things.PersonParty("a"), Name: "Alice", Role: RoleViewer, WhenPrivate: rolePtr(RoleNone)},
	}
	slices.SortFunc(sRows, ShareOrder)
	if sRows[0].PartyKey != "person/o" || sRows[1].PartyKey != "person/b" || sRows[2].PartyKey != "person/a" || sRows[3].PartyKey != "agent/s1" {
		t.Fatalf("ShareOrder = %+v", sRows)
	}
	slices.SortFunc(sRows, HereFirst(map[string]struct{}{"a": {}}))
	if sRows[0].PartyKey != "person/a" {
		t.Fatalf("HereFirst put %s first, want person/a", sRows[0].PartyKey)
	}
	if leaving := LeavingOnPrivate(sRows); len(leaving) != 2 {
		t.Fatalf("LeavingOnPrivate len = %d, want 2", len(leaving))
	}
	if InheritedChoice(sRows[2]) == nil || InheritedChoice(sRows[0]) != nil {
		t.Fatalf("InheritedChoice mismatch")
	}

	// Share RoleText, WriteRoleChoice, LabelsOf, TargetOf.
	roleTxt := RoleText([]string{"acme.ops"}, []RoleValue{{Name: "acme.ops", Label: contracts.MessageData{Key: "Ops"}}}, "Editor", func(m contracts.MessageData) string { return m.Key })
	if roleTxt != "Editor, Ops" {
		t.Fatalf("RoleText = %q", roleTxt)
	}
	sw := &stubShareWriter{}
	rowBob := ShareRow{Party: things.PersonParty("b"), Role: RoleEditor, Extras: []string{"e1"}}
	_ = WriteRoleChoice(context.Background(), sw, rowBob, RoleChoice{Kind: "extra", Role: "e2"}, nil)
	if !slices.Equal(sw.lastExtras, []string{"e1", "e2"}) {
		t.Fatalf("WriteRoleChoice add extra = %v", sw.lastExtras)
	}
	_ = WriteRoleChoice(context.Background(), sw, rowBob, RoleChoice{Kind: "extra", Role: "e1"}, nil)
	if len(sw.lastExtras) != 0 {
		t.Fatalf("WriteRoleChoice remove extra = %v", sw.lastExtras)
	}
	_ = WriteRoleChoice(context.Background(), sw, rowBob, RoleChoice{Kind: "inherit"}, nil)
	if !sw.unsetCalled {
		t.Fatalf("expected UnsetRole on inherit")
	}
	_ = WriteRoleChoice(context.Background(), sw, rowBob, RoleChoice{Kind: "remove"}, nil)
	if sw.lastRole != RoleNone {
		t.Fatalf("expected RoleNone on remove, got %s", sw.lastRole)
	}
	if TargetOf(things.AgentParty("s1"), "w1") != nil || TargetOf(things.PersonParty("u1"), "w1").Kind != "person" {
		t.Fatalf("TargetOf mismatch")
	}

	// Debouncer settles only latest pushed value after quiet period.
	settledCh := make(chan string, 2)
	deb := NewDebouncer("", 20*time.Millisecond, func(v string) { settledCh <- v })
	defer deb.Stop()
	deb.Push("a")
	deb.Push("ab")
	deb.Push("abc")
	select {
	case v := <-settledCh:
		if v != "abc" || deb.Value() != "abc" {
			t.Fatalf("Debouncer settled %q, want abc", v)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("Debouncer timed out")
	}
}

type stubShareWriter struct {
	lastRole    Role
	lastExtras  []string
	unsetCalled bool
}

func (s *stubShareWriter) SetRole(_ context.Context, _ things.Party, role Role, extras []string, _ *string) error {
	s.lastRole = role
	s.lastExtras = extras
	return nil
}
func (s *stubShareWriter) UnsetRole(_ context.Context, _ things.Party, _ *string) error {
	s.unsetCalled = true
	return nil
}
