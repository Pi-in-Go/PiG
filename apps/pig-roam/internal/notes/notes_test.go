package notes

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/store"
	chordsqlitenode "github.com/Pi-in-Go/PiG/chord/sqlite/node"
)

func openTestNotesEnv(t *testing.T, nowFn func() int64) (*StoreClient, *things.World, *Service, func()) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()

	db, err := chordsqlitenode.OpenNodeSqliteDatabase(filepath.Join(dir, "notes.sqlite"), chordsqlitenode.NodeSqliteDatabaseOptions{})
	if err != nil {
		t.Fatalf("OpenNodeSqliteDatabase: %v", err)
	}
	cs, err := store.OpenStore(store.SqliteBackend(db), ctx, store.StoreOptions{})
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	srvAddr := contracts.Address{Kind: "server"}
	h, err := host.CreateHost(host.HostOptions{
		Address:   &srvAddr,
		Principal: data.Principal(delta.JsonObjectOf("kind", "server")),
		Store:     cs,
		OnError:   func(e host.HostError) { t.Errorf("host error: %s %v", e.Kind, e.Failure) },
	})
	if err != nil {
		_ = cs.Close(ctx)
		t.Fatalf("CreateHost: %v", err)
	}
	report, err := h.Load([]host.HostFacet{{Name: PluginName, Facet: ServerFacet(StoreOptions{Now: nowFn})}}, ctx)
	if err != nil || len(report.Failed) > 0 {
		_ = h.Close(ctx)
		_ = cs.Close(ctx)
		t.Fatalf("Load: err=%v failed=%v", err, report.Failed)
	}
	ref, err := h.Get(ctx, NotesStore, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		_ = h.Close(ctx)
		_ = cs.Close(ctx)
		t.Fatalf("Get NotesStore: %v", err)
	}
	sc := NewStoreClient(ref)

	world, err := things.OpenWorld(filepath.Join(dir, "things.sqlite"))
	if err != nil {
		sc.Release()
		_ = h.Close(ctx)
		_ = cs.Close(ctx)
		t.Fatalf("OpenWorld: %v", err)
	}
	svc := NewService(sc, WorldPeopleResolver{World: world}, world)
	svc.RegisterWithWorld(world)

	return sc, world, svc, func() {
		_ = world.Close()
		sc.Release()
		_ = h.Close(ctx)
		_ = cs.Close(ctx)
	}
}

// Ports apps/p4/plugins/notes/test/store.test.ts.
func TestNotesStore(t *testing.T) {
	ctx := context.Background()
	var clock atomic.Int64
	baseNow := int64(1_700_000_000_000)
	clock.Store(baseNow)

	sc, _, _, cleanup := openTestNotesEnv(t, func() int64 { return clock.Load() })
	defer cleanup()

	ann := things.PersonCaller("ann")
	nbA := "notebook-a"
	nbB := "notebook-b"

	first, err := sc.Add(ctx, nbA, "1", ann)
	if err != nil {
		t.Fatalf("add 1: %v", err)
	}
	if _, err := sc.Add(ctx, nbA, "2", ann); err != nil {
		t.Fatalf("add 2: %v", err)
	}
	// Clock moves backwards by 1000ms: writtenAt must stay strictly monotonic.
	clock.Store(baseNow - 1000)
	if _, err := sc.Add(ctx, nbA, "3", ann); err != nil {
		t.Fatalf("add 3: %v", err)
	}
	if err := sc.Edit(ctx, nbA, first, "1 edited", things.AgentCaller("s1")); err != nil {
		t.Fatalf("edit first: %v", err)
	}
	if _, err := sc.Add(ctx, nbB, "other", ann); err != nil {
		t.Fatalf("add other: %v", err)
	}

	items, _, err := sc.NotesPage(ctx, nbA, OrderNewest, 10, "")
	if err != nil {
		t.Fatalf("NotesPage: %v", err)
	}
	if len(items) != 3 {
		t.Fatalf("len(items) = %d, want 3", len(items))
	}
	wantTexts := []string{"1 edited", "3", "2"}
	wantOffsets := []int64{3, 2, 1}
	for i := range wantTexts {
		if items[i].Text != wantTexts[i] || items[i].WrittenAt-baseNow != wantOffsets[i] {
			t.Fatalf("item[%d] = (%q, +%d), want (%q, +%d)",
				i, items[i].Text, items[i].WrittenAt-baseNow, wantTexts[i], wantOffsets[i])
		}
	}
	if items[0].Author != things.AgentCaller("s1") {
		t.Fatalf("edited author = %+v, want agent s1", items[0].Author)
	}

	// Missing note returns invalid("args") with noNote message.
	if err := sc.Edit(ctx, nbA, "nonexistent", "x", ann); err == nil || !strings.Contains(err.Error(), "has no note") {
		t.Fatalf("edit missing note err = %v, want noNote error", err)
	}
	if err := sc.Remove(ctx, nbA, "nonexistent"); err == nil || !strings.Contains(err.Error(), "has no note") {
		t.Fatalf("remove missing note err = %v, want noNote error", err)
	}

	// setOrder stores one row per notebook.
	if err := sc.SetOrder(ctx, nbA, OrderOldest); err != nil {
		t.Fatalf("SetOrder oldest: %v", err)
	}
	if ord, err := sc.OrderOf(ctx, nbA); err != nil || ord != OrderOldest {
		t.Fatalf("OrderOf = (%q, %v), want oldest", ord, err)
	}
	if err := sc.SetOrder(ctx, nbA, OrderNewest); err != nil {
		t.Fatalf("SetOrder newest: %v", err)
	}
	if ord, err := sc.OrderOf(ctx, nbA); err != nil || ord != OrderNewest {
		t.Fatalf("OrderOf = (%q, %v), want newest", ord, err)
	}

	// clear removes only nbA's notes and order and is idempotent.
	if err := sc.Clear(ctx, nbA); err != nil {
		t.Fatalf("Clear 1: %v", err)
	}
	if err := sc.Clear(ctx, nbA); err != nil {
		t.Fatalf("Clear 2: %v", err)
	}
	if itemsA, _, err := sc.NotesPage(ctx, nbA, OrderNewest, 10, ""); err != nil || len(itemsA) != 0 {
		t.Fatalf("nbA after clear = (%d, %v), want 0", len(itemsA), err)
	}
	if itemsB, _, err := sc.NotesPage(ctx, nbB, OrderNewest, 10, ""); err != nil || len(itemsB) != 1 {
		t.Fatalf("nbB after clear = (%d, %v), want 1", len(itemsB), err)
	}
}

// Ports core scenarios from apps/p4/plugins/notes/test/server.test.ts.
func TestNotesServer(t *testing.T) {
	ctx := context.Background()
	sc, world, svc, cleanup := openTestNotesEnv(t, nil)
	defer cleanup()

	ownerID := world.MachineOwner()
	owner := things.PersonCaller(ownerID)
	pi := world.Pi()

	// Make a notebook with an optional first note via making hook.
	nbID, err := world.MakeThing(owner, pi, NotesKind.Name, "Field Notes", map[string]any{"text": "First note"}, things.Without{}, false)
	if err != nil {
		t.Fatalf("MakeThing: %v", err)
	}

	page, err := svc.Page(ctx, owner, pi, nbID, nil)
	if err != nil {
		t.Fatalf("Page: %v", err)
	}
	if page.Order != OrderNewest || len(page.Rows) != 1 || page.Rows[0].Text != "First note" {
		t.Fatalf("initial page = %+v", page)
	}

	// Multi-author attribution: person (live name resolution), agent, server.
	adaID, err := world.CreatePerson("Ada", things.ThingsPluginSource(), false)
	if err != nil {
		t.Fatalf("CreatePerson Ada: %v", err)
	}
	if err := world.PutIn(owner, pi, things.PersonParty(adaID), things.ManualSource()); err != nil {
		t.Fatalf("PutIn Ada: %v", err)
	}
	ada := things.PersonCaller(adaID)

	if _, err := svc.Add(ctx, ada, pi, nbID, "By Ada"); err != nil {
		t.Fatalf("Add by Ada: %v", err)
	}
	if _, err := svc.Add(ctx, things.ServerCaller(), pi, nbID, "By Server"); err != nil {
		t.Fatalf("Add by Server: %v", err)
	}
	if _, err := sc.Add(ctx, nbID, "By Agent", things.AgentCaller("sess-1")); err != nil {
		t.Fatalf("Add by Agent: %v", err)
	}

	page, err = svc.Page(ctx, owner, pi, nbID, nil)
	if err != nil {
		t.Fatalf("Page after authors: %v", err)
	}
	if len(page.Rows) != 4 {
		t.Fatalf("len(rows) = %d, want 4", len(page.Rows))
	}
	if page.Rows[0].Author != (Author{Kind: "agent", Session: "sess-1"}) {
		t.Fatalf("row[0] author = %+v, want agent sess-1", page.Rows[0].Author)
	}
	if page.Rows[1].Author != (Author{Kind: "server"}) {
		t.Fatalf("row[1] author = %+v, want server", page.Rows[1].Author)
	}
	if page.Rows[2].Author != (Author{Kind: "person", Person: adaID, Name: "Ada"}) {
		t.Fatalf("row[2] author = %+v, want person Ada", page.Rows[2].Author)
	}

	// Renaming Ada updates live attribution.
	if err := world.RenamePerson(ada, adaID, "Ada Lovelace"); err != nil {
		t.Fatalf("RenamePerson: %v", err)
	}
	page, err = svc.Page(ctx, owner, pi, nbID, nil)
	if err != nil {
		t.Fatalf("Page after rename: %v", err)
	}
	if page.Rows[2].Author.Name != "Ada Lovelace" {
		t.Fatalf("renamed author = %+v, want Ada Lovelace", page.Rows[2].Author)
	}

	// Withholding write from Ada denies Add/Edit/Remove/SetOrder but keeps Read.
	falseVal := false
	if err := world.SetTick(owner, things.TickInput{
		Workspace: pi, Thing: nbID, Party: things.PersonParty(adaID), Tick: TickWrite, Gives: &falseVal,
	}); err != nil {
		t.Fatalf("SetTick withhold write: %v", err)
	}
	if _, err := svc.Add(ctx, ada, pi, nbID, "denied"); err == nil {
		t.Fatalf("expected Add denied when write withheld")
	}
	if _, err := svc.Page(ctx, ada, pi, nbID, nil); err != nil {
		t.Fatalf("expected Page allowed with read tick: %v", err)
	}

	// Pagination (PageSize=50) + orderChanged cursor check + CallerList.More & order reset.
	nb2, err := world.MakeThing(owner, pi, NotesKind.Name, "Many Notes", nil, things.Without{}, false)
	if err != nil {
		t.Fatalf("MakeThing nb2: %v", err)
	}
	for i := range 65 {
		if _, err := svc.Add(ctx, owner, pi, nb2, fmt.Sprintf("n%d", i)); err != nil {
			t.Fatalf("Add n%d: %v", i, err)
		}
	}

	p1, err := svc.Page(ctx, owner, pi, nb2, nil)
	if err != nil {
		t.Fatalf("Page 1: %v", err)
	}
	if len(p1.Rows) != PageSize || !strings.HasPrefix(p1.Next, "newest:") {
		t.Fatalf("page 1 = len %d next %q", len(p1.Rows), p1.Next)
	}
	p2, err := svc.Page(ctx, owner, pi, nb2, &p1.Next)
	if err != nil {
		t.Fatalf("Page 2: %v", err)
	}
	if len(p2.Rows) != 15 || p2.Next != "" {
		t.Fatalf("page 2 = len %d next %q", len(p2.Rows), p2.Next)
	}

	// Changing order invalidates prior cursor with MsgOrderChanged.
	list := svc.OpenList(owner, pi, nb2)
	v1, err := list.Value(ctx)
	if err != nil || len(v1.Rows) != PageSize || !v1.MoreAfter {
		t.Fatalf("CallerList initial = (len %d, more %v, err %v)", len(v1.Rows), v1.MoreAfter, err)
	}
	if err := list.More(ctx); err != nil {
		t.Fatalf("CallerList.More: %v", err)
	}
	v2, err := list.Value(ctx)
	if err != nil || len(v2.Rows) != 65 || v2.MoreAfter {
		t.Fatalf("CallerList after More = (len %d, more %v, err %v)", len(v2.Rows), v2.MoreAfter, err)
	}

	if err := svc.SetOrder(ctx, owner, pi, nb2, OrderOldest); err != nil {
		t.Fatalf("SetOrder oldest: %v", err)
	}
	if _, err := svc.Page(ctx, owner, pi, nb2, &p1.Next); err == nil || !strings.Contains(err.Error(), "order changed") {
		t.Fatalf("stale cursor err = %v, want order changed", err)
	}
	// CallerList resets to 1 page on order change and returns oldest first.
	v3, err := list.Value(ctx)
	if err != nil || len(v3.Rows) != PageSize || !v3.MoreAfter || v3.Rows[0].Text != "n0" {
		t.Fatalf("CallerList after order change = (len %d, more %v, first %q, err %v)", len(v3.Rows), v3.MoreAfter, v3.Rows[0].Text, err)
	}

	// Deleted hook clears notes.
	if err := svc.Deleted(ctx, nb2); err != nil {
		t.Fatalf("Deleted: %v", err)
	}
	empty, err := svc.Page(ctx, owner, pi, nb2, nil)
	if err != nil || len(empty.Rows) != 0 || empty.Order != OrderNewest {
		t.Fatalf("after Deleted = %+v, err=%v", empty, err)
	}
}

type mockNotebookRef struct {
	id        string
	name      string
	svc       *Service
	caller    things.Caller
	workspace string
	read      bool
	write     bool
}

func (m *mockNotebookRef) ThingID() string { return m.id }
func (m *mockNotebookRef) Name() string    { return m.name }
func (m *mockNotebookRef) HasTick(tick string) bool {
	if tick == TickWrite {
		return m.write
	}
	if tick == TickRead {
		return m.read || m.write
	}
	return false
}
func (m *mockNotebookRef) Page(ctx context.Context, after *string) (NotesPage, error) {
	return m.svc.Page(ctx, m.caller, m.workspace, m.id, after)
}
func (m *mockNotebookRef) Add(ctx context.Context, text string) (string, error) {
	return m.svc.Add(ctx, m.caller, m.workspace, m.id, text)
}
func (m *mockNotebookRef) Edit(ctx context.Context, noteID, text string) error {
	return m.svc.Edit(ctx, m.caller, m.workspace, m.id, noteID, text)
}
func (m *mockNotebookRef) Remove(ctx context.Context, noteID string) error {
	return m.svc.Remove(ctx, m.caller, m.workspace, m.id, noteID)
}
func (m *mockNotebookRef) SetOrder(ctx context.Context, order NotesOrder) error {
	return m.svc.SetOrder(ctx, m.caller, m.workspace, m.id, order)
}

// Ports apps/p4/plugins/notes/test/worker.test.ts.
func TestNotesWorkerTools(t *testing.T) {
	ctx := context.Background()
	_, world, svc, cleanup := openTestNotesEnv(t, nil)
	defer cleanup()

	owner := things.PersonCaller(world.MachineOwner())
	pi := world.Pi()

	nb1, err := world.MakeThing(owner, pi, NotesKind.Name, "Shared", nil, things.Without{}, false)
	if err != nil {
		t.Fatalf("MakeThing nb1: %v", err)
	}
	nb2, err := world.MakeThing(owner, pi, NotesKind.Name, "ReadOnly", nil, things.Without{}, false)
	if err != nil {
		t.Fatalf("MakeThing nb2: %v", err)
	}

	// Empty held list exposes no tools.
	emptyPart := BuildHarnessPart(nil)
	if emptyPart.Namespace.Name != "notes" || len(emptyPart.Tools) != 0 {
		t.Fatalf("empty part = %+v", emptyPart)
	}

	ref1 := &mockNotebookRef{id: nb1, name: "Shared", svc: svc, caller: things.ServerCaller(), workspace: pi, read: true, write: true}
	ref2 := &mockNotebookRef{id: nb2, name: "ReadOnly", svc: svc, caller: things.ServerCaller(), workspace: pi, read: true, write: false}

	part := BuildHarnessPart([]NotebookRef{ref1, ref2})
	if len(part.Tools) != 3 {
		t.Fatalf("len(tools) = %d, want 3", len(part.Tools))
	}
	byName := make(map[string]AgentTool, len(part.Tools))
	for _, tool := range part.Tools {
		byName[tool.Name] = tool
	}
	if byName["notes_list"].Replay != "safe" || byName["notes_read"].Replay != "safe" || byName["notes_write"].Replay != "" {
		t.Fatalf("unexpected replay flags: list=%q read=%q write=%q",
			byName["notes_list"].Replay, byName["notes_read"].Replay, byName["notes_write"].Replay)
	}

	// notes_list returns both notebooks with accurate read/write flags.
	listRes, err := byName["notes_list"].Execute(ctx, nil)
	if err != nil {
		t.Fatalf("notes_list: %v", err)
	}
	var entries []NotesListEntry
	if err := json.Unmarshal([]byte(listRes.Text), &entries); err != nil {
		t.Fatalf("unmarshal notes_list: %v", err)
	}
	if len(entries) != 2 || !entries[0].Write || entries[1].Write || !entries[1].Read {
		t.Fatalf("entries = %+v", entries)
	}

	// notes_write add, edit, order, remove.
	addRes, err := byName["notes_write"].Execute(ctx, map[string]any{
		"notebook": nb1,
		"change":   map[string]any{"kind": "add", "text": "hello"},
	})
	if err != nil {
		t.Fatalf("notes_write add: %v", err)
	}
	var wr NotesWriteResult
	if err := json.Unmarshal([]byte(addRes.Text), &wr); err != nil || wr.Note == "" {
		t.Fatalf("notes_write add result = %q, err=%v", addRes.Text, err)
	}

	if _, err := byName["notes_write"].Execute(ctx, map[string]any{
		"notebook": nb1,
		"change":   map[string]any{"kind": "edit", "note": wr.Note, "text": "hello edited"},
	}); err != nil {
		t.Fatalf("notes_write edit: %v", err)
	}

	if _, err := byName["notes_write"].Execute(ctx, map[string]any{
		"notebook": nb1,
		"change":   map[string]any{"kind": "order", "order": "oldest"},
	}); err != nil {
		t.Fatalf("notes_write order: %v", err)
	}

	// notes_read reflects the edit and order.
	readRes, err := byName["notes_read"].Execute(ctx, map[string]any{"notebook": nb1})
	if err != nil {
		t.Fatalf("notes_read: %v", err)
	}
	var readPage NotesPage
	if err := json.Unmarshal([]byte(readRes.Text), &readPage); err != nil {
		t.Fatalf("unmarshal notes_read: %v", err)
	}
	if readPage.Order != OrderOldest || len(readPage.Rows) != 1 || readPage.Rows[0].Text != "hello edited" {
		t.Fatalf("readPage = %+v", readPage)
	}

	// Writing to read-only notebook nb2 is refused as invalid args (not in writable set).
	if _, err := byName["notes_write"].Execute(ctx, map[string]any{
		"notebook": nb2,
		"change":   map[string]any{"kind": "add", "text": "nope"},
	}); err == nil || !strings.Contains(err.Error(), "you have no notebook") {
		t.Fatalf("write to read-only err = %v, want invalid notebook error", err)
	}

	// Live tick revocation after tool offer refuses with forbidden.
	ref1.write = false
	if _, err := byName["notes_write"].Execute(ctx, map[string]any{
		"notebook": nb1,
		"change":   map[string]any{"kind": "remove", "note": wr.Note},
	}); err == nil || !strings.Contains(err.Error(), "may not write") {
		t.Fatalf("write after live revoke err = %v, want forbidden", err)
	}
	ref1.read = false
	if _, err := byName["notes_read"].Execute(ctx, map[string]any{"notebook": nb1}); err == nil || !strings.Contains(err.Error(), "may not read") {
		t.Fatalf("read after live revoke err = %v, want forbidden", err)
	}
}

func TestNotesKindHooksOnLockedOSThread(t *testing.T) {
	ctx := context.Background()
	_, world, svc, cleanup := openTestNotesEnv(t, nil)
	defer cleanup()

	owner := things.PersonCaller(world.MachineOwner())
	pi := world.Pi()

	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		nbID, err := world.MakeThing(owner, pi, NotesKind.Name, "Locked Notes", map[string]any{"text": "Hello from locked OS thread"}, things.Without{}, false)
		if err != nil {
			t.Errorf("MakeThing NotesKind on locked OS thread: %v", err)
			return
		}
		page, err := svc.Page(ctx, owner, pi, nbID, nil)
		if err != nil {
			t.Errorf("svc.Page: %v", err)
			return
		}
		if len(page.Rows) != 1 || page.Rows[0].Text != "Hello from locked OS thread" {
			t.Errorf("unexpected rows: %+v", page.Rows)
			return
		}
		if _, err := world.UnlinkThing(owner, pi, nbID, "delete"); err != nil {
			t.Errorf("UnlinkThing NotesKind on locked OS thread: %v", err)
			return
		}
		if err := things.NewJobRunner(world, nil).RunPending(ctx); err != nil {
			t.Errorf("JobRunner.RunPending (Deleted hook) on locked OS thread: %v", err)
		}
	}()
	<-done
}
