package workers

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Ports packages/chord/src/node/workers/lock.ts. Process locks (slice 10 §3; decision "Process locks are kernel locks on
// macOS and the BSDs"): one live holder per name, held by a kernel object that ends with the holder, so nothing is ever
// cleared. Linux and Android: an abstract socket; Windows: a named pipe. macOS and the BSDs have neither, and a socket
// file outlives a holder killed by a signal, so there the lock is an exclusive flock on a directory per name, with a
// socket in it that only wakes waiters.
//
// Forced Go differences. `processLock` and the `ProcessLock` type share a name upstream; the function keeps it and the type
// is ProcessLockHandle. `processLockState` and `ProcessLockState` similarly become ProcessLockState (function) and
// LockState (type, with ProcessLockHeld and ProcessLockFree constants). An awaited Promise is a blocking call returning
// (value, error); a rejection with the abort's reason is `context.Cause(ctx)`. Node's `process.once("exit", tidy)` is
// atExit (workers_exit.go): Go has no exit event, so a worker's own exit path runs it. A held lock's accepted connections
// are owned by one goroutine that Release joins, never detached.

// LockState reports whether a process holds a lock at the moment it was read (`ProcessLockState` type upstream).
type LockState string

const (
	ProcessLockHeld LockState = "held"
	ProcessLockFree LockState = "free"
)

// lockKind is where a lock lives: an abstract socket (Linux, Android), a named pipe (Windows), an exclusive flock on a
// directory (macOS, the BSDs), or a socket file (forced via the Unix test seam).
type lockKind string

const (
	lockAbstract lockKind = "abstract"
	lockPipe     lockKind = "pipe"
	lockFlock    lockKind = "flock"
	lockFile     lockKind = "file"
)

// lockLocation is Pi's `LockAddress`.
type lockLocation struct {
	kind      lockKind
	address   string
	base      string
	directory string
	legacy    string
}

type takenDirectory struct {
	listener net.Listener
	fd       int
}

type waitOutcomeKind int

const (
	waitedClosed waitOutcomeKind = iota
	waitedUnreachable
	waitedFailed
)

type waitOutcome struct {
	kind waitOutcomeKind
	err  error
}

const (
	firstPause = time.Millisecond
	lastPause  = 100 * time.Millisecond
)

// Platform hooks populated by workers_lock_unix.go on Unix platforms; nil on Windows where locks are named pipes.
var (
	takeDirectoryHook        func(lockLocation) (*takenDirectory, error)
	directoryStateHook       func(lockLocation) (LockState, error)
	closeFDHook              func(int)
	lockFlockUnreachableHook func(error) bool
	lockLegacyNobodyHook     func(error) bool
)

// ProcessLock takes the lock name, waiting while another process holds it (until ctx aborts: it returns its cause). It
// returns what the take throws besides "held": a lock base that is not this user's own, a socket path too long.
func ProcessLock(name string, ctx context.Context) (*ProcessLockHandle, error) {
	if ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}
	location, err := lockAddress(name)
	if err != nil {
		return nil, err
	}
	return lockAt(location, ctx)
}

// ProcessLockState reports whether a process holds the lock name, read without taking it.
func ProcessLockState(name string, ctx context.Context) (LockState, error) {
	if ctx.Err() != nil {
		return "", context.Cause(ctx)
	}
	location, err := lockAddress(name)
	if err != nil {
		return "", err
	}
	if ctx.Err() != nil {
		return "", context.Cause(ctx)
	}
	return lockStateAt(location, ctx)
}

// ClearStaleLock removes a socket file of the lock name when nobody accepts on it; returns whether it did.
// Kept for callers exercising the socket-file test seam (chord/nextnode/app). Abstract sockets, named pipes, and
// kernel flock locks end with their holder: nothing to clear.
func ClearStaleLock(name string, ctx context.Context) (bool, error) {
	location, err := lockAddress(name)
	if err != nil {
		return false, err
	}
	return clearStaleLockAt(location, ctx)
}

// lockAddress is where the lock name lives on this platform (`lockAddress` upstream).
func lockAddress(name string) (lockLocation, error) {
	sum := sha256.Sum256([]byte(name))
	//portlint:allow utf16units the slice is of a hex digest, ASCII only, so bytes are UTF-16 units; lock.ts `.digest("hex").slice(0, 32)`
	key := hex.EncodeToString(sum[:])[:32]
	return platformLockLocation(key)
}

func clearStaleLockAt(location lockLocation, ctx context.Context) (bool, error) {
	if ctx.Err() != nil {
		return false, context.Cause(ctx)
	}
	if location.kind != lockFile || !nobodyAccepts(ctx, location) {
		return false, nil
	}
	if err := os.Remove(location.address); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func nobodyAccepts(ctx context.Context, location lockLocation) bool {
	conn, err := platformDialLock(location, ctx)
	if err != nil {
		return lockRefused(err)
	}
	_ = conn.Close()
	return false
}

func lockStateAt(location lockLocation, ctx context.Context) (LockState, error) {
	switch location.kind {
	case lockFlock:
		if directoryStateHook != nil {
			return directoryStateHook(location)
		}
		return ProcessLockFree, nil
	case lockPipe:
		return pipeState(location.address)
	default:
		return socketState(location, ctx)
	}
}

// pipeState checks Windows' \\.\pipe\ namespace without connecting (WaitNamedPipeW cannot be cancelled).
func pipeState(address string) (LockState, error) {
	const prefix = `\\.\pipe\`
	pipeName := strings.TrimPrefix(address, prefix)
	entries, err := os.ReadDir(prefix)
	if err != nil {
		return "", err
	}
	for _, entry := range entries {
		if strings.EqualFold(entry.Name(), pipeName) {
			return ProcessLockHeld, nil
		}
	}
	return ProcessLockFree, nil
}

// socketState probes an abstract or file socket by connecting: a full backlog (EAGAIN) is a holder; ECONNREFUSED,
// ENOENT, or ECONNRESET is free.
func socketState(location lockLocation, ctx context.Context) (LockState, error) {
	if ctx.Err() != nil {
		return "", context.Cause(ctx)
	}
	conn, err := platformDialLock(location, ctx)
	if err == nil {
		_ = conn.Close()
		return ProcessLockHeld, nil
	}
	if ctx.Err() != nil {
		return "", context.Cause(ctx)
	}
	if lockFullBacklog(err) {
		return ProcessLockHeld, nil
	}
	if lockSocketFree(err) {
		return ProcessLockFree, nil
	}
	return "", err
}

func lockConnReset(err error) bool {
	return errors.Is(err, syscall.ECONNRESET)
}

func lockFullBacklog(err error) bool {
	return errors.Is(err, syscall.EAGAIN) || errors.Is(err, syscall.EWOULDBLOCK)
}

func lockSocketFree(err error) bool {
	return lockRefused(err) || errors.Is(err, syscall.ENOENT) || errors.Is(err, fs.ErrNotExist) || lockConnReset(err)
}

// lockAt takes the lock at location, waiting while it is held.
func lockAt(location lockLocation, ctx context.Context) (*ProcessLockHandle, error) {
	pause := firstPause
	for {
		if ctx.Err() != nil {
			return nil, context.Cause(ctx)
		}
		if location.kind == lockFlock && takeDirectoryHook != nil {
			taken, err := takeDirectoryHook(location)
			if err != nil {
				return nil, err
			}
			if taken != nil {
				held := newLockHandle(taken.listener, location, taken.fd)
				if err := legacyGone(location.legacy, ctx); err != nil {
					_ = held.Release()
					return nil, err
				}
				return held, nil
			}
		} else {
			listener, err := listenLock(location)
			if err == nil {
				return newLockHandle(listener, location, -1), nil
			}
			if !lockInUse(err) {
				return nil, err
			}
		}
		waited, err := waitWhileHeld(location, ctx)
		if err != nil {
			return nil, err
		}
		if location.kind == lockFile && waited.kind == waitedUnreachable {
			return nil, fmt.Errorf("lock: %s is a stale lock file (no process holds it); remove it if no worker runs", location.address)
		}
		// On the flock platforms an unknown connect error (a directory nobody may search) would fail every try at once.
		if waited.kind == waitedFailed && location.kind == lockFlock {
			return nil, waited.err
		}
		if waited.kind != waitedUnreachable {
			pause = firstPause
			continue
		}
		if err := sleepWithContext(pause, ctx); err != nil {
			return nil, err
		}
		pause = min(pause*2, lastPause)
	}
}

func newLockHandle(listener net.Listener, location lockLocation, flockFD int) *ProcessLockHandle {
	lock := &ProcessLockHandle{
		listener:  listener,
		location:  location,
		flockFD:   flockFD,
		waiters:   map[net.Conn]struct{}{},
		accepting: make(chan struct{}),
	}
	switch location.kind {
	case lockFlock:
		lock.removeExitHook = atExit(func() {
			removeFileIgnoreNotExist(location.address)
			removeDirectoryIgnoreError(location.directory)
		})
	case lockFile:
		lock.removeExitHook = atExit(func() {
			_ = os.Remove(location.address)
		})
	}
	//portlint:allow golifetime the accept loop returns when Release closes the listener, and Release joins it
	go lock.accept() //portlint:allow asyncorder the accept loop is lock.ts createServer((socket) => ...) connection callback, an event source with no caller to order against; Release joins it
	return lock
}

// ProcessLockHandle is a held lock: its listening socket, optional flock descriptor, and the connections of the waiters,
// kept open and never answered. Release frees it (the process's exit does too).
type ProcessLockHandle struct {
	listener       net.Listener
	location       lockLocation
	flockFD        int
	removeExitHook func()
	accepting      chan struct{}

	// waiting joins the goroutines that read the waiters' connections: Release closes the connections, so they end.
	waiting sync.WaitGroup

	// releaseDone lets concurrent Release callers wait for the active release to finish before reading result.
	releaseDone sync.WaitGroup

	mu       sync.Mutex
	waiters  map[net.Conn]struct{}
	released bool
	result   error
}

// accept keeps every waiter's connection open: a waiter learns of the release when its connection closes, and the holder
// learns of a waiter that closed its own (it gave up, or died) and forgets it.
func (lock *ProcessLockHandle) accept() {
	defer close(lock.accepting)
	for {
		conn, err := lock.listener.Accept()
		if err != nil {
			return
		}
		lock.mu.Lock()
		if lock.released {
			lock.mu.Unlock()
			_ = conn.Close()
			continue
		}
		lock.waiters[conn] = struct{}{}
		lock.waiting.Add(1)
		lock.mu.Unlock()
		//portlint:allow golifetime the reader ends with its connection, which its waiter or Release closes, and Release joins it
		go lock.watch(conn) //portlint:allow asyncorder the reader is lock.ts socket.once("close", () => waiters.delete(socket)), an event with no ordering against other work; Release joins it
	}
}

// watch reads conn, which is never answered, until it closes, then forgets it (`socket.once("close", ...)`).
func (lock *ProcessLockHandle) watch(conn net.Conn) {
	defer lock.waiting.Done()
	var sink [1]byte
	for {
		if _, err := conn.Read(sink[:]); err != nil {
			break
		}
	}
	lock.mu.Lock()
	delete(lock.waiters, conn)
	lock.mu.Unlock()
	_ = conn.Close()
}

// Release closes the lock's socket while the flock is still owned, removes the directory, frees the flock, and closes
// the waiters' connections (so the first takes at once). Releasing again joins an active release and returns the first result.
func (lock *ProcessLockHandle) Release() error {
	lock.mu.Lock()
	if lock.released {
		lock.mu.Unlock()
		lock.releaseDone.Wait()
		return lock.result
	}
	lock.released = true
	lock.releaseDone.Add(1)
	lock.mu.Unlock()
	defer lock.releaseDone.Done()
	if lock.removeExitHook != nil {
		lock.removeExitHook()
	}
	err := lock.listener.Close()
	<-lock.accepting
	if lock.location.kind == lockFlock {
		removeFileIgnoreNotExist(lock.location.address)
		removeDirectoryIgnoreError(lock.location.directory)
		if closeFDHook != nil {
			closeFDHook(lock.flockFD)
		}
	}
	lock.mu.Lock()
	for conn := range lock.waiters {
		_ = conn.Close()
	}
	clear(lock.waiters)
	lock.mu.Unlock()
	lock.waiting.Wait()
	lock.result = err
	return err
}

// listenLock is Node's `server.listen(address)` of the lock's kind; the error is the kernel's.
func listenLock(location lockLocation) (net.Listener, error) {
	return platformListenLock(location)
}

// waitWhileHeld connects to the holder of the lock and returns waitedClosed when that connection closes or resets,
// waitedUnreachable for connect errors in the platform's nobody-accepts set, or waitedFailed for another error.
func waitWhileHeld(location lockLocation, ctx context.Context) (waitOutcome, error) {
	if ctx.Err() != nil {
		return waitOutcome{}, context.Cause(ctx)
	}
	conn, err := platformDialLock(location, ctx)
	if err != nil {
		if ctx.Err() != nil {
			return waitOutcome{}, context.Cause(ctx)
		}
		if lockConnReset(err) {
			return waitOutcome{kind: waitedClosed}, nil
		}
		if isNobodyError(location.kind, err) {
			return waitOutcome{kind: waitedUnreachable}, nil
		}
		return waitOutcome{kind: waitedFailed, err: err}, nil
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	// The holder never answers: the read ends when it closes the connection.
	var sink [1]byte
	for {
		if _, err := conn.Read(sink[:]); err != nil {
			break
		}
	}
	stop()
	_ = conn.Close()
	if ctx.Err() != nil {
		return waitOutcome{}, context.Cause(ctx)
	}
	return waitOutcome{kind: waitedClosed}, nil
}

func isNobodyError(kind lockKind, err error) bool {
	switch kind {
	case lockFlock:
		if lockFlockUnreachableHook != nil {
			return lockFlockUnreachableHook(err)
		}
		return false
	case lockFile:
		return lockRefused(err)
	default:
		return lockFullBacklog(err)
	}
}

// legacyGone resolves once no process of the previous release accepts on legacy; removes nothing.
func legacyGone(legacy string, ctx context.Context) error {
	if legacy == "" {
		return nil
	}
	loc := lockLocation{kind: lockFile, address: legacy}
	for {
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		conn, err := platformDialLock(loc, ctx)
		if err != nil {
			if ctx.Err() != nil {
				return context.Cause(ctx)
			}
			if lockConnReset(err) {
				continue
			}
			if lockLegacyNobodyHook != nil && lockLegacyNobodyHook(err) {
				return nil
			}
			return err
		}
		stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
		var sink [1]byte
		for {
			if _, err := conn.Read(sink[:]); err != nil {
				break
			}
		}
		stop()
		_ = conn.Close()
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
	}
}

func sleepWithContext(d time.Duration, ctx context.Context) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}

func removeFileIgnoreNotExist(path string) {
	_ = os.Remove(path)
}

func removeDirectoryIgnoreError(path string) {
	_ = os.Remove(path)
}
