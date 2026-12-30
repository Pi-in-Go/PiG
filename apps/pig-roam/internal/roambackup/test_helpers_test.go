package roambackup

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/backup"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/documents"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/store"
	chordsqlitenode "github.com/Pi-in-Go/PiG/chord/sqlite/node"
)

type testStoreWithWriter struct {
	store store.Store
	host  host.Host
	ref   *host.Reference
	close func()
}

func (w *testStoreWithWriter) add(t *testing.T, n int) int64 {
	t.Helper()
	if _, err := w.ref.Call("add", int64(n), context.Background()); err != nil {
		t.Fatalf("add(%d): %v", n, err)
	}
	return w.store.LastSeq()
}

// openStoreWithWriter mirrors upstream test/store-with-writer.ts: opens a real SQLite-backed
// Chord store with its outbox enabled and a small writer table for committing numbered rows.
func openStoreWithWriter(t *testing.T) *testStoreWithWriter {
	t.Helper()
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "store.sqlite")
	db, err := chordsqlitenode.OpenNodeSqliteDatabase(dbPath, chordsqlitenode.NodeSqliteDatabaseOptions{})
	if err != nil {
		t.Fatalf("OpenNodeSqliteDatabase: %v", err)
	}
	s, err := store.OpenStore(store.SqliteBackend(db), ctx, store.StoreOptions{Outbox: new(true)})
	if err != nil {
		_ = db.Close()
		t.Fatalf("OpenStore: %v", err)
	}
	tbl, err := store.DefineTable("test.rows", store.TableOptions{
		Version: 1,
		Columns: []store.ColumnProp{
			store.Col("id", store.Int()),
		},
		Key: []string{"id"},
	})
	if err != nil {
		_ = s.Close(ctx)
		t.Fatalf("DefineTable: %v", err)
	}
	writerContract, err := contracts.Local("test.writer", contracts.LocalDeclaration{
		Version: 1,
		Params:  contracts.Params{},
		Members: []contracts.LocalEntry{contracts.Mem("add", contracts.NewMethod(contracts.Int()))},
	})
	if err != nil {
		_ = s.Close(ctx)
		t.Fatalf("contracts.Local: %v", err)
	}
	addr := contracts.Address{Kind: "server"}
	h, err := host.CreateHost(host.HostOptions{
		Address:   &addr,
		Principal: data.Principal(delta.JsonObjectOf("kind", "server")),
		Store:     s,
	})
	if err != nil {
		_ = s.Close(ctx)
		t.Fatalf("CreateHost: %v", err)
	}
	facet := host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
		return fh.Serve(writerContract, host.LocalFactory(func(_ *delta.JsonObject, plain host.Self) (contracts.MembersImplementation, error) {
			self := plain.(host.StoreSelf)
			tHandle := self.Table(tbl)
			return contracts.MembersImplementation{
				Methods: map[string]contracts.MethodFunction{
					"add": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						var id int64
						switch v := args.(type) {
						case int64:
							id = v
						case float64:
							id = int64(v)
						case int:
							id = int64(v)
						}
						_, err := self.Tx(func(tx documents.Tx) (any, error) {
							return nil, tx.Put(tHandle, map[string]any{"id": id})
						}, ctx)
						return nil, err
					},
				},
			}, nil
		}), host.ServeOptions{})
	})
	report, err := h.Load([]host.HostFacet{{Name: "test", Facet: facet}}, ctx)
	if err != nil || len(report.Failed) > 0 {
		_ = h.Close(ctx)
		_ = s.Close(ctx)
		t.Fatalf("Load: err=%v failed=%v", err, report.Failed)
	}
	ref, err := h.Get(ctx, writerContract, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		_ = h.Close(ctx)
		_ = s.Close(ctx)
		t.Fatalf("Get writer: %v", err)
	}
	return &testStoreWithWriter{
		store: s,
		host:  h,
		ref:   ref,
		close: func() {
			ref.Release()
			_ = h.Close(ctx)
			_ = s.Close(ctx)
		},
	}
}

func eventually(t *testing.T, timeout time.Duration, check func() bool, desc string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if check() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", desc)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// testBackupWorld mirrors upstream apps/p4/plugins/backup/test/backup-world.ts.
type testBackupWorld struct {
	dataDir string
	folder  string
	machine string
	pi      string
	owner   Principal
	backup  string
	world   *things.World
	svc     *Service
	restart func()
	cleanup func()
}

func newTestBackupWorld(t *testing.T, onRestart func()) *testBackupWorld {
	t.Helper()
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	folder := filepath.Join(root, "target")
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatalf("mkdir dataDir: %v", err)
	}
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatalf("mkdir folder: %v", err)
	}
	world, err := things.OpenWorld(filepath.Join(dataDir, "things.sqlite"))
	if err != nil {
		t.Fatalf("OpenWorld: %v", err)
	}
	// Register session workspace kind and a non-session workspace kind for onboarding tests.
	world.RegisterWorkspaceKind(&things.WorkspaceKindInfo{
		Name: SessionWorkspaceKind,
		Leaf: true,
	})
	world.RegisterWorkspaceKind(&things.WorkspaceKindInfo{
		Name: "test.area",
		Leaf: false,
	})

	ownerID, err := world.CreatePerson("Owner", things.Source{Kind: "plugin", Plugin: "test"}, true)
	if err != nil {
		_ = world.Close()
		t.Fatalf("CreatePerson owner: %v", err)
	}
	owner := PersonPrincipal(ownerID, "Owner")
	machineID := "this-device"
	localHost := backup.LocalMachineHost(dataDir)

	svc, err := NewService(ServiceOptions{
		DataDir: dataDir,
		World:   world,
		MachineReach: func(_ context.Context, m string) (*backup.MachineHost, error) {
			if m == machineID {
				return localHost, nil
			}
			return nil, nil
		},
		ListMachines: func(_ context.Context) ([]MachineEntry, error) {
			return []MachineEntry{
				{Machine: machineID, Name: "This Mac", Usable: true},
				{Machine: "offline-box", Name: "Offline", Usable: false},
			}, nil
		},
		ThisDevice:   func() string { return machineID },
		Restart:      onRestart,
		RestartAfter: 15 * time.Millisecond,
	})
	if err != nil {
		_ = world.Close()
		t.Fatalf("NewService: %v", err)
	}
	backupID := world.OneThingID(BackupKind.Name)
	if backupID == "" {
		svc.Close()
		_ = world.Close()
		t.Fatal("expected BackupKind singleton thing in Pi")
	}

	return &testBackupWorld{
		dataDir: dataDir,
		folder:  folder,
		machine: machineID,
		pi:      world.Pi(),
		owner:   owner,
		backup:  backupID,
		world:   world,
		svc:     svc,
		restart: onRestart,
		cleanup: func() {
			svc.Close()
			_ = world.Close()
		},
	}
}

func (w *testBackupWorld) folderChoice(p ...string) TargetChoice {
	dir := w.folder
	if len(p) > 0 && p[0] != "" {
		dir = p[0]
	}
	return TargetChoice{
		Type:     "folder",
		Settings: map[string]any{"machine": w.machine, "path": dir},
	}
}

func (w *testBackupWorld) newSession(t *testing.T, name string) string {
	t.Helper()
	id, err := w.world.MakeWorkspace(
		things.Caller{Kind: "server"},
		w.pi,
		SessionWorkspaceKind,
		name,
		map[string]any{},
		things.Without{},
	)
	if err != nil {
		t.Fatalf("MakeWorkspace session %q: %v", name, err)
	}
	return id
}

func (w *testBackupWorld) archiveSession(t *testing.T, sessionID string) {
	t.Helper()
	if _, err := w.world.ArchiveWorkspace(things.Caller{Kind: "server"}, w.pi, sessionID, true); err != nil {
		t.Fatalf("ArchiveWorkspace %q: %v", sessionID, err)
	}
}
