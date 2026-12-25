package backup

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/store"
	chordsync "github.com/Pi-in-Go/PiG/chord/sync"
)

// UrgentEntryTypes are the Durable commit entry kinds that trigger a 200ms urgent flush
// instead of the ordinary 5s flush (apps/p4/plugins/backup/worker.ts:143-156).
var UrgentEntryTypes = map[string]bool{
	"pi.input":     true,
	"pi.user":      true,
	"pi.assistant": true,
}

// CommitPublication describes a Durable commit observed by a session worker.
type CommitPublication struct {
	EntryTypes []string
	Done       bool
	Unanswered bool
}

// IsUrgentCommit reports whether a Durable commit should be flushed urgently (200ms).
// Upstream: apps/p4/plugins/backup/worker.ts:150-156.
func IsUrgentCommit(pub CommitPublication) bool {
	if pub.Done || pub.Unanswered {
		return true
	}
	for _, t := range pub.EntryTypes {
		if UrgentEntryTypes[t] {
			return true
		}
	}
	return false
}

// SessionBackupRPC is the worker-to-server RPC surface matching SessionBackup
// (`p4.backup.session`). ChunkedRemote calls these methods.
type SessionBackupRPC interface {
	Begin(ctx context.Context, after, to int64, archive bool, copyID CopyID) (Begun, error)
	Describe(ctx context.Context, copyID CopyID, at string) error
	Append(ctx context.Context, uploadID UploadID, chunk []byte) error
	Finish(ctx context.Context, uploadID UploadID) (PutResult, error)
	Abort(ctx context.Context, uploadID UploadID) error
}

// ChunkedRemote implements chordsync.SessionSyncUploader by chunking SyncBody
// into <= ChunkBytes (1 MiB) slices and relaying them over SessionBackupRPC.
// Upstream: apps/p4/plugins/backup/chunked-remote.ts.
type ChunkedRemote struct {
	sessionName string
	rpc         SessionBackupRPC
}

var _ chordsync.SessionSyncStore = (*ChunkedRemote)(nil)

// NewChunkedRemote constructs a ChunkedRemote restricted to sessionName (and its conflicted copies).
func NewChunkedRemote(sessionName string, rpc SessionBackupRPC) *ChunkedRemote {
	return &ChunkedRemote{sessionName: sessionName, rpc: rpc}
}

func (c *ChunkedRemote) copyOf(sessionID string) (CopyID, error) {
	if sessionID == c.sessionName {
		return "", nil
	}
	prefix := c.sessionName + "."
	if strings.HasPrefix(sessionID, prefix) {
		cid := CopyID(strings.TrimPrefix(sessionID, prefix))
		if !cid.Valid() {
			return "", data.Invalid("args", fmt.Sprintf("backup: invalid copy id in %s", sessionID))
		}
		return cid, nil
	}
	return "", data.Invalid("args", fmt.Sprintf("backup: a worker uploads only its own store, not %s", sessionID))
}

// Unused SessionSyncStore read methods (ChunkedRemote is upload-only).
func (c *ChunkedRemote) GetBatch(context.Context, string, chordsync.Seq) (chordsync.SyncBody, error) {
	return nil, errors.New("backup: ChunkedRemote is upload-only")
}
func (c *ChunkedRemote) GetSnapshot(context.Context, string, chordsync.Seq) (chordsync.SyncBody, error) {
	return nil, errors.New("backup: ChunkedRemote is upload-only")
}
func (c *ChunkedRemote) List(context.Context, string) (chordsync.RemoteListing, error) {
	return chordsync.RemoteListing{}, errors.New("backup: ChunkedRemote is upload-only")
}
func (c *ChunkedRemote) Sessions(context.Context, *string) (chordsync.SessionChanges, error) {
	return chordsync.SessionChanges{}, errors.New("backup: ChunkedRemote is upload-only")
}
func (c *ChunkedRemote) GetMeta(context.Context, string) (*chordsync.JsonObject, error) {
	return nil, errors.New("backup: ChunkedRemote is upload-only")
}
func (c *ChunkedRemote) PutMeta(context.Context, string, *chordsync.JsonObject) error {
	return errors.New("backup: use SessionBackup.describe for copy metadata")
}

// PutBatch streams body in <= ChunkBytes chunks through begin/append/finish (aborting on error).
func (c *ChunkedRemote) PutBatch(
	ctx context.Context,
	sessionID string,
	after, to chordsync.Seq,
	_ string,
	body chordsync.SyncBody,
	options chordsync.PutBatchOptions,
) (chordsync.PutBatchResult, error) {
	defer func() {
		if body != nil {
			_ = body.Close()
		}
	}()
	copyID, err := c.copyOf(sessionID)
	if err != nil {
		return chordsync.PutBatchResult{}, err
	}
	begun, err := c.rpc.Begin(ctx, after, to, options.Archive, copyID)
	if err != nil {
		return chordsync.PutBatchResult{}, err
	}
	if begun.Kind == "result" && begun.Result != nil {
		return chordPutResultFromWire(*begun.Result), nil
	}
	uploadID := begun.Upload
	if err := c.streamChunks(ctx, uploadID, body); err != nil {
		_ = c.rpc.Abort(context.Background(), uploadID)
		return chordsync.PutBatchResult{}, err
	}
	res, err := c.rpc.Finish(ctx, uploadID)
	if err != nil {
		return chordsync.PutBatchResult{}, err
	}
	return chordPutResultFromWire(res), nil
}

func (c *ChunkedRemote) streamChunks(ctx context.Context, uploadID UploadID, body chordsync.SyncBody) error {
	if body == nil {
		return nil
	}
	var buf []byte
	for {
		part, ok, err := body.Next(ctx)
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return err
		}
		if !ok {
			break
		}
		for len(part) > 0 {
			space := ChunkBytes - len(buf)
			take := len(part)
			if take > space {
				take = space
			}
			buf = append(buf, part[:take]...)
			part = part[take:]
			if len(buf) == ChunkBytes {
				if err := c.rpc.Append(ctx, uploadID, buf); err != nil {
					return err
				}
				buf = buf[:0]
			}
		}
	}
	if len(buf) > 0 {
		if err := c.rpc.Append(ctx, uploadID, buf); err != nil {
			return err
		}
	}
	return nil
}

// BackupUploaderOptions configures BackupUploader.
type BackupUploaderOptions struct {
	Store        store.Store
	Name         string
	Device       DeviceID
	Remote       chordsync.SessionSyncStore
	BookmarksDir string
	Files        chordsync.SyncFileSystem
	DescribeCopy func(ctx context.Context, copyID CopyID, at string) error
	Report       func(status BackupStatus)
	// WorkerBusy hooks called around in-flight uploads (optional).
	AcquireBusy func() func()
	// Optional scheduler timing overrides (ms).
	IntervalMs int64
	UrgentMs   int64
	RetryMs    int64
	MaxRetryMs int64
	Now        func() int64
}

// BackupUploader runs Chord's UploadSession on a FlushScheduler for one store
// and target, handling conflicted-copy creation on divergence, remote_empty
// restart, and PluginError classification into BackupState.
// Upstream: apps/p4/plugins/backup/uploader.ts.
type BackupUploader struct {
	opts      BackupUploaderOptions
	state     *chordsync.FileSyncStateStore
	scheduler *chordsync.FlushScheduler
	now       func() int64

	mu      sync.Mutex
	stopped bool
	closed  bool
	copyID  CopyID
	loaded  bool
}

// NewBackupUploader constructs a BackupUploader and starts its FlushScheduler.
func NewBackupUploader(opts BackupUploaderOptions) *BackupUploader {
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = func() int64 { return time.Now().UnixMilli() }
	}
	files := opts.Files
	if files == nil {
		files = LocalSyncFS{}
	}
	opts.Files = files
	u := &BackupUploader{
		opts:  opts,
		state: chordsync.NewFileSyncStateStore(files, opts.BookmarksDir),
		now:   nowFn,
	}
	setTimer, _ := chordsync.RealTimers()
	u.scheduler = chordsync.NewFlushScheduler(chordsync.FlushSchedulerOptions{
		Flush:      func() error { return u.flushOnce(context.Background()) },
		SetTimer:   setTimer,
		Now:        nowFn,
		OnError:    func(error) {}, // handleError has reported it, and the scheduler tries again
		IntervalMs: opts.IntervalMs,
		UrgentMs:   opts.UrgentMs,
		RetryMs:    opts.RetryMs,
		MaxRetryMs: opts.MaxRetryMs,
	})
	return u
}

// Committed notifies the scheduler of a store commit (urgent = 200ms, ordinary = 5s).
func (u *BackupUploader) Committed(urgent bool) {
	u.mu.Lock()
	stopped := u.stopped || u.closed
	u.mu.Unlock()
	if stopped {
		return
	}
	u.scheduler.Notify(urgent)
}

// UploadNow performs one upload pass synchronously (used by ServerBackup before session slots).
func (u *BackupUploader) UploadNow(ctx context.Context) error {
	return u.flushOnce(ctx)
}

// Close flushes once more and stops scheduling.
func (u *BackupUploader) Close(ctx context.Context) error {
	u.mu.Lock()
	if u.closed {
		u.mu.Unlock()
		return nil
	}
	u.closed = true
	u.mu.Unlock()
	return u.scheduler.Close(ctx)
}

func (u *BackupUploader) flushOnce(ctx context.Context) error {
	u.mu.Lock()
	if u.stopped {
		u.mu.Unlock()
		return nil
	}
	if !u.loaded {
		cid, err := ReadCopyPointer(ctx, u.opts.Files, u.opts.BookmarksDir, u.opts.Name)
		if err == nil {
			u.copyID = cid
		}
		u.loaded = true
	}
	activeCopy := u.copyID
	u.mu.Unlock()

	if u.opts.AcquireBusy != nil {
		release := u.opts.AcquireBusy()
		defer release()
	}

	u.emit(BackupStatus{
		State:      BackupStatusState{Kind: "uploading"},
		ReportedAt: u.now(),
	})

	remoteName := CopyName(u.opts.Name, activeCopy)
	res, err := chordsync.UploadSession(ctx, chordsync.UploadOptions{
		SessionID: remoteName,
		Device:    string(u.opts.Device),
		Source:    u.opts.Store,
		Store:     u.opts.Remote,
		State:     u.state,
	})
	if err != nil {
		return u.handleError(err)
	}

	switch res.Type {
	case chordsync.Uploaded, chordsync.Idle:
		head := res.Head
		u.emit(BackupStatus{
			State:      BackupStatusState{Kind: string(StateSynced)},
			SyncedHead: &head,
			ReportedAt: u.now(),
		})
		return nil

	case chordsync.RemoteEmpty:
		// Target backup was deleted or reset: forget bookmark and re-upload whole store.
		if err := u.state.Delete(ctx, remoteName); err != nil {
			return u.handleError(err)
		}
		res2, err := chordsync.UploadSession(ctx, chordsync.UploadOptions{
			SessionID: remoteName,
			Device:    string(u.opts.Device),
			Source:    u.opts.Store,
			Store:     u.opts.Remote,
			State:     u.state,
		})
		if err != nil {
			return u.handleError(err)
		}
		if res2.Type == chordsync.Uploaded || res2.Type == chordsync.Idle {
			head := res2.Head
			u.emit(BackupStatus{
				State:      BackupStatusState{Kind: string(StateSynced)},
				SyncedHead: &head,
				ReportedAt: u.now(),
			})
			return nil
		}
		return u.handleUploadResult(ctx, res2)

	case chordsync.Diverged:
		// Another Pi continued this session: fork to a conflicted copy `<name>.<copyId>`
		// and upload the whole store there.
		if activeCopy == "" {
			newCopy, err := generateCopyID()
			if err != nil {
				return u.handleError(err)
			}
			if err := WriteCopyPointer(ctx, u.opts.Files, u.opts.BookmarksDir, u.opts.Name, newCopy); err != nil {
				return u.handleError(err)
			}
			u.mu.Lock()
			u.copyID = newCopy
			u.mu.Unlock()
			if u.opts.DescribeCopy != nil {
				_ = u.opts.DescribeCopy(ctx, newCopy, time.UnixMilli(u.now()).UTC().Format(time.RFC3339))
			}
			copyRemoteName := CopyName(u.opts.Name, newCopy)
			res2, err := chordsync.UploadSession(ctx, chordsync.UploadOptions{
				SessionID: copyRemoteName,
				Device:    string(u.opts.Device),
				Source:    u.opts.Store,
				Store:     u.opts.Remote,
				State:     u.state,
			})
			if err != nil {
				return u.handleError(err)
			}
			if res2.Type == chordsync.Uploaded || res2.Type == chordsync.Idle {
				head := res2.Head
				u.emit(BackupStatus{
					State:      BackupStatusState{Kind: string(StateSynced)},
					SyncedHead: &head,
					ReportedAt: u.now(),
				})
				return nil
			}
		}
		u.stop()
		u.emit(BackupStatus{
			State: BackupStatusState{
				Kind:   string(StateStopped),
				Reason: "diverged",
				Error:  fmt.Sprintf("session diverged at seq %d", res.At),
			},
			ReportedAt: u.now(),
		})
		return nil

	default:
		return u.handleUploadResult(ctx, res)
	}
}

func (u *BackupUploader) handleUploadResult(_ context.Context, res chordsync.UploadResult) error {
	switch res.Type {
	case chordsync.Behind:
		u.stop()
		u.emit(BackupStatus{
			State: BackupStatusState{
				Kind:   string(StateStopped),
				Reason: "behind",
				Error:  fmt.Sprintf("store head %d is behind synced head %d", res.Head, res.SyncedHead),
			},
			ReportedAt: u.now(),
		})
		return nil
	case chordsync.Refused:
		u.stop()
		u.emit(BackupStatus{
			State: BackupStatusState{
				Kind:   string(StateStopped),
				Reason: "refused",
				Error:  string(res.Reason),
			},
			ReportedAt: u.now(),
		})
		return nil
	default:
		return nil
	}
}

func (u *BackupUploader) handleError(err error) error {
	var pe *data.PluginError
	if errors.As(err, &pe) {
		switch pe.Code {
		case ErrNoTarget:
			u.emit(BackupStatus{
				State:      BackupStatusState{Kind: string(StatePaused), Reason: "no_target"},
				ReportedAt: u.now(),
			})
			return nil
		case ErrInvalidTarget:
			u.stop()
			u.emit(BackupStatus{
				State: BackupStatusState{
					Kind:   string(StateStopped),
					Reason: "invalid_target",
					Error:  pe.Error(),
				},
				ReportedAt: u.now(),
			})
			return nil
		case ErrSessionGone:
			u.stop()
			return nil
		case ErrUnreachable:
			u.emit(BackupStatus{
				State: BackupStatusState{
					Kind:  string(StateRetrying),
					Error: pe.Error(),
				},
				ReportedAt: u.now(),
			})
			return err
		}
	}
	u.emit(BackupStatus{
		State: BackupStatusState{
			Kind:  string(StateRetrying),
			Error: err.Error(),
		},
		ReportedAt: u.now(),
	})
	return err
}

func (u *BackupUploader) stop() {
	u.mu.Lock()
	u.stopped = true
	u.mu.Unlock()
}

func (u *BackupUploader) emit(st BackupStatus) {
	if u.opts.Report != nil {
		u.opts.Report(st)
	}
}

func generateCopyID() (CopyID, error) {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return CopyID(hex.EncodeToString(b[:])), nil
}

// EnableOutboxOnce turns on the Chord store's outbox when backup is enabled;
// it never turns the outbox back off (upstream worker facet `p4.backup.outbox`).
// Upstream: apps/p4/plugins/backup/worker.ts:34-40.
func EnableOutboxOnce(ctx context.Context, s store.Store, enabled bool) error {
	if !enabled || s == nil {
		return nil
	}
	return s.SetOutbox(true, ctx)
}

// StoreUploads manages a store's BackupUploader + PausedOutbox across changes
// to `enabled` and `target` (shared by both session workers and ServerBackup).
// Upstream: apps/p4/plugins/backup/store-uploads.ts.
type StoreUploads struct {
	store  store.Store
	dir    string
	files  chordsync.SyncFileSystem
	pause  *PausedOutbox
	makeUp func(bookmarksDir string, report func(BackupStatus)) *BackupUploader
	report func(status BackupStatus, target BackupTargetID)
	now    func() int64

	mu      sync.Mutex
	target  BackupTargetID
	running *BackupUploader
}

// StoreUploadsOptions configures NewStoreUploads.
type StoreUploadsOptions struct {
	Store        store.Store
	Dir          string
	Files        chordsync.SyncFileSystem
	MakeUploader func(bookmarksDir string, report func(BackupStatus)) *BackupUploader
	Report       func(status BackupStatus, target BackupTargetID)
	Now          func() int64
}

// NewStoreUploads constructs a StoreUploads coordinator.
func NewStoreUploads(opts StoreUploadsOptions) *StoreUploads {
	files := opts.Files
	if files == nil {
		files = LocalSyncFS{}
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = func() int64 { return time.Now().UnixMilli() }
	}
	return &StoreUploads{
		store:  opts.Store,
		dir:    opts.Dir,
		files:  files,
		pause:  NewPausedOutbox(opts.Store, files, opts.Dir, nowFn),
		makeUp: opts.MakeUploader,
		report: opts.Report,
		now:    nowFn,
	}
}

// Follow reconciles the running BackupUploader and PausedOutbox with (enabled, target).
func (s *StoreUploads) Follow(ctx context.Context, enabled bool, target BackupTargetID) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !enabled || target == "" {
		if s.running != nil {
			_ = s.running.Close(ctx)
			s.running = nil
			s.target = ""
		}
		if err := s.pause.Paused(ctx); err != nil {
			return err
		}
		reason := "off"
		if enabled && target == "" {
			reason = "no_target"
		}
		if s.report != nil {
			s.report(BackupStatus{
				State:      BackupStatusState{Kind: string(StatePaused), Reason: reason},
				ReportedAt: s.now(),
			}, "")
		}
		return nil
	}

	if err := EnableOutboxOnce(ctx, s.store, true); err != nil {
		return err
	}
	if s.running != nil && s.target == target {
		return nil
	}
	if s.running != nil {
		_ = s.running.Close(ctx)
		s.running = nil
	}
	if err := s.pause.Resumed(ctx); err != nil {
		return err
	}
	bookmarks := BookmarksDir(s.dir, target)
	s.target = target
	s.running = s.makeUp(bookmarks, func(st BackupStatus) {
		if st.State.Kind == string(StateStopped) {
			_ = s.pause.Paused(context.Background())
		}
		if s.report != nil {
			s.report(st, target)
		}
	})
	// Kick off an initial upload check.
	s.running.Committed(true)
	return nil
}

// Committed forwards a commit notification to the active uploader or PausedOutbox.
func (s *StoreUploads) Committed(ctx context.Context, urgent bool) {
	s.mu.Lock()
	up := s.running
	s.mu.Unlock()
	if up != nil {
		up.Committed(urgent)
		return
	}
	_ = s.pause.Committed(ctx)
}

// Uploader returns the active BackupUploader, or nil when paused.
func (s *StoreUploads) Uploader() *BackupUploader {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}

// Close flushes the active uploader once more and stops it.
func (s *StoreUploads) Close(ctx context.Context) error {
	s.mu.Lock()
	up := s.running
	s.running = nil
	s.target = ""
	s.mu.Unlock()
	if up != nil {
		return up.Close(ctx)
	}
	return nil
}
