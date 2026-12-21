package backup

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	chordsync "github.com/Pi-in-Go/PiG/chord/sync"
	"github.com/google/uuid"
)

// DefaultUploadIdleTimeout is how long a StreamedUpload waits without a chunk
// before dropping the upload (60 seconds).
// Upstream: apps/p4/plugins/backup/streamed-upload.ts:10.
const DefaultUploadIdleTimeout = 60 * time.Second

// StreamedUpload relays a slot body chunk-by-chunk from a worker's append calls
// to the target's PutBatch call, holding at most one chunk in flight.
// Upstream: apps/p4/plugins/backup/streamed-upload.ts.
type StreamedUpload struct {
	Session string

	mu       sync.Mutex
	chunkCh  chan []byte
	askedCh  chan struct{}
	doneCh   chan struct{}
	res      chordsync.PutBatchResult
	err      error
	answered bool
	aborted  error
	closed   bool

	idleTimer *time.Timer
	idleDur   time.Duration
	onIdle    func()
}

type streamedBody struct {
	u *StreamedUpload
}

func (b *streamedBody) Next(ctx context.Context) ([]byte, bool, error) {
	b.u.signalAsked()
	select {
	case <-ctx.Done():
		return nil, false, ctx.Err()
	case chunk, ok := <-b.u.chunkCh:
		if !ok {
			b.u.mu.Lock()
			abortErr := b.u.aborted
			b.u.mu.Unlock()
			if abortErr != nil {
				return nil, false, abortErr
			}
			return nil, false, nil
		}
		return chunk, true, nil
	}
}

func (b *streamedBody) Close() error {
	b.u.signalAsked()
	return nil
}

// NewStreamedUpload starts put(body) in a goroutine and streams chunks into it.
func NewStreamedUpload(
	session string,
	put func(body chordsync.SyncBody) (chordsync.PutBatchResult, error),
) *StreamedUpload {
	u := &StreamedUpload{
		Session: session,
		chunkCh: make(chan []byte),
		askedCh: make(chan struct{}, 1),
		doneCh:  make(chan struct{}),
		idleDur: DefaultUploadIdleTimeout,
	}
	body := &streamedBody{u: u}
	go func() {
		res, err := put(body)
		u.mu.Lock()
		u.res = res
		u.err = err
		u.answered = true
		u.stopIdleLocked()
		u.mu.Unlock()
		u.signalAsked()
		close(u.doneCh)
	}()
	return u
}

func (u *StreamedUpload) signalAsked() {
	select {
	case u.askedCh <- struct{}{}:
	default:
	}
}

// WaitReady blocks until the remote either requests the first chunk or answers
// without needing a body (exists / not_head / error).
func (u *StreamedUpload) WaitReady(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-u.doneCh:
		return nil
	case <-u.askedCh:
		return nil
	}
}

// Answered reports whether the remote has already produced a result.
func (u *StreamedUpload) Answered() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.answered
}

// Result blocks until the remote's PutBatch call settles and returns its outcome.
func (u *StreamedUpload) Result() (chordsync.PutBatchResult, error) {
	<-u.doneCh
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.res, u.err
}

// Watch arms the idle timeout; if no Push arrives within idleDur, onIdle is called.
func (u *StreamedUpload) Watch(onIdle func(), idleDur time.Duration) {
	if idleDur <= 0 {
		idleDur = DefaultUploadIdleTimeout
	}
	u.mu.Lock()
	u.onIdle = onIdle
	u.idleDur = idleDur
	u.restartIdleLocked()
	u.mu.Unlock()
}

func (u *StreamedUpload) restartIdleLocked() {
	if u.answered || u.onIdle == nil {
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

// Push hands one chunk to the remote and waits until the remote takes it or answers.
func (u *StreamedUpload) Push(ctx context.Context, chunk []byte) error {
	u.mu.Lock()
	if u.answered {
		u.mu.Unlock()
		return nil
	}
	if u.aborted != nil {
		err := u.aborted
		u.mu.Unlock()
		return err
	}
	u.restartIdleLocked()
	u.mu.Unlock()

	cp := make([]byte, len(chunk))
	copy(cp, chunk)

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-u.doneCh:
		return nil
	case u.chunkCh <- cp:
	}

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-u.doneCh:
		return nil
	case <-u.askedCh:
		return nil
	}
}

// End closes the body stream and returns the remote's PutBatchResult.
func (u *StreamedUpload) End() (chordsync.PutBatchResult, error) {
	u.mu.Lock()
	u.stopIdleLocked()
	if !u.closed {
		u.closed = true
		close(u.chunkCh)
	}
	u.mu.Unlock()
	return u.Result()
}

// Abort fails the body stream so the remote discards partial writes.
func (u *StreamedUpload) Abort() {
	u.mu.Lock()
	u.stopIdleLocked()
	if u.aborted == nil {
		u.aborted = errors.New("backup: upload aborted")
	}
	if !u.closed {
		u.closed = true
		close(u.chunkCh)
	}
	u.mu.Unlock()
}

// UploadsRelay implements the `p4.backup.uploads` per-session serialized lane
// queue and streamed upload relay (begin, describe, append, finish, abort, drain).
// Upstream: apps/p4/plugins/backup/uploads.ts.
type UploadsRelay struct {
	store         *StoreClient
	targets       *TargetRegistry
	sessionExists func(ctx context.Context, session string) (bool, error)
	beforeBegin   func(ctx context.Context) error
	idleTimeout   time.Duration

	mu    sync.Mutex
	lanes map[string]*uploadLane
}

type currentUpload struct {
	id        UploadID
	streamed  *StreamedUpload
	finishing bool
}

type uploadLane struct {
	mu      sync.Mutex
	curMu   sync.Mutex
	current *currentUpload
}

// UploadsRelayOptions configures NewUploadsRelay.
type UploadsRelayOptions struct {
	Store         *StoreClient
	Targets       *TargetRegistry
	SessionExists func(ctx context.Context, session string) (bool, error)
	BeforeBegin   func(ctx context.Context) error
	IdleTimeout   time.Duration
}

// NewUploadsRelay constructs an UploadsRelay.
func NewUploadsRelay(opts UploadsRelayOptions) *UploadsRelay {
	idle := opts.IdleTimeout
	if idle <= 0 {
		idle = DefaultUploadIdleTimeout
	}
	return &UploadsRelay{
		store:         opts.Store,
		targets:       opts.Targets,
		sessionExists: opts.SessionExists,
		beforeBegin:   opts.BeforeBegin,
		idleTimeout:   idle,
		lanes:         make(map[string]*uploadLane),
	}
}

func (r *UploadsRelay) laneFor(session string) *uploadLane {
	r.mu.Lock()
	defer r.mu.Unlock()
	l := r.lanes[session]
	if l == nil {
		l = &uploadLane{}
		r.lanes[session] = l
	}
	return l
}

// Begin starts a slot upload for session in its serialized lane.
// Upstream: apps/p4/plugins/backup/uploads.ts:105-155.
func (r *UploadsRelay) Begin(ctx context.Context, session string, after, to int64, archive bool, copyID CopyID) (Begun, error) {
	if copyID != "" && !copyID.Valid() {
		return Begun{}, data.Invalid("args", fmt.Sprintf("backup: invalid copy id %q", copyID))
	}
	if r.beforeBegin != nil {
		_ = r.beforeBegin(ctx)
	}

	lane := r.laneFor(session)
	lane.mu.Lock()
	defer lane.mu.Unlock()

	if r.sessionExists != nil {
		exists, err := r.sessionExists(ctx, session)
		if err != nil {
			return Begun{}, err
		}
		if !exists {
			return Begun{}, data.NewPluginError(ErrSessionGone, "backup: session gone", messageToJSON(Message(MsgNoSession)))
		}
	}

	if r.store != nil {
		if err := r.store.Track(ctx, session); err != nil {
			return Begun{}, err
		}
	}

	lane.curMu.Lock()
	prev := lane.current
	lane.curMu.Unlock()
	if prev != nil {
		if !prev.finishing {
			prev.streamed.Abort()
		}
		_, _ = prev.streamed.Result()
		lane.curMu.Lock()
		if lane.current == prev {
			lane.current = nil
		}
		lane.curMu.Unlock()
	}

	var choice *ChosenTarget
	if r.store != nil {
		choice = r.store.Target()
	}
	target, err := OpenOwnersTarget(ctx, choice, r.targets)
	if err != nil {
		return Begun{}, err
	}

	remoteName := CopyName(session, copyID)
	streamed := NewStreamedUpload(session, func(body chordsync.SyncBody) (chordsync.PutBatchResult, error) {
		defer func() { _ = target.Close(context.Background()) }()
		return target.Remote.PutBatch(
			context.Background(),
			remoteName,
			after,
			to,
			string(target.Device),
			body,
			chordsync.PutBatchOptions{Archive: archive},
		)
	})

	if err := streamed.WaitReady(ctx); err != nil {
		streamed.Abort()
		_, _ = streamed.Result()
		return Begun{}, err
	}

	if streamed.Answered() {
		res, err := streamed.Result()
		if err != nil {
			return Begun{}, err
		}
		pr := putResultFromChord(res)
		return Begun{Kind: "result", Result: &pr}, nil
	}

	uploadID := UploadID(uuid.NewString())
	cur := &currentUpload{id: uploadID, streamed: streamed}
	lane.curMu.Lock()
	lane.current = cur
	lane.curMu.Unlock()

	streamed.Watch(func() {
		lane.curMu.Lock()
		if lane.current == cur && !cur.finishing {
			cur.streamed.Abort()
		}
		lane.curMu.Unlock()
	}, r.idleTimeout)

	return Begun{Kind: "upload", Upload: uploadID}, nil
}

// Append sends one chunk (<= ChunkBytes) to an active upload.
func (r *UploadsRelay) Append(ctx context.Context, session string, uploadID UploadID, chunk []byte) error {
	if len(chunk) > ChunkBytes {
		return data.Invalid("args", fmt.Sprintf("backup: chunk size %d exceeds %d", len(chunk), ChunkBytes))
	}
	lane := r.laneFor(session)
	lane.curMu.Lock()
	cur := lane.current
	lane.curMu.Unlock()
	if cur == nil || cur.id != uploadID {
		return data.Invalid("args", fmt.Sprintf("backup: unknown upload %s", uploadID))
	}
	return cur.streamed.Push(ctx, chunk)
}

// Finish closes the upload stream and returns the target's PutResult.
func (r *UploadsRelay) Finish(_ context.Context, session string, uploadID UploadID) (PutResult, error) {
	lane := r.laneFor(session)
	lane.curMu.Lock()
	cur := lane.current
	if cur == nil || cur.id != uploadID {
		lane.curMu.Unlock()
		return PutResult{}, data.Invalid("args", fmt.Sprintf("backup: unknown upload %s", uploadID))
	}
	cur.finishing = true
	lane.curMu.Unlock()

	res, err := cur.streamed.End()
	lane.curMu.Lock()
	if lane.current == cur {
		lane.current = nil
	}
	lane.curMu.Unlock()
	if err != nil {
		return PutResult{}, err
	}
	return putResultFromChord(res), nil
}

// Abort aborts an active upload and waits for the target write to settle.
func (r *UploadsRelay) Abort(_ context.Context, session string, uploadID UploadID) error {
	lane := r.laneFor(session)
	lane.curMu.Lock()
	cur := lane.current
	if cur == nil || cur.id != uploadID || cur.finishing {
		lane.curMu.Unlock()
		return nil
	}
	lane.curMu.Unlock()

	cur.streamed.Abort()
	_, _ = cur.streamed.Result()
	lane.curMu.Lock()
	if lane.current == cur {
		lane.current = nil
	}
	lane.curMu.Unlock()
	return nil
}

// Describe writes CopyMeta for a conflicted copy `<session>.<copy>` at the target.
func (r *UploadsRelay) Describe(ctx context.Context, session string, copyID CopyID, at string) error {
	if !copyID.Valid() {
		return data.Invalid("args", fmt.Sprintf("backup: invalid copy id %q", copyID))
	}
	var choice *ChosenTarget
	if r.store != nil {
		choice = r.store.Target()
	}
	target, err := OpenOwnersTarget(ctx, choice, r.targets)
	if err != nil {
		return err
	}
	defer func() { _ = target.Close(ctx) }()

	meta := delta.JsonObjectOf(
		"copyOf", session,
		"reason", "diverged",
		"from", string(target.Device),
		"at", at,
	)
	return target.Remote.PutMeta(ctx, CopyName(session, copyID), meta)
}

// Drain waits for all in-flight uploads on session's lane to settle, aborting
// any non-finishing upload so deletion never races a concurrent write.
// Upstream: apps/p4/plugins/backup/uploads.ts:207-220.
func (r *UploadsRelay) Drain(_ context.Context, session string) error {
	lane := r.laneFor(session)
	lane.mu.Lock()
	defer lane.mu.Unlock()

	lane.curMu.Lock()
	cur := lane.current
	lane.curMu.Unlock()
	if cur != nil {
		if !cur.finishing {
			cur.streamed.Abort()
		}
		_, _ = cur.streamed.Result()
		lane.curMu.Lock()
		if lane.current == cur {
			lane.current = nil
		}
		lane.curMu.Unlock()
	}
	return nil
}

func putResultFromChord(r chordsync.PutBatchResult) PutResult {
	return PutResult{
		Type:   string(r.Type),
		To:     r.To,
		Device: DeviceID(r.Device),
		Head:   r.Head,
		Reason: string(r.Reason),
	}
}

func chordPutResultFromWire(r PutResult) chordsync.PutBatchResult {
	return chordsync.PutBatchResult{
		Type:   chordsync.PutBatchType(r.Type),
		To:     r.To,
		Device: string(r.Device),
		Head:   r.Head,
		Reason: chordsync.RefusalReason(r.Reason),
	}
}
