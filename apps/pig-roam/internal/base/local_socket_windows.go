//go:build windows

package base

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/Pi-in-Go/PiG/chord/nextnode/workers"
	"golang.org/x/sys/windows"
)

// TakeSocket acquires a Windows AF_UNIX socket at path (Windows 10 1803+ supports
// AF_UNIX sockets in Go's net package). Uses Chord's ProcessLock guard so two
// concurrent takers cannot both win.
func TakeSocket(path string, ctx context.Context, answer SocketAnswer) (Taken, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return Taken{}, context.Cause(ctx)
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
	defer func() { _ = guard.Release() }()

	if held, err := heldAt(path); err != nil {
		return Taken{}, err
	} else if held {
		return Taken{Kind: TakeHeld}, nil
	}

	// Remove stale socket file before binding on Windows.
	_ = os.Remove(path)

	var rnd [9]byte
	_, _ = rand.Read(rnd[:])
	_ = filepath.Join(filepath.Dir(path), "."+base64.RawURLEncoding.EncodeToString(rnd[:]))

	ln, err := net.Listen("unix", path)
	if err != nil {
		return Taken{}, err
	}
	tracker := newOpenConnTracker()
	go serveLocalSocket(ln, answer, tracker.track)

	return Taken{
		Kind: TakeTaken,
		Socket: &windowsHeldSocket{
			path:    path,
			ln:      ln,
			tracker: tracker,
		},
	}, nil
}

type windowsHeldSocket struct {
	path    string
	ln      net.Listener
	tracker *openConnTracker
	once    sync.Once
	err     error
}

func (w *windowsHeldSocket) Release() error {
	w.once.Do(func() {
		w.err = w.ln.Close()
		w.tracker.closeAll()
		_ = os.Remove(w.path)
	})
	return w.err
}

func heldAt(path string) (bool, error) {
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	if info.Mode().IsRegular() {
		return false, fmt.Errorf("pig-roam: %s is not a socket; remove it if no pig-roam runs there", path)
	}
	conn, err := net.DialTimeout("unix", path, time.Second)
	if err != nil {
		if isNobodyErr(err) {
			return false, nil
		}
		return false, err
	}
	_ = conn.Close()
	return true, nil
}

func dialLocalSocket(path string, deadline time.Time) (net.Conn, error) {
	d := net.Dialer{Deadline: deadline}
	return d.Dial("unix", path)
}

// Winsock reports its own error numbers; Go's portable syscall.ECONNREFUSED and friends never match them.
func isNobodyErr(err error) bool {
	return errors.Is(err, fs.ErrNotExist) ||
		errors.Is(err, syscall.ENOENT) ||
		errors.Is(err, syscall.ECONNREFUSED) ||
		errors.Is(err, windows.WSAECONNREFUSED)
}

func isGoneErr(err error) bool {
	return errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE) ||
		errors.Is(err, windows.WSAECONNRESET) || errors.Is(err, windows.WSAECONNABORTED)
}
