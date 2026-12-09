//go:build unix

package workers

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	chordctx "github.com/Pi-in-Go/PiG/chord/context"
	"github.com/Pi-in-Go/PiG/chord/nextnode/internal/lockseam"
)

// pi: packages/chord/src/node/workers/lock.ts
// A temporary directory too deep for sun_path does not break the lock: the socket goes to a private per-user directory under
// /tmp (lock.ts `socketPath`).
func TestASocketFileLockFallsBackToAPrivateDirectoryWhenTheTempDirIsTooLongForASocketPath(t *testing.T) {
	deep := t.TempDir()
	for len(deep) <= maxSocketPathBytes {
		deep = filepath.Join(deep, "a-directory-name-that-makes-the-path-long")
	}
	if err := os.MkdirAll(deep, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", deep)
	file := fmt.Sprintf("chord-lock-test-%d-%d.sock", os.Getpid(), time.Now().UnixNano())
	address, err := socketPath(file)
	if err != nil {
		t.Fatal(err)
	}
	if len(address) > maxSocketPathBytes || strings.HasPrefix(address, deep) {
		t.Fatalf("socketPath = %q (%d bytes), want a path under /tmp that fits in sun_path", address, len(address))
	}
	held, err := lockAt(lockLocation{kind: lockFile, address: address}, chordctx.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := held.Release(); err != nil {
		t.Fatal(err)
	}
}

// pi: packages/chord/src/node/workers/lock.ts waitWhileHeld
// Nobody accepts on a socket file a crashed holder left: Linux's connect(2) to it fails with ECONNREFUSED, and macOS's and the
// BSDs' fail with ENOTSOCK when the leftover is a plain file. Either way the waiter must end with "stale lock file". The
// classifier took only ECONNREFUSED, so on macOS a plain stale file made lockAt retry its listen and connect forever (nightly
// 42368266926: both takers in connect(2) when the 1 h test timeout killed TestSocketFileLocksFailClosedOnAStaleLockFile...).
// mutation-checked: dropping ENOTSOCK from lockRefused fails it
func TestAConnectErrorMeaningNobodyAcceptsOnTheLockMarksItStale(t *testing.T) {
	dial := func(errno syscall.Errno) error {
		return &net.OpError{Op: "dial", Net: "unix", Err: os.NewSyscallError("connect", errno)}
	}
	for name, test := range map[string]struct {
		errno syscall.Errno
		want  bool
	}{
		"ECONNREFUSED (Linux, a socket file nobody listens on)": {syscall.ECONNREFUSED, true},
		"ENOTSOCK (macOS and the BSDs, a plain file)":           {syscall.ENOTSOCK, true},
		"ENOENT (the holder released and removed it)":           {syscall.ENOENT, false},
	} {
		if got := lockRefused(dial(test.errno)); got != test.want {
			t.Errorf("lockRefused(%s) = %v, want %v", name, got, test.want)
		}
	}
}

// The lockseam hook forces Unix process locks into socket files under a test directory even on Linux, so tests can
// exercise stale-file refusal and ClearStaleLock through ProcessLock and ClearStaleLock without macOS.
func TestLockSeamForcesSocketFileLocksOnUnix(t *testing.T) {
	dir := shortLockDir(t)
	restore := lockseam.ForceSocketFile(dir)
	t.Cleanup(restore)

	name := fmt.Sprintf("chord-seam-test-%d-%d", os.Getpid(), time.Now().UnixNano())
	loc, err := lockAddress(name)
	if err != nil {
		t.Fatal(err)
	}
	if loc.kind != lockFile || filepath.Dir(loc.address) != dir {
		t.Fatalf("lockAddress = %+v, want lockFile in %s", loc, dir)
	}
	leaveSocketFile(t, loc.address)
	if _, err := ProcessLock(name, chordctx.Background()); err == nil || !strings.Contains(err.Error(), "is a stale lock file") {
		t.Fatalf("ProcessLock on stale file = %v, want stale lock file error", err)
	}
	cleared, err := ClearStaleLock(name, chordctx.Background())
	if err != nil || !cleared {
		t.Fatalf("ClearStaleLock = %v, %v, want true, nil", cleared, err)
	}
	held, err := ProcessLock(name, chordctx.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := held.Release(); err != nil {
		t.Fatal(err)
	}
}

// Ports lock.test.ts "a holder's death: by SIGKILL/SIGTERM frees the lock at once: free, and a taker takes it within 200 ms".
func TestProcessLockHoldersDeathFreesLockAtOnce(t *testing.T) {
	for _, tc := range []struct {
		label string
		sig   os.Signal
	}{
		{"SIGKILL", syscall.SIGKILL},
		{"SIGTERM", syscall.SIGTERM},
	} {
		t.Run(tc.label, func(t *testing.T) {
			name := testLockName("death-" + tc.label)
			cleanupLockName(t, name)
			other := spawnLockHolder(t, name, "stay", nil, nil)
			killHolder(t, other, tc.sig)
			state, err := ProcessLockState(name, chordctx.Background())
			if err != nil || state != ProcessLockFree {
				t.Fatalf("ProcessLockState after %s = %q, %v; want %q, nil", tc.label, state, err, ProcessLockFree)
			}
			started := time.Now()
			lock, err := ProcessLock(name, chordctx.Background())
			if err != nil {
				t.Fatal(err)
			}
			elapsed := time.Since(started)
			if err := lock.Release(); err != nil {
				t.Fatal(err)
			}
			if elapsed >= 200*time.Millisecond {
				t.Fatalf("ProcessLock after %s took %v, want < 200ms", tc.label, elapsed)
			}
		})
	}
}

// Ports lock.test.ts "a stopped or busy holder: keeps the lock when stopped (SIGSTOP), past refused connects and probes".
func TestProcessLockStoppedHolderKeepsLockUntilResumedOrKilled(t *testing.T) {
	name := testLockName("stopped")
	cleanupLockName(t, name)
	other := spawnLockHolder(t, name, "stay", nil, nil)
	if err := other.cmd.Process.Signal(syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	resumed := false
	t.Cleanup(func() {
		if !resumed && other.cmd.Process != nil {
			_ = other.cmd.Process.Signal(syscall.SIGCONT)
		}
	})

	// Saturate the stopped holder's listen backlog so connects hit EAGAIN/ECONNREFUSED, then verify
	// ProcessLockState still reads held and a taker waits without stealing.
	loc, err := lockAddress(name)
	if err != nil {
		t.Fatal(err)
	}
	var queued []net.Conn
	defer func() {
		for _, c := range queued {
			_ = c.Close()
		}
	}()
	refused := 0
	dialer := net.Dialer{Timeout: 50 * time.Millisecond}
	for i := 0; i < 2000 && refused < 32; i++ {
		c, dialErr := dialer.Dial("unix", loc.address)
		if dialErr == nil {
			queued = append(queued, c)
			continue
		}
		if lockFullBacklog(dialErr) || lockRefused(dialErr) {
			refused++
		}
	}
	for range 50 {
		state, err := ProcessLockState(name, chordctx.Background())
		if err != nil || state != ProcessLockHeld {
			t.Fatalf("ProcessLockState while stopped = %q, %v; want %q, nil", state, err, ProcessLockHeld)
		}
	}
	timeout, cancel := context.WithTimeout(chordctx.Background(), 250*time.Millisecond)
	defer cancel()
	if lock, err := ProcessLock(name, timeout); err == nil {
		_ = lock.Release()
		t.Fatal("ProcessLock stole lock from SIGSTOPped holder")
	}
	for _, c := range queued {
		_ = c.Close()
	}
	queued = nil

	// Resume and kill the holder: lock becomes free and a taker acquires it.
	if err := other.cmd.Process.Signal(syscall.SIGCONT); err != nil {
		t.Fatal(err)
	}
	resumed = true
	killHolder(t, other, syscall.SIGKILL)
	state, err := ProcessLockState(name, chordctx.Background())
	if err != nil || state != ProcessLockFree {
		t.Fatalf("ProcessLockState after SIGKILL = %q, %v; want %q, nil", state, err, ProcessLockFree)
	}
	lock, err := ProcessLock(name, chordctx.Background())
	if err != nil {
		t.Fatalf("ProcessLock after SIGKILL failed: %v", err)
	}
	if err := lock.Release(); err != nil {
		t.Fatal(err)
	}
}

// Ports lock.test.ts "the inode check (sameDirectory): refuses a directory replaced or removed after it was opened, and accepts the one still named".
func TestSameDirectoryRefusesReplacedOrRemovedDirectory(t *testing.T) {
	parent := t.TempDir()
	path := filepath.Join(parent, "lock")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_DIRECTORY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = syscall.Close(fd) }()
	ok, err := sameDirectory(fd, path)
	if err != nil || !ok {
		t.Fatalf("sameDirectory(same) = %v, %v; want true, nil", ok, err)
	}
	if err := os.Rename(path, filepath.Join(parent, "removed")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	ok, err = sameDirectory(fd, path)
	if err != nil || ok {
		t.Fatalf("sameDirectory(replaced) = %v, %v; want false, nil", ok, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	ok, err = sameDirectory(fd, path)
	if err != nil || ok {
		t.Fatalf("sameDirectory(removed) = %v, %v; want false, nil", ok, err)
	}
}

// Ports lock.test.ts "children of a holder: inherit no lock: a holder killed while its children live frees it".
func TestProcessLockChildrenInheritNoLock(t *testing.T) {
	name := testLockName("children")
	cleanupLockName(t, name)
	other := spawnLockHolder(t, name, "children", nil, nil)
	line := other.next(t)
	parts := strings.Fields(line)
	if len(parts) != 3 || parts[0] != "children" {
		t.Fatalf("children line = %q, want 'children <pid1> <pid2>'", line)
	}
	var pids []int
	for _, s := range parts[1:] {
		pid, err := strconv.Atoi(s)
		if err != nil {
			t.Fatal(err)
		}
		pids = append(pids, pid)
		t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	}
	killHolder(t, other, os.Kill)
	state, err := ProcessLockState(name, chordctx.Background())
	if err != nil || state != ProcessLockFree {
		t.Fatalf("ProcessLockState after parent killed = %q, %v; want %q, nil", state, err, ProcessLockFree)
	}
	lock, err := ProcessLock(name, chordctx.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := lock.Release(); err != nil {
		t.Fatal(err)
	}
	for _, pid := range pids {
		if err := syscall.Kill(pid, 0); err != nil {
			t.Fatalf("child pid %d not alive: %v", pid, err)
		}
	}
}

// Ports lock.test.ts "flock lock directories: a release removes its directory; a holder killed leaves it and the next holder takes it; directoryState reads free beside a shared flock; an exit without a release removes the directory".
func TestFlockDirectoryLifecycleAndState(t *testing.T) {
	dir := shortLockDir(t)
	base := filepath.Join(dir, "base")
	keySum := sha256.Sum256([]byte("flock-lifecycle"))
	key := hex.EncodeToString(keySum[:])[:32]
	lockDir := filepath.Join(base, key)
	sock := filepath.Join(lockDir, "s.sock")
	legacy := filepath.Join(dir, "legacy.sock")
	loc := lockLocation{kind: lockFlock, base: base, directory: lockDir, address: sock, legacy: legacy}

	state, err := lockStateAt(loc, chordctx.Background())
	if err != nil || state != ProcessLockFree {
		t.Fatalf("initial lockStateAt = %q, %v; want free, nil", state, err)
	}

	first, err := lockAt(loc, chordctx.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(sock); err != nil {
		t.Fatalf("socket missing while held: %v", err)
	}
	state, err = lockStateAt(loc, chordctx.Background())
	if err != nil || state != ProcessLockHeld {
		t.Fatalf("held lockStateAt = %q, %v; want held, nil", state, err)
	}

	// Second taker waits until first releases.
	secondCh := make(chan *ProcessLockHandle, 1)
	go func() {
		l, err := lockAt(loc, chordctx.Background())
		if err != nil {
			t.Error(err)
		}
		secondCh <- l
	}()
	time.Sleep(50 * time.Millisecond)
	if err := first.Release(); err != nil {
		t.Fatal(err)
	}
	second := <-secondCh
	if err := second.Release(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(lockDir); !os.IsNotExist(err) {
		t.Fatalf("lock directory still exists after release: %v", err)
	}

	// Stale socket file left in directory (as by a SIGKILLed holder): next taker takes it without clearing.
	if err := os.MkdirAll(lockDir, 0o700); err != nil {
		t.Fatal(err)
	}
	leaveSocketFile(t, sock)
	third, err := lockAt(loc, chordctx.Background())
	if err != nil {
		t.Fatalf("lockAt past leftover socket file failed: %v", err)
	}
	if err := third.Release(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(lockDir); !os.IsNotExist(err) {
		t.Fatalf("lock directory still exists after third release: %v", err)
	}

	// Reads free beside another probe's shared flock.
	if err := os.MkdirAll(lockDir, 0o700); err != nil {
		t.Fatal(err)
	}
	sharedFD, status, err := openDirectoryFlock(lockDir, syscall.LOCK_SH|syscall.LOCK_NB)
	if err != nil || status != openedOK {
		t.Fatalf("openDirectoryFlock(LOCK_SH) = %d, %v, %v; want openedOK", sharedFD, status, err)
	}
	state, err = lockStateAt(loc, chordctx.Background())
	_ = syscall.Close(sharedFD)
	_ = os.Remove(lockDir)
	if err != nil || state != ProcessLockFree {
		t.Fatalf("lockStateAt beside shared flock = %q, %v; want %q, nil", state, err, ProcessLockFree)
	}

	// An exit without a release runs the atExit hook and removes the directory.
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(),
		lockHolderEnv+"=flock-exit",
		"CHORD_LOCK_HOLDER_NAME=flock-exit",
		"CHORD_LOCK_HOLDER_BASE="+base,
		"CHORD_LOCK_HOLDER_DIR="+lockDir,
		"CHORD_LOCK_HOLDER_SOCK="+sock,
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("flock-exit holder failed: %v\n%s", err, out)
	}
	if _, err := os.Stat(lockDir); !os.IsNotExist(err) {
		t.Fatalf("lock directory still exists after exit without release: %v", err)
	}
}

// Ports lock.test.ts "the previous release's holders (the legacy check): legacySocket path rule with short and long TMPDIR, taker waits while legacy socket accepts, and releases flock if aborted".
func TestFlockLegacyCheckWaitsAndReleasesOnAbort(t *testing.T) {
	keySum := sha256.Sum256([]byte("flock-legacy-" + strconv.Itoa(os.Getpid()) + "-" + strconv.FormatInt(time.Now().UnixNano(), 10)))
	key := hex.EncodeToString(keySum[:])[:32]

	// Exercise legacySocket path selection: short TMPDIR uses TMPDIR, long TMPDIR falls back to /tmp/chord-lock-<uid>.
	shortTmp := shortLockDir(t)
	t.Setenv("TMPDIR", shortTmp)
	shortLegacy := legacySocket(key)
	if filepath.Dir(shortLegacy) != shortTmp {
		t.Fatalf("legacySocket(short TMPDIR) = %q, want under %q", shortLegacy, shortTmp)
	}
	longTmp := filepath.Join(shortTmp, strings.Repeat("d", 60))
	if err := os.MkdirAll(longTmp, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", longTmp)
	longLegacy := legacySocket(key)
	wantFallbackDir := "/tmp/chord-lock-" + strconv.Itoa(os.Getuid())
	if filepath.Dir(longLegacy) != wantFallbackDir {
		t.Fatalf("legacySocket(long TMPDIR) = %q, want under %q", longLegacy, wantFallbackDir)
	}

	// Use the short-TMPDIR legacySocket path in a real flock lockLocation.
	t.Setenv("TMPDIR", shortTmp)
	legacy := legacySocket(key)
	t.Cleanup(func() { _ = os.Remove(legacy) })
	base := filepath.Join(shortTmp, "base")
	lockDir := filepath.Join(base, key)
	sock := filepath.Join(lockDir, "s.sock")
	loc := lockLocation{kind: lockFlock, base: base, directory: lockDir, address: sock, legacy: legacy}

	legacyLn, err := net.Listen("unix", legacy)
	if err != nil {
		t.Fatal(err)
	}
	var legacyConns sync.Mutex
	var accepted []net.Conn
	go func() {
		for {
			c, err := legacyLn.Accept()
			if err != nil {
				return
			}
			legacyConns.Lock()
			accepted = append(accepted, c)
			legacyConns.Unlock()
		}
	}()
	defer func() {
		_ = legacyLn.Close()
		legacyConns.Lock()
		for _, c := range accepted {
			_ = c.Close()
		}
		legacyConns.Unlock()
	}()

	// Aborted taker gives its flock back.
	timeout, cancel := context.WithTimeout(chordctx.Background(), 200*time.Millisecond)
	defer cancel()
	if lock, err := lockAt(loc, timeout); err == nil {
		_ = lock.Release()
		t.Fatal("lockAt succeeded while legacy holder accepted")
	}
	state, err := lockStateAt(loc, chordctx.Background())
	if err != nil || state != ProcessLockFree {
		t.Fatalf("lockStateAt after aborted legacy wait = %q, %v; want free, nil", state, err)
	}

	// Taker acquires once legacy holder closes.
	var taken atomic.Bool
	takenCh := make(chan *ProcessLockHandle, 1)
	go func() {
		l, err := lockAt(loc, chordctx.Background())
		if err != nil {
			t.Error(err)
		}
		taken.Store(true)
		takenCh <- l
	}()
	time.Sleep(100 * time.Millisecond)
	if taken.Load() {
		t.Fatal("taker acquired while legacy holder still alive")
	}
	_ = legacyLn.Close()
	legacyConns.Lock()
	for _, c := range accepted {
		_ = c.Close()
	}
	accepted = nil
	legacyConns.Unlock()

	got := <-takenCh
	if err := got.Release(); err != nil {
		t.Fatal(err)
	}
}
