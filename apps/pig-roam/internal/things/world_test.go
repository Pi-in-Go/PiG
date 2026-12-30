package things

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

func openTestWorld(t *testing.T) (*World, *ThingKind, *ThingKind, int64) {
	t.Helper()
	now := int64(1_700_000_000_000)
	w, err := OpenWorld(":memory:", StoreConfig{Now: func() int64 { return now }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })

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
	cfg := mustDefineThing(t, "test.config", ThingDeclaration{
		Version:      1,
		Makers:       MakersPeople,
		Stacking:     StackingNearest,
		Ticks:        map[string]TickDeclaration{"use": {Label: testLabel("use")}},
		DefaultTicks: DefaultTicks{Everyone: []string{"use"}},
	})
	w.RegisterKind(board)
	w.RegisterKind(cfg)
	return w, board, cfg, now
}

// Ports core scenarios from store.test.ts, tree.test.ts, workspace-object.test.ts,
// ticks.test.ts, people.test.ts, my-marks.test.ts, archive.test.ts, move-workspace.test.ts,
// invites.test.ts, cleanup.test.ts, secret-records.test.ts, default-app-object.test.ts,
// who-may.test.ts, selection-list.test.ts, presence-paths.test.ts.
func TestWorldEndToEnd(t *testing.T) {
	w, board, cfg, _ := openTestWorld(t)
	pi := w.Pi()
	owner := PersonCaller(w.MachineOwner())
	server := ServerCaller()

	if pi == "" || owner.Person == "" {
		t.Fatalf("first start must seed Pi and owner")
	}

	// DefaultApp: owner sets it, non-owner denied.
	adaID, err := w.CreatePerson("Ada", ThingsPluginSource(), false)
	if err != nil {
		t.Fatal(err)
	}
	ada := PersonCaller(adaID)
	if err := w.SetDefaultApp(ada, "home.app"); err == nil {
		t.Fatal("non-owner should not set DefaultApp")
	}
	if err := w.SetDefaultApp(owner, "home.app"); err != nil {
		t.Fatal(err)
	}
	if app, err := w.DefaultApp(ada); err != nil || app != "home.app" {
		t.Fatalf("DefaultApp = %q, %v", app, err)
	}

	// Make workspaces: Pi -> Team -> Sub.
	team, err := w.MakeWorkspace(owner, pi, WorkspaceKindPlain, "Team", nil, Without{})
	if err != nil {
		t.Fatal(err)
	}
	sub, err := w.MakeWorkspace(owner, team, WorkspaceKindPlain, "Sub", nil, Without{})
	if err != nil {
		t.Fatal(err)
	}

	// Put Ada in Sub only -> Team and Pi are inert ancestors (OnPath = true, Present = false).
	if err := w.PutIn(owner, sub, PersonParty(adaID), ManualSource()); err != nil {
		t.Fatal(err)
	}
	if !w.OnPath(team, ada) || !w.OnPath(pi, ada) {
		t.Fatal("Pi and Team should be on Ada's presence path")
	}
	teamInfo, err := w.WorkspaceInfo(ada, team)
	if err != nil {
		t.Fatal(err)
	}
	if teamInfo.Present {
		t.Fatal("Ada should see Team as inert (Present=false)")
	}
	subInfo, err := w.WorkspaceInfo(ada, sub)
	if err != nil || !subInfo.Present {
		t.Fatalf("Ada should be present in Sub: %+v, %v", subInfo, err)
	}

	// Make a board in Team, link it in Sub, verify linkCount and unlink expect="remove" on last link.
	bID, err := w.MakeThing(owner, team, board.Name, "Main Board", nil, Without{}, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.LinkThing(owner, sub, bID, Without{}); err != nil {
		t.Fatal(err)
	}
	// Rename thing in Sub.
	if err := w.RenameThing(owner, sub, bID, "Renamed Board"); err != nil {
		t.Fatal(err)
	}
	list, err := w.ThingsList(ada, sub, NoKind, "here")
	if err != nil || len(list) != 1 || list[0].Name != "Renamed Board" {
		t.Fatalf("ThingsList = %+v, %v", list, err)
	}

	// Unlink from Team (linkCount 2 -> 1 => removed).
	out, err := w.UnlinkThing(owner, team, bID, "remove")
	if err != nil || out != "removed" {
		t.Fatalf("unlink 1 = %q, %v", out, err)
	}
	// Unlink last link with expect="remove" -> refused with lastLink.
	_, err = w.UnlinkThing(owner, sub, bID, "remove")
	assertErrContains(t, err, "last link")

	// Fixed thing cannot be linked elsewhere or unlinked.
	fixedID, err := w.MakeThing(server, pi, cfg.Name, "Root Config", nil, Without{}, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.LinkThing(owner, team, fixedID, Without{}); err == nil {
		t.Fatal("fixed thing should not link elsewhere")
	}
	if _, err := w.UnlinkThing(owner, pi, fixedID, ""); err == nil {
		t.Fatal("fixed thing should not unlink")
	}

	// HideThing refuses hiding directly linked thing (fromAboveOnly), allows hiding inherited thing.
	if err := w.HideThing(owner, sub, bID, false); err == nil {
		t.Fatal("cannot hide directly linked thing")
	}
	if err := w.HideThing(owner, sub, fixedID, false); err != nil {
		t.Fatalf("should hide inherited thing: %v", err)
	}

	// SetTick: placement rules (management tick to Agents refused, owner manageTicks withhold refused, belowLink refused).
	if err := w.SetTick(owner, TickInput{Workspace: team, Thing: team, Party: AgentsParty(), Tick: TickManagePeople, Gives: new(true)}); err == nil {
		t.Fatal("management tick to Agents should be refused")
	}
	if err := w.SetTick(owner, TickInput{Workspace: team, Thing: team, Party: PersonParty(owner.Person), Tick: TickManageTicks, Gives: new(false)}); err == nil {
		t.Fatal("withholding owner manageTicks should be refused")
	}
	if err := w.SetTick(owner, TickInput{Workspace: team, Thing: fixedID, Party: EveryoneParty(), Tick: "use", Gives: new(true)}); err == nil {
		t.Fatal("giving tick below link should be refused")
	}

	// WhoMay returns columns and lines for bID in sub.
	cols, lines, err := w.WhoMay(owner, sub, bID)
	if err != nil || len(cols) != 4 || len(lines) < 2 {
		t.Fatalf("WhoMay = cols:%d lines:%d err:%v", len(cols), len(lines), err)
	}

	// Marks: rising mark enforces monotonicity and fallback deletes row.
	w.RegisterMark(&MarkSpec{Name: "readAt", Fallback: float64(0), Rises: true})
	if err := w.SetMark(ada, sub, bID, "readAt", float64(100)); err != nil {
		t.Fatal(err)
	}
	if err := w.SetMark(ada, sub, bID, "readAt", float64(50)); err == nil {
		t.Fatal("rising mark below stored value should fail with markBelow")
	}

	// Archive and restore Sub.
	if archived, err := w.ArchiveWorkspace(owner, team, sub, true); err != nil || !archived {
		t.Fatalf("archive = %v, %v", archived, err)
	}
	if _, err := w.WorkspaceInfo(ada, sub); err == nil {
		t.Fatal("archived workspace should not be accessible")
	}
	if archived, err := w.ArchiveWorkspace(owner, team, sub, false); err != nil || archived {
		t.Fatalf("restore = %v, %v", archived, err)
	}
	if info, err := w.WorkspaceInfo(ada, sub); err != nil || !info.Present {
		t.Fatalf("restored workspace should be accessible again: %+v, %v", info, err)
	}

	// MoveWorkspace: create Other under Pi, move Sub from Team to Other, refuse moving Team into Sub.
	other, err := w.MakeWorkspace(owner, pi, WorkspaceKindPlain, "Other", nil, Without{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.MoveWorkspace(owner, pi, team, sub); err == nil {
		t.Fatal("moving workspace into its descendant should be refused")
	}
	if _, err := w.MoveWorkspace(owner, team, sub, other); err != nil {
		t.Fatal(err)
	}
	subInfo2, err := w.WorkspaceInfo(owner, sub)
	if err != nil || subInfo2.Parent != other {
		t.Fatalf("moved sub parent = %+v, %v", subInfo2, err)
	}

	// Invites: guest invite auto-creates Guests group, two-phase spend works, guestsOut enforced.
	guestLink, err := w.CreateInvite(owner, InviteArgs{Workspace: other, Role: "guest", Note: "for Leo"})
	if err != nil {
		t.Fatal(err)
	}
	asks, err := w.RedeemInvite(guestLink, "", "")
	if err != nil || asks.Kind != "asks" || asks.Note != "for Leo" {
		t.Fatalf("unnamed redeem = %+v, %v", asks, err)
	}
	made, err := w.RedeemInvite(guestLink, "", "Leo")
	if err != nil || made.Kind != "made" || made.Person == "" {
		t.Fatalf("named redeem = %+v, %v", made, err)
	}
	// Idempotent retry returns same person.
	retry, err := w.RedeemInvite(guestLink, "", "OtherName")
	if err != nil || retry.Kind != "made" || retry.Person != made.Person {
		t.Fatalf("idempotent retry = %+v, %v", retry, err)
	}
	// Spend completes one-use invite; second spend is lost.
	if spent, err := w.SpendInvite(guestLink, made.Person); err != nil || spent != "spent" {
		t.Fatalf("spend = %q, %v", spent, err)
	}
	if spent2, err := w.SpendInvite(guestLink, made.Person); err != nil || spent2 != "lost" {
		t.Fatalf("second spend = %q, %v", spent2, err)
	}

	// IsMultiUseInvite is safe concurrently with RedeemInvite.
	multiLink, err := w.CreateInvite(owner, InviteArgs{Workspace: other, Role: "member", Several: true})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_ = w.IsMultiUseInvite(multiLink)
			_, _ = w.RedeemInvite(multiLink, "", fmt.Sprintf("Guest%d", idx))
		}(i)
	}
	wg.Wait()
	if !w.IsMultiUseInvite(multiLink) {
		t.Fatal("expected multi-use invite to report true")
	}

	// Cleanup: automated source retirement removes source rows, managed groups, and orphan persons.
	shareSrc := ThingSource("share-1")
	guestFromShare, err := w.CreatePerson("GuestX", shareSrc, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.PutIn(server, other, PersonParty(guestFromShare), shareSrc); err != nil {
		t.Fatal(err)
	}
	signedOut, err := w.DeleteEverythingFrom(shareSrc)
	if err != nil || !slices.Equal(signedOut, []string{guestFromShare}) {
		t.Fatalf("cleanup signedOut = %v, %v", signedOut, err)
	}

	// SelectionList: register selection and query.
	w.RegisterSelection(&SelectionSpec{Name: "all-boards", ThingKinds: []string{board.Name}, Depth: "below"})
	selRows, err := w.SelectionList(owner, other, "all-boards")
	if err != nil || len(selRows) != 1 || selRows[0].Thing != bID {
		t.Fatalf("SelectionList = %+v, %v", selRows, err)
	}

	// Fenced two-phase secret records.
	if err := w.ClaimSecretWriter("w1"); err != nil {
		t.Fatal(err)
	}
	if err := w.ReserveSecret("w1", "hash1", bID, fixedID, "ref1", "rev1"); err != nil {
		t.Fatal(err)
	}
	if err := w.ReserveSecret("stale", "hash2", bID, fixedID, "ref2", "rev2"); err == nil {
		t.Fatal("stale writer should be fenced")
	}
	if err := w.CommitSecret("w1", "hash1"); err != nil {
		t.Fatal(err)
	}

	// RemoveWorkspace cuts line and enqueues p4.things.remove + workspace-change jobs.
	w.DrainJobs()
	if err := w.RemoveWorkspace(owner, other, sub); err != nil {
		t.Fatal(err)
	}
	jobs := w.DrainJobs()
	if len(jobs) != 2 || jobs[0].Kind != JobRemove || jobs[1].Kind != JobWorkspaceChanges {
		t.Fatalf("expected [JobRemove JobWorkspaceChanges], got %+v", jobs)
	}
}

func TestPrivatePreviewMatchesRemainingAccess(t *testing.T) {
	w, _, _, _ := openTestWorld(t)
	owner := PersonCaller(w.MachineOwner())
	parent := w.Pi()
	child, err := w.MakeWorkspace(owner, parent, WorkspaceKindPlain, "Team", nil, Without{})
	if err != nil {
		t.Fatal(err)
	}
	add := func(name string) Party {
		t.Helper()
		id, err := w.CreatePerson(name, ThingsPluginSource(), false)
		if err != nil {
			t.Fatal(err)
		}
		party := PersonParty(id)
		if err := w.PutIn(owner, parent, party, ManualSource()); err != nil {
			t.Fatal(err)
		}
		return party
	}
	inherited, local, shown, member := add("Inherited"), add("Local"), add("Shown"), add("Member")
	if err := w.PutIn(owner, child, local, ManualSource()); err != nil {
		t.Fatal(err)
	}
	if err := w.HideParty(owner, child, shown, true); err != nil {
		t.Fatal(err)
	}
	group, err := w.MakeGroup(owner, child, "Local group")
	if err != nil {
		t.Fatal(err)
	}
	if err := w.AddGroupMember(owner, group, member.Person, ManualSource()); err != nil {
		t.Fatal(err)
	}
	above, err := w.MakeGroup(owner, parent, "Parent group")
	if err != nil {
		t.Fatal(err)
	}
	rows, err := w.PeopleList(owner, child)
	if err != nil {
		t.Fatal(err)
	}
	want := map[Party]bool{
		inherited: true, GroupParty(above): true,
		PersonParty(owner.Person): false, local: false, shown: false, member: false, GroupParty(group): false,
	}
	for _, row := range rows {
		if leaves, ok := want[row.Party]; ok {
			if row.LeavingIfPrivate == nil || *row.LeavingIfPrivate != leaves {
				t.Fatalf("wrong preview for %s, want leaving=%v", row.Name, leaves)
			}
			delete(want, row.Party)
		}
	}
	if len(want) != 0 {
		t.Fatalf("missing parties in preview: %v", want)
	}
	if err := w.SetShowsPeople(owner, child, false); err != nil {
		t.Fatal(err)
	}
	for _, party := range []Party{inherited, local, shown, member, PersonParty(owner.Person)} {
		info, err := w.WorkspaceInfo(PersonCaller(party.Person), child)
		if present := err == nil && info.Present; present != (party != inherited) {
			t.Fatalf("unexpected access for %v after making private: %v, %v", party, info, err)
		}
	}
}

func TestDeclareRemoteContracts(t *testing.T) {
	rc, err := DeclareRemoteContracts()
	if err != nil {
		t.Fatalf("DeclareRemoteContracts: %v", err)
	}
	if rc.Workspace.Name != ContractWorkspace || rc.DefaultApp.Name != ContractDefaultApp || rc.MyMarks.Name != ContractMyMarks {
		t.Fatalf("unexpected contract names: %+v", rc)
	}
}

func TestMakeThingReleasesLockAroundMakingHookAndRevalidates(t *testing.T) {
	w, err := OpenWorld(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = w.Close() }()

	nearestKind, err := DefineThing("test.nearest", ThingDeclaration{
		Version:  1,
		Stacking: StackingNearest,
		Makers:   MakersPeople,
	})
	if err != nil {
		t.Fatalf("DefineThing: %v", err)
	}

	hookEntered := make(chan struct{}, 2)
	releaseHook := make(chan struct{})
	var retiredMu sync.Mutex
	var retired []string
	var callbackMu sync.Mutex
	var callbackName string
	w.RegisterKind(nearestKind, &KindHookSet{
		Making: func(thingID, ws string, input any) error {
			// Verify w.mu is not held by calling back into World.
			if me, err := w.Me(PersonCaller(w.MachineOwner())); err == nil && me != nil {
				callbackMu.Lock()
				callbackName = me.Name
				callbackMu.Unlock()
			}
			hookEntered <- struct{}{}
			<-releaseHook
			return nil
		},
		Deleted: func(thingID string) error {
			retiredMu.Lock()
			retired = append(retired, thingID)
			retiredMu.Unlock()
			return nil
		},
	})

	owner := PersonCaller(w.MachineOwner())
	pi := w.Pi()

	var wg sync.WaitGroup
	errs := make(chan error, 2)
	ids := make(chan string, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			id, err := w.MakeThing(owner, pi, nearestKind.Name, "Singleton", nil, Without{}, false)
			if err != nil {
				errs <- err
				return
			}
			ids <- id
		}()
	}

	<-hookEntered
	<-hookEntered
	close(releaseHook)
	wg.Wait()
	close(errs)
	close(ids)

	callbackMu.Lock()
	gotName := callbackName
	callbackMu.Unlock()
	if gotName == "" {
		t.Fatalf("expected Making hook callback into World.Me to succeed without deadlocking")
	}
	if len(ids) != 1 || len(errs) != 1 {
		t.Fatalf("expected 1 success and 1 stacking error, got ids=%d errs=%d", len(ids), len(errs))
	}
	runner := NewJobRunner(w, nil)
	if err := runner.RunPending(context.Background()); err != nil {
		t.Fatalf("RunPending: %v", err)
	}
	retiredMu.Lock()
	gotRetired := len(retired)
	retiredMu.Unlock()
	if gotRetired != 1 {
		t.Fatalf("expected aborted concurrent MakeThing to enqueue JobRetire once, got %v", retired)
	}
}
