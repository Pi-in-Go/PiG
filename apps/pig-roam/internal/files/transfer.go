package files

import (
	"context"
	"errors"
	"io"
	"net/http"
	"sync"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/durable/env"
	"github.com/google/uuid"
)

// Transfer lifecycle and atomic upload landing ported from:
// - apps/p4/plugins/files/transfer.ts
// - apps/p4/plugins/files/upload.ts

var (
	// ErrUploadTooLarge indicates an upload exceeded FilesUploadMax.
	ErrUploadTooLarge = errors.New("files: upload exceeds maximum allowed size")
	// ErrTempCleanupFailed indicates a staged temp file could not be removed on failure.
	ErrTempCleanupFailed = errors.New("files: staged upload temp file removal failed")
)

// Transfer holds an active, hold-watched file transfer session (transfer.ts:23).
type Transfer struct {
	At      MachineHost
	Path    string
	Lost    context.Context
	Working context.Context
	release func()
	once    sync.Once
}

// Release ends the transfer and releases the underlying hold (idempotent) (transfer.ts:32).
func (t *Transfer) Release() {
	if t == nil {
		return
	}
	t.once.Do(func() {
		if t.release != nil {
			t.release()
		}
	})
}

// StartedTransfer is the result of StartTransfer: either Transfer or an HTTP refusal status (transfer.ts:36).
type StartedTransfer struct {
	Started  bool
	Status   int // 400, 403, 404 when Started == false
	Transfer *Transfer
}

// TransferHold represents a live Files hold watched for Use withdrawal.
type TransferHold interface {
	WatchLoss(cancelLost context.CancelFunc) (stopWatch func())
	Release()
}

// StartTransfer validates transfer route params, acquires the Files hold (403 if forbidden),
// watches hold loss, and reaches the machine (403 if hold lost while connecting, 404 if unreachable)
// (transfer.ts:45).
func StartTransfer(
	ctx context.Context,
	workspace base.WorkspaceId,
	machine base.ThingId,
	rawRelPath string,
	acquireHold func(ctx context.Context, ws base.WorkspaceId, m base.ThingId) (TransferHold, error),
	reach func(ctx context.Context, ws base.WorkspaceId, m base.ThingId) (MachineHost, error),
) (StartedTransfer, error) {
	targetPath := "/" + rawRelPath
	if workspace == "" || !isValidMachineSegment(string(machine)) || !IsValidFilePath(targetPath) {
		return StartedTransfer{Status: http.StatusBadRequest}, nil
	}
	hold, err := acquireHold(ctx, workspace, machine)
	if err != nil {
		var ce *data.ChordError
		if errors.As(err, &ce) && ce.Code == data.CodeForbidden {
			return StartedTransfer{Status: http.StatusForbidden}, nil
		}
		return StartedTransfer{}, err
	}

	lostCtx, cancelLost := context.WithCancel(context.Background())
	stopWatch := hold.WatchLoss(cancelLost)

	workingCtx, cancelWorking := context.WithCancel(ctx)
	stopParentWatch := context.AfterFunc(lostCtx, cancelWorking)

	releaseFn := func() {
		stopParentWatch()
		if stopWatch != nil {
			stopWatch()
		}
		cancelLost()
		cancelWorking()
		hold.Release()
	}

	at, err := reach(workingCtx, workspace, machine)
	if err != nil {
		lostUse := lostCtx.Err() != nil && ctx.Err() == nil
		releaseFn()
		if lostUse {
			return StartedTransfer{Status: http.StatusForbidden}, nil
		}
		var ce *data.ChordError
		if errors.As(err, &ce) && ce.Code == data.CodeInvalid {
			return StartedTransfer{Status: http.StatusNotFound}, nil
		}
		return StartedTransfer{}, err
	}

	return StartedTransfer{
		Started: true,
		Transfer: &Transfer{
			At:      at,
			Path:    targetPath,
			Lost:    lostCtx,
			Working: workingCtx,
			release: releaseFn,
		},
	}, nil
}

const uploadChunkSize = 64 * 1024

// LandUpload streams body into a fixed-length unique temp file beside targetPath,
// enforces maxBytes (defaulting to FilesUploadMax when <= 0), checks lostCtx between chunks,
// atomically renames onto targetPath, and strictly removes the temp file on any error/abort
// before rename. After rename succeeds, it flushes the target directory (upload.ts:84).
func LandUpload(
	ctx context.Context,
	at MachineHost,
	targetFolder string,
	targetPath string,
	body io.Reader,
	maxBytes int64,
	lostCtx context.Context,
) error {
	if maxBytes <= 0 {
		maxBytes = FilesUploadMax
	}
	if lostCtx == nil {
		lostCtx = context.Background()
	}
	temp := Joined(targetFolder, ".p4-upload-"+uuid.NewString())

	cleanupTemp := func(cause error) error {
		rerr := at.Env.Remove(context.Background(), temp, &env.RemoveOptions{Force: true})
		if rerr != nil {
			return errors.Join(cause, ErrTempCleanupFailed, rerr)
		}
		return cause
	}

	if err := at.Env.WriteFile(ctx, temp, []byte{}); err != nil {
		return cleanupTemp(RefusalOf(err))
	}

	buf := make([]byte, uploadChunkSize)
	var total int64
	for {
		if lostCtx.Err() != nil {
			return cleanupTemp(lostCtx.Err())
		}
		if ctx.Err() != nil {
			return cleanupTemp(ctx.Err())
		}
		n, rerr := body.Read(buf)
		if n > 0 {
			total += int64(n)
			if total > maxBytes {
				return cleanupTemp(ErrUploadTooLarge)
			}
			if lostCtx.Err() != nil {
				return cleanupTemp(lostCtx.Err())
			}
			if err := at.Env.AppendFile(ctx, temp, buf[:n]); err != nil {
				return cleanupTemp(RefusalOf(err))
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return cleanupTemp(rerr)
		}
	}

	if err := at.Env.FlushFile(ctx, temp); err != nil {
		return cleanupTemp(RefusalOf(err))
	}
	if lostCtx.Err() != nil {
		return cleanupTemp(lostCtx.Err())
	}
	if err := at.Env.RenameFile(ctx, temp, targetPath); err != nil {
		return cleanupTemp(RefusalOf(err))
	}
	// Landed: flush dir past request cancellation; failure does not fail the landed upload.
	_ = at.Env.FlushDir(context.Background(), targetFolder)
	return nil
}
