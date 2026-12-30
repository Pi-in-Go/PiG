package roambackup

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	chordsync "github.com/Pi-in-Go/PiG/chord/sync"
)

type stubServerBackup struct {
	uploads atomic.Int32
	status  *BackupStatus
}

func (s *stubServerBackup) Status() *BackupStatus { return s.status }
func (s *stubServerBackup) Upload(context.Context) error {
	s.uploads.Add(1)
	return nil
}

// Mirrors apps/p4/plugins/backup/test/server.test.ts.
func TestServerDoors(t *testing.T) {
	ctx := context.Background()
	workerS1 := WorkerPrincipal("s1")

	t.Run("backup thing is the one of its kind in Pi with initial defaults", func(t *testing.T) {
		w := newTestBackupWorld(t, nil)
		defer w.cleanup()

		ans := w.world.Answers(w.pi, w.owner.toThingsCaller())[w.backup]
		if ans == nil || ans.Kind != BackupKind.Name {
			t.Fatalf("owner answer for backup thing = %+v", ans)
		}
		hasManage := false
		for _, tick := range ans.Ticks {
			if tick == TickManage {
				hasManage = true
			}
		}
		if !hasManage {
			t.Fatalf("owner ticks = %v, want manage", ans.Ticks)
		}
		ov, err := w.svc.Overview(w.owner, w.pi, w.backup)
		if err != nil {
			t.Fatalf("Overview: %v", err)
		}
		want := OverviewState{
			Enabled: false,
			Target:  nil,
			Server:  nil,
			Counts:  Counts{Synced: 0, Retrying: 0, Paused: 0, Stopped: 0},
		}
		if !reflect.DeepEqual(ov, want) {
			t.Fatalf("Overview = %+v, want %+v", ov, want)
		}
	})

	t.Run("turns Pi backup on for owner and session worker sees it", func(t *testing.T) {
		w := newTestBackupWorld(t, nil)
		defer w.cleanup()

		ws, err := w.svc.OpenWorkerSession(workerS1)
		if err != nil {
			t.Fatalf("OpenWorkerSession: %v", err)
		}
		if ws.Enabled() {
			t.Fatal("expected worker to see enabled=false initially")
		}
		if err := w.svc.SetEnabled(w.owner, w.pi, w.backup, true); err != nil {
			t.Fatalf("SetEnabled(true): %v", err)
		}
		ov, err := w.svc.Overview(w.owner, w.pi, w.backup)
		if err != nil || !ov.Enabled {
			t.Fatalf("Overview enabled = (%v, %v), want true", ov.Enabled, err)
		}
		if !ws.Enabled() {
			t.Fatal("expected worker to see enabled=true")
		}
	})

	t.Run("is fixed in Pi: nobody removes it", func(t *testing.T) {
		w := newTestBackupWorld(t, nil)
		defer w.cleanup()

		_, err := w.world.UnlinkThing(w.owner.toThingsCaller(), w.pi, w.backup, "")
		if err == nil {
			t.Fatal("expected UnlinkThing on fixed backup thing to fail")
		}
		if got := w.world.OneThingID(BackupKind.Name); got != w.backup {
			t.Fatalf("OneThingID = %q, want %q", got, w.backup)
		}
	})

	t.Run("gives backup thing members and BackupsList to Manage only: owner and whom owner grants Admin", func(t *testing.T) {
		w := newTestBackupWorld(t, nil)
		defer w.cleanup()

		leoID, err := w.world.CreatePerson("Leo", things.Source{Kind: "plugin", Plugin: "test"}, false)
		if err != nil {
			t.Fatalf("CreatePerson Leo: %v", err)
		}
		if err := w.world.PutIn(w.owner.toThingsCaller(), w.pi, things.Party{Kind: "person", Person: leoID}, things.Source{Kind: "plugin", Plugin: "test"}); err != nil {
			t.Fatalf("PutIn Leo: %v", err)
		}
		leo := PersonPrincipal(leoID, "Leo")

		for _, p := range []Principal{leo, workerS1} {
			if _, err := w.svc.Overview(p, w.pi, w.backup); err == nil {
				t.Fatalf("Overview(%+v) should be forbidden", p)
			}
			_, err := w.svc.OpenBackupsList(p, w.pi, w.backup, StateSynced)
			if _, ok := data.IsChordErrorCode(err, data.CodeForbidden); !ok {
				t.Fatalf("OpenBackupsList(%+v) err = %v, want forbidden", p, err)
			}
		}

		// Owner succeeds.
		ownerList, err := w.svc.OpenBackupsList(w.owner, w.pi, w.backup, StateSynced)
		if err != nil {
			t.Fatalf("owner OpenBackupsList: %v", err)
		}
		rows, more, err := ownerList.ListValue()
		if err != nil || len(rows) != 0 || more {
			t.Fatalf("owner ListValue = (%v, %v, %v), want empty", rows, more, err)
		}

		// Grant Leo the Manage tick on the backup thing: both Overview and BackupsList now succeed.
		if err := w.world.SetTick(w.owner.toThingsCaller(), things.TickInput{
			Workspace: w.pi,
			Thing:     w.backup,
			Party:     things.Party{Kind: "person", Person: leoID},
			Tick:      TickManage,
			Gives:     new(true),
		}); err != nil {
			t.Fatalf("SetTick manage for Leo: %v", err)
		}
		ov, err := w.svc.Overview(leo, w.pi, w.backup)
		if err != nil || ov.Enabled {
			t.Fatalf("Leo Overview after Manage grant = (%+v, %v)", ov, err)
		}
		leoList, err := w.svc.OpenBackupsList(leo, w.pi, w.backup, StateSynced)
		if err != nil {
			t.Fatalf("Leo OpenBackupsList after Manage grant: %v", err)
		}
		if rows, _, err := leoList.ListValue(); err != nil || len(rows) != 0 {
			t.Fatalf("Leo ListValue = (%v, %v), want empty", rows, err)
		}
	})

	t.Run("shows session worker target id and device matching backup-device.json", func(t *testing.T) {
		w := newTestBackupWorld(t, nil)
		defer w.cleanup()

		ws, err := w.svc.OpenWorkerSession(workerS1)
		if err != nil {
			t.Fatalf("OpenWorkerSession: %v", err)
		}
		if ws.Target() != "" {
			t.Fatalf("initial worker target = %q, want empty", ws.Target())
		}
		choice := w.folderChoice()
		if err := w.svc.SetTarget(ctx, w.owner, w.pi, w.backup, &choice); err != nil {
			t.Fatalf("SetTarget: %v", err)
		}
		ov, _ := w.svc.Overview(w.owner, w.pi, w.backup)
		if ov.Target == nil || ws.Target() != ov.Target.Target {
			t.Fatalf("worker target = %q, want %+v", ws.Target(), ov.Target)
		}
		rawDev, err := os.ReadFile(filepath.Join(w.dataDir, "backup-device.json"))
		if err != nil {
			t.Fatalf("read backup-device.json: %v", err)
		}
		var devFile struct {
			Device DeviceID `json:"device"`
		}
		if err := json.Unmarshal(rawDev, &devFile); err != nil {
			t.Fatalf("unmarshal backup-device.json: %v", err)
		}
		if ws.Device() != devFile.Device {
			t.Fatalf("worker device = %q, want %q", ws.Device(), devFile.Device)
		}
	})

	t.Run("gives SessionBackup to a session worker only", func(t *testing.T) {
		w := newTestBackupWorld(t, nil)
		defer w.cleanup()

		_, err := w.svc.OpenWorkerSession(w.owner)
		if _, ok := data.IsChordErrorCode(err, data.CodeForbidden); !ok {
			t.Fatalf("OpenWorkerSession(owner) err = %v, want forbidden", err)
		}
	})

	t.Run("SessionBackup begin uploads server store first and relays chunks end-to-end", func(t *testing.T) {
		w := newTestBackupWorld(t, nil)
		defer w.cleanup()

		srvHook := &stubServerBackup{}
		w.svc.ServerBackup = srvHook

		choice := w.folderChoice()
		if err := w.svc.SetTarget(ctx, w.owner, w.pi, w.backup, &choice); err != nil {
			t.Fatalf("SetTarget: %v", err)
		}
		sessID := w.newSession(t, "s-live")
		ws, err := w.svc.OpenWorkerSession(WorkerPrincipal(sessID))
		if err != nil {
			t.Fatalf("OpenWorkerSession: %v", err)
		}

		// Upload a real store via ChunkedRemote -> WorkerSession -> UploadsService -> folder target.
		opened := openStoreWithWriter(t)
		defer opened.close()
		opened.add(t, 1)
		opened.add(t, 2)

		remote := NewChunkedRemote(sessID, func(callCtx context.Context, fn func(SessionBackupRemote, context.Context) error) error {
			return fn(ws, callCtx)
		})
		stateDir := t.TempDir()
		res, err := chordsync.UploadSession(ctx, chordsync.UploadOptions{
			SessionID: sessID,
			Device:    string(ws.Device()),
			Source:    opened.store,
			Store:     remote,
			State:     chordsync.NewFileSyncStateStore(w.svc.Onboarding.opts.Files, stateDir),
		})
		if err != nil {
			t.Fatalf("UploadSession through ChunkedRemote: %v", err)
		}
		if res.Type != chordsync.Uploaded {
			t.Fatalf("UploadSession result = %+v, want uploaded", res)
		}
		if srvHook.uploads.Load() < 1 {
			t.Fatalf("expected ServerBackup.Upload called before slot begin, got %d", srvHook.uploads.Load())
		}
		if err := ws.Report(ctx, BackupStatus{State: BackupStatusState{Kind: "synced"}, ReportedAt: 100}, ws.Target()); err != nil {
			t.Fatalf("Report: %v", err)
		}
		ov, _ := w.svc.Overview(w.owner, w.pi, w.backup)
		if ov.Counts.Synced != 1 {
			t.Fatalf("counts = %+v, want synced=1", ov.Counts)
		}

		// Deleting the workspace drains uploads, deletes session folder at target, and forgets row.
		if err := w.svc.DeleteBackupOf(ctx, sessID); err != nil {
			t.Fatalf("DeleteBackupOf: %v", err)
		}
		if _, err := os.Stat(filepath.Join(w.folder, sessID)); !os.IsNotExist(err) {
			t.Fatalf("expected target session dir deleted, stat err = %v", err)
		}
		ovAfter, _ := w.svc.Overview(w.owner, w.pi, w.backup)
		if ovAfter.Counts.Synced != 0 {
			t.Fatalf("counts after delete = %+v, want synced=0", ovAfter.Counts)
		}
	})
}
