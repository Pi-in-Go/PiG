// SPDX-License-Identifier: MIT

package things_test

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/secrets"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/store"
	"github.com/Pi-in-Go/PiG/chord/sqlite/node"
)

type recordHost struct {
	t     *testing.T
	world *things.World
	ref   *host.Reference
	close func()
}

func openRecordHost(t *testing.T, dir string) *recordHost {
	t.Helper()
	r := &recordHost{t: t}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	w, err := things.OpenWorld(filepath.Join(dir, "things.sqlite"), things.StoreConfig{})
	if err != nil {
		t.Fatal(err)
	}
	r.world = w
	var cs *store.ChordStore
	var h host.Host
	r.close = sync.OnceFunc(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if r.ref != nil {
			r.ref.Release()
		}
		if h != nil {
			if err := h.Close(ctx); err != nil {
				t.Error(err)
			}
		}
		if cs != nil {
			if err := cs.Close(ctx); err != nil {
				t.Error(err)
			}
		}
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	})
	t.Cleanup(r.close)
	kind, err := things.DefineThing("test.record-owner", things.ThingDeclaration{
		Version: 1, Makers: things.MakersAnyone, State: map[string]contracts.Schema{"title": contracts.Str()},
	})
	if err != nil {
		t.Fatal(err)
	}
	w.RegisterKind(kind)
	db, err := node.OpenNodeSqliteDatabase(filepath.Join(dir, "chord.sqlite"), node.NodeSqliteDatabaseOptions{})
	if err != nil {
		t.Fatal(err)
	}
	cs, err = store.OpenStore(store.SqliteBackend(db), ctx, store.StoreOptions{})
	if err != nil {
		t.Fatal(err)
	}
	server := base.ServerAddress()
	h, err = host.CreateHost(host.HostOptions{Address: &server, Principal: base.ServerPrincipalValue, PrincipalKey: base.PrincipalKeyFunc, Store: cs})
	if err != nil {
		t.Fatal(err)
	}
	report, err := h.Load([]host.HostFacet{{Name: secrets.ThingsPluginName, Facet: things.ServerFacet(w, nil)}}, ctx)
	if err != nil || len(report.Failed) != 0 {
		t.Fatalf("load: %v, failed: %+v", err, report.Failed)
	}
	r.ref, err = h.Get(ctx, secrets.SecretRecords, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *recordHost) makeThing(name string) string {
	r.t.Helper()
	id, err := r.world.MakeThing(things.PersonCaller(r.world.MachineOwner()), r.world.Pi(), "test.record-owner", name, nil, things.Without{}, false)
	if err != nil {
		r.t.Fatal(err)
	}
	return id
}

func (r *recordHost) call(op string, args *delta.JsonObject) delta.JsonValue {
	r.t.Helper()
	v, err := r.ref.Call(op, args, r.t.Context())
	if err != nil {
		r.t.Fatalf("%s: %v", op, err)
	}
	return v
}

func (r *recordHost) expect(op string, args *delta.JsonObject, want any) {
	r.t.Helper()
	got := r.call(op, args)
	if obj, ok := got.(*delta.JsonObject); ok && (op == "reserve" || op == "commit") {
		got = obj.Value("kind")
	}
	if got != want {
		r.t.Fatalf("%s(%v) = %v, want %v", op, args, got, want)
	}
}

func (r *recordHost) visible(id string, want bool) {
	r.t.Helper()
	key := delta.JsonObjectOf("thing", id, "tokenHash", "hash")
	for name, args := range map[string]*delta.JsonObject{"one": key, "ofThing": delta.JsonObjectOf("thing", id)} {
		q := r.ref.Queries("secrets")[name]
		if q == nil {
			r.t.Fatalf("missing query %s", name)
		}
		page, err := q.Page(args, 2, r.t.Context(), contracts.QueryPageOptions{})
		if err != nil {
			r.t.Fatal(err)
		}
		if !want && len(page.Items) == 0 {
			continue
		}
		if !want || len(page.Items) != 1 {
			r.t.Fatalf("%s returned %d rows, expected visible=%v", name, len(page.Items), want)
		}
		row, ok := page.Items[0].(*delta.JsonObject)
		if !ok || row.Value("tokenHash") != "hash" || row.Value("thing") != id || row.Value("reference") != "ref" || row.Value("vault") != "vault" {
			r.t.Fatalf("%s: unexpected row %v", name, row)
		}
	}
}

func recordIdentity(id string) *delta.JsonObject {
	return delta.JsonObjectOf("thing", id, "tokenHash", "hash", "reference", "ref", "vault", "vault")
}

func recordWrite(id, writer string) *delta.JsonObject {
	row := recordIdentity(id)
	row.Set("writer", writer)
	row.Set("revision", "revision")
	return row
}

func TestServerFacetSecretRecordsBindingAndReopen(t *testing.T) {
	dir := t.TempDir()
	r := openRecordHost(t, dir)
	id, other, removed := r.makeThing("One"), r.makeThing("Two"), r.makeThing("Removed")
	r.call("beginWrites", delta.JsonObjectOf("writer", "first"))
	r.expect("reserve", recordWrite(removed, "first"), "reserved")
	if result, err := r.world.UnlinkThing(things.PersonCaller(r.world.MachineOwner()), r.world.Pi(), removed, "delete"); err != nil || result != "deleted" {
		t.Fatalf("delete: %s, %v", result, err)
	}
	r.expect("commit", recordWrite(removed, "first"), "changed")
	r.call("cancelPending", recordWrite(removed, "first"))
	for _, bad := range []string{"absent", r.world.Pi(), removed} {
		if _, err := r.ref.Call("checkOwner", delta.JsonObjectOf("thing", bad), t.Context()); err == nil {
			t.Fatalf("accepted owner %q", bad)
		}
		r.expect("reserve", recordWrite(bad, "first"), "changed")
	}
	write := recordWrite(id, "first")
	r.expect("reserve", write, "reserved")
	r.expect("reserve", write, "collision")
	r.visible(id, false)
	r.expect("isBound", recordIdentity(id), false)
	for _, field := range []string{"writer", "thing", "reference", "vault", "revision", "tokenHash"} {
		wrong := recordWrite(id, "first")
		wrong.Set(field, other)
		r.expect("commit", wrong, "changed")
	}
	r.expect("commit", write, "committed")
	r.expect("reserve", write, "collision")
	for _, field := range []string{"thing", "tokenHash", "reference", "vault"} {
		wrong := recordIdentity(id)
		wrong.Set(field, other)
		r.expect("isBound", wrong, false)
	}
	r.call("remove", delta.JsonObjectOf("thing", other, "tokenHash", "hash"))
	r.visible(id, true)
	r.close()
	r = openRecordHost(t, dir)
	r.call("checkOwner", delta.JsonObjectOf("thing", id))
	r.expect("isBound", recordIdentity(id), true)
	r.visible(id, true)
	r.call("remove", delta.JsonObjectOf("thing", id, "tokenHash", "hash"))
	r.visible(id, false)
	r.expect("isBound", recordIdentity(id), false)
}

func TestServerFacetSecretRecordsPendingRecovery(t *testing.T) {
	dir := t.TempDir()
	r := openRecordHost(t, dir)
	id := r.makeThing("One")
	first, second := delta.JsonObjectOf("writer", "first"), delta.JsonObjectOf("writer", "second")
	r.call("beginWrites", first)
	old := recordWrite(id, "first")
	r.expect("reserve", old, "reserved")
	r.expect("claimPending", first, nil)
	wrong := recordWrite(id, "first")
	wrong.Set("reference", "another")
	r.call("cancelPending", wrong)
	r.expect("reserve", old, "collision")
	r.call("cancelPending", old)
	r.expect("reserve", old, "reserved")
	r.close()
	r = openRecordHost(t, dir)
	r.call("beginWrites", first)
	r.expect("claimPending", first, nil)
	r.expect("reserve", old, "collision")
	r.call("beginWrites", second)
	r.expect("commit", old, "changed")
	r.expect("reserve", old, "changed")
	claimed, ok := r.call("claimPending", second).(*delta.JsonObject)
	fresh := recordWrite(id, "second")
	for _, key := range fresh.Keys() {
		if !ok || claimed.Value(key) != fresh.Value(key) {
			t.Fatalf("claim pending: wrong %s in %v", key, claimed)
		}
	}
	r.expect("claimPending", second, nil)
	r.call("settlePending", old)
	wrong.Set("writer", "second")
	r.call("settlePending", wrong)
	r.expect("reserve", fresh, "collision")
	r.call("settlePending", claimed)
	r.expect("isBound", recordIdentity(id), false)
	r.expect("reserve", fresh, "reserved")
	r.expect("commit", fresh, "committed")
	r.visible(id, true)
}
