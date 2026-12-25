package backup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/documents"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/store"
	chordsqlitenode "github.com/Pi-in-Go/PiG/chord/sqlite/node"
	chordsync "github.com/Pi-in-Go/PiG/chord/sync"
)

func openTestBackupEnv(t *testing.T, nowFn func() int64) (
	dataDir string,
	targetDir string,
	serverStore store.Store,
	svc *Service,
	world *things.World,
	cleanup func(),
) {
	t.Helper()
	ctx := context.Background()
	root := t.TempDir()
	dataDir = filepath.Join(root, "data")
	targetDir = filepath.Join(root, "backups")
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatalf("mkdir dataDir: %v", err)
	}
	if err := os.MkdirAll(targetDir, 0o700); err != nil {
		t.Fatalf("mkdir targetDir: %v", err)
	}

	dev, err := ReadOrCreateDeviceID(dataDir)
	if err != nil {
		t.Fatalf("ReadOrCreateDeviceID: %v", err)
	}

	world, err = things.OpenWorld(filepath.Join(dataDir, "things.sqlite"))
	if err != nil {
		t.Fatalf("OpenWorld: %v", err)
	}

	db, err := chordsqlitenode.OpenNodeSqliteDatabase(filepath.Join(dataDir, "server.sqlite"), chordsqlitenode.NodeSqliteDatabaseOptions{})
	if err != nil {
		_ = world.Close()
		t.Fatalf("OpenNodeSqliteDatabase: %v", err)
	}
	serverStore, err = store.OpenStore(store.SqliteBackend(db), ctx, store.StoreOptions{Outbox: new(true)})
	if err != nil {
		_ = world.Close()
		t.Fatalf("OpenStore: %v", err)
	}

	targets := NewTargetRegistry()
	localHost := LocalMachineHost(dataDir)
	targets.Register(PluginName, NewFolderTargetType(
		func(_ context.Context, machine string) (*MachineHost, error) {
			if machine == "this-device" {
				return localHost, nil
			}
			return nil, nil
		},
		func(_ context.Context) (DeviceID, error) { return dev, nil },
	))

	srvAddr := contracts.Address{Kind: "server"}
	h, err := host.CreateHost(host.HostOptions{
		Address:   &srvAddr,
		Principal: data.Principal(delta.JsonObjectOf("kind", "server")),
		Store:     serverStore,
		OnError:   func(e host.HostError) { t.Errorf("host error: %s %v", e.Kind, e.Failure) },
	})
	if err != nil {
		_ = serverStore.Close(ctx)
		_ = world.Close()
		t.Fatalf("CreateHost: %v", err)
	}

	var storeClient *StoreClient
	facet := host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
		if err := ServeDevice(fh, dataDir); err != nil {
			return err
		}
		if err := ServeBackupStore(fh, StoreOptions{Targets: targets, Now: nowFn}); err != nil {
			return err
		}
		return ServeCatchUp(fh, func() *StoreClient { return storeClient }, nowFn)
	})
	report, err := h.Load([]host.HostFacet{{Name: PluginName, Facet: facet}}, ctx)
	if err != nil || len(report.Failed) > 0 {
		_ = h.Close(ctx)
		_ = serverStore.Close(ctx)
		_ = world.Close()
		t.Fatalf("Load: err=%v failed=%v", err, report.Failed)
	}
	storeRef, err := h.Get(ctx, BackupStore, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		_ = h.Close(ctx)
		_ = serverStore.Close(ctx)
		_ = world.Close()
		t.Fatalf("Get BackupStore: %v", err)
	}
	storeClient = NewStoreClient(storeRef)
	cuRef, err := h.Get(ctx, CatchUpContract, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		storeClient.Release()
		_ = h.Close(ctx)
		_ = serverStore.Close(ctx)
		_ = world.Close()
		t.Fatalf("Get CatchUp: %v", err)
	}
	cuClient := NewCatchUpClient(cuRef)
	sb := NewServerBackup(ServerBackupOptions{
		ServerStore: serverStore,
		DataDir:     dataDir,
		BackupStore: storeClient,
		Targets:     targets,
		Device:      dev,
		Now:         nowFn,
	})
	uploads := NewUploadsRelay(UploadsRelayOptions{
		Store:       storeClient,
		Targets:     targets,
		BeforeBegin: sb.Upload,
	})

	svc = &Service{
		Store:        storeClient,
		CatchUp:      cuClient,
		Uploads:      uploads,
		ServerBackup: sb,
		Targets:      targets,
		Device:       dev,
		World:        world,
	}
	svc.RegisterWithWorld(world)

	return dataDir, targetDir, serverStore, svc, world, func() {
		_ = sb.Close(ctx)
		cuClient.Release()
		storeClient.Release()
		_ = h.Close(ctx)
		_ = serverStore.Close(ctx)
		_ = world.Close()
	}
}

func seedTableRow(t *testing.T, ctx context.Context, s store.Store, tbl *store.TableDefinition, row map[string]any) error {
	t.Helper()
	c, err := contracts.Local("test.seeder", contracts.LocalDeclaration{
		Version: 1,
		Params:  contracts.Params{},
		Members: []contracts.LocalEntry{contracts.Mem("put", contracts.NewMethod())},
	})
	if err != nil {
		return err
	}
	addr := contracts.Address{Kind: "server"}
	h, err := host.CreateHost(host.HostOptions{
		Address:   &addr,
		Principal: data.Principal(delta.JsonObjectOf("kind", "server")),
		Store:     s,
	})
	if err != nil {
		return err
	}
	defer func() { _ = h.Close(ctx) }()
	f := host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
		return fh.Serve(c, host.LocalFactory(func(_ *delta.JsonObject, plain host.Self) (contracts.MembersImplementation, error) {
			self := plain.(host.StoreSelf)
			tHandle := self.Table(tbl)
			return contracts.MembersImplementation{
				Methods: map[string]contracts.MethodFunction{
					"put": func(_ delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						_, err := self.Tx(func(tx documents.Tx) (any, error) {
							return nil, tx.Put(tHandle, row)
						}, ctx)
						return nil, err
					},
				},
			}, nil
		}), host.ServeOptions{})
	})
	if _, err := h.Load([]host.HostFacet{{Name: "test", Facet: f}}, ctx); err != nil {
		return err
	}
	ref, err := h.Get(ctx, c, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		return err
	}
	defer ref.Release()
	_, err = ref.Call("put", nil, ctx)
	return err
}

// Ports apps/p4/plugins/backup/test/device.test.ts.
func TestBackupDeviceID(t *testing.T) {
	dir := t.TempDir()
	id1, err := ReadOrCreateDeviceID(dir)
	if err != nil || id1 == "" {
		t.Fatalf("ReadOrCreateDeviceID 1 = (%q, %v)", id1, err)
	}
	id2, err := ReadOrCreateDeviceID(dir)
	if err != nil || id2 != id1 {
		t.Fatalf("ReadOrCreateDeviceID 2 = (%q, %v), want %q", id2, err, id1)
	}
	if err := os.WriteFile(filepath.Join(dir, deviceFileName), []byte("not-json"), 0o600); err != nil {
		t.Fatalf("write corrupt file: %v", err)
	}
	id3, err := ReadOrCreateDeviceID(dir)
	if err != nil || id3 == "" || id3 == id1 {
		t.Fatalf("ReadOrCreateDeviceID after corrupt = (%q, %v)", id3, err)
	}
}

// Ports apps/p4/plugins/backup/test/folder.test.ts and targets.test.ts.
func TestFolderTargetValidation(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	dataDir := filepath.Join(root, "pi-data")
	goodDir := filepath.Join(root, "backups")
	filePath := filepath.Join(root, "not-a-dir")
	_ = os.MkdirAll(dataDir, 0o700)
	_ = os.MkdirAll(goodDir, 0o700)
	_ = os.WriteFile(filePath, []byte("x"), 0o600)

	reg := NewTargetRegistry()
	mh := LocalMachineHost(dataDir)
	reg.Register(PluginName, NewFolderTargetType(
		func(_ context.Context, m string) (*MachineHost, error) {
			if m == "m1" {
				return mh, nil
			}
			return nil, nil
		},
		func(_ context.Context) (DeviceID, error) { return "dev-1", nil },
	))

	if res, _ := reg.OpenChoice(ctx, TargetChoice{Type: "unknown", Settings: map[string]any{}}); res.Kind != "invalid" {
		t.Fatalf("unknown type = %+v, want invalid", res)
	}
	if res, _ := reg.OpenChoice(ctx, TargetChoice{Type: "folder", Settings: FolderSettings{Machine: "m1", Path: "relative/path"}}); res.Kind != "invalid" || res.Message.Key != MsgNotAbsolute {
		t.Fatalf("relative path = %+v, want notAbsolute", res)
	}
	if res, _ := reg.OpenChoice(ctx, TargetChoice{Type: "folder", Settings: FolderSettings{Machine: "m1", Path: dataDir}}); res.Kind != "invalid" || res.Message.Key != MsgInsidePiData {
		t.Fatalf("inside dataDir = %+v, want insidePiData", res)
	}
	missing := filepath.Join(root, "does-not-exist")
	if res, _ := reg.OpenChoice(ctx, TargetChoice{Type: "folder", Settings: FolderSettings{Machine: "m1", Path: missing}}); res.Kind != "unreachable" || res.Message.Key != MsgFolderMissing {
		t.Fatalf("missing dir = %+v, want folderMissing", res)
	}
	if _, err := os.Stat(missing); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing dir was created!")
	}
	if res, _ := reg.OpenChoice(ctx, TargetChoice{Type: "folder", Settings: FolderSettings{Machine: "m1", Path: filePath}}); res.Kind != "invalid" || res.Message.Key != MsgNotAFolder {
		t.Fatalf("file path = %+v, want notAFolder", res)
	}
	if res, _ := reg.OpenChoice(ctx, TargetChoice{Type: "folder", Settings: FolderSettings{Machine: "offline", Path: goodDir}}); res.Kind != "unreachable" || res.Message.Key != MsgMachineUnavailable {
		t.Fatalf("unknown machine = %+v, want machineUnavailable", res)
	}
	res, err := reg.OpenChoice(ctx, TargetChoice{Type: "folder", Settings: FolderSettings{Machine: "m1", Path: goodDir}})
	if err != nil || res.Kind != "open" || res.Target == nil || res.Target.Device != "dev-1" {
		t.Fatalf("valid dir = (%+v, %v), want open", res, err)
	}
	_ = res.Target.Close(ctx)
}

// Ports apps/p4/plugins/backup/test/store.test.ts, server.test.ts, catch-up.test.ts, deletions.test.ts.
func TestBackupStoreCatchUpAndDeletions(t *testing.T) {
	ctx := context.Background()
	var clock atomic.Int64
	clock.Store(1_700_000_000_000)

	_, targetDir, _, svc, _, cleanup := openTestBackupEnv(t, func() int64 { return clock.Load() })
	defer cleanup()

	if svc.Store.Enabled() || svc.Store.Target() != nil || svc.Store.Counts() != (Counts{}) {
		t.Fatalf("initial state unexpected: enabled=%v target=%v counts=%+v", svc.Store.Enabled(), svc.Store.Target(), svc.Store.Counts())
	}

	if err := svc.Store.SetTarget(ctx, &TargetChoice{
		Type:     "folder",
		Settings: FolderSettings{Machine: "this-device", Path: targetDir},
	}); err != nil {
		t.Fatalf("SetTarget 1: %v", err)
	}
	t1 := svc.Store.Target()
	if t1 == nil || t1.Target == "" {
		t.Fatalf("target 1 nil")
	}
	if err := svc.Store.SetTarget(ctx, &TargetChoice{
		Type:     "folder",
		Settings: FolderSettings{Machine: "this-device", Path: targetDir + "/"},
	}); err != nil {
		t.Fatalf("SetTarget same place: %v", err)
	}
	if t2 := svc.Store.Target(); t2 == nil || t2.Target != t1.Target {
		t.Fatalf("samePlace changed target ID: %v -> %v", t1, t2)
	}

	if err := svc.Store.SetEnabled(ctx, true); err != nil {
		t.Fatalf("SetEnabled: %v", err)
	}
	if !svc.Store.Enabled() {
		t.Fatalf("expected enabled=true")
	}

	if err := svc.Store.Report(ctx, "s1", BackupStatus{State: BackupStatusState{Kind: "uploading"}, ReportedAt: clock.Load()}); err != nil {
		t.Fatalf("report uploading: %v", err)
	}
	if svc.Store.Counts() != (Counts{}) {
		t.Fatalf("uploading must not be persisted, got counts %+v", svc.Store.Counts())
	}
	if err := svc.Store.Report(ctx, "s1", BackupStatus{State: BackupStatusState{Kind: "synced"}, ReportedAt: clock.Load()}); err != nil {
		t.Fatalf("report s1 synced: %v", err)
	}
	clock.Add(5_000)
	if err := svc.Store.Report(ctx, "s2", BackupStatus{State: BackupStatusState{Kind: "retrying", Error: "offline"}, ReportedAt: clock.Load()}); err != nil {
		t.Fatalf("report s2 retrying: %v", err)
	}
	if got := svc.Store.Counts(); got != (Counts{Synced: 1, Retrying: 1}) {
		t.Fatalf("counts = %+v, want {Synced:1 Retrying:1}", got)
	}

	if err := svc.CatchUp.Reported(ctx, "s1", StateSynced, t1.Target); err != nil {
		t.Fatalf("CatchUp.Reported s1: %v", err)
	}
	pending, err := svc.CatchUp.Pending(ctx, []string{"s1", "s2"}, t1.Target)
	if err != nil || len(pending) != 1 || pending[0] != "s2" {
		t.Fatalf("pending = (%v, %v), want [s2]", pending, err)
	}
	if err := svc.CatchUp.Failed(ctx, "s2", t1.Target, "worker crashed"); err != nil {
		t.Fatalf("CatchUp.Failed 1: %v", err)
	}
	clock.Add(CatchUpGiveUpMS + 1000)
	if err := svc.CatchUp.Failed(ctx, "s2", t1.Target, "still failing"); err != nil {
		t.Fatalf("CatchUp.Failed 2: %v", err)
	}
	rowS2, err := svc.Store.StateOne(ctx, "s2")
	if err != nil || rowS2 == nil || rowS2.State.Kind != StateStopped || rowS2.State.Reason != "catch_up_failed" {
		t.Fatalf("s2 after 7d give-up = (%+v, %v)", rowS2, err)
	}

	_ = os.MkdirAll(filepath.Join(targetDir, "s1"), 0o700)
	_ = os.MkdirAll(filepath.Join(targetDir, "s1.deadbeef"), 0o700)
	if err := DeleteBackupOf(ctx, "s1", svc.Store, svc.CatchUp, svc.Uploads, svc.Targets); err != nil {
		t.Fatalf("DeleteBackupOf s1: %v", err)
	}
	if _, err := os.Stat(filepath.Join(targetDir, "s1")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("s1 folder still exists after deletion")
	}
	if _, err := os.Stat(filepath.Join(targetDir, "s1.deadbeef")); err != nil {
		t.Fatalf("conflicted copy s1.deadbeef should be preserved, err=%v", err)
	}
	if has, _ := svc.Store.Has(ctx, "s1"); has {
		t.Fatalf("s1 row still in BackupStore after deletion")
	}
}

// Ports apps/p4/plugins/backup/test/pause.test.ts.
func TestPausedOutbox30DayCap(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := chordsqlitenode.OpenNodeSqliteDatabase(filepath.Join(dir, "s.sqlite"), chordsqlitenode.NodeSqliteDatabaseOptions{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	s, err := store.OpenStore(store.SqliteBackend(db), ctx, store.StoreOptions{Outbox: new(true)})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = s.Close(ctx) }()

	tbl, _ := store.DefineTable("test.items", store.TableOptions{
		Version: 1,
		Columns: []store.ColumnProp{store.Col("id", store.Str())},
		Key:     []string{"id"},
	})
	if err := seedTableRow(t, ctx, s, tbl, map[string]any{"id": "one"}); err != nil {
		t.Fatalf("seed write: %v", err)
	}
	head := s.LastSeq()
	if head == 0 {
		t.Fatalf("expected LastSeq > 0")
	}

	var clock atomic.Int64
	clock.Store(1_700_000_000_000)
	po := NewPausedOutbox(s, LocalSyncFS{}, dir, func() int64 { return clock.Load() })

	if err := po.Paused(ctx); err != nil {
		t.Fatalf("Paused: %v", err)
	}
	clock.Add(MaxPauseMS - 1000)
	if err := po.Check(ctx); err != nil {
		t.Fatalf("Check before 30d: %v", err)
	}
	if s.Outbox().Floor() >= head {
		t.Fatalf("outbox dropped before 30d: floor=%d head=%d", s.Outbox().Floor(), head)
	}

	clock.Add(2000)
	if err := po.Committed(ctx); err != nil {
		t.Fatalf("Committed past 30d: %v", err)
	}
	if s.Outbox().Floor() < head {
		t.Fatalf("outbox not dropped after 30d: floor=%d head=%d", s.Outbox().Floor(), head)
	}

	if err := po.Resumed(ctx); err != nil {
		t.Fatalf("Resumed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "backup", "paused.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("paused.json still exists after Resumed")
	}
}

// Ports apps/p4/plugins/backup/test/e2e.test.ts and restore.test.ts.
func TestBackupUploadAndRestorePiEndToEnd(t *testing.T) {
	ctx := context.Background()
	_, targetDir, _, svc, _, cleanup := openTestBackupEnv(t, nil)
	defer cleanup()

	if err := svc.Store.SetTarget(ctx, &TargetChoice{
		Type:     "folder",
		Settings: FolderSettings{Machine: "this-device", Path: targetDir},
	}); err != nil {
		t.Fatalf("SetTarget: %v", err)
	}
	if err := svc.Store.SetEnabled(ctx, true); err != nil {
		t.Fatalf("SetEnabled: %v", err)
	}
	if err := svc.ServerBackup.Reconcile(ctx); err != nil {
		t.Fatalf("ServerBackup.Reconcile: %v", err)
	}
	if err := svc.ServerBackup.Upload(ctx); err != nil {
		t.Fatalf("ServerBackup.Upload: %v", err)
	}

	workerDir := filepath.Join(t.TempDir(), "worker-sess1")
	_ = os.MkdirAll(workerDir, 0o700)
	wdb, err := chordsqlitenode.OpenNodeSqliteDatabase(filepath.Join(workerDir, "store.sqlite"), chordsqlitenode.NodeSqliteDatabaseOptions{})
	if err != nil {
		t.Fatalf("open worker db: %v", err)
	}
	ws, err := store.OpenStore(store.SqliteBackend(wdb), ctx, store.StoreOptions{Outbox: new(true)})
	if err != nil {
		t.Fatalf("open worker store: %v", err)
	}
	defer func() { _ = ws.Close(ctx) }()

	wTbl, _ := store.DefineTable("test.notes", store.TableOptions{
		Version: 1,
		Columns: []store.ColumnProp{store.Col("id", store.Str()), store.Col("body", store.Str())},
		Key:     []string{"id"},
	})
	if err := seedTableRow(t, ctx, ws, wTbl, map[string]any{"id": "n1", "body": "hello backup"}); err != nil {
		t.Fatalf("worker write: %v", err)
	}

	rpc, err := svc.OpenWorkerSession(things.AgentCaller("sess1"))
	if err != nil {
		t.Fatalf("OpenWorkerSession: %v", err)
	}
	remote := NewChunkedRemote("sess1", rpc)
	var gotSynced atomic.Bool
	up := NewBackupUploader(BackupUploaderOptions{
		Store:        ws,
		Name:         "sess1",
		Device:       rpc.Device(),
		Remote:       remote,
		BookmarksDir: BookmarksDir(workerDir, rpc.Target()),
		Report: func(st BackupStatus) {
			_ = rpc.Report(ctx, st, rpc.Target())
			if st.State.Kind == string(StateSynced) {
				gotSynced.Store(true)
			}
		},
	})
	if err := up.UploadNow(ctx); err != nil {
		t.Fatalf("worker UploadNow: %v", err)
	}
	_ = up.Close(ctx)
	if !gotSynced.Load() {
		t.Fatalf("expected worker to report synced")
	}

	if !IsUrgentCommit(CommitPublication{EntryTypes: []string{"pi.input"}}) ||
		!IsUrgentCommit(CommitPublication{EntryTypes: []string{"pi.assistant"}}) ||
		!IsUrgentCommit(CommitPublication{Done: true}) ||
		IsUrgentCommit(CommitPublication{EntryTypes: []string{"pi.tool"}}) {
		t.Fatalf("IsUrgentCommit rules failed")
	}

	fsRemote := chordsync.NewFileSystemSyncRemote(LocalSyncFS{}, targetDir)
	devices, err := BackupsAt(ctx, fsRemote)
	if err != nil || len(devices) != 1 || devices[0] != string(svc.Device) {
		t.Fatalf("BackupsAt = (%v, %v), want [%s]", devices, err, svc.Device)
	}

	nonEmpty := t.TempDir()
	_ = os.WriteFile(filepath.Join(nonEmpty, "existing"), []byte("x"), 0o600)
	if _, err := RestorePi(ctx, nonEmpty, fsRemote, LocalSyncFS{}, ""); err == nil || !strings.Contains(err.Error(), "not empty") {
		t.Fatalf("RestorePi into non-empty dir err = %v, want not empty", err)
	}

	restoreDir := filepath.Join(t.TempDir(), "restored-pi")
	restored, err := RestorePi(ctx, restoreDir, fsRemote, LocalSyncFS{}, "")
	if err != nil {
		t.Fatalf("RestorePi: %v", err)
	}
	if restored.Device != string(svc.Device) || len(restored.Sessions) != 1 || restored.Sessions[0] != "sess1" {
		t.Fatalf("Restored = %+v, want device %s and [sess1]", restored, svc.Device)
	}
	if _, err := os.Stat(filepath.Join(restoreDir, "server", "store.sqlite")); err != nil {
		t.Fatalf("restored server/store.sqlite missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(restoreDir, "workers", "sess1", "store.sqlite")); err != nil {
		t.Fatalf("restored workers/sess1/store.sqlite missing: %v", err)
	}
	if CatchUpBackoffMS(1) != CatchUpRetryMS || CatchUpBackoffMS(2) != 2*CatchUpRetryMS || CatchUpBackoffMS(20) != CatchUpMaxBackoffMS {
		t.Fatalf("unexpected CatchUpBackoffMS curve")
	}
}

// refusingRemote is a backup folder nothing can be written to.
type refusingRemote struct{ *ChunkedRemote }

func (refusingRemote) PutBatch(context.Context, string, chordsync.Seq, chordsync.Seq, string, chordsync.SyncBody, chordsync.PutBatchOptions) (chordsync.PutBatchResult, error) {
	return chordsync.PutBatchResult{}, errors.New("disk full")
}

// Upstream's uploader names a failed upload and tries again (apps/p4/plugins/backup/uploader.ts:85, #failed).
func TestAFailedScheduledUploadIsReportedAndTriedAgain(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	db, err := chordsqlitenode.OpenNodeSqliteDatabase(filepath.Join(dir, "store.sqlite"), chordsqlitenode.NodeSqliteDatabaseOptions{})
	if err != nil {
		t.Fatal(err)
	}
	s, err := store.OpenStore(store.SqliteBackend(db), ctx, store.StoreOptions{Outbox: new(true)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close(context.Background()) }()
	notes, err := store.DefineTable("test.notes", store.TableOptions{
		Version: 1,
		Columns: []store.ColumnProp{store.Col("id", store.Str()), store.Col("body", store.Str())},
		Key:     []string{"id"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := seedTableRow(t, ctx, s, notes, map[string]any{"id": "n1", "body": "kept"}); err != nil {
		t.Fatal(err)
	}
	retrying := make(chan string, 64)
	up := NewBackupUploader(BackupUploaderOptions{
		Store:        s,
		Name:         "s1",
		Device:       "device",
		Remote:       refusingRemote{},
		BookmarksDir: filepath.Join(dir, "bookmarks"),
		UrgentMs:     1,
		RetryMs:      1,
		MaxRetryMs:   1,
		Report: func(status BackupStatus) {
			if status.State.Kind == string(StateRetrying) {
				select {
				case retrying <- status.State.Error:
				default:
				}
			}
		},
	})
	up.Committed(true)
	for range 2 {
		if got := <-retrying; !strings.Contains(got, "disk full") {
			t.Errorf("the report names %q, want the disk's failure", got)
		}
	}
	if err := up.Close(ctx); err == nil || !strings.Contains(err.Error(), "disk full") {
		t.Errorf("closing answers %v, want the last upload's failure", err)
	}
}
