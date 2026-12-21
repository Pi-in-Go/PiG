package mcp

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/documents"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/store"
	chordsqlitenode "github.com/Pi-in-Go/PiG/chord/sqlite/node"
)

func openMcpStoreAtDB(t *testing.T, dbPath string, preSeed func(h host.FacetHost) error) (host.Host, *host.Reference, func()) {
	t.Helper()
	ctx := context.Background()
	db, err := chordsqlitenode.OpenNodeSqliteDatabase(dbPath, chordsqlitenode.NodeSqliteDatabaseOptions{})
	if err != nil {
		t.Fatalf("OpenNodeSqliteDatabase: %v", err)
	}
	cs, err := store.OpenStore(store.SqliteBackend(db), ctx, store.StoreOptions{})
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	srvAddr := base.ServerAddress()
	h, err := host.CreateHost(host.HostOptions{
		Address:      &srvAddr,
		Principal:    base.ServerPrincipalValue,
		PrincipalKey: base.PrincipalKeyFunc,
		Store:        cs,
		OnError:      func(e host.HostError) { t.Errorf("host error: %s %+v", e.Kind, e.Failure) },
	})
	if err != nil {
		_ = cs.Close(ctx)
		t.Fatalf("CreateHost: %v", err)
	}

	facet := host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
		if preSeed != nil {
			return preSeed(fh)
		}
		return ServeStore(fh)
	})
	report, err := h.Load([]host.HostFacet{{Name: PluginName, Facet: facet}}, ctx)
	if err != nil || len(report.Failed) > 0 {
		_ = h.Close(ctx)
		_ = cs.Close(ctx)
		t.Fatalf("Load: err=%v failed=%v", err, report.Failed)
	}

	var ref *host.Reference
	if preSeed == nil {
		ref, err = h.Get(ctx, McpStore, delta.NewJsonObject(0), host.GetOptions{})
		if err != nil {
			_ = h.Close(ctx)
			_ = cs.Close(ctx)
			t.Fatalf("Get McpStore: %v", err)
		}
	}

	cleanup := func() {
		if ref != nil {
			ref.Release()
		}
		_ = h.Close(ctx)
		_ = cs.Close(ctx)
	}
	return h, ref, cleanup
}

func keyReadObj(t *testing.T, ctx context.Context, ref *host.Reference, key string) *delta.JsonObject {
	t.Helper()
	v, _, err := ref.Keyed("servers").Get(ctx, key)
	if err != nil {
		t.Fatalf("Keyed(servers).Get(%q): %v", key, err)
	}
	obj, _ := v.(*delta.JsonObject)
	return obj
}

// Ports apps/p4/plugins/mcp/test/store.test.ts:
// covers persisted v1/v2 -> v3 migration and McpStore token lifecycle methods.
func TestStoreMigrationsAndTokenLifecycle(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "mcp-store.sqlite")

	// Seed a v1 keyed document (`pi.mcp.servers` v1) via a helper local contract.
	serversV1Doc := mustDefineDocument(PluginID("servers"), documents.DocumentOptions{
		Schema:  StoredV1Schema,
		Version: 1,
		Keyed:   true,
		Persist: true,
		Initial: func() *delta.JsonObject {
			return delta.JsonObjectOf("transport", nil)
		},
		CheckpointWhen: func(*delta.JsonObject, []delta.Op, documents.CheckpointInfo) bool {
			return true
		},
	})
	seedV1Contract := mustDefineLocalContract(PluginID("store"), contracts.LocalDeclaration{
		Version: 1,
		Params:  contracts.Params{},
		Members: []contracts.LocalEntry{
			contracts.Mem("seed", contracts.NewMethod(contracts.Obj())),
		},
	})
	h1Seed, _, closeV1Seed := openMcpStoreAtDB(t, dbPath, func(fh host.FacetHost) error {
		return fh.Serve(seedV1Contract, host.LocalFactory(func(_ *delta.JsonObject, plain host.Self) (contracts.MembersImplementation, error) {
			self := plain.(host.StoreSelf)
			handle := self.Document(serversV1Doc).(documents.KeyedHandle)
			return contracts.MembersImplementation{
				Methods: map[string]contracts.MethodFunction{
					"seed": func(_ delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						return handle.Change(ctx, "s-v1", func(d *delta.Object) (any, error) {
							if err := d.Set("transport", delta.JsonObjectOf("kind", "http", "url", "https://example.test/v1")); err != nil {
								return nil, err
							}
							if err := d.Set("secret", "sec-v1"); err != nil {
								return nil, err
							}
							return nil, d.Set("retired", []any{"sec-v0"})
						})
					},
				},
			}, nil
		}), host.ServeOptions{})
	})
	seedRef1, err := h1Seed.Get(ctx, seedV1Contract, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		closeV1Seed()
		t.Fatalf("Get seedV1Contract: %v", err)
	}
	if _, err := seedRef1.Call("seed", delta.NewJsonObject(0), ctx); err != nil {
		seedRef1.Release()
		closeV1Seed()
		t.Fatalf("seed v1: %v", err)
	}
	seedRef1.Release()
	closeV1Seed()

	// Reopen at current v3 (`ServeStore`) and verify v1 -> v3 migration.
	_, ref1, closeMigrated1 := openMcpStoreAtDB(t, dbPath, nil)
	idsRaw, err := ref1.Call("ids", delta.NewJsonObject(0), ctx)
	if err != nil {
		closeMigrated1()
		t.Fatalf("ids: %v", err)
	}
	ids := asStringSlice(idsRaw)
	if !slices.Equal(ids, []string{"s-v1"}) {
		closeMigrated1()
		t.Fatalf("ids after v1 migration = %v, want [s-v1]", ids)
	}
	obj1 := keyReadObj(t, ctx, ref1, "s-v1")
	if jsonStringValue(obj1, "token") != "sec-v1" || jsonStringValue(obj1, "source") != "" {
		closeMigrated1()
		t.Fatalf("v1 migrated state = %+v, want token=sec-v1 source=\"\"", obj1)
	}
	if retired := asStringSlice(obj1.Value("retired")); !slices.Equal(retired, []string{"sec-v0"}) {
		closeMigrated1()
		t.Fatalf("v1 migrated retired = %v, want [sec-v0]", retired)
	}
	closeMigrated1()

	// Seed a fresh DB with v2 (`pi.mcp.servers` v2) and migrate to v3.
	dbPathV2 := filepath.Join(t.TempDir(), "mcp-store-v2.sqlite")
	serversV2Doc := mustDefineDocument(PluginID("servers"), documents.DocumentOptions{
		Schema:  StoredV2Schema,
		Version: 2,
		Keyed:   true,
		Persist: true,
		Initial: func() *delta.JsonObject {
			return delta.JsonObjectOf("transport", nil, "token", "", "retired", []any{})
		},
		CheckpointWhen: func(*delta.JsonObject, []delta.Op, documents.CheckpointInfo) bool {
			return true
		},
	})
	seedV2Contract := mustDefineLocalContract(PluginID("store"), contracts.LocalDeclaration{
		Version: 2,
		Params:  contracts.Params{},
		Members: []contracts.LocalEntry{
			contracts.Mem("seed", contracts.NewMethod(contracts.Obj())),
		},
	})
	h2Seed, _, closeV2Seed := openMcpStoreAtDB(t, dbPathV2, func(fh host.FacetHost) error {
		return fh.Serve(seedV2Contract, host.LocalFactory(func(_ *delta.JsonObject, plain host.Self) (contracts.MembersImplementation, error) {
			self := plain.(host.StoreSelf)
			handle := self.Document(serversV2Doc).(documents.KeyedHandle)
			return contracts.MembersImplementation{
				Methods: map[string]contracts.MethodFunction{
					"seed": func(_ delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						return handle.Change(ctx, "s-v2", func(d *delta.Object) (any, error) {
							if err := d.Set("transport", delta.JsonObjectOf("kind", "http", "url", "https://example.test/v2")); err != nil {
								return nil, err
							}
							if err := d.Set("token", "tok-v2"); err != nil {
								return nil, err
							}
							return nil, d.Set("retired", []any{"tok-old"})
						})
					},
				},
			}, nil
		}), host.ServeOptions{})
	})
	seedRef2, err := h2Seed.Get(ctx, seedV2Contract, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		closeV2Seed()
		t.Fatalf("Get seedV2Contract: %v", err)
	}
	if _, err := seedRef2.Call("seed", delta.NewJsonObject(0), ctx); err != nil {
		seedRef2.Release()
		closeV2Seed()
		t.Fatalf("seed v2: %v", err)
	}
	seedRef2.Release()
	closeV2Seed()

	_, ref2, closeMigrated2 := openMcpStoreAtDB(t, dbPathV2, nil)
	defer closeMigrated2()
	obj2 := keyReadObj(t, ctx, ref2, "s-v2")
	if jsonStringValue(obj2, "token") != "tok-v2" || jsonStringValue(obj2, "source") != "" {
		t.Fatalf("v2 migrated state = %+v, want token=tok-v2 source=\"\"", obj2)
	}
	if retired := asStringSlice(obj2.Value("retired")); !slices.Equal(retired, []string{"tok-old"}) {
		t.Fatalf("v2 migrated retired = %v, want [tok-old]", retired)
	}

	// Test McpStore mutations on `ref2`.
	if _, err := ref2.Call("make", delta.JsonObjectOf(
		"server", "s-new",
		"transport", delta.JsonObjectOf("kind", "http", "url", "https://api.example.test/mcp"),
		"source", "src-1",
	), ctx); err != nil {
		t.Fatalf("make: %v", err)
	}

	// setToken rejects mismatched URL.
	okVal, err := ref2.Call("setToken", delta.JsonObjectOf(
		"server", "s-new",
		"token", "tok-1",
		"url", "https://other.example.test/mcp",
	), ctx)
	if err != nil || okVal != false {
		t.Fatalf("setToken mismatched URL = (%v, %v), want (false, nil)", okVal, err)
	}

	// setToken accepts matching URL.
	okVal, err = ref2.Call("setToken", delta.JsonObjectOf(
		"server", "s-new",
		"token", "tok-1",
		"url", "https://api.example.test/mcp",
	), ctx)
	if err != nil || okVal != true {
		t.Fatalf("setToken matching URL = (%v, %v), want (true, nil)", okVal, err)
	}

	// setTransport with identical transport preserves token.
	if _, err := ref2.Call("setTransport", delta.JsonObjectOf(
		"server", "s-new",
		"transport", delta.JsonObjectOf("kind", "http", "url", "https://api.example.test/mcp"),
	), ctx); err != nil {
		t.Fatalf("setTransport same: %v", err)
	}
	sNew := keyReadObj(t, ctx, ref2, "s-new")
	if jsonStringValue(sNew, "token") != "tok-1" {
		t.Fatalf("token after identical setTransport = %q, want tok-1", jsonStringValue(sNew, "token"))
	}

	// setTransport with different URL retires tok-1.
	if _, err := ref2.Call("setTransport", delta.JsonObjectOf(
		"server", "s-new",
		"transport", delta.JsonObjectOf("kind", "http", "url", "https://moved.example.test/mcp"),
	), ctx); err != nil {
		t.Fatalf("setTransport moved: %v", err)
	}
	sNew = keyReadObj(t, ctx, ref2, "s-new")
	if jsonStringValue(sNew, "token") != "" || !slices.Equal(asStringSlice(sNew.Value("retired")), []string{"tok-1"}) {
		t.Fatalf("after moved setTransport: token=%q retired=%v", jsonStringValue(sNew, "token"), sNew.Value("retired"))
	}

	// Set tok-2 then dropToken -> retired contains tok-1, tok-2; then forget tok-1.
	if okVal, err := ref2.Call("setToken", delta.JsonObjectOf("server", "s-new", "token", "tok-2", "url", "https://moved.example.test/mcp"), ctx); err != nil || okVal != true {
		t.Fatalf("setToken tok-2: (%v, %v)", okVal, err)
	}
	if _, err := ref2.Call("dropToken", delta.JsonObjectOf("server", "s-new"), ctx); err != nil {
		t.Fatalf("dropToken: %v", err)
	}
	if _, err := ref2.Call("forget", delta.JsonObjectOf("server", "s-new", "tokens", []any{"tok-1"}), ctx); err != nil {
		t.Fatalf("forget: %v", err)
	}
	sNew = keyReadObj(t, ctx, ref2, "s-new")
	if !slices.Equal(asStringSlice(sNew.Value("retired")), []string{"tok-2"}) {
		t.Fatalf("retired after drop+forget = %v, want [tok-2]", sNew.Value("retired"))
	}

	// clear resets server back to initial empty state.
	if _, err := ref2.Call("clear", delta.JsonObjectOf("server", "s-new"), ctx); err != nil {
		t.Fatalf("clear: %v", err)
	}
	sNew = keyReadObj(t, ctx, ref2, "s-new")
	if sNew.Value("transport") != nil || jsonStringValue(sNew, "token") != "" || len(asStringSlice(sNew.Value("retired"))) != 0 {
		t.Fatalf("after clear = %+v", sNew)
	}
}

func jsonStringValue(obj *delta.JsonObject, key string) string {
	if obj == nil {
		return ""
	}
	s, _ := obj.Value(key).(string)
	return s
}

func asStringSlice(v any) []string {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, item := range arr {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}
