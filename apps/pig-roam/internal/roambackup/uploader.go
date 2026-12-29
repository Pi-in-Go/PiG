package roambackup

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/backup"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/store"
	chordsync "github.com/Pi-in-Go/PiG/chord/sync"
)

// SyncKit provides Chord's upload primitives (defaults to the standard chordsync functions when unset).
// Upstream: apps/p4/plugins/backup/uploader.ts (`SyncKit`).
type SyncKit struct {
	UploadSession         func(ctx context.Context, options chordsync.UploadOptions) (chordsync.UploadResult, error)
	NewFlushScheduler     func(options chordsync.FlushSchedulerOptions) *chordsync.FlushScheduler
	NewFileSyncStateStore func(files chordsync.SyncFileSystem, dir string) *chordsync.FileSyncStateStore
}

func (k SyncKit) withDefaults() SyncKit {
	if k.UploadSession == nil {
		k.UploadSession = chordsync.UploadSession
	}
	if k.NewFlushScheduler == nil {
		k.NewFlushScheduler = chordsync.NewFlushScheduler
	}
	if k.NewFileSyncStateStore == nil {
		k.NewFileSyncStateStore = chordsync.NewFileSyncStateStore
	}
	return k
}

// BackupUploaderOptions configures NewBackupUploader.
// Upstream: apps/p4/plugins/backup/uploader.ts (`BackupUploaderOptions`).
type BackupUploaderOptions struct {
	Sync       SyncKit
	Store      store.Store
	Name       string
	Device     DeviceID
	Remote     chordsync.SessionSyncStore
	Bookmarks  string
	Files      chordsync.SyncFileSystem
	Report     func(status BackupStatus)
	Describe   func(ctx context.Context, copyID CopyID, at string) error
	IntervalMs int64
	UrgentMs   int64
	RetryMs    int64
	MaxRetryMs int64
	Now        func() int64
}

// BackupUploader manages one store's continuous uploads to a backup target via Chord's UploadSession
// and FlushScheduler, keeping per-target bookmarks under `<dir>/backup/<target id>/`.
// Upstream: apps/p4/plugins/backup/uploader.ts (`BackupUploader`).
type BackupUploader struct {
	opts      BackupUploaderOptions
	syncKit   SyncKit
	state     *chordsync.FileSyncStateStore
	scheduler *chordsync.FlushScheduler
	now       func() int64

	mu      sync.Mutex
	stopped bool
	current string
	queue   *serialQueue
}

// NewBackupUploader constructs a BackupUploader and immediately schedules an initial upload check.
// Upstream: apps/p4/plugins/backup/uploader.ts (`constructor`).
func NewBackupUploader(opts BackupUploaderOptions) *BackupUploader {
	kit := opts.Sync.withDefaults()
	files := opts.Files
	if files == nil {
		files = backup.LocalSyncFS{}
	}
	opts.Files = files
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = func() int64 { return time.Now().UnixMilli() }
	}
	u := &BackupUploader{
		opts:    opts,
		syncKit: kit,
		state:   kit.NewFileSyncStateStore(files, opts.Bookmarks),
		now:     nowFn,
		queue:   newSerialQueue(),
	}
	setTimer, _ := chordsync.RealTimers()
	u.scheduler = kit.NewFlushScheduler(chordsync.FlushSchedulerOptions{
		Flush: func() error {
			return u.queue.do(func() error {
				return u.flush(context.Background())
			})
		},
		SetTimer:   setTimer,
		Now:        nowFn,
		OnError:    func(err error) { u.failed(err) },
		IntervalMs: opts.IntervalMs,
		UrgentMs:   opts.UrgentMs,
		RetryMs:    opts.RetryMs,
		MaxRetryMs: opts.MaxRetryMs,
	})
	// Whatever the store holds that the target does not (commits from before a restart), soon.
	u.scheduler.Notify(false)
	return u
}

// Committed notifies the scheduler that the store committed (`urgent` for commits that should leave soon).
// Upstream: apps/p4/plugins/backup/uploader.ts (`committed`).
func (u *BackupUploader) Committed(urgent bool) {
	u.scheduler.Notify(urgent)
}

// UploadNow uploads what the target lacks now, serialized after any flush under way, and settles
// whatever the outcome (failures are reported via the same classification as scheduled flushes).
// Upstream: apps/p4/plugins/backup/uploader.ts (`uploadNow`).
func (u *BackupUploader) UploadNow(ctx context.Context) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := u.queue.do(func() error {
		return u.flush(ctx)
	}); err != nil {
		u.failed(err)
	}
}

// Close uploads what is left and stops, as the worker stops; a failure returns an error
// (commits stay in the outbox).
// Upstream: apps/p4/plugins/backup/uploader.ts (`close`).
func (u *BackupUploader) Close(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	return u.scheduler.Close(ctx)
}

// Stop stops without uploading again (backup was turned off, or the target changed).
// Upstream: apps/p4/plugins/backup/uploader.ts (`stop`).
func (u *BackupUploader) Stop(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	u.mu.Lock()
	u.stopped = true
	u.mu.Unlock()
	return u.scheduler.Close(ctx)
}

func (u *BackupUploader) isStopped() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.stopped
}

func (u *BackupUploader) setStopped() {
	u.mu.Lock()
	u.stopped = true
	u.mu.Unlock()
}

func (u *BackupUploader) flush(ctx context.Context) error {
	// Stopped: nothing is retried (the scheduler's backoff, or the next commit, would retry forever).
	if u.isStopped() {
		return nil
	}
	name, err := u.storeName(ctx)
	if err != nil {
		return err
	}
	syncedBefore, err := u.syncedHead(ctx, name)
	if err != nil {
		return err
	}
	u.report(BackupStatusState{Kind: "uploading"}, syncedBefore)

	res, err := u.upload(ctx, name)
	if err != nil {
		return err
	}
	if res.Type == chordsync.RemoteEmpty {
		// The backup was deleted at the target: start over, the whole store from the start.
		if err := u.state.Delete(ctx, name); err != nil {
			return err
		}
		res, err = u.upload(ctx, name)
		if err != nil {
			return err
		}
	}
	if res.Type == chordsync.Diverged && name == u.opts.Name {
		// Another Pi continued the session first: this store goes up whole as a copy, both histories kept.
		name, err = u.startCopy(ctx)
		if err != nil {
			return err
		}
		res, err = u.upload(ctx, name)
		if err != nil {
			return err
		}
	}

	syncedAfter, err := u.syncedHead(ctx, name)
	if err != nil {
		return err
	}
	switch res.Type {
	case chordsync.Uploaded, chordsync.Idle:
		u.report(BackupStatusState{Kind: string(StateSynced)}, syncedAfter)
	case chordsync.RemoteEmpty, chordsync.Diverged:
		u.stopWith(
			BackupStatusState{
				Kind:   string(StateStopped),
				Reason: "diverged",
				Error:  "the backup's history is not this store's",
			},
			syncedAfter,
		)
	case chordsync.Behind:
		u.stopWith(
			BackupStatusState{
				Kind:   string(StateStopped),
				Reason: "behind",
				Error:  "the store lost commits the backup holds",
			},
			syncedAfter,
		)
	case chordsync.Refused:
		u.stopWith(
			BackupStatusState{
				Kind:   string(StateStopped),
				Reason: "refused",
				Error:  fmt.Sprintf("the target refused the slot (%s)", res.Reason),
			},
			syncedAfter,
		)
	}
	return nil
}

// failed classifies a failed flush error into a BackupStatus report.
// Upstream: apps/p4/plugins/backup/uploader.ts (`#failed`).
func (u *BackupUploader) failed(err error) {
	if err == nil {
		return
	}
	msg := err.Error()
	var code string
	var pe *data.PluginError
	if errors.As(err, &pe) {
		code = pe.Code
		if pe.Message != "" {
			msg = pe.Message
		}
	}
	switch code {
	case ErrSessionGone:
		// Deleted: nothing more goes up, and nothing is reported (the session has no row to report to).
		u.setStopped()
	case ErrNoTarget:
		u.report(BackupStatusState{Kind: string(StatePaused), Reason: "no_target"}, nil)
	case ErrInvalidTarget:
		u.stopWith(BackupStatusState{Kind: string(StateStopped), Reason: "invalid_target", Error: msg}, nil)
	default:
		u.report(BackupStatusState{Kind: string(StateRetrying), Error: msg}, nil)
	}
}

func (u *BackupUploader) upload(ctx context.Context, name string) (chordsync.UploadResult, error) {
	return u.syncKit.UploadSession(ctx, chordsync.UploadOptions{
		SessionID: name,
		Device:    string(u.opts.Device),
		Source:    u.opts.Store,
		Store:     u.opts.Remote,
		State:     u.state,
	})
}

func (u *BackupUploader) storeName(ctx context.Context) (string, error) {
	u.mu.Lock()
	cur := u.current
	u.mu.Unlock()
	if cur != "" {
		return cur, nil
	}
	pointerPath := filepath.Join(u.opts.Bookmarks, u.opts.Name+".copy")
	text, err := u.opts.Files.ReadTextFile(ctx, pointerPath)
	var copyID CopyID
	if err != nil {
		if !chordsync.IsNotFound(err) && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
	} else {
		copyID = copyOfPointer(text)
	}
	resolved := CopyName(u.opts.Name, copyID)
	u.mu.Lock()
	u.current = resolved
	u.mu.Unlock()
	return resolved, nil
}

// startCopy registers a conflicted copy: writes its metadata at the target first via Describe,
// then atomically writes `<bookmarks>/<name>.copy` (createDir, writeFile tmp, flushFile, renameFile, flushDir).
// Upstream: apps/p4/plugins/backup/uploader.ts (`#copy`).
func (u *BackupUploader) startCopy(ctx context.Context) (string, error) {
	copyID, err := generateCopyID()
	if err != nil {
		return "", err
	}
	at := time.UnixMilli(u.now()).UTC().Format(time.RFC3339Nano)
	if u.opts.Describe != nil {
		if err := u.opts.Describe(ctx, copyID, at); err != nil {
			return "", err
		}
	}
	pointer := filepath.Join(u.opts.Bookmarks, u.opts.Name+".copy")
	temporary := pointer + ".tmp"
	payload, err := json.Marshal(struct {
		Copy   CopyID `json:"copy"`
		CopyOf string `json:"copyOf"`
		At     string `json:"at"`
	}{
		Copy:   copyID,
		CopyOf: u.opts.Name,
		At:     at,
	})
	if err != nil {
		return "", err
	}
	files := u.opts.Files
	for _, step := range []func() error{
		func() error { return files.CreateDir(ctx, u.opts.Bookmarks, true) },
		func() error { return files.WriteFile(ctx, temporary, payload) },
		func() error { return files.FlushFile(ctx, temporary) },
		func() error { return files.RenameFile(ctx, temporary, pointer) },
		func() error { return files.FlushDir(ctx, u.opts.Bookmarks) },
	} {
		if err := step(); err != nil {
			return "", err
		}
	}
	resolved := CopyName(u.opts.Name, copyID)
	u.mu.Lock()
	u.current = resolved
	u.mu.Unlock()
	return resolved, nil
}

func (u *BackupUploader) stopWith(state BackupStatusState, synced *int64) {
	u.setStopped()
	u.report(state, synced)
}

func (u *BackupUploader) report(state BackupStatusState, synced *int64) {
	if u.opts.Report == nil {
		return
	}
	u.opts.Report(BackupStatus{
		State:      state,
		SyncedHead: synced,
		ReportedAt: u.now(),
	})
}

func (u *BackupUploader) syncedHead(ctx context.Context, name string) (*int64, error) {
	st, err := u.state.Get(ctx, name)
	if err != nil {
		return nil, err
	}
	if st == nil || st.SyncedHead == nil {
		return nil, nil
	}
	head := int64(*st.SyncedHead)
	return &head, nil
}

// BookmarksOf returns the folder of a store's upload bookmarks for target beside its store in dir
// (`<dir>/backup/<target id>`).
// Upstream: apps/p4/plugins/backup/uploader.ts (`bookmarksOf`).
func BookmarksOf(dir string, target BackupTargetID) string {
	return filepath.Join(dir, "backup", string(target))
}

func copyOfPointer(text string) CopyID {
	var stored struct {
		Copy string `json:"copy"`
	}
	if err := json.Unmarshal([]byte(text), &stored); err != nil {
		return ""
	}
	cid := CopyID(stored.Copy)
	if !cid.Valid() {
		return ""
	}
	return cid
}

func generateCopyID() (CopyID, error) {
	var raw [4]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return CopyID(hex.EncodeToString(raw[:])), nil
}
