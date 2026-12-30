package roamsessions

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/documents"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/store"
	chordsqlitenode "github.com/Pi-in-Go/PiG/chord/sqlite/node"
)

// Ports apps/p4/plugins/sessions/test/recent.test.ts.
func TestRecentFolders(t *testing.T) {
	ctx := context.Background()

	// Synthetic recent-folders table mirroring upstream tables.ts `RecentTable` + `AgentStore.recent.ofMachine`.
	recentTable, err := store.DefineTable(PluginID("recent"), store.TableOptions{
		Version: 1,
		Columns: []store.ColumnProp{
			store.Col("person", store.Str()),
			store.Col("machine", store.Str()),
			store.Col("folder", store.Str()),
			store.Col("usedAt", store.Int()),
		},
		Key: []string{"person", "machine", "folder"},
		Indexes: store.IndexRecords{
			{Name: "by_used", Columns: []string{"person", "machine", "usedAt", "folder"}},
		},
	})
	if err != nil {
		t.Fatalf("DefineTable: %v", err)
	}

	recentStoreContract := mustLocalContract(PluginID("test-recent-store"), contracts.LocalDeclaration{
		Version: 1,
		Params:  contracts.Params{},
		Members: []contracts.LocalEntry{
			contracts.Mem("recent", contracts.Queries(contracts.Str(), []contracts.Property{
				contracts.Prop("ofMachine", contracts.Obj(
					contracts.Prop("person", contracts.Str()),
					contracts.Prop("machine", contracts.Str()),
				)),
			})),
			contracts.Mem("record", contracts.NewMethod(contracts.Obj(
				contracts.Prop("person", contracts.Str()),
				contracts.Prop("machine", contracts.Str()),
				contracts.Prop("folder", contracts.Str()),
				contracts.Prop("usedAt", contracts.Int()),
			))),
		},
	})

	dbPath := filepath.Join(t.TempDir(), "recent.sqlite")
	db, err := chordsqlitenode.OpenNodeSqliteDatabase(dbPath, chordsqlitenode.NodeSqliteDatabaseOptions{})
	if err != nil {
		t.Fatalf("OpenNodeSqliteDatabase: %v", err)
	}
	st, err := store.OpenStore(store.SqliteBackend(db), ctx, store.StoreOptions{})
	if err != nil {
		_ = db.Close()
		t.Fatalf("OpenStore: %v", err)
	}
	defer func() {
		_ = st.Close(ctx)
		_ = db.Close()
	}()

	addr := base.ServerAddress()
	h, err := host.CreateHost(host.HostOptions{
		Address:      &addr,
		Store:        st,
		Principal:    base.ServerPrincipalValue,
		PrincipalKey: base.PrincipalKeyFunc,
	})
	if err != nil {
		t.Fatalf("CreateHost: %v", err)
	}
	defer func() { _ = h.Close(ctx) }()

	makePlugin := func() host.HostFacet {
		return host.HostFacet{
			Name: PluginName,
			Facet: host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
				if err := fh.Serve(
					recentStoreContract,
					host.LocalFactory(func(_ *delta.JsonObject, plain host.Self) (contracts.MembersImplementation, error) {
						self := plain.(host.StoreSelf)
						tbl := self.Table(recentTable)
						recentQ := self.Queries(
							tbl,
							host.QueriesOptions{
								Map: func(row store.Row, _ host.PartnerRow) (delta.JsonValue, error) {
									s, _ := row["folder"].(string)
									return s, nil
								},
								Reads: []string{"person", "machine", "folder", "usedAt"},
							},
							map[string]host.QueryBuilder{
								"ofMachine": {
									Build: func(args delta.JsonValue) *store.Query {
										obj, _ := args.(*delta.JsonObject)
										person := jsonStr(obj, "person")
										machine := jsonStr(obj, "machine")
										return store.NewQuery(recentTable).
											Where(func(r, _ store.ColumnRefs) store.Condition {
												return store.And(
													store.Eq(r["person"], person),
													store.Eq(r["machine"], machine),
												)
											}).
											OrderBy(func(r, _ store.ColumnRefs) *store.ColumnRef {
												return r["usedAt"]
											}, "desc")
									},
								},
							},
						)
						return contracts.MembersImplementation{
							Queries: map[string]map[string]contracts.NamedQuery[delta.JsonValue, delta.JsonValue]{
								"recent": recentQ,
							},
							Methods: map[string]contracts.MethodFunction{
								"record": func(args delta.JsonValue, callCtx context.Context) (delta.JsonValue, error) {
									obj, _ := args.(*delta.JsonObject)
									person := jsonStr(obj, "person")
									machine := jsonStr(obj, "machine")
									folder := jsonStr(obj, "folder")
									usedAt := jsonInt64(obj, "usedAt")
									_, err := self.Tx(func(tx documents.Tx) (any, error) {
										existing, err := tx.Get(tbl, map[string]any{
											"person":  person,
											"machine": machine,
											"folder":  folder,
										})
										if err != nil {
											return nil, err
										}
										if existing != nil {
											if prev, ok := existing["usedAt"].(int64); ok && prev >= usedAt {
												return nil, nil
											}
										}
										return nil, tx.Put(tbl, store.Row{
											"person":  person,
											"machine": machine,
											"folder":  folder,
											"usedAt":  usedAt,
										})
									}, callCtx)
									return nil, err
								},
							},
						}, nil
					}),
					host.ServeOptions{},
				); err != nil {
					return err
				}
				return ServeRecentFolders(fh, recentStoreContract)
			}),
		}
	}

	if _, err := h.Load([]host.HostFacet{makePlugin()}, ctx); err != nil {
		t.Fatalf("Load: %v", err)
	}

	record := func(person PersonID, machine MachineID, folder string, usedAt int64) {
		_, err := h.Root(func(c host.Ctx) (any, error) {
			ref, err := c.Get(recentStoreContract, delta.NewJsonObject(0), host.GetOptions{ReadyTimeout: durPtr(time.Second)})
			if err != nil {
				return nil, err
			}
			defer ref.Release()
			return ref.Call("record", delta.JsonObjectOf(
				"person", string(person),
				"machine", string(machine),
				"folder", folder,
				"usedAt", usedAt,
			), c)
		}, ctx, host.RootOptions{Principal: base.ServerPrincipalValue})
		if err != nil {
			t.Fatalf("record: %v", err)
		}
	}

	decodeFolders := func(v delta.JsonValue) []string {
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

	ann := base.PersonPrincipal("p-ann", "Ann", "")
	bob := base.PersonPrincipal("p-bob", "Bob", "")
	device := MachineID("m-local")

	t.Run("lists a person's own folders on a machine newest first, live, capped at 5", func(t *testing.T) {
		record("p-ann", device, "/a", 100)
		record("p-bob", device, "/b", 200)

		_, err := h.Root(func(c host.Ctx) (any, error) {
			ref, err := c.Get(RecentFolders, delta.JsonObjectOf("machine", string(device)), host.GetOptions{ReadyTimeout: durPtr(time.Second)})
			if err != nil {
				return nil, err
			}
			defer ref.Release()

			v1 := waitJSONMember(t, c, ref.Member("folders"), func(v delta.JsonValue) bool {
				return slices.Equal(decodeFolders(v), []string{"/a"})
			})
			if !slices.Equal(decodeFolders(v1), []string{"/a"}) {
				t.Fatalf("ann initial = %v, want [/a]", decodeFolders(v1))
			}

			record("p-ann", device, "/c", 300)
			v2 := waitJSONMember(t, c, ref.Member("folders"), func(v delta.JsonValue) bool {
				return slices.Equal(decodeFolders(v), []string{"/c", "/a"})
			})
			if !slices.Equal(decodeFolders(v2), []string{"/c", "/a"}) {
				t.Fatalf("ann live update = %v, want [/c /a]", decodeFolders(v2))
			}

			// Push 4 more folders so total is 6; RecentFolders caps at RecentFoldersLimit (5).
			record("p-ann", device, "/d", 400)
			record("p-ann", device, "/e", 500)
			record("p-ann", device, "/f", 600)
			record("p-ann", device, "/g", 700)
			v3 := waitJSONMember(t, c, ref.Member("folders"), func(v delta.JsonValue) bool {
				return slices.Equal(decodeFolders(v), []string{"/g", "/f", "/e", "/d", "/c"})
			})
			if len(decodeFolders(v3)) != RecentFoldersLimit {
				t.Fatalf("len(folders) = %d, want %d", len(decodeFolders(v3)), RecentFoldersLimit)
			}
			return nil, nil
		}, ctx, host.RootOptions{Principal: ann})
		if err != nil {
			t.Fatalf("Root(ann): %v", err)
		}

		// Bob sees only /b, and Ann on another machine sees [].
		_, err = h.Root(func(c host.Ctx) (any, error) {
			ref, err := c.Get(RecentFolders, delta.JsonObjectOf("machine", string(device)), host.GetOptions{ReadyTimeout: durPtr(time.Second)})
			if err != nil {
				return nil, err
			}
			defer ref.Release()
			waitJSONMember(t, c, ref.Member("folders"), func(v delta.JsonValue) bool {
				return slices.Equal(decodeFolders(v), []string{"/b"})
			})
			return nil, nil
		}, ctx, host.RootOptions{Principal: bob})
		if err != nil {
			t.Fatalf("Root(bob): %v", err)
		}

		_, err = h.Root(func(c host.Ctx) (any, error) {
			ref, err := c.Get(RecentFolders, delta.JsonObjectOf("machine", "m-other"), host.GetOptions{ReadyTimeout: durPtr(time.Second)})
			if err != nil {
				return nil, err
			}
			defer ref.Release()
			val, err := ref.Member("folders").Value()
			if err != nil {
				return nil, err
			}
			if len(decodeFolders(val)) != 0 {
				t.Fatalf("other machine folders = %v, want empty", decodeFolders(val))
			}
			return nil, nil
		}, ctx, host.RootOptions{Principal: ann})
		if err != nil {
			t.Fatalf("Root(ann, other machine): %v", err)
		}
	})

	t.Run("is for a person only: worker and server denied with noRecent", func(t *testing.T) {
		for _, p := range []data.Principal{base.WorkerPrincipal("s1"), base.ServerPrincipalValue} {
			_, err := h.Root(func(c host.Ctx) (any, error) {
				return c.Get(RecentFolders, delta.JsonObjectOf("machine", string(device)), host.GetOptions{ReadyTimeout: durPtr(300 * time.Millisecond)})
			}, ctx, host.RootOptions{Principal: p})
			if err == nil {
				t.Errorf("expected principal %v to be denied RecentFolders", p)
			}
		}
		denied := AdmitRecentFolders(base.ServerPrincipalValue)
		obj, _ := denied.(*delta.JsonObject)
		if jsonStr(obj, "kind") != "deny" {
			t.Fatalf("AdmitRecentFolders(server) = %v, want deny", denied)
		}
	})
}
