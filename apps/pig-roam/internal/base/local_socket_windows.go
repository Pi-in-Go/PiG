//go:build windows

// SPDX-License-Identifier: MIT

package base

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"sync"
	"time"

	"github.com/Microsoft/go-winio"
	"github.com/Pi-in-Go/PiG/chord/nextnode/workers"
	"golang.org/x/sys/windows"
)

// The name is a fixed length regardless of the data directory's length.
func checkSocketPaths(string) error { return nil }

// TakeSocket listens on a first-instance pipe. Only the owner of the pipe name publishes a channel key.
func TakeSocket(path string, ctx context.Context, answer SocketAnswer) (Taken, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	guardCtx, cancel := context.WithTimeout(ctx, GuardTimeout)
	defer cancel()
	guard, err := workers.ProcessLock("p4-socket:"+path, guardCtx)
	if err != nil {
		if ctx.Err() != nil {
			return Taken{}, context.Cause(ctx)
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return Taken{}, fmt.Errorf("pig-roam: the take guard of %s stayed held for %d s", path, int(GuardTimeout.Seconds()))
		}
		return Taken{}, err
	}
	defer guard.Release()
	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeSocket != 0 {
			return Taken{Kind: TakeHeld}, nil
		}
		return Taken{}, fmt.Errorf("pig-roam: %s is not a socket; remove it if no pig-roam runs there", path)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return Taken{}, err
	}
	holder, err := listenLocalPipe(path)
	if errors.Is(err, errPipeHeld) {
		return Taken{Kind: TakeHeld}, nil
	}
	if err != nil {
		return Taken{}, err
	}
	go serveLocalSocket(holder.ln, answer, holder.tracker.track, holder.prove)
	return Taken{Kind: TakeTaken, Socket: holder}, nil
}

type windowsHeldSocket struct {
	path, key string
	ln        net.Listener
	tracker   *openConnTracker
	once      sync.Once
	err       error
}

var errPipeHeld = errors.New("pipe already held")

func listenLocalPipe(path string) (*windowsHeldSocket, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	ln, err := winio.ListenPipe(pipeOf(path), &winio.PipeConfig{SecurityDescriptor: "D:P(A;;GA;;;" + user.User.Sid.String() + ")"})
	if errors.Is(err, windows.ERROR_ACCESS_DENIED) || errors.Is(err, windows.ERROR_PIPE_BUSY) {
		return nil, errPipeHeld
	}
	if err != nil {
		return nil, err
	}
	key, err := newPipeKey(path)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("publish channel key: %w", err), ln.Close())
	}
	return &windowsHeldSocket{path: path, key: key, ln: ln, tracker: newOpenConnTracker()}, nil
}

func (w *windowsHeldSocket) prove(c net.Conn, r *bufio.Reader) error {
	return provePipe(c, r, w.key)
}

func (w *windowsHeldSocket) Release() error {
	w.once.Do(func() {
		// Drop our key while we still own the name, before a successor can publish its own.
		w.err = errors.Join(dropPipeKey(w.path, w.key), w.ln.Close())
		w.tracker.closeAll()
	})
	return w.err
}

func dialLocalSocket(path string, deadline time.Time) (net.Conn, error) {
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	// A restart can replace the key between the read and connect. Only a failed proof gets a second attempt, under the original deadline.
	for attempt := 0; ; attempt++ {
		key, err := readPipeKey(path)
		if err != nil && !errors.Is(err, windows.ERROR_SHARING_VIOLATION) && !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			return nil, err
		}
		conn, err := winio.DialPipeContext(ctx, pipeOf(path))
		if err != nil {
			return nil, err
		}
		if err = conn.SetDeadline(deadline); err == nil {
			err = verifyPipe(conn, key)
		}
		if err == nil {
			return conn, nil
		}
		_ = conn.Close()
		if attempt != 0 || !errors.Is(err, errUnproven) {
			return nil, err
		}
	}
}

func isNobodyErr(err error) bool {
	return errors.Is(err, fs.ErrNotExist)
}

func isGoneErr(err error) bool {
	return errors.Is(err, windows.ERROR_BROKEN_PIPE) || errors.Is(err, windows.ERROR_NO_DATA) || errors.Is(err, windows.ERROR_PIPE_NOT_CONNECTED)
}
