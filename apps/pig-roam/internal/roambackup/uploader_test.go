package roambackup

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/backup"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	chordsync "github.com/Pi-in-Go/PiG/chord/sync"
)

type countingRemote struct {
	chordsync.SessionSyncStore
	calls atomic.Int64
	putFn func(ctx context.Context, sessionID string, after, to chordsync.Seq, device string, body chordsync.SyncBody, options chordsync.PutBatchOptions) (chordsync.PutBatchResult, error)
}

func (r *countingRemote) PutBatch(
	ctx context.Context,
	sessionID string,
	after, to chordsync.Seq,
	device string,
	body chordsync.SyncBody,
	options chordsync.PutBatchOptions,
) (chordsync.PutBatchResult, error) {
	r.calls.Add(1)
	if r.putFn != nil {
		return r.putFn(ctx, sessionID, after, to, device, body, options)
	}
	return r.SessionSyncStore.PutBatch(ctx, sessionID, after, to, device, body, options)
}

type uploaderTestWorld struct {
	t        *testing.T
	dir      string
	target   string
	bookmark string
	opened   *testStoreWithWriter
	files    chordsync.SyncFileSystem

	mu        sync.Mutex
	reports   []BackupStatus
	uploaders []*BackupUploader
}

func newUploaderTestWorld(t *testing.T) *uploaderTestWorld {
	t.Helper()
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.MkdirAll(target, 0o700); err != nil {
		t.Fatalf("mkdir target: %v", err)
	}
	opened := openStoreWithWriter(t)
	w := &uploaderTestWorld{
		t:        t,
		dir:      dir,
		target:   target,
		bookmark: filepath.Join(dir, "backup", "t1", "s1.json"),
		opened:   opened,
		files:    backup.LocalSyncFS{},
	}
	t.Cleanup(func() {
		w.mu.Lock()
		ups := append([]*BackupUploader(nil), w.uploaders...)
		w.mu.Unlock()
		for _, up := range ups {
			_ = up.Stop(context.Background())
		}
		opened.close()
	})
	return w
}

func (w *uploaderTestWorld) commit(n int) int64 {
	return w.opened.add(w.t, n)
}

func (w *uploaderTestWorld) folder() *countingRemote {
	return &countingRemote{SessionSyncStore: chordsync.NewFileSystemSyncRemote(w.files, w.target)}
}

func (w *uploaderTestWorld) newUploader(remote chordsync.SessionSyncStore) *BackupUploader {
	up := NewBackupUploader(BackupUploaderOptions{
		Store:      w.opened.store,
		Name:       "s1",
		Device:     "dev-a",
		Remote:     remote,
		Bookmarks:  filepath.Join(w.dir, "backup", "t1"),
		Files:      w.files,
		Report:     func(st BackupStatus) { w.mu.Lock(); w.reports = append(w.reports, st); w.mu.Unlock() },
		Describe:   func(context.Context, CopyID, string) error { return nil },
		IntervalMs: 20,
		UrgentMs:   5,
		RetryMs:    25,
	})
	w.mu.Lock()
	w.uploaders = append(w.uploaders, up)
	w.mu.Unlock()
	return up
}

func (w *uploaderTestWorld) lastReport() (BackupStatus, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.reports) == 0 {
		return BackupStatus{}, false
	}
	return w.reports[len(w.reports)-1], true
}

func (w *uploaderTestWorld) allReports() []BackupStatus {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]BackupStatus(nil), w.reports...)
}

func (w *uploaderTestWorld) waitReported(kind string, minHead int64) BackupStatus {
	w.t.Helper()
	var got BackupStatus
	eventually(w.t, 5*time.Second, func() bool {
		st, ok := w.lastReport()
		if !ok || st.State.Kind != kind {
			return false
		}
		var head int64
		if st.SyncedHead != nil {
			head = *st.SyncedHead
		}
		if head < minHead {
			return false
		}
		got = st
		return true
	}, "report "+kind)
	return got
}

func failingRemote(err error) *countingRemote {
	return &countingRemote{
		putFn: func(_ context.Context, _ string, _, _ chordsync.Seq, _ string, body chordsync.SyncBody, _ chordsync.PutBatchOptions) (chordsync.PutBatchResult, error) {
			if body != nil {
				_ = body.Close()
			}
			return chordsync.PutBatchResult{}, err
		},
	}
}

func readBookmarkSyncedHead(t *testing.T, path string) int64 {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read bookmark %s: %v", path, err)
	}
	var payload struct {
		SyncedHead int64 `json:"syncedHead"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatalf("unmarshal bookmark: %v", err)
	}
	return payload.SyncedHead
}

// Mirrors apps/p4/plugins/backup/test/uploader.test.ts.
func TestBackupUploader(t *testing.T) {
	t.Run("sends committed data, reports synced with head, and keeps bookmark", func(t *testing.T) {
		w := newUploaderTestWorld(t)
		w.commit(1)
		head := w.commit(2)
		w.newUploader(w.folder())
		w.waitReported("synced", head)
		if got := readBookmarkSyncedHead(t, w.bookmark); got != head {
			t.Fatalf("bookmark syncedHead = %d, want %d", got, head)
		}
		slots, err := os.ReadDir(filepath.Join(w.target, "s1", "slots"))
		if err != nil || len(slots) < 1 {
			t.Fatalf("expected >=1 slot in target/s1/slots, err=%v count=%d", err, len(slots))
		}
	})

	t.Run("retries a failure then reports synced", func(t *testing.T) {
		w := newUploaderTestWorld(t)
		head := w.commit(1)
		folder := w.folder()
		var first atomic.Bool
		first.Store(true)
		flaky := &countingRemote{
			putFn: func(ctx context.Context, sessionID string, after, to chordsync.Seq, device string, body chordsync.SyncBody, options chordsync.PutBatchOptions) (chordsync.PutBatchResult, error) {
				if first.CompareAndSwap(true, false) {
					if body != nil {
						_ = body.Close()
					}
					return chordsync.PutBatchResult{}, errors.New("offline")
				}
				return folder.PutBatch(ctx, sessionID, after, to, device, body, options)
			},
		}
		w.newUploader(flaky)
		w.waitReported("synced", head)
		foundRetry := false
		for _, r := range w.allReports() {
			if r.State.Kind == "retrying" && r.State.Error == "offline" {
				foundRetry = true
				break
			}
		}
		if !foundRetry {
			t.Fatalf("expected retrying report with 'offline', got %+v", w.allReports())
		}
	})

	t.Run("pauses for no target and stops for good on an invalid one", func(t *testing.T) {
		w1 := newUploaderTestWorld(t)
		w1.commit(1)
		w1.newUploader(failingRemote(data.NewPluginError(ErrNoTarget, "no target chosen")))
		paused := w1.waitReported("paused", 0)
		if paused.State.Reason != "no_target" {
			t.Fatalf("paused state = %+v, want reason=no_target", paused.State)
		}

		w2 := newUploaderTestWorld(t)
		w2.commit(1)
		inv := failingRemote(data.NewPluginError(ErrInvalidTarget, "target unusable"))
		up := w2.newUploader(inv)
		stopped := w2.waitReported("stopped", 0)
		if stopped.State.Reason != "invalid_target" || stopped.State.Error != "target unusable" {
			t.Fatalf("stopped state = %+v, want invalid_target/'target unusable'", stopped.State)
		}
		calls := inv.calls.Load()
		w2.commit(2)
		up.Committed(true)
		time.Sleep(100 * time.Millisecond)
		if got := inv.calls.Load(); got != calls {
			t.Fatalf("invalid target retried: calls went from %d to %d", calls, got)
		}
	})

	t.Run("stops quietly for a deleted session: nothing reported, nothing tried again", func(t *testing.T) {
		w := newUploaderTestWorld(t)
		w.commit(1)
		gone := failingRemote(data.NewPluginError(ErrSessionGone, "the session is deleted"))
		up := w.newUploader(gone)
		eventually(t, 3*time.Second, func() bool { return gone.calls.Load() >= 1 }, "first call")
		w.commit(2)
		up.Committed(true)
		time.Sleep(100 * time.Millisecond)
		if got := gone.calls.Load(); got != 1 {
			t.Fatalf("calls = %d, want 1", got)
		}
		for _, r := range w.allReports() {
			if r.State.Kind != "uploading" {
				t.Fatalf("unexpected non-uploading report for deleted session: %+v", r)
			}
		}
	})

	t.Run("starts over from the whole store when the target was emptied", func(t *testing.T) {
		w := newUploaderTestWorld(t)
		w.commit(1)
		before := w.commit(2)
		up := w.newUploader(w.folder())
		w.waitReported("synced", before)
		if err := os.RemoveAll(filepath.Join(w.target, "s1")); err != nil {
			t.Fatalf("remove target/s1: %v", err)
		}
		head := w.commit(3)
		up.Committed(true)
		w.waitReported("synced", head)
		slots, err := os.ReadDir(filepath.Join(w.target, "s1", "slots"))
		if err != nil || len(slots) < 1 {
			t.Fatalf("expected >=1 slot after remote_empty recovery, err=%v len=%d", err, len(slots))
		}
	})

	t.Run("uploads nothing more once stopped and flushes what is left when closed", func(t *testing.T) {
		w := newUploaderTestWorld(t)
		synced := w.commit(1)
		folder := w.folder()
		first := w.newUploader(folder)
		w.waitReported("synced", synced)
		if err := first.Stop(context.Background()); err != nil {
			t.Fatalf("Stop: %v", err)
		}
		calls := folder.calls.Load()
		head := w.commit(2)
		first.Committed(true)
		time.Sleep(100 * time.Millisecond)
		if got := folder.calls.Load(); got != calls {
			t.Fatalf("stopped uploader made calls: %d -> %d", calls, got)
		}
		second := w.newUploader(folder)
		if err := second.Close(context.Background()); err != nil {
			t.Fatalf("Close: %v", err)
		}
		if got := readBookmarkSyncedHead(t, w.bookmark); got != head {
			t.Fatalf("bookmark syncedHead after close = %d, want %d", got, head)
		}
	})

	t.Run("uploads a diverged store as a copy with metadata and keeps uploading the copy", func(t *testing.T) {
		w := newUploaderTestWorld(t)
		w.commit(1)
		a := w.newUploader(w.folder())
		w.waitReported("synced", 1)
		_ = a.Stop(context.Background())

		// Device B: separate store, separate bookmarks, same target folder.
		bStore := openStoreWithWriter(t)
		defer bStore.close()
		bBookmarks := filepath.Join(w.dir, "device-b", "backup", "t1")
		bFolder := chordsync.NewFileSystemSyncRemote(w.files, w.target)
		type describedCall struct {
			copy CopyID
			at   string
		}
		var descMu sync.Mutex
		var described []describedCall

		uploadB := func() BackupStatus {
			var rMu sync.Mutex
			var bReports []BackupStatus
			up := NewBackupUploader(BackupUploaderOptions{
				Store:     bStore.store,
				Name:      "s1",
				Device:    "dev-b",
				Remote:    bFolder,
				Bookmarks: bBookmarks,
				Files:     w.files,
				Report:    func(st BackupStatus) { rMu.Lock(); bReports = append(bReports, st); rMu.Unlock() },
				Describe: func(ctx context.Context, copyID CopyID, at string) error {
					descMu.Lock()
					described = append(described, describedCall{copy: copyID, at: at})
					descMu.Unlock()
					return bFolder.PutMeta(ctx, CopyName("s1", copyID), delta.JsonObjectOf(
						"copyOf", "s1", "reason", "diverged", "from", "dev-b", "at", at,
					))
				},
				IntervalMs: 20,
				UrgentMs:   5,
			})
			defer func() { _ = up.Stop(context.Background()) }()
			var last BackupStatus
			eventually(t, 5*time.Second, func() bool {
				rMu.Lock()
				defer rMu.Unlock()
				if len(bReports) == 0 {
					return false
				}
				st := bReports[len(bReports)-1]
				if st.State.Kind == "synced" && st.SyncedHead != nil && *st.SyncedHead == bStore.store.LastSeq() {
					last = st
					return true
				}
				return false
			}, "device B synced")
			return last
		}

		bStore.add(t, 10)
		synced := uploadB()
		if synced.State.Kind != "synced" {
			t.Fatalf("synced = %+v, want synced", synced)
		}
		entries, err := os.ReadDir(w.target)
		if err != nil {
			t.Fatalf("readdir target: %v", err)
		}
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		slices.Sort(names)
		if len(names) != 2 {
			t.Fatalf("target entries = %v, want 2 (s1 and s1.<copy>)", names)
		}
		var copyStoreName string
		for _, n := range names {
			if n != "s1" {
				copyStoreName = n
			}
		}
		if !regexp.MustCompile(`^s1\.[0-9a-f]{8}$`).MatchString(copyStoreName) {
			t.Fatalf("copyStoreName = %q, want s1.<8hex>", copyStoreName)
		}
		copyID := CopyID(copyStoreName[3:])
		rawPtr, err := os.ReadFile(filepath.Join(bBookmarks, "s1.copy"))
		if err != nil {
			t.Fatalf("read s1.copy: %v", err)
		}
		var ptr struct {
			Copy   CopyID `json:"copy"`
			CopyOf string `json:"copyOf"`
			At     string `json:"at"`
		}
		if err := json.Unmarshal(rawPtr, &ptr); err != nil {
			t.Fatalf("unmarshal s1.copy: %v", err)
		}
		if ptr.Copy != copyID || ptr.CopyOf != "s1" {
			t.Fatalf("pointer = %+v, want copy=%q copyOf=s1", ptr, copyID)
		}
		descMu.Lock()
		if len(described) != 1 || described[0].copy != copyID || described[0].at != ptr.At {
			t.Fatalf("described = %+v, want [{%q %q}]", described, copyID, ptr.At)
		}
		descMu.Unlock()

		// B's next commit goes to its copy; A's slots stay untouched.
		beforeCopySlots, _ := os.ReadDir(filepath.Join(w.target, copyStoreName, "slots"))
		aSlotsBefore, _ := os.ReadDir(filepath.Join(w.target, "s1", "slots"))
		bStore.add(t, 11)
		uploadB()
		afterCopySlots, _ := os.ReadDir(filepath.Join(w.target, copyStoreName, "slots"))
		aSlotsAfter, _ := os.ReadDir(filepath.Join(w.target, "s1", "slots"))
		if len(afterCopySlots) <= len(beforeCopySlots) {
			t.Fatalf("expected copy slots to grow: before=%d after=%d", len(beforeCopySlots), len(afterCopySlots))
		}
		if len(aSlotsAfter) != len(aSlotsBefore) {
			t.Fatalf("device A slots changed: before=%d after=%d", len(aSlotsBefore), len(aSlotsAfter))
		}

		// B restarted again: reuses pointer, makes no new copy and calls Describe no second time.
		bStore.add(t, 12)
		uploadB()
		entriesAfter, _ := os.ReadDir(w.target)
		if len(entriesAfter) != 2 {
			t.Fatalf("target entries after restart = %d, want 2", len(entriesAfter))
		}
		descMu.Lock()
		if len(described) != 1 {
			t.Fatalf("described calls after restart = %d, want 1", len(described))
		}
		descMu.Unlock()
	})
}
