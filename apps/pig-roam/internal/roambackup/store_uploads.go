package roambackup

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"path/filepath"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/backup"
	"github.com/Pi-in-Go/PiG/chord/next/store"
	chordsync "github.com/Pi-in-Go/PiG/chord/sync"
)

// MaxPauseMS is how long uploads may stay stopped/paused before pending outbox commits are dropped (30 days).
// Upstream: apps/p4/plugins/backup/pause.ts (`MAX_PAUSE_MS`).
const MaxPauseMS int64 = 30 * 24 * 60 * 60 * 1000

// serialQueue runs closures strictly one at a time in FIFO call order,
// matching JS promise-chain serialization (`#queue = #queue.then(...)`).
type serialQueue struct {
	mu   sync.Mutex
	tail chan struct{}
}

func newSerialQueue() *serialQueue {
	done := make(chan struct{})
	close(done)
	return &serialQueue{tail: done}
}

func (q *serialQueue) enqueue(fn func() error) <-chan error {
	res := make(chan error, 1)
	next := make(chan struct{})
	q.mu.Lock()
	prev := q.tail
	q.tail = next
	q.mu.Unlock()
	go func() {
		<-prev
		err := fn()
		close(next)
		res <- err
	}()
	return res
}

func (q *serialQueue) do(fn func() error) error {
	return <-q.enqueue(fn)
}

func (q *serialQueue) settled() {
	q.mu.Lock()
	tail := q.tail
	q.mu.Unlock()
	<-tail
}

// PausedOutbox tracks `<dir>/backup/paused.json` ({since}) and drops pending outbox commits once MaxPauseMS
// has elapsed while uploads are stopped, resetting the 30-day clock. All state mutations run serially in call order.
// Upstream: apps/p4/plugins/backup/pause.ts (`PausedOutbox`).
type PausedOutbox struct {
	store store.Store
	files chordsync.SyncFileSystem
	file  string
	now   func() int64
	queue *serialQueue

	mu          sync.Mutex
	pausedAt    *int64
	checkQueued bool
}

// NewPausedOutbox constructs a PausedOutbox for s with metadata under dir.
func NewPausedOutbox(s store.Store, files chordsync.SyncFileSystem, dir string, now func() int64) *PausedOutbox {
	if files == nil {
		files = backup.LocalSyncFS{}
	}
	if now == nil {
		now = func() int64 { return time.Now().UnixMilli() }
	}
	return &PausedOutbox{
		store: s,
		files: files,
		file:  filepath.Join(dir, "backup", "paused.json"),
		now:   now,
		queue: newSerialQueue(),
	}
}

// Paused records when uploads stopped (preserving any existing stored timestamp across restarts) and checks the cap.
func (p *PausedOutbox) Paused(ctx context.Context) error {
	return <-p.enqueuePaused(ctx)
}

// enqueuePaused queues a Paused transition synchronously into the serial queue and returns its result channel.
func (p *PausedOutbox) enqueuePaused(ctx context.Context) <-chan error {
	return p.queue.enqueue(func() error {
		since, ok := p.stored(ctx)
		if !ok {
			var err error
			since, err = p.write(ctx, p.now())
			if err != nil {
				return err
			}
		}
		p.mu.Lock()
		p.pausedAt = &since
		p.mu.Unlock()
		return p.checkAtTurn(ctx)
	})
}

// Resumed clears paused.json so pending outbox commits are no longer dropped.
func (p *PausedOutbox) Resumed(ctx context.Context) error {
	return p.queue.do(func() error {
		p.mu.Lock()
		p.pausedAt = nil
		p.mu.Unlock()
		return p.files.Remove(ctx, p.file, false, true)
	})
}

// Committed schedules at most one cap check when the store commits after MaxPauseMS while paused.
func (p *PausedOutbox) Committed(ctx context.Context) {
	p.mu.Lock()
	if p.pausedAt == nil || p.checkQueued || p.now()-*p.pausedAt < MaxPauseMS {
		p.mu.Unlock()
		return
	}
	p.checkQueued = true
	p.mu.Unlock()
	p.queue.enqueue(func() error {
		p.mu.Lock()
		p.checkQueued = false
		p.mu.Unlock()
		return p.checkAtTurn(ctx)
	})
}

// Check runs the 30-day cap check in the serial queue.
func (p *PausedOutbox) Check(ctx context.Context) error {
	return p.queue.do(func() error {
		return p.checkAtTurn(ctx)
	})
}

// Settled blocks until every change queued before it has completed.
func (p *PausedOutbox) Settled() {
	p.queue.settled()
}

func (p *PausedOutbox) checkAtTurn(ctx context.Context) error {
	if p.store == nil {
		return nil
	}
	outbox := p.store.Outbox()
	p.mu.Lock()
	pausedAt := p.pausedAt
	p.mu.Unlock()
	if pausedAt == nil || outbox == nil {
		return nil
	}
	if p.now()-*pausedAt < MaxPauseMS {
		return nil
	}
	if p.store.LastSeq() > outbox.Floor() {
		if err := outbox.Trim(p.store.LastSeq(), ctx); err != nil {
			return err
		}
	}
	next, err := p.write(ctx, p.now())
	if err != nil {
		return err
	}
	p.mu.Lock()
	p.pausedAt = &next
	p.mu.Unlock()
	return nil
}

func (p *PausedOutbox) write(ctx context.Context, pausedAt int64) (int64, error) {
	if err := p.files.CreateDir(ctx, filepath.Dir(p.file), true); err != nil {
		return 0, err
	}
	raw, err := json.Marshal(struct {
		Since int64 `json:"since"`
	}{Since: pausedAt})
	if err != nil {
		return 0, err
	}
	if err := p.files.WriteFile(ctx, p.file, raw); err != nil {
		return 0, err
	}
	return pausedAt, nil
}

func (p *PausedOutbox) stored(ctx context.Context) (int64, bool) {
	text, err := p.files.ReadTextFile(ctx, p.file)
	if err != nil {
		if chordsync.IsNotFound(err) || errors.Is(err, fs.ErrNotExist) {
			return 0, false
		}
		return 0, false
	}
	var payload struct {
		Since float64 `json:"since"`
	}
	if err := json.Unmarshal([]byte(text), &payload); err != nil {
		return 0, false
	}
	if payload.Since <= 0 || float64(int64(payload.Since)) != payload.Since {
		return 0, false
	}
	return int64(payload.Since), true
}

// StoreUploader is the subset of BackupUploader controlled by StoreUploads.
// Implemented by *BackupUploader and replaceable by fakes in unit tests.
type StoreUploader interface {
	Committed(urgent bool)
	Stop(ctx context.Context) error
	Close(ctx context.Context) error
}

var _ StoreUploader = (*BackupUploader)(nil)

// WatchSource is a reactive source followed by StoreUploads.Run; when it changes, onChange is invoked.
type WatchSource interface {
	Watch(ctx context.Context, onChange func()) (stop func() error, err error)
}

// StoreUploadsOptions configures NewStoreUploads.
// Upstream: apps/p4/plugins/backup/store-uploads.ts (`StoreUploadsOptions`).
type StoreUploadsOptions struct {
	Store    store.Store
	Dir      string
	Files    chordsync.SyncFileSystem
	On       func() bool
	Target   func() BackupTargetID
	Uploader func(bookmarks string, report func(status BackupStatus)) StoreUploader
	Report   func(status BackupStatus, target BackupTargetID)
	Now      func() int64
}

type runningUploader struct {
	target   BackupTargetID
	uploader StoreUploader
}

// StoreUploads follows whether a store is backed up and where backups go: keeping one uploader for the
// chosen target, stopping it when backup turns off or target clears, replacing it for another target,
// pausing the outbox cap while nothing uploads, and joining all queued writes cleanly on exit.
// Upstream: apps/p4/plugins/backup/store-uploads.ts (`StoreUploads`).
type StoreUploads struct {
	opts  StoreUploadsOptions
	pause *PausedOutbox
	now   func() int64
	queue *serialQueue

	mu      sync.Mutex
	running *runningUploader
}

// NewStoreUploads constructs a StoreUploads coordinator.
func NewStoreUploads(opts StoreUploadsOptions) *StoreUploads {
	files := opts.Files
	if files == nil {
		files = backup.LocalSyncFS{}
	}
	opts.Files = files
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = func() int64 { return time.Now().UnixMilli() }
	}
	return &StoreUploads{
		opts:  opts,
		pause: NewPausedOutbox(opts.Store, files, opts.Dir, nowFn),
		now:   nowFn,
		queue: newSerialQueue(),
	}
}

// Uploader returns the active uploader, or nil while nothing uploads.
// Upstream: apps/p4/plugins/backup/store-uploads.ts (`uploader`).
func (s *StoreUploads) Uploader() StoreUploader {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running == nil {
		return nil
	}
	return s.running.uploader
}

// Follow reconciles the uploader and PausedOutbox once in the serial queue.
func (s *StoreUploads) Follow() error {
	return s.queue.do(s.follow)
}

// Run follows watchables and the store's commits until ctx is canceled; on exit it stops watchers,
// waits for any in-flight follow, closes the active uploader (flushing what is left once more),
// and waits for all queued pause-file writes to settle before returning.
// Upstream: apps/p4/plugins/backup/store-uploads.ts (`run`).
func (s *StoreUploads) Run(ctx context.Context, watchables ...WatchSource) error {
	var stops []func() error
	defer func() {
		for _, stop := range stops {
			_ = stop()
		}
		// A follow still under way (a pause being written) ends before the store's owner goes.
		s.queue.settled()
		s.mu.Lock()
		last := s.running
		s.running = nil
		s.mu.Unlock()
		if last != nil {
			_ = last.uploader.Close(context.Background())
		}
		// Join pause changes after the last step that can queue one (commit check or final flush stop).
		s.pause.Settled()
	}()

	if s.opts.Store != nil {
		remove := s.opts.Store.OnCommitted(
			func(_ int64) {
				if up := s.Uploader(); up != nil {
					up.Committed(false)
				}
				s.pause.Committed(context.Background())
			},
			func(error) {},
		)
		stops = append(stops, func() error { remove(); return nil })
	}

	for _, w := range watchables {
		stop, err := w.Watch(ctx, func() {
			s.queue.enqueue(s.follow)
		})
		if err != nil {
			return err
		}
		stops = append(stops, stop)
	}

	if err := s.Follow(); err != nil {
		return err
	}

	<-ctx.Done()
	return nil
}

func (s *StoreUploads) follow() error {
	enabled := s.opts.On != nil && s.opts.On()
	var target BackupTargetID
	if s.opts.Target != nil {
		target = s.opts.Target()
	}
	if !enabled || target == "" {
		was := s.stopRunning()
		if !enabled && was != nil {
			s.reportPaused(BackupStatus{
				State:      BackupStatusState{Kind: string(StatePaused), Reason: "off"},
				ReportedAt: s.now(),
			})
		}
		if enabled {
			s.reportPaused(BackupStatus{
				State:      BackupStatusState{Kind: string(StatePaused), Reason: "no_target"},
				ReportedAt: s.now(),
			})
		}
		// Backed up, or was (its outbox is on): paused. A store never backed up has nothing to drop.
		if enabled || (s.opts.Store != nil && s.opts.Store.Outbox() != nil) {
			if err := s.pause.Paused(context.Background()); err != nil {
				return err
			}
		}
		return nil
	}

	s.mu.Lock()
	same := s.running != nil && s.running.target == target
	s.mu.Unlock()
	if same {
		return nil
	}

	s.stopRunning()
	// Uploads run (or retry, offline): nothing pending is dropped.
	if err := s.pause.Resumed(context.Background()); err != nil {
		return err
	}
	made := s.opts.Uploader(BookmarksOf(s.opts.Dir, target), func(status BackupStatus) {
		if status.State.Kind == string(StateStopped) {
			s.pause.enqueuePaused(context.Background())
		}
		if s.opts.Report != nil {
			s.opts.Report(status, target)
		}
	})
	s.mu.Lock()
	s.running = &runningUploader{target: target, uploader: made}
	s.mu.Unlock()
	return nil
}

func (s *StoreUploads) reportPaused(status BackupStatus) {
	if s.opts.Report != nil {
		s.opts.Report(status, "")
	}
}

func (s *StoreUploads) stopRunning() *runningUploader {
	s.mu.Lock()
	stopped := s.running
	s.running = nil
	s.mu.Unlock()
	if stopped != nil {
		_ = stopped.uploader.Stop(context.Background())
	}
	return stopped
}
