package roambackup

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/backup"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	chordsync "github.com/Pi-in-Go/PiG/chord/sync"
)

func seedDeviceBackup(t *testing.T, folder, device, machineName string) {
	t.Helper()
	ctx := context.Background()
	opened := openStoreWithWriter(t)
	defer opened.close()
	for _, n := range []int{1, 2, 3} {
		opened.add(t, n)
	}
	files := backup.LocalSyncFS{}
	remote := chordsync.NewFileSystemSyncRemote(files, folder)
	stateDir := t.TempDir()
	_, err := chordsync.UploadSession(ctx, chordsync.UploadOptions{
		SessionID: serverStorePrefix + device,
		Device:    device,
		Source:    opened.store,
		Store:     remote,
		State:     chordsync.NewFileSyncStateStore(files, stateDir),
	})
	if err != nil {
		t.Fatalf("UploadSession server-%s: %v", device, err)
	}
	if machineName != "" {
		if err := remote.PutMeta(ctx, serverStorePrefix+device, delta.JsonObjectOf("name", machineName)); err != nil {
			t.Fatalf("PutMeta server-%s: %v", device, err)
		}
	}
}

func assertRefusedWithMessage(t *testing.T, err error, wantKey string) {
	t.Helper()
	if _, ok := data.IsChordErrorCode(err, data.CodeInvalid); !ok {
		t.Fatalf("err = %v, want invalid ChordError", err)
	}
	msg := OwnMessage(err)
	if msg == nil || msg.Key != wantKey {
		t.Fatalf("OwnMessage(err) = %+v, want key %q", msg, wantKey)
	}
}

// Mirrors apps/p4/plugins/backup/test/onboarding.test.ts.
func TestOnboarding(t *testing.T) {
	ctx := context.Background()

	t.Run("isNew is true for a fresh Pi, false with live or archived session, true with another workspace kind", func(t *testing.T) {
		w := newTestBackupWorld(t, nil)
		defer w.cleanup()

		isNew, err := w.svc.IsNew(ctx, w.owner, w.pi, w.backup)
		if err != nil || !isNew {
			t.Fatalf("fresh Pi isNew = (%v, %v), want (true, nil)", isNew, err)
		}

		// A workspace of another kind leaves Pi new.
		if _, err := w.world.MakeWorkspace(things.Caller{Kind: "server"}, w.pi, "test.area", "Family", map[string]any{}, things.Without{}); err != nil {
			t.Fatalf("MakeWorkspace test.area: %v", err)
		}
		isNew, err = w.svc.IsNew(ctx, w.owner, w.pi, w.backup)
		if err != nil || !isNew {
			t.Fatalf("Pi with non-session workspace isNew = (%v, %v), want (true, nil)", isNew, err)
		}

		// Adding a session makes Pi used, even after archiving it.
		sess := w.newSession(t, "one")
		isNew, err = w.svc.IsNew(ctx, w.owner, w.pi, w.backup)
		if err != nil || isNew {
			t.Fatalf("Pi with session isNew = (%v, %v), want (false, nil)", isNew, err)
		}
		w.archiveSession(t, sess)
		isNew, err = w.svc.IsNew(ctx, w.owner, w.pi, w.backup)
		if err != nil || isNew {
			t.Fatalf("Pi with archived session isNew = (%v, %v), want (false, nil)", isNew, err)
		}
	})

	t.Run("backupsIn lists devices with machine name or nil", func(t *testing.T) {
		w := newTestBackupWorld(t, nil)
		defer w.cleanup()

		seedDeviceBackup(t, w.folder, "a", "")
		seedDeviceBackup(t, w.folder, "b", "Studio")
		found, err := w.svc.BackupsIn(ctx, w.owner, w.pi, w.backup, w.folderChoice())
		if err != nil {
			t.Fatalf("BackupsIn: %v", err)
		}
		if len(found) != 2 {
			t.Fatalf("found = %+v, want 2", found)
		}
		if found[0].Device != "a" || found[0].Name != nil {
			t.Fatalf("found[0] = %+v, want device=a name=nil", found[0])
		}
		if found[1].Device != "b" || found[1].Name == nil || *found[1].Name != "Studio" {
			t.Fatalf("found[1] = %+v, want device=b name=Studio", found[1])
		}
	})

	t.Run("restore is refused on a Pi that is not new, staging nothing", func(t *testing.T) {
		w := newTestBackupWorld(t, nil)
		defer w.cleanup()

		seedDeviceBackup(t, w.folder, "a", "")
		w.newSession(t, "one")
		err := w.svc.Restore(ctx, w.owner, w.pi, w.backup, w.folderChoice(), "a")
		assertRefusedWithMessage(t, err, MsgNotNewPi)
		if _, err := os.Stat(StagedDir(w.dataDir)); !os.IsNotExist(err) {
			t.Fatalf("expected nothing staged, stat err = %v", err)
		}
	})

	t.Run("restore of unknown device is refused, stages nothing, and a valid restore after it succeeds", func(t *testing.T) {
		w := newTestBackupWorld(t, nil)
		defer w.cleanup()

		seedDeviceBackup(t, w.folder, "a", "")
		err := w.svc.Restore(ctx, w.owner, w.pi, w.backup, w.folderChoice(), "z")
		assertRefusedWithMessage(t, err, MsgNoBackupThere)
		if _, err := os.Stat(StagedDir(w.dataDir)); !os.IsNotExist(err) {
			t.Fatalf("expected nothing staged after unknown device refusal, stat err = %v", err)
		}
		if err := w.svc.Restore(ctx, w.owner, w.pi, w.backup, w.folderChoice(), "a"); err != nil {
			t.Fatalf("restore a after refusal: %v", err)
		}
		if _, err := os.Stat(StagedDir(w.dataDir)); err != nil {
			t.Fatalf("expected staged dir after valid restore: %v", err)
		}
	})

	t.Run("restore writes staged Pi marked complete, leaves running data untouched, restarts, and refuses second restore", func(t *testing.T) {
		var restarts atomic.Int32
		w := newTestBackupWorld(t, func() { restarts.Add(1) })
		defer w.cleanup()

		seedDeviceBackup(t, w.folder, "a", "")
		listNonStaged := func() []string {
			entries, err := os.ReadDir(w.dataDir)
			if err != nil {
				t.Fatalf("readdir dataDir: %v", err)
			}
			var out []string
			for _, e := range entries {
				if e.Name() != stagedDirName {
					out = append(out, e.Name())
				}
			}
			slices.Sort(out)
			return out
		}
		before := listNonStaged()

		if err := w.svc.Restore(ctx, w.owner, w.pi, w.backup, w.folderChoice(), "a"); err != nil {
			t.Fatalf("Restore: %v", err)
		}
		if _, err := os.Stat(filepath.Join(StagedDir(w.dataDir), stagedComplete)); err != nil {
			t.Fatalf("expected .complete marker in staged: %v", err)
		}
		if _, err := os.Stat(filepath.Join(StagedDir(w.dataDir), "server", "store.sqlite")); err != nil {
			t.Fatalf("expected staged server/store.sqlite: %v", err)
		}
		if after := listNonStaged(); !slices.Equal(before, after) {
			t.Fatalf("running Pi data changed: before=%v after=%v", before, after)
		}
		eventually(t, 2*time.Second, func() bool { return restarts.Load() == 1 }, "restart called once")

		// A second restore while one is staged is refused.
		err := w.svc.Restore(ctx, w.owner, w.pi, w.backup, w.folderChoice(), "a")
		assertRefusedWithMessage(t, err, MsgRestoring)

		// TakeStaged replaces entries into dataDir and removes staged/.
		if err := TakeStaged(w.dataDir); err != nil {
			t.Fatalf("TakeStaged: %v", err)
		}
		if _, err := os.Stat(StagedDir(w.dataDir)); !os.IsNotExist(err) {
			t.Fatalf("expected staged removed after TakeStaged, err = %v", err)
		}
		if _, err := os.Stat(filepath.Join(w.dataDir, "server", "store.sqlite")); err != nil {
			t.Fatalf("expected restored server/store.sqlite after TakeStaged: %v", err)
		}
	})
}

// Tests apps/p4/plugins/backup/commands.ts (`backup-machines`, `backup-list`, `backup-restore`).
func TestCommands(t *testing.T) {
	ctx := context.Background()
	w := newTestBackupWorld(t, nil)
	defer w.cleanup()

	seedDeviceBackup(t, w.folder, "dev-1", "Laptop")

	t.Run("backup-machines returns only usable machines", func(t *testing.T) {
		ans := w.svc.Commands.Run(ctx, CommandBackupMachines, nil)
		obj, ok := ans.(*delta.JsonObject)
		if !ok || obj.Value("kind") != "machines" {
			t.Fatalf("ans = %+v, want kind=machines", ans)
		}
		list, _ := obj.Value("machines").([]any)
		if len(list) != 1 {
			t.Fatalf("machines len = %d, want 1", len(list))
		}
		m0 := list[0].(*delta.JsonObject)
		if m0.Value("machine") != w.machine || m0.Value("name") != "This Mac" {
			t.Fatalf("machine[0] = %+v", m0)
		}
	})

	t.Run("backup-list defaults folder machine to this device and validates args", func(t *testing.T) {
		ans := w.svc.Commands.Run(ctx, CommandBackupList, delta.JsonObjectOf(
			"from", delta.JsonObjectOf("kind", "folder", "path", w.folder),
		))
		obj := ans.(*delta.JsonObject)
		if obj.Value("kind") != "backups" {
			t.Fatalf("ans = %+v, want kind=backups", ans)
		}
		backups, _ := obj.Value("backups").([]any)
		if len(backups) != 1 {
			t.Fatalf("backups len = %d, want 1", len(backups))
		}
		b0 := backups[0].(*delta.JsonObject)
		if b0.Value("device") != "dev-1" || b0.Value("name") != "Laptop" {
			t.Fatalf("backup[0] = %+v", b0)
		}

		// Invalid args answer refused with text.
		bad := w.svc.Commands.Run(ctx, CommandBackupList, delta.JsonObjectOf("from", delta.JsonObjectOf("kind", "ftp")))
		badObj := bad.(*delta.JsonObject)
		if badObj.Value("kind") != "refused" || badObj.Value("text") == "" {
			t.Fatalf("bad args ans = %+v, want refused", bad)
		}

		// TargetOf radius maps to {type: "radius", settings: {}}.
		rt := TargetOf(CommandFrom{Kind: "radius"}, w.machine)
		if rt.Type != "radius" {
			t.Fatalf("TargetOf(radius) = %+v", rt)
		}
	})

	t.Run("backup-restore renders own English message on refusal and succeeds for valid device", func(t *testing.T) {
		refusedAns := w.svc.Commands.Run(ctx, CommandBackupRestore, delta.JsonObjectOf(
			"from", delta.JsonObjectOf("kind", "folder", "path", w.folder),
			"device", "missing-dev",
		)).(*delta.JsonObject)
		if refusedAns.Value("kind") != "refused" {
			t.Fatalf("expected refused, got %+v", refusedAns)
		}
		wantText := "There is no backup of missing-dev here."
		if refusedAns.Value("text") != wantText {
			t.Fatalf("refused text = %q, want %q", refusedAns.Value("text"), wantText)
		}

		okAns := w.svc.Commands.Run(ctx, CommandBackupRestore, delta.JsonObjectOf(
			"from", delta.JsonObjectOf("kind", "folder", "path", w.folder),
			"device", "dev-1",
		)).(*delta.JsonObject)
		if okAns.Value("kind") != "restoring" {
			t.Fatalf("expected kind=restoring, got %+v", okAns)
		}
	})
}
