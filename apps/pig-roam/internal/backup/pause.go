package backup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/chord/next/store"
	chordsync "github.com/Pi-in-Go/PiG/chord/sync"
)

// MaxPauseMS is how long uploads may stay stopped/paused before pending outbox
// commits are dropped (30 days).
// Upstream: apps/p4/plugins/backup/pause.ts:17.
const MaxPauseMS int64 = 30 * 24 * 60 * 60 * 1000

type pausedFilePayload struct {
	Since int64 `json:"since"`
}

// PausedOutbox tracks `<dir>/backup/paused.json` ({since}) and drops pending
// outbox commits once MaxPauseMS (30 days) have elapsed while uploads are
// paused or stopped, resetting the 30-day clock.
// Upstream: apps/p4/plugins/backup/pause.ts:20-118.
type PausedOutbox struct {
	store store.Store
	fs    chordsync.SyncFileSystem
	file  string
	now   func() int64

	mu       sync.Mutex // serializes paused, resumed, check
	pausedAt *int64
}

// NewPausedOutbox constructs a PausedOutbox for store whose metadata lives under dir.
func NewPausedOutbox(s store.Store, files chordsync.SyncFileSystem, dir string, now func() int64) *PausedOutbox {
	if now == nil {
		now = func() int64 { return time.Now().UnixMilli() }
	}
	return &PausedOutbox{
		store: s,
		fs:    files,
		file:  filepath.Join(dir, "backup", "paused.json"),
		now:   now,
	}
}

// Paused records when uploads stopped (preserving an existing timestamp across restarts)
// and immediately checks whether MaxPauseMS has elapsed.
func (p *PausedOutbox) Paused(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	since, ok, err := p.readStoredLocked(ctx)
	if err != nil {
		return err
	}
	if !ok {
		since = p.now()
		if err := p.writeStoredLocked(ctx, since); err != nil {
			return err
		}
	}
	p.pausedAt = &since
	return p.checkLocked(ctx)
}

// Resumed clears paused.json so outbox commits are no longer dropped.
func (p *PausedOutbox) Resumed(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.pausedAt = nil
	return p.fs.Remove(ctx, p.file, false, true)
}

// Committed checks whether the 30-day cap has elapsed while paused.
func (p *PausedOutbox) Committed(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pausedAt == nil || p.now()-*p.pausedAt < MaxPauseMS {
		return nil
	}
	return p.checkLocked(ctx)
}

// Check explicitly runs the 30-day cap check.
func (p *PausedOutbox) Check(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.checkLocked(ctx)
}

func (p *PausedOutbox) checkLocked(ctx context.Context) error {
	if p.pausedAt == nil {
		return nil
	}
	now := p.now()
	if now-*p.pausedAt < MaxPauseMS {
		return nil
	}
	if p.store != nil {
		if ob := p.store.Outbox(); ob != nil {
			head := p.store.LastSeq()
			if err := ob.Trim(head, ctx); err != nil {
				return err
			}
		}
	}
	if err := p.writeStoredLocked(ctx, now); err != nil {
		return err
	}
	p.pausedAt = &now
	return nil
}

func (p *PausedOutbox) writeStoredLocked(ctx context.Context, since int64) error {
	if err := p.fs.CreateDir(ctx, filepath.Dir(p.file), true); err != nil {
		return err
	}
	data, err := json.Marshal(pausedFilePayload{Since: since})
	if err != nil {
		return err
	}
	tmp := p.file + ".tmp"
	if err := p.fs.WriteFile(ctx, tmp, data); err != nil {
		return err
	}
	_ = p.fs.FlushFile(ctx, tmp)
	return p.fs.RenameFile(ctx, tmp, p.file)
}

func (p *PausedOutbox) readStoredLocked(ctx context.Context) (int64, bool, error) {
	text, err := p.fs.ReadTextFile(ctx, p.file)
	if err != nil {
		if chordsync.IsNotFound(err) || errors.Is(err, fs.ErrNotExist) {
			return 0, false, nil
		}
		return 0, false, err
	}
	var payload pausedFilePayload
	if err := json.Unmarshal([]byte(text), &payload); err != nil || payload.Since <= 0 {
		return 0, false, nil
	}
	return payload.Since, true, nil
}

// BookmarksDir returns `<dir>/backup/<targetId>`.
// Upstream: apps/p4/plugins/backup/uploader.ts:254-256.
func BookmarksDir(dir string, target BackupTargetID) string {
	return filepath.Join(dir, "backup", string(target))
}

// CopyPointerPath returns `<bookmarksDir>/<name>.copy`.
func CopyPointerPath(bookmarksDir, name string) string {
	return filepath.Join(bookmarksDir, name+".copy")
}

// ReadCopyPointer reads a conflicted-copy pointer from `<bookmarksDir>/<name>.copy`.
func ReadCopyPointer(ctx context.Context, files chordsync.SyncFileSystem, bookmarksDir, name string) (CopyID, error) {
	text, err := files.ReadTextFile(ctx, CopyPointerPath(bookmarksDir, name))
	if err != nil {
		if chordsync.IsNotFound(err) {
			return "", nil
		}
		return "", err
	}
	var payload struct {
		Copy string `json:"copy"`
	}
	if err := json.Unmarshal([]byte(text), &payload); err != nil {
		return "", nil
	}
	cid := CopyID(payload.Copy)
	if !cid.Valid() {
		return "", nil
	}
	return cid, nil
}

// WriteCopyPointer atomically writes `<bookmarksDir>/<name>.copy`.
func WriteCopyPointer(ctx context.Context, files chordsync.SyncFileSystem, bookmarksDir, name string, copyID CopyID) error {
	if !copyID.Valid() {
		return fmt.Errorf("backup: invalid copy id %q", copyID)
	}
	if err := files.CreateDir(ctx, bookmarksDir, true); err != nil {
		return err
	}
	path := CopyPointerPath(bookmarksDir, name)
	tmp := path + ".tmp"
	data, _ := json.Marshal(map[string]string{"copy": string(copyID)})
	if err := files.WriteFile(ctx, tmp, data); err != nil {
		return err
	}
	_ = files.FlushFile(ctx, tmp)
	return files.RenameFile(ctx, tmp, path)
}
