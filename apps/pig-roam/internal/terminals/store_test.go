package terminals

import (
	"context"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/store"
	chordsqlitenode "github.com/Pi-in-Go/PiG/chord/sqlite/node"
)

func openTestStore(t *testing.T, nowFn func() base.EpochMs) (*StoreClient, func()) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()

	db, err := chordsqlitenode.OpenNodeSqliteDatabase(filepath.Join(dir, "terminals.sqlite"), chordsqlitenode.NodeSqliteDatabaseOptions{})
	if err != nil {
		t.Fatalf("OpenNodeSqliteDatabase: %v", err)
	}
	cs, err := store.OpenStore(store.SqliteBackend(db), ctx, store.StoreOptions{})
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	srvAddr := base.ServerAddress()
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
	facet := host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
		return ServeStore(fh, StoreOptions{Now: nowFn})
	})
	report, err := h.Load([]host.HostFacet{{Name: PluginName, Facet: facet}}, ctx)
	if err != nil || len(report.Failed) > 0 {
		_ = h.Close(ctx)
		_ = cs.Close(ctx)
		t.Fatalf("Load: err=%v failed=%v", err, report.Failed)
	}
	ref, err := h.Get(ctx, TerminalsStore, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		_ = h.Close(ctx)
		_ = cs.Close(ctx)
		t.Fatalf("Get TerminalsStore: %v", err)
	}
	sc := NewStoreClient(ref)
	return sc, func() {
		sc.Release()
		_ = h.Close(ctx)
		_ = cs.Close(ctx)
	}
}

// Mirrors test/store.test.ts.
func TestStore(t *testing.T) {
	ctx := context.Background()
	s1 := base.SessionId("s1")
	s2 := base.SessionId("s2")
	at := harness.Location{Machine: "m1", Folder: "/w"}
	ann := things.PersonCaller("ann")

	t.Run("numbers and order", func(t *testing.T) {
		sc, cleanup := openTestStore(t, func() base.EpochMs { return 100 })
		defer cleanup()

		a, err := sc.Insert(ctx, s1, "a", "", at, ann)
		if err != nil {
			t.Fatalf("insert a: %v", err)
		}
		b, err := sc.Insert(ctx, s1, "b", "", at, ann)
		if err != nil {
			t.Fatalf("insert b: %v", err)
		}
		if a.Number != 1 || b.Number != 2 {
			t.Fatalf("numbers = %d, %d", a.Number, b.Number)
		}
		if b.OpenedAt <= a.OpenedAt {
			t.Fatalf("openedAt not increasing: a=%d b=%d", a.OpenedAt, b.OpenedAt)
		}
		if err := sc.Remove(ctx, s1, "a"); err != nil {
			t.Fatalf("remove a: %v", err)
		}
		c, err := sc.Insert(ctx, s1, "c", "", at, ann)
		if err != nil {
			t.Fatalf("insert c: %v", err)
		}
		if c.Number != 1 {
			t.Fatalf("reused number = %d", c.Number)
		}
		d, err := sc.Insert(ctx, s2, "d", "", at, ann)
		if err != nil {
			t.Fatalf("insert d: %v", err)
		}
		if d.Number != 1 {
			t.Fatalf("s2 number = %d", d.Number)
		}
		items, _, err := sc.TerminalsOfSession(ctx, s1, 10, "")
		if err != nil {
			t.Fatalf("TerminalsOfSession: %v", err)
		}
		got := []TerminalId{items[0].Terminal, items[1].Terminal}
		if !reflect.DeepEqual(got, []TerminalId{"b", "c"}) {
			t.Fatalf("items = %v", got)
		}
	})

	t.Run("a terminal's writes", func(t *testing.T) {
		sc, cleanup := openTestStore(t, func() base.EpochMs { return 100 })
		defer cleanup()

		if _, err := sc.Insert(ctx, s1, "a", "", at, ann); err != nil {
			t.Fatalf("insert: %v", err)
		}
		c3, c9 := 3, 9
		if err := sc.SetEnded(ctx, s1, "a", &c3); err != nil {
			t.Fatalf("setEnded 3: %v", err)
		}
		if err := sc.SetEnded(ctx, s1, "a", &c9); err != nil {
			t.Fatalf("setEnded 9: %v", err)
		}
		if err := sc.SetReadAt(ctx, s1, "a", 20); err != nil {
			t.Fatalf("setReadAt 20: %v", err)
		}
		if err := sc.SetReadAt(ctx, s1, "a", 10); err != nil {
			t.Fatalf("setReadAt 10: %v", err)
		}
		rows, _, err := sc.StoredOfSession(ctx, s1, 1, "")
		if err != nil {
			t.Fatalf("StoredOfSession: %v", err)
		}
		if len(rows) != 1 || rows[0].Run.Kind != "ended" || rows[0].Run.ExitCode == nil || *rows[0].Run.ExitCode != 3 {
			t.Fatalf("row = %+v", rows)
		}
		if rows[0].ReadAt != 20 {
			t.Fatalf("readAt = %d", rows[0].ReadAt)
		}
		err = sc.Rename(ctx, s1, "x", "n")
		if err == nil || !strings.Contains(err.Error(), "no terminal") {
			t.Fatalf("expected no terminal error, got %v", err)
		}
	})

	t.Run("keyed calls", func(t *testing.T) {
		sc, cleanup := openTestStore(t, func() base.EpochMs { return 100 })
		defer cleanup()

		key := "task-1"
		if b, err := sc.BeginCall(ctx, s1, key); err != nil || b.Kind != "new" {
			t.Fatalf("begin 1 = %+v err=%v", b, err)
		}
		if b, err := sc.BeginCall(ctx, s1, key); err != nil || b.Kind != "begun" {
			t.Fatalf("begin 2 = %+v err=%v", b, err)
		}
		res := CallResult{Kind: "closed", Window: 1, Terminal: "a"}
		if err := sc.EndCall(ctx, s1, key, res); err != nil {
			t.Fatalf("endCall: %v", err)
		}
		if b, err := sc.BeginCall(ctx, s1, key); err != nil || b.Kind != "done" || b.Result == nil || *b.Result != res {
			t.Fatalf("begin 3 = %+v err=%v", b, err)
		}
		if err := sc.DropCall(ctx, s1, key); err != nil {
			t.Fatalf("dropCall: %v", err)
		}
		if b, err := sc.BeginCall(ctx, s1, key); err != nil || b.Kind != "new" {
			t.Fatalf("begin 4 = %+v err=%v", b, err)
		}

		if _, err := sc.Insert(ctx, s1, "a", "", at, ann); err != nil {
			t.Fatalf("insert: %v", err)
		}
		if _, err := sc.BeginCall(ctx, s1, "k"); err != nil {
			t.Fatalf("beginCall: %v", err)
		}
		if err := sc.Clear(ctx, s1); err != nil {
			t.Fatalf("clear: %v", err)
		}
		rows, _, err := sc.StoredOfSession(ctx, s1, 1, "")
		if err != nil || len(rows) != 0 {
			t.Fatalf("rows after clear = %+v err=%v", rows, err)
		}
		if b, err := sc.BeginCall(ctx, s1, "k"); err != nil || b.Kind != "new" {
			t.Fatalf("begin after clear = %+v err=%v", b, err)
		}
	})
}
