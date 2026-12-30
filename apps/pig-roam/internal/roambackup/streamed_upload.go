package roambackup

import (
	"context"
	"errors"
	"sync"
	"time"

	chordsync "github.com/Pi-in-Go/PiG/chord/sync"
)

// UploadIdleTimeout is how long an upload whose worker sends nothing is kept before being dropped (60s).
// Upstream: apps/p4/plugins/backup/streamed-upload.ts (`UPLOAD_IDLE_MS = 60_000`).
const UploadIdleTimeout = 60 * time.Second

type streamedChunk struct {
	bytes []byte
	done  bool
	err   error
}

// StreamedUpload hands one slot's body to a target's PutBatch as its chunks arrive from the worker:
// the target reads each chunk before the next Push resolves, so the server holds at most one chunk;
// an upload whose worker stops sending is dropped by its idle watchdog, failing the target's read.
// Upstream: apps/p4/plugins/backup/streamed-upload.ts (`StreamedUpload`).
type StreamedUpload struct {
	// Session is the session whose store the slot belongs to.
	Session string

	mu          sync.Mutex
	asked       chan struct{}
	askedClosed bool
	waiting     chan streamedChunk
	answered    bool
	aborted     error
	res         chordsync.PutBatchResult
	resErr      error
	doneCh      chan struct{}

	idleTimer *time.Timer
	idleDur   time.Duration
	onIdle    func()
}

type streamedUploadBody struct {
	u *StreamedUpload
}

func (b *streamedUploadBody) Next(ctx context.Context) ([]byte, bool, error) {
	u := b.u
	u.mu.Lock()
	if u.aborted != nil {
		err := u.aborted
		u.mu.Unlock()
		return nil, false, err
	}
	w := make(chan streamedChunk, 1)
	u.waiting = w
	u.closeAskedLocked()
	u.mu.Unlock()

	select {
	case <-ctx.Done():
		u.mu.Lock()
		if u.waiting == w {
			u.waiting = nil
		}
		u.mu.Unlock()
		return nil, false, ctx.Err()
	case item := <-w:
		if item.err != nil {
			return nil, false, item.err
		}
		if item.done {
			return nil, false, nil
		}
		return item.bytes, true, nil
	}
}

func (b *streamedUploadBody) Close() error {
	return nil
}

// NewStreamedUpload starts put(body) in a goroutine and streams chunks into it.
func NewStreamedUpload(
	session string,
	put func(body chordsync.SyncBody) (chordsync.PutBatchResult, error),
) *StreamedUpload {
	u := &StreamedUpload{
		Session: session,
		asked:   make(chan struct{}),
		doneCh:  make(chan struct{}),
		idleDur: UploadIdleTimeout,
	}
	body := &streamedUploadBody{u: u}
	go func() {
		res, err := put(body)
		u.mu.Lock()
		u.res = res
		u.resErr = err
		u.answered = true
		u.stopIdleLocked()
		u.closeAskedLocked()
		u.mu.Unlock()
		close(u.doneCh)
	}()
	return u
}

func (u *StreamedUpload) closeAskedLocked() {
	if !u.askedClosed {
		u.askedClosed = true
		close(u.asked)
	}
}

// Ready blocks until the remote asks for the body's first chunk or answers without needing it.
// Upstream: apps/p4/plugins/backup/streamed-upload.ts (`ready`).
func (u *StreamedUpload) Ready(ctx context.Context) error {
	u.mu.Lock()
	asked := u.asked
	u.mu.Unlock()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-asked:
		return nil
	}
}

// Answered reports whether the remote settled (before or while reading the body).
// Upstream: apps/p4/plugins/backup/streamed-upload.ts (`answered`).
func (u *StreamedUpload) Answered() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.answered
}

// Result blocks until put settles and returns its outcome.
// Upstream: apps/p4/plugins/backup/streamed-upload.ts (`result`).
func (u *StreamedUpload) Result() (chordsync.PutBatchResult, error) {
	<-u.doneCh
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.res, u.resErr
}

// Watch runs onIdle if no chunk arrives for idle (defaults to UploadIdleTimeout); each Push restarts the wait.
// Upstream: apps/p4/plugins/backup/streamed-upload.ts (`watch`).
func (u *StreamedUpload) Watch(onIdle func(), idle time.Duration) {
	if idle <= 0 {
		idle = UploadIdleTimeout
	}
	u.mu.Lock()
	u.idleDur = idle
	u.onIdle = onIdle
	u.restartIdleLocked()
	u.mu.Unlock()
}

// Push hands one chunk to the remote and waits until the remote asks for the next chunk or settles.
// Upstream: apps/p4/plugins/backup/streamed-upload.ts (`push`).
func (u *StreamedUpload) Push(ctx context.Context, bytes []byte) error {
	u.mu.Lock()
	u.restartIdleLocked()
	asked := u.asked
	u.mu.Unlock()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-asked:
	}

	u.mu.Lock()
	w := u.waiting
	if u.answered || w == nil {
		u.mu.Unlock()
		return nil
	}
	u.waiting = nil
	nextAsked := make(chan struct{})
	u.asked = nextAsked
	u.askedClosed = false
	u.mu.Unlock()

	cp := make([]byte, len(bytes))
	copy(cp, bytes)
	w <- streamedChunk{bytes: cp}

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-nextAsked:
		return nil
	}
}

// End closes the body stream and returns the remote's PutBatchResult.
// Upstream: apps/p4/plugins/backup/streamed-upload.ts (`end`).
func (u *StreamedUpload) End(ctx context.Context) (chordsync.PutBatchResult, error) {
	u.mu.Lock()
	u.stopIdleLocked()
	asked := u.asked
	u.mu.Unlock()

	select {
	case <-ctx.Done():
		return chordsync.PutBatchResult{}, ctx.Err()
	case <-asked:
	}

	u.mu.Lock()
	w := u.waiting
	u.waiting = nil
	u.mu.Unlock()

	if w != nil {
		w <- streamedChunk{done: true}
	}
	return u.Result()
}

// Abort fails the body stream so the remote drops what it read.
// Upstream: apps/p4/plugins/backup/streamed-upload.ts (`abort`).
func (u *StreamedUpload) Abort() {
	u.mu.Lock()
	u.stopIdleLocked()
	if u.aborted == nil {
		u.aborted = errors.New("The upload was aborted")
	}
	w := u.waiting
	u.waiting = nil
	abortErr := u.aborted
	u.mu.Unlock()

	if w != nil {
		w <- streamedChunk{err: abortErr}
	}
}

func (u *StreamedUpload) restartIdleLocked() {
	if u.onIdle == nil || u.answered {
		return
	}
	if u.idleTimer != nil {
		u.idleTimer.Stop()
	}
	cb := u.onIdle
	u.idleTimer = time.AfterFunc(u.idleDur, cb)
}

func (u *StreamedUpload) stopIdleLocked() {
	if u.idleTimer != nil {
		u.idleTimer.Stop()
		u.idleTimer = nil
	}
}
