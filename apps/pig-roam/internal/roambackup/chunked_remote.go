package roambackup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/Pi-in-Go/PiG/chord/next/data"
	chordsync "github.com/Pi-in-Go/PiG/chord/sync"
)

// BeginArgs are the slot arguments passed to SessionBackup.begin.
// Upstream: apps/p4/plugins/backup/chunked-remote.ts (`slot` / `{ ...slot, copy }`).
type BeginArgs struct {
	After   int64  `json:"after"`
	To      int64  `json:"to"`
	Archive bool   `json:"archive,omitempty"`
	Copy    CopyID `json:"copy,omitempty"`
}

// SessionBackupRemote is the subset of SessionBackup methods used by ChunkedRemote.
// Upstream: apps/p4/plugins/backup/chunked-remote.ts.
type SessionBackupRemote interface {
	Begin(ctx context.Context, args BeginArgs) (Begun, error)
	Append(ctx context.Context, upload UploadID, bytes []byte) error
	Finish(ctx context.Context, upload UploadID) (PutResult, error)
	Abort(ctx context.Context, upload UploadID) error
}

// WithRemote runs fn with the server's SessionBackup remote as the worker under ctx.
// Upstream: apps/p4/plugins/backup/chunked-remote.ts (`WithRemote`).
type WithRemote func(ctx context.Context, fn func(remote SessionBackupRemote, ctx context.Context) error) error

// ChunkedRemote uploads a session worker's own store (or its conflicted copy `<name>.<copy>`)
// through the server's SessionBackup in chunks of at most ChunkBytes.
// Upstream: apps/p4/plugins/backup/chunked-remote.ts (`ChunkedRemote`).
type ChunkedRemote struct {
	name       string
	withRemote WithRemote
}

var _ chordsync.SessionSyncStore = (*ChunkedRemote)(nil)

// NewChunkedRemote constructs a ChunkedRemote for session name using withRemote.
func NewChunkedRemote(name string, withRemote WithRemote) *ChunkedRemote {
	return &ChunkedRemote{name: name, withRemote: withRemote}
}

// PutBatch streams body in chunks of at most ChunkBytes through begin, append, and finish
// (calling abort if reading or appending fails). Refuses any sessionID that is neither this
// worker's own store nor one of its copies before touching the remote.
// Upstream: apps/p4/plugins/backup/chunked-remote.ts (`putBatch`).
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
	var out chordsync.PutBatchResult
	err = c.withRemote(ctx, func(remote SessionBackupRemote, callCtx context.Context) error {
		begun, err := remote.Begin(callCtx, BeginArgs{
			After:   after,
			To:      to,
			Archive: options.Archive,
			Copy:    copyID,
		})
		if err != nil {
			return err
		}
		if begun.Kind == "result" && begun.Result != nil {
			out = chordPutResultFromWire(*begun.Result)
			return nil
		}
		if err := sendChunks(callCtx, body, func(chunk []byte) error {
			return remote.Append(callCtx, begun.Upload, chunk)
		}); err != nil {
			// The body could not be read or sent: the server drops what it has; the upload is retried from the start.
			_ = remote.Abort(callCtx, begun.Upload)
			return err
		}
		res, err := remote.Finish(callCtx, begun.Upload)
		if err != nil {
			return err
		}
		out = chordPutResultFromWire(res)
		return nil
	})
	if err != nil {
		return chordsync.PutBatchResult{}, err
	}
	return out, nil
}

// copyOf returns the copy id named by sessionID (`<name>.<copy>`), empty for the store itself,
// or an invalid("args") ChordError for any other session's name.
// Upstream: apps/p4/plugins/backup/chunked-remote.ts (`#copyOf`).
func (c *ChunkedRemote) copyOf(sessionID string) (CopyID, error) {
	if sessionID == c.name {
		return "", nil
	}
	prefix := c.name + "."
	if strings.HasPrefix(sessionID, prefix) {
		return CopyID(sessionID[len(prefix):]), nil
	}
	return "", data.Invalid("args", fmt.Sprintf("backup: a worker uploads only its own store, not %s", sessionID))
}

// sendChunks reads body and yields chunks of at most ChunkBytes to send.
// Upstream: apps/p4/plugins/backup/chunked-remote.ts (`chunks`, `joined`).
func sendChunks(ctx context.Context, body chordsync.SyncBody, send func([]byte) error) error {
	if body == nil {
		return nil
	}
	var pending [][]byte
	size := 0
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
		at := 0
		for at < len(part) {
			take := min(len(part)-at, ChunkBytes-size)
			pending = append(pending, part[at:at+take])
			size += take
			at += take
			if size == ChunkBytes {
				if err := send(joinChunks(pending, size)); err != nil {
					return err
				}
				pending = nil
				size = 0
			}
		}
	}
	if size > 0 {
		return send(joinChunks(pending, size))
	}
	return nil
}

func joinChunks(parts [][]byte, size int) []byte {
	if len(parts) == 1 && len(parts[0]) == size {
		return parts[0]
	}
	out := make([]byte, size)
	at := 0
	for _, part := range parts {
		at += copy(out[at:], part)
	}
	return out
}

// Unused SessionSyncStore read methods: ChunkedRemote is upload-only.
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
