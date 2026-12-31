//go:build !windows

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
)

// TakeSocket atomically acquires the UNIX socket at path (apps/p4/src/local-socket.ts:89):
// binds a temporary socket in the same directory, acquires a Chord processLock guard
// (bounded by GuardTimeout), verifies no live process holds path, and renames the
// temporary socket into place. Release removes path only if its inode/dev still match.
func TakeSocket(path string, ctx context.Context, answer SocketAnswer) (Taken, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return Taken{}, context.Cause(ctx)
	}
	var rnd [9]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return Taken{}, err
	}
	tempPath := filepath.Join(filepath.Dir(path), "."+base64.RawURLEncoding.EncodeToString(rnd[:]))

	tempAddr, dir, err := socketEndpoint(tempPath)
	if err != nil {
		return Taken{}, err
	}
	ln, err := net.Listen("unix", tempAddr)
	if dir != nil {
		_ = dir.Close()
	}
	if err != nil {
		return Taken{}, err
	}
	// Prevent Go's UnixListener.Close from unlinking the original tempPath after we rename it.
	if uln, ok := ln.(*net.UnixListener); ok {
		uln.SetUnlinkOnClose(false)
	}

	tracker := newOpenConnTracker()
	go serveLocalSocket(ln, answer, tracker.track, nil)

	cleanupTemp := func() {
		_ = ln.Close()
		tracker.closeAll()
		_ = os.Remove(tempPath)
	}

	guard, err := acquireGuard(path, ctx)
	if err != nil {
		cleanupTemp()
		return Taken{}, err
	}
	defer func() { _ = guard.Release() }()

	held, err := heldAt(path)
	if err != nil {
		cleanupTemp()
		return Taken{}, err
	}
	if held {
		cleanupTemp()
		return Taken{Kind: TakeHeld}, nil
	}

	ownInfo, err := os.Lstat(tempPath)
	if err != nil {
		cleanupTemp()
		return Taken{}, err
	}
	ownStat, _ := ownInfo.Sys().(*syscall.Stat_t)

	if err := os.Rename(tempPath, path); err != nil {
		cleanupTemp()
		return Taken{}, err
	}

	return Taken{
		Kind: TakeTaken,
		Socket: &unixHeldSocket{
			path:    path,
			ownStat: ownStat,
			ln:      ln,
			tracker: tracker,
		},
	}, nil
}

type unixHeldSocket struct {
	path    string
	ownStat *syscall.Stat_t
	ln      net.Listener
	tracker *openConnTracker

	once sync.Once
	err  error
}

func (u *unixHeldSocket) Release() error {
	u.once.Do(func() {
		if u.ownStat != nil {
			if nowInfo, err := os.Lstat(u.path); err == nil {
				if nowStat, ok := nowInfo.Sys().(*syscall.Stat_t); ok {
					if nowStat.Ino == u.ownStat.Ino && nowStat.Dev == u.ownStat.Dev {
						_ = os.Remove(u.path)
					}
				}
			}
		} else {
			_ = os.Remove(u.path)
		}
		u.err = u.ln.Close()
		u.tracker.closeAll()
	})
	return u.err
}

var (
	guardProcessMu sync.Mutex
	guardPerPath   = map[string]*sync.Mutex{}
)

func pathMutex(path string) *sync.Mutex {
	guardProcessMu.Lock()
	defer guardProcessMu.Unlock()
	m, ok := guardPerPath[path]
	if !ok {
		m = &sync.Mutex{}
		guardPerPath[path] = m
	}
	return m
}

type combinedGuard struct {
	mu   *sync.Mutex
	lock *workers.ProcessLockHandle
}

func (g *combinedGuard) Release() error {
	err := g.lock.Release()
	g.mu.Unlock()
	return err
}

func acquireGuard(path string, ctx context.Context) (*combinedGuard, error) {
	mu := pathMutex(path)
	mu.Lock()
	guardCtx, cancel := context.WithTimeout(ctx, GuardTimeout)
	defer cancel()
	lock, err := workers.ProcessLock("p4-socket:"+path, guardCtx)
	if err != nil {
		mu.Unlock()
		if ctx.Err() != nil {
			return nil, context.Cause(ctx)
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, fmt.Errorf(
				"pig-roam: the take guard of %s stayed held for %d s: another process holds it (on Linux and Android any local user can)",
				path, int(GuardTimeout.Seconds()),
			)
		}
		return nil, err
	}
	return &combinedGuard{mu: mu, lock: lock}, nil
}

func heldAt(path string) (bool, error) {
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	if info.Mode()&fs.ModeSocket == 0 {
		return false, fmt.Errorf("pig-roam: %s is not a socket; remove it if no pig-roam runs there", path)
	}
	conn, err := dialLocalSocket(path, time.Now().Add(time.Second))
	if err != nil {
		if errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ENOENT) || errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	_ = conn.Close()
	return true, nil
}

func dialLocalSocket(path string, deadline time.Time) (net.Conn, error) {
	addr, dir, err := socketEndpoint(path)
	if err != nil {
		return nil, err
	}
	if dir != nil {
		defer dir.Close()
	}
	d := net.Dialer{Deadline: deadline}
	return d.Dial("unix", addr)
}

func isNobodyErr(err error) bool {
	return errors.Is(err, fs.ErrNotExist) ||
		errors.Is(err, syscall.ENOENT) ||
		errors.Is(err, syscall.ECONNREFUSED) ||
		errors.Is(err, syscall.ENOTSOCK)
}

func isGoneErr(err error) bool {
	return errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE)
}
