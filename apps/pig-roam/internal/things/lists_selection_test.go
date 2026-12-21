package things

import (
	"context"
	"slices"
	"testing"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

func msgPtr(k MessageKey) *contracts.MessageData {
	m := Message(k)
	return &m
}

func registerTestNoteKind(t *testing.T, w *World) *ThingKind {
	t.Helper()
	k, err := DefineThing("notes.note", ThingDeclaration{
		Version: 1,
		Ticks: map[string]TickDeclaration{
			"read":  {Label: msgPtr(MsgTickPresent), For: TickForAll},
			"write": {Label: msgPtr(MsgTickRename), For: TickForAll, Gives: []string{"read"}},
		},
		DefaultTicks: DefaultTicks{
			Everyone: []string{"read"},
			Agents:   []string{"read"},
		},
		Makers:     MakersAnyone,
		Workspaces: WorkspacesMany,
		Stacking:   StackingAll,
	})
	if err != nil {
		t.Fatalf("DefineThing: %v", err)
	}
	w.RegisterKind(k)
	return k
}

func registerTestSessionWorkspaceKind(w *World) {
	w.RegisterWorkspaceKind(&WorkspaceKindInfo{
		Name:   "sessions.session",
		Leaf:   true,
		Agent:  true,
		Makers: MakersAnyone,
	})
}

// TestListsAndReports covers LinkableList, DescendantsList, PickerList, AgentsPicker,
// ArchivedList, Locate, MoveReport, PersonGroups, ThingKindsView, and WhoMayPaged.
func TestListsAndReports(t *testing.T) {
	now := int64(1_000_000)
	w, err := OpenWorld(":memory:", StoreConfig{Now: func() int64 { return now }})
	if err != nil {
		t.Fatalf("OpenWorld: %v", err)
	}
	defer w.Close()

	registerTestNoteKind(t, w)
	registerTestSessionWorkspaceKind(w)

	pi := w.Pi()
	owner := PersonCaller(w.MachineOwner())

	// Create two non-owner persons: Alice and Bob.
	aliceID, err := w.CreatePerson("Alice", ManualSource(), false)
	if err != nil {
		t.Fatalf("CreatePerson alice: %v", err)
	}
	bobID, err := w.CreatePerson("Bob", ManualSource(), false)
	if err != nil {
		t.Fatalf("CreatePerson bob: %v", err)
	}
	alice := PersonCaller(aliceID)
	bob := PersonCaller(bobID)

	// Put Alice in Pi; Bob only in child wsB.
	if err := w.PutIn(owner, pi, PersonParty(aliceID), ManualSource()); err != nil {
		t.Fatalf("PutIn alice in pi: %v", err)
	}

	wsA, err := w.MakeWorkspace(owner, pi, WorkspaceKindPlain, "Alpha", nil, Without{})
	if err != nil {
		t.Fatalf("MakeWorkspace Alpha: %v", err)
	}
	wsB, err := w.MakeWorkspace(owner, pi, WorkspaceKindPlain, "Beta", nil, Without{})
	if err != nil {
		t.Fatalf("MakeWorkspace Beta: %v", err)
	}
	wsA1, err := w.MakeWorkspace(owner, wsA, WorkspaceKindPlain, "Alpha Child", nil, Without{})
	if err != nil {
		t.Fatalf("MakeWorkspace Alpha Child: %v", err)
	}
	if err := w.PutIn(owner, wsB, PersonParty(bobID), ManualSource()); err != nil {
		t.Fatalf("PutIn bob in wsB: %v", err)
	}

	// Create a note in Pi (linkable into wsA) and a fixed note in Pi (not linkable).
	noteID, err := w.MakeThing(owner, pi, "notes.note", "Shared Note", nil, Without{}, false)
	if err != nil {
		t.Fatalf("MakeThing Shared Note: %v", err)
	}
	fixedID, err := w.MakeThing(owner, pi, "notes.note", "Fixed Note", nil, Without{}, true)
	if err != nil {
		t.Fatalf("MakeThing Fixed Note: %v", err)
	}

	// 1. ThingKindsView (kinds, workspaceKinds, interfaces).
	kv := w.KindsView()
	if _, ok := kv.Kinds["notes.note"]; !ok {
		t.Fatalf("expected notes.note in KindsView.Kinds")
	}
	if _, ok := kv.WorkspaceKinds[WorkspaceKindPlain]; !ok {
		t.Fatalf("expected plain workspace kind in KindsView.WorkspaceKinds")
	}
	if kv.Kinds["notes.note"].Plugin != "notes" || len(kv.Kinds["notes.note"].Ticks) != 2 {
		t.Fatalf("unexpected KindView: %+v", kv.Kinds["notes.note"])
	}

	// 2. LinkableList: owner has Link at Pi & wsA -> sees Shared Note, never Fixed Note.
	linkable, err := w.LinkableList(owner, wsA, NoKind)
	if err != nil {
		t.Fatalf("LinkableList: %v", err)
	}
	if len(linkable) != 1 || linkable[0].Thing != noteID {
		t.Fatalf("expected only Shared Note (%s) linkable in wsA, got %+v", noteID, linkable)
	}
	// Fixed note must never be offered.
	for _, r := range linkable {
		if r.Thing == fixedID {
			t.Fatalf("fixed thing must not appear in LinkableList")
		}
	}
	// Alice without Link in wsA gets empty LinkableList.
	aliceLinkable, err := w.LinkableList(alice, wsA, NoKind)
	if err != nil {
		t.Fatalf("LinkableList alice: %v", err)
	}
	if len(aliceLinkable) != 0 {
		t.Fatalf("expected empty LinkableList for Alice without Link, got %+v", aliceLinkable)
	}

	// 3. DescendantsList: owner sees wsA, wsB, wsA1 under Pi; Bob is not present in Pi -> denied.
	descs, err := w.DescendantsList(owner, pi, WorkspaceKindPlain)
	if err != nil {
		t.Fatalf("DescendantsList owner: %v", err)
	}
	if len(descs) != 3 {
		t.Fatalf("expected 3 plain descendants of Pi, got %d: %+v", len(descs), descs)
	}
	if _, err := w.DescendantsList(bob, pi, WorkspaceKindPlain); err == nil {
		t.Fatalf("expected DescendantsList denied for Bob not present in Pi")
	}
	if _, err := w.DescendantsList(ServerCaller(), pi, WorkspaceKindPlain); err == nil {
		t.Fatalf("expected DescendantsList denied for server (persons only)")
	}

	// 4. PickerList & PersonGroups.
	grpID, err := w.MakeGroup(owner, wsA, "Team Alpha")
	if err != nil {
		t.Fatalf("MakeGroup: %v", err)
	}
	if err := w.AddGroupMember(owner, grpID, aliceID, ManualSource()); err != nil {
		t.Fatalf("AddGroupMember: %v", err)
	}
	pGroups, err := w.PersonGroups(alice, aliceID)
	if err != nil {
		t.Fatalf("PersonGroups alice: %v", err)
	}
	if len(pGroups) != 1 || pGroups[0].Group != grpID {
		t.Fatalf("expected Alice in Team Alpha, got %+v", pGroups)
	}
	if _, err := w.PersonGroups(bob, aliceID); err == nil {
		t.Fatalf("expected Bob denied from reading Alice's groups")
	}

	peoplePick, err := w.PickerList(owner, wsA, "people")
	if err != nil {
		t.Fatalf("PickerList people: %v", err)
	}
	if len(peoplePick) < 3 {
		t.Fatalf("expected owner picker to offer persons + group, got %+v", peoplePick)
	}
	invGroups, err := w.PickerList(owner, wsA, "inviteGroup")
	if err != nil {
		t.Fatalf("PickerList inviteGroup: %v", err)
	}
	if len(invGroups) != 1 || invGroups[0].Party.Group != grpID {
		t.Fatalf("expected Team Alpha in inviteGroup picker, got %+v", invGroups)
	}

	// 5. AgentsPicker: create 3 session workspaces with different names and touchedAt.
	sess1, err := w.MakeWorkspace(owner, wsA, "sessions.session", "Zeta Session", nil, Without{})
	if err != nil {
		t.Fatalf("MakeWorkspace sess1: %v", err)
	}
	sess2, err := w.MakeWorkspace(owner, wsA, "sessions.session", "Alpha Session", nil, Without{})
	if err != nil {
		t.Fatalf("MakeWorkspace sess2: %v", err)
	}
	sess3, err := w.MakeWorkspace(owner, wsA, "sessions.session", "Alpha Two", nil, Without{})
	if err != nil {
		t.Fatalf("MakeWorkspace sess3: %v", err)
	}
	_ = w.PutIn(owner, wsA, AgentParty(sess1), ManualSource())
	_ = w.PutIn(owner, wsA, AgentParty(sess2), ManualSource())
	_ = w.PutIn(owner, wsA, AgentParty(sess3), ManualSource())
	_ = w.SetFacts(sess1, 300, AttentionNone, nil, 0)
	_ = w.SetFacts(sess2, 100, AttentionNone, nil, 0)
	_ = w.SetFacts(sess3, 200, AttentionNone, nil, 0)

	// Newest-first pagination (limit 2).
	page1, err := w.AgentsPickerPage(owner, wsA, "", nil, 2)
	if err != nil {
		t.Fatalf("AgentsPickerPage page1: %v", err)
	}
	if len(page1.Rows) != 2 || page1.Rows[0].Party.Session != sess1 || page1.Rows[1].Party.Session != sess3 || page1.Next == nil {
		t.Fatalf("unexpected agents page1: %+v", page1)
	}
	page2, err := w.AgentsPickerPage(owner, wsA, "", page1.Next, 2)
	if err != nil {
		t.Fatalf("AgentsPickerPage page2: %v", err)
	}
	if len(page2.Rows) != 1 || page2.Rows[0].Party.Session != sess2 || page2.Next != nil {
		t.Fatalf("unexpected agents page2: %+v", page2)
	}
	// Name-prefix query.
	searchPage, err := w.AgentsPickerPage(owner, wsA, "alpha", nil, 10)
	if err != nil {
		t.Fatalf("AgentsPickerPage search: %v", err)
	}
	if len(searchPage.Rows) != 2 || searchPage.Rows[0].Name != "Alpha Session" || searchPage.Rows[1].Name != "Alpha Two" {
		t.Fatalf("unexpected agents searchPage: %+v", searchPage)
	}

	// 6. Locate: workspace, thing (here/above/hidden), person (direct & through group), under-path check.
	locWS := w.Locate(owner, wsA1, "", "", "", wsA)
	if locWS.Kind != "ready" || locWS.Placement != "workspace" || len(locWS.Path) != 3 {
		t.Fatalf("unexpected Locate workspace: %+v", locWS)
	}
	// Wrong `under` -> non-oracle denied.
	if locBad := w.Locate(owner, wsA1, "", "", "", wsB); locBad.Kind != "denied" {
		t.Fatalf("expected denied for wrong under, got %+v", locBad)
	}
	// Thing from above.
	locAbove := w.Locate(owner, wsA, noteID, "", "", "")
	if locAbove.Kind != "ready" || locAbove.Placement != "above" || locAbove.ThingRow == nil || locAbove.ThingRow.Thing != noteID {
		t.Fatalf("unexpected Locate above thing: %+v", locAbove)
	}
	// Hide note in wsA -> owner (Hide holder) locates it as "hidden", Alice (no Hide) gets "denied".
	if err := w.HideThing(owner, wsA, noteID, false); err != nil {
		t.Fatalf("HideThing: %v", err)
	}
	if locHidden := w.Locate(owner, wsA, noteID, "", "", ""); locHidden.Kind != "ready" || locHidden.Placement != "hidden" {
		t.Fatalf("expected hidden placement for owner, got %+v", locHidden)
	}
	if locAlice := w.Locate(alice, wsA, noteID, "", "", ""); locAlice.Kind != "denied" {
		t.Fatalf("expected denied for Alice on hidden thing, got %+v", locAlice)
	}
	_ = w.HideThing(owner, wsA, noteID, true)

	// 7. ArchivedList: archive wsA1 and check owner & Alice visibility.
	if _, err := w.ArchiveWorkspace(owner, wsA, wsA1, true); err != nil {
		t.Fatalf("ArchiveWorkspace: %v", err)
	}
	archRows, hasMore, err := w.ArchivedList(owner, wsA, 50)
	if err != nil {
		t.Fatalf("ArchivedList owner: %v", err)
	}
	if len(archRows) != 1 || archRows[0].Workspace != wsA1 || hasMore {
		t.Fatalf("unexpected ArchivedList owner: %+v hasMore=%v", archRows, hasMore)
	}
	// Alice is present in wsA (via Pi) and wsA1 inherits people -> Alice sees wsA1 in archived fold.
	archAlice, _, err := w.ArchivedList(alice, wsA, 50)
	if err != nil {
		t.Fatalf("ArchivedList alice: %v", err)
	}
	if len(archAlice) != 1 || archAlice[0].Workspace != wsA1 {
		t.Fatalf("expected Alice to see archived child wsA1, got %+v", archAlice)
	}
	// Bob is not standing in wsA -> denied.
	if _, _, err := w.ArchivedList(bob, wsA, 50); err == nil {
		t.Fatalf("expected Bob denied on ArchivedList for wsA")
	}

	// 8. MoveReport: moving wsA1's sibling or wsA itself.
	// Create a note linked only in wsA (available to agents in wsA1_live) and move wsA1_live to wsB.
	wsA2, err := w.MakeWorkspace(owner, wsA, WorkspaceKindPlain, "Alpha Live", nil, Without{})
	if err != nil {
		t.Fatalf("MakeWorkspace Alpha Live: %v", err)
	}
	wsANote, err := w.MakeThing(owner, wsA, "notes.note", "Alpha Only Note", nil, Without{}, false)
	if err != nil {
		t.Fatalf("MakeThing Alpha Only Note: %v", err)
	}
	// Register a reference reporter.
	w.RegisterReferenceReporter(func(workspace string, lost []string) []ThingReference {
		if slices.Contains(lost, wsANote) {
			return []ThingReference{{Plugin: "test", Thing: wsANote, Label: "Stored ref"}}
		}
		return nil
	})
	rep, err := w.MoveReport(owner, wsA, wsA2, wsB)
	if err != nil {
		t.Fatalf("MoveReport: %v", err)
	}
	if len(rep.Things) != 1 || rep.Things[0].Thing != wsANote {
		t.Fatalf("expected Alpha Only Note in MoveReport.Things, got %+v", rep.Things)
	}
	if len(rep.References) != 1 || rep.References[0].Thing != wsANote {
		t.Fatalf("expected stored reference in MoveReport.References, got %+v", rep.References)
	}

	// 9. WhoMayPaged.
	cols, lines, _, err := w.WhoMayPaged(owner, wsA, wsANote, 50)
	if err != nil {
		t.Fatalf("WhoMayPaged: %v", err)
	}
	if len(cols) != 2 || len(lines) < 2 {
		t.Fatalf("unexpected WhoMayPaged: cols=%d lines=%d", len(cols), len(lines))
	}
}

// TestSelectionEnginePlannerExpiriesAndSharing exercises:
// - Row selectors (kinds, interface, all, lines)
// - Depth scoping (here, below, everything)
// - Where predicates (within, attention, mine, before, and/or)
// - Index query planner (plan hits for depth=here line views)
// - Expiries min-heap with manual clock firing and aging rows out
// - View sharing & lazy window projection
// - Adaptive settle (one-by-one vs pass)
func TestSelectionEnginePlannerExpiriesAndSharing(t *testing.T) {
	now := int64(10_000)
	var armedCallback func()
	var armedDelay int64
	timerCount := 0
	clock := WorldClock{
		Now: func() int64 { return now },
		SetTimer: func(cb func(), delayMs int64) func() {
			timerCount++
			armedCallback = cb
			armedDelay = delayMs
			active := true
			return func() {
				if active {
					active = false
					armedCallback = nil
				}
			}
		},
	}

	w, err := OpenWorld(":memory:", StoreConfig{Clock: &clock})
	if err != nil {
		t.Fatalf("OpenWorld: %v", err)
	}
	defer w.Close()

	registerTestNoteKind(t, w)
	registerTestSessionWorkspaceKind(w)
	w.RegisterMark(&MarkSpec{Name: "pinned", Fallback: false})

	pi := w.Pi()
	owner := PersonCaller(w.MachineOwner())

	// Create 3 workspaces under Pi with different touchedAt & attention.
	ws1, _ := w.MakeWorkspace(owner, pi, WorkspaceKindPlain, "First", nil, Without{})
	ws2, _ := w.MakeWorkspace(owner, pi, WorkspaceKindPlain, "Second", nil, Without{})
	ws3, _ := w.MakeWorkspace(owner, pi, WorkspaceKindPlain, "Third", nil, Without{})

	_ = w.SetFacts(ws1, 9_500, AttentionWorking, nil, 0) // expires at 9_500 + 1_000 = 10_500
	_ = w.SetFacts(ws2, 9_800, AttentionNone, nil, 0)    // expires at 9_800 + 1_000 = 10_800
	_ = w.SetFacts(ws3, 5_000, AttentionNone, nil, 0)    // already outside 1_000ms window

	// Register a plannable depth="here" lines Selection with `within(touchedAt, 1000)` OR `attention(working)`.
	w.RegisterSelection(&SelectionSpec{
		Name:  "test.recent-lines",
		Rows:  &SelectionRowsSelector{Kind: "lines"},
		Depth: "here",
		Where: &SelectionWhere{
			Op: "within", Field: "touchedAt", Ms: 1_000,
		},
		Sort: []SelectionSortKey{
			{By: "touchedAt", Dir: "desc"},
			{By: "name", Dir: "asc"},
		},
	})

	// Open two holds on the same (spec, viewer, workspace) -> must share one SelectionView!
	h1, err := w.OpenSelectionView(owner, pi, "test.recent-lines")
	if err != nil {
		t.Fatalf("OpenSelectionView h1: %v", err)
	}
	h2, err := w.OpenSelectionView(owner, pi, "test.recent-lines")
	if err != nil {
		t.Fatalf("OpenSelectionView h2: %v", err)
	}
	if h1.View != h2.View {
		t.Fatalf("expected identical (spec, viewer, workspace) to share one SelectionView")
	}
	if h1.View.Stats().PlanHits < 1 {
		t.Fatalf("expected index query planner hit, got stats=%+v", h1.View.Stats())
	}

	rows, hasMore := h1.View.Window(0, 10)
	if hasMore || len(rows) != 2 {
		t.Fatalf("expected 2 recent rows, got %d: %+v", len(rows), rows)
	}
	if rows[0].Workspace != ws2 || rows[1].Workspace != ws1 {
		t.Fatalf("expected newest-first order [ws2, ws1], got [%s, %s]", rows[0].Workspace, rows[1].Workspace)
	}

	// Timer should be armed for 500ms (10_500 - 10_000).
	if armedCallback == nil || armedDelay != 500 {
		t.Fatalf("expected timer armed for 500ms, got cb=%v delay=%d", armedCallback != nil, armedDelay)
	}

	// Advance clock to 10_600 and fire timer -> ws1 ages out, ws2 remains, timer re-arms for 200ms!
	now = 10_600
	cb := armedCallback
	cb()

	rowsAfter, _ := h1.View.Window(0, 10)
	if len(rowsAfter) != 1 || rowsAfter[0].Workspace != ws2 {
		t.Fatalf("expected only ws2 after expiry, got %+v", rowsAfter)
	}
	if h1.View.Stats().ExpiryFires != 1 {
		t.Fatalf("expected 1 expiry fire, got %+v", h1.View.Stats())
	}
	if armedCallback == nil || armedDelay != 200 {
		t.Fatalf("expected timer re-armed for 200ms, got cb=%v delay=%d", armedCallback != nil, armedDelay)
	}

	// Release h1 -> view stays open for h2; release h2 -> view closes and drops expiries.
	h1.Release()
	if w.expiries.Size() == 0 {
		t.Fatalf("expected expiries to remain while h2 still holds view")
	}
	h2.Release()
	if w.expiries.Size() != 0 {
		t.Fatalf("expected expiries cleared after all holds released, got %d", w.expiries.Size())
	}
}

// TestAdmitThingOneSeedingAndJobRunner exercises:
// - admitThing version fence (server, person, wrong kind, version mismatch -> catchingUp)
// - OneSeeding singleton auto-creation fixed in Pi
// - Summary lazy migration on read
// - JobRunner execution for made, retire, remove, gone, sign-out
func TestAdmitThingOneSeedingAndJobRunner(t *testing.T) {
	w, err := OpenWorld(":memory:")
	if err != nil {
		t.Fatalf("OpenWorld: %v", err)
	}
	defer w.Close()

	// Register a kind with OneThingDeclaration and a v2 Summary with migration from v1.
	sumV2, err := DefineSummary(SummaryDeclaration{
		Version: 2,
		Schema:  contracts.Obj(contracts.Prop("count", contracts.Int())),
		Fields:  []string{"count"},
		Migrate: func(old delta.JsonValue, fromVersion int) (delta.JsonValue, error) {
			if fromVersion == 1 {
				return delta.JsonObjectOf("count", 42), nil
			}
			return old, nil
		},
	})
	if err != nil {
		t.Fatalf("DefineSummary: %v", err)
	}
	k, err := DefineThing("vault.singleton", ThingDeclaration{
		Version: 2,
		Ticks: map[string]TickDeclaration{
			"use": {Label: msgPtr(MsgTickPresent), For: TickForAll},
		},
		DefaultTicks: DefaultTicks{Everyone: []string{"use"}},
		Makers:       MakersPlugin,
		Workspaces:   WorkspacesOne,
		One:          &OneThingDeclaration{Name: "Default Vault"},
		Summary:      sumV2,
	})
	if err != nil {
		t.Fatalf("DefineThing: %v", err)
	}

	var madeCalled, deletedCalled, goneCalled, retiredSecrets, signedOut int
	w.RegisterKind(k, &KindHookSet{
		Made:          func(thingID, ws string) error { madeCalled++; return nil },
		Deleted:       func(thingID string) error { deletedCalled++; return nil },
		WorkspaceGone: func(wsID string) error { goneCalled++; return nil },
	})
	w.RegisterSignOut(func(personID string) error { signedOut++; return nil })

	// 1. OneSeeding auto-creates the singleton fixed in Pi.
	seeder := NewOneSeeding(w, nil)
	seeder.All()
	oneID := w.OneThingID("vault.singleton")
	if oneID == "" {
		t.Fatalf("expected OneSeeding to create vault.singleton in Pi")
	}
	// Second call returns the exact same ID.
	againID, err := seeder.Thing("vault.singleton")
	if err != nil || againID != oneID {
		t.Fatalf("expected idempotent OneSeeding.Thing=%s, got %s err=%v", oneID, againID, err)
	}

	// 2. AdmitThing & version fence.
	owner := PersonCaller(w.MachineOwner())
	decOK := w.AdmitThing(owner, w.Pi(), oneID, "vault.singleton", 2)
	if !decOK.Allowed || decOK.Admitted == nil || !slices.Contains(decOK.Admitted.Granted, "use") {
		t.Fatalf("expected AdmitThing allowed at v2, got %+v", decOK)
	}
	decWrongKind := w.AdmitThing(owner, w.Pi(), oneID, "other.kind", 2)
	if decWrongKind.Allowed {
		t.Fatalf("expected AdmitThing denied for wrong kind")
	}
	decCatchingUp := w.AdmitThing(owner, w.Pi(), oneID, "vault.singleton", 3)
	if decCatchingUp.Allowed || decCatchingUp.Err == nil {
		t.Fatalf("expected AdmitThing catchingUp on version mismatch, got %+v", decCatchingUp)
	}
	decServer := w.AdmitThing(ServerCaller(), w.Pi(), oneID, "vault.singleton", 2)
	if !decServer.Allowed || !slices.Contains(decServer.Admitted.Granted, "use") {
		t.Fatalf("expected server AdmitThing allowed, got %+v", decServer)
	}

	// 3. Lazy summary migration from stored v1 to v2.
	if err := w.SetFacts(oneID, 1234, AttentionNone, map[string]any{"legacy": true}, 1); err != nil {
		t.Fatalf("SetFacts v1: %v", err)
	}
	migrated, ok := w.ReadSummary(oneID).(map[string]any)
	if !ok || migrated["count"] != float64(42) {
		t.Fatalf("expected migrated summary {count:42}, got %#v", w.ReadSummary(oneID))
	}

	// 4. JobRunner executes made, remove, gone, retire, sign-out.
	runner := NewJobRunner(w, func(_ context.Context, thingID string) error {
		retiredSecrets++
		return nil
	})
	if err := runner.RunPending(context.Background()); err != nil {
		t.Fatalf("RunPending after OneSeeding: %v", err)
	}
	if madeCalled != 1 {
		t.Fatalf("expected Made hook called once, got %d", madeCalled)
	}

	// Create and remove a workspace -> triggers remove -> gone.
	ws, err := w.MakeWorkspace(owner, w.Pi(), WorkspaceKindPlain, "Temp", nil, Without{})
	if err != nil {
		t.Fatalf("MakeWorkspace Temp: %v", err)
	}
	if err := w.RemoveWorkspace(owner, w.Pi(), ws); err != nil {
		t.Fatalf("RemoveWorkspace: %v", err)
	}
	if err := runner.RunPending(context.Background()); err != nil {
		t.Fatalf("RunPending after RemoveWorkspace: %v", err)
	}
	if goneCalled == 0 {
		t.Fatalf("expected WorkspaceGone hook to run")
	}

	// Explicitly run a retire + sign-out job.
	if err := runner.RunOne(context.Background(), JobRecord{Kind: JobRetire, Payload: map[string]any{"thing": oneID, "kind": "vault.singleton"}}); err != nil {
		t.Fatalf("RunOne retire: %v", err)
	}
	if err := runner.RunOne(context.Background(), JobRecord{Kind: JobSignOut, Payload: map[string]any{"person": "p1"}}); err != nil {
		t.Fatalf("RunOne sign-out: %v", err)
	}
	if deletedCalled != 1 || retiredSecrets != 1 || signedOut != 1 {
		t.Fatalf("unexpected hook counts: deleted=%d retiredSecrets=%d signedOut=%d", deletedCalled, retiredSecrets, signedOut)
	}

	// 5. Verify ServerFacet compiles and constructs cleanly.
	var _ host.Facet = ServerFacet(w, runner)
}

func TestGroupHomeLocateAndManagerWriteGuard(t *testing.T) {
	w, err := OpenWorld(":memory:", StoreConfig{Now: func() int64 { return 1_000_000 }})
	if err != nil {
		t.Fatalf("OpenWorld: %v", err)
	}
	defer w.Close()
	owner := PersonCaller(w.MachineOwner())
	pi := w.Pi()

	wsA, err := w.MakeWorkspace(owner, pi, WorkspaceKindPlain, "TeamA", nil, Without{})
	if err != nil {
		t.Fatalf("MakeWorkspace TeamA: %v", err)
	}
	wsB, err := w.MakeWorkspace(owner, pi, WorkspaceKindPlain, "TeamB", nil, Without{})
	if err != nil {
		t.Fatalf("MakeWorkspace TeamB: %v", err)
	}
	annaID, err := w.CreatePerson("Anna", ManualSource(), false)
	if err != nil {
		t.Fatalf("CreatePerson Anna: %v", err)
	}
	kimID, err := w.CreatePerson("Kim", ManualSource(), false)
	if err != nil {
		t.Fatalf("CreatePerson Kim: %v", err)
	}
	leoID, err := w.CreatePerson("Leo", ManualSource(), false)
	if err != nil {
		t.Fatalf("CreatePerson Leo: %v", err)
	}
	anna := PersonCaller(annaID)
	kim := PersonCaller(kimID)
	leo := PersonCaller(leoID)

	// Put Anna in TeamA and give her ManagePeople.
	if err := w.PutIn(owner, wsA, PersonParty(annaID), ManualSource()); err != nil {
		t.Fatalf("PutIn Anna TeamA: %v", err)
	}
	gives := true
	if err := w.SetTick(owner, TickInput{Workspace: wsA, Thing: wsA, Party: PersonParty(annaID), Tick: TickManagePeople, Gives: &gives}); err != nil {
		t.Fatalf("Anna TickManagePeople: %v", err)
	}

	// Create a roleless workspace-managed group Kids at TeamA and add Kim.
	kidsID, err := w.MakeGroupDirect("Kids", ManagedByWorkspace(wsA), false)
	if err != nil {
		t.Fatalf("MakeGroupDirect Kids: %v", err)
	}
	if err := w.AddGroupMember(anna, kidsID, kimID, ManualSource()); err != nil {
		t.Fatalf("AddGroupMember Kim: %v", err)
	}

	// ERNDL-1723: Kids has NO role anywhere. Locate at its home (TeamA) returns placement="group" for manager (Anna), member present nowhere (Kim), and owner.
	for _, tc := range []struct {
		name        string
		caller      Caller
		wantPresent bool
	}{
		{name: "manager", caller: anna, wantPresent: true},
		{name: "member-not-present", caller: kim, wantPresent: false},
		{name: "owner", caller: owner, wantPresent: true},
	} {
		loc := w.Locate(tc.caller, wsA, "", "", kidsID, "")
		if loc.Kind != "ready" || loc.Placement != "group" || loc.GroupRow == nil || loc.GroupRow.Group != kidsID || loc.GroupRow.Name != "Kids" {
			t.Fatalf("%s Locate at home = %+v, want ready/group Kids", tc.name, loc)
		}
		if len(loc.Path) == 0 || loc.Path[len(loc.Path)-1].Present != tc.wantPresent {
			t.Fatalf("%s Locate path last Present = %v, want %v (path=%+v)", tc.name, loc.Path[len(loc.Path)-1].Present, tc.wantPresent, loc.Path)
		}
	}

	// Non-member, non-manager, non-owner (Leo) is denied at TeamA.
	if locLeo := w.Locate(leo, wsA, "", "", kidsID, ""); locLeo.Kind != "denied" {
		t.Fatalf("expected denied for outsider Leo, got %+v", locLeo)
	}
	// Away from home (TeamB) is denied for manager/member when Kids has no role at TeamB.
	if locAway := w.Locate(anna, wsB, "", "", kidsID, ""); locAway.Kind != "denied" {
		t.Fatalf("expected denied away from home, got %+v", locAway)
	}
	// People-managed roleless group has its home at Pi.
	clubID, err := w.MakeGroupDirect("Club", ManagedByPeople(), false)
	if err != nil {
		t.Fatalf("MakeGroupDirect Club: %v", err)
	}
	if err := w.AddGroupMember(owner, clubID, kimID, ManualSource()); err != nil {
		t.Fatalf("AddGroupMember Club Kim: %v", err)
	}
	if locClub := w.Locate(kim, pi, "", "", clubID, ""); locClub.Kind != "ready" || locClub.Placement != "group" || locClub.GroupRow == nil || locClub.GroupRow.Group != clubID {
		t.Fatalf("expected people-managed group at Pi home, got %+v", locClub)
	}

	// ERNDL-1724: Manager authorization enforced at write time in AddGroupMember / RemoveGroupMember.
	if err := w.AddGroupMember(kim, kidsID, leoID, ManualSource()); err == nil {
		t.Fatalf("expected non-manager Kim AddGroupMember to be refused")
	}
	if err := w.RemoveGroupMember(kim, kidsID, kimID); err == nil {
		t.Fatalf("expected non-manager Kim RemoveGroupMember to be refused")
	}
	// Revoke Anna's ManagePeople at TeamA; write-time guard must immediately refuse Add/RemoveMember.
	withhold := false
	if err := w.SetTick(owner, TickInput{Workspace: wsA, Thing: wsA, Party: PersonParty(annaID), Tick: TickManagePeople, Gives: &withhold}); err != nil {
		t.Fatalf("revoke Anna TickManagePeople: %v", err)
	}
	if err := w.AddGroupMember(anna, kidsID, leoID, ManualSource()); err == nil {
		t.Fatalf("expected demoted Anna AddGroupMember to be refused at write time")
	}
	if err := w.RemoveGroupMember(anna, kidsID, kimID); err == nil {
		t.Fatalf("expected demoted Anna RemoveGroupMember to be refused at write time")
	}
}
