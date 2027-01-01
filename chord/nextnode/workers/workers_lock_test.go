package workers

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	chordctx "github.com/Pi-in-Go/PiG/chord/context"
)

// pi: packages/chord/src/node/workers/lock.ts
// Ports packages/chord/test/node/workers/lock.test.ts: one holder at a time, a waiter taking the lock when the
// holder releases it (told by its connection's close, no polling), a waiter's abort, ProcessLockState, a holder's death,
// a stopped or busy holder, racing takes, the location, children, and on macOS and the BSDs the lock directory and the
// legacy check (decision "Process locks are kernel locks on macOS and the BSDs").

const lockHolderEnv = "CHORD_LOCK_HOLDER_MODE"

func init() {
	mode := os.Getenv(lockHolderEnv)
	if mode == "" {
		return
	}
	runLockHolderSubprocess(mode)
	os.Exit(0)
}

func runLockHolderSubprocess(mode string) {
	name := os.Getenv("CHORD_LOCK_HOLDER_NAME")
	switch mode {
	case "stay":
		lock, err := ProcessLock(name, chordctx.Background())
		if err != nil {
			fmt.Fprintf(os.Stderr, "lock holder stay: %v\n", err)
			os.Exit(1)
		}
		_ = lock
		fmt.Println("held")
		select {}
	case "exit":
		_, err := ProcessLock(name, chordctx.Background())
		if err != nil {
			fmt.Fprintf(os.Stderr, "lock holder exit: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("held")
		exitProcess(0)
	case "flock-exit":
		base := os.Getenv("CHORD_LOCK_HOLDER_BASE")
		lockDir := os.Getenv("CHORD_LOCK_HOLDER_DIR")
		sock := os.Getenv("CHORD_LOCK_HOLDER_SOCK")
		loc := lockLocation{kind: lockFlock, base: base, directory: lockDir, address: sock}
		_, err := lockAt(loc, chordctx.Background())
		if err != nil {
			fmt.Fprintf(os.Stderr, "lock holder flock-exit: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("held")
		exitProcess(0)
	case "children":
		lock, err := ProcessLock(name, chordctx.Background())
		if err != nil {
			fmt.Fprintf(os.Stderr, "lock holder children: %v\n", err)
			os.Exit(1)
		}
		_ = lock
		fmt.Println("held")
		exe, err := os.Executable()
		if err != nil {
			fmt.Fprintf(os.Stderr, "lock holder exe: %v\n", err)
			os.Exit(1)
		}
		c1 := exec.Command(exe)
		c1.Env = append(os.Environ(), lockHolderEnv+"=idle")
		c2 := exec.Command(exe)
		c2.Env = append(os.Environ(), lockHolderEnv+"=idle")
		if err := c1.Start(); err != nil {
			fmt.Fprintf(os.Stderr, "lock holder c1: %v\n", err)
			os.Exit(1)
		}
		if err := c2.Start(); err != nil {
			fmt.Fprintf(os.Stderr, "lock holder c2: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("children %d %d\n", c1.Process.Pid, c2.Process.Pid)
		select {}
	case "idle":
		select {}
	case "cycle":
		takes, _ := strconv.Atoi(os.Getenv("CHORD_LOCK_HOLDER_TAKES"))
		marker := os.Getenv("CHORD_LOCK_HOLDER_MARKER")
		socket := os.Getenv("CHORD_LOCK_HOLDER_SOCKET")
		lock, err := ProcessLock(name, chordctx.Background())
		if err != nil {
			fmt.Fprintf(os.Stderr, "lock holder cycle: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("held")
		failures := 0
		for range takes {
			if err := lock.Release(); err != nil {
				failures++
			}
			lock, err = ProcessLock(name, chordctx.Background())
			if err != nil {
				failures++
				continue
			}
			if socket != "" {
				if _, err := os.Stat(socket); err != nil {
					failures++
				}
			}
			f, err := os.OpenFile(marker, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
			if err != nil {
				failures++
				continue
			}
			_ = f.Close()
			runtime.Gosched()
			_ = os.Remove(marker)
		}
		if lock != nil {
			_ = lock.Release()
		}
		fmt.Printf("cycled %d\n", failures)
	default:
		fmt.Fprintf(os.Stderr, "unknown lock holder mode %q\n", mode)
		os.Exit(2)
	}
}

type spawnedHolder struct {
	cmd   *exec.Cmd
	lines *bufio.Scanner
}

func (s *spawnedHolder) next(t *testing.T) string {
	t.Helper()
	if !s.lines.Scan() {
		t.Fatalf("holder exited before next line: %v", s.lines.Err())
	}
	return s.lines.Text()
}

func spawnLockHolder(t *testing.T, name, mode string, extraEnv []string, customEnv []string) *spawnedHolder {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe)
	if customEnv != nil {
		cmd.Env = append([]string(nil), customEnv...)
	} else {
		cmd.Env = os.Environ()
	}
	cmd.Env = append(cmd.Env, lockHolderEnv+"="+mode, "CHORD_LOCK_HOLDER_NAME="+name)
	cmd.Env = append(cmd.Env, extraEnv...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	})
	h := &spawnedHolder{cmd: cmd, lines: bufio.NewScanner(stdout)}
	if got := h.next(t); got != "held" {
		t.Fatalf("holder first line = %q, want held", got)
	}
	return h
}

func killHolder(t *testing.T, h *spawnedHolder, sig os.Signal) {
	t.Helper()
	if err := h.cmd.Process.Signal(sig); err != nil {
		t.Fatal(err)
	}
	_ = h.cmd.Wait()
}

var lockNameSeq atomic.Int64

func testLockName(what string) string {
	return fmt.Sprintf("chord-test-lock-%s-%d-%d-%d", what, os.Getpid(), time.Now().UnixNano(), lockNameSeq.Add(1))
}

// cleanupLockName registers a t.Cleanup that takes and releases name so macOS/BSD flock lock directories left
// behind by killed holders are removed after the test.
func cleanupLockName(t *testing.T, name string) {
	t.Helper()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(chordctx.Background(), 5*time.Second)
		defer cancel()
		if lock, err := ProcessLock(name, ctx); err == nil {
			_ = lock.Release()
		}
	})
}

func TestProcessLockMakesASecondTakerWaitUntilTheHolderReleasesThenTakesIt(t *testing.T) {
	name := testLockName("basic")
	first, err := ProcessLock(name, chordctx.Background())
	if err != nil {
		t.Fatal(err)
	}
	var taken atomic.Bool
	secondResult := make(chan *ProcessLockHandle, 1)
	go func() {
		lock, err := ProcessLock(name, chordctx.Background())
		if err != nil {
			t.Error(err)
		}
		taken.Store(true)
		secondResult <- lock
	}()
	time.Sleep(100 * time.Millisecond)
	if taken.Load() {
		t.Fatal("the second taker took a held lock")
	}
	released := time.Now()
	if err := first.Release(); err != nil {
		t.Fatal(err)
	}
	firstReleased := time.Now()
	second := <-secondResult
	secondTaken := time.Now()
	if err := second.Release(); err != nil {
		t.Fatal(err)
	}
	if !taken.Load() {
		t.Fatal("the second taker never took the lock")
	}
	if elapsed := time.Since(released); elapsed >= 100*time.Millisecond {
		t.Fatalf("lock handoff and release took %v, want under 100ms (first release %v, wait for second %v, second release %v)", elapsed, firstReleased.Sub(released), secondTaken.Sub(firstReleased), elapsed-secondTaken.Sub(released))
	}
}

func TestProcessLockStopsWaitingWhenTheWaitersContextAborts(t *testing.T) {
	name := testLockName("abort")
	held, err := ProcessLock(name, chordctx.Background())
	if err != nil {
		t.Fatal(err)
	}
	abort, cancel := chordctx.WithCancel(chordctx.Background())
	var waiting sync.WaitGroup
	var failure error
	waiting.Go(func() {
		_, failure = ProcessLock(name, abort)
	})
	cancel(errors.New("gave up"))
	waiting.Wait()
	if failure == nil || failure.Error() != "gave up" {
		t.Fatalf("aborted wait = %v, want the abort's reason %q", failure, "gave up")
	}
	if err := held.Release(); err != nil {
		t.Fatal(err)
	}
	again, err := ProcessLock(name, chordctx.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := again.Release(); err != nil {
		t.Fatal(err)
	}
}

// Ports lock.test.ts "releases once however often it is asked".
func TestProcessLockReleasesOnceHoweverOftenItIsAsked(t *testing.T) {
	name := testLockName("twice")
	lock, err := ProcessLock(name, chordctx.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := lock.Release(); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(os.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if err := lock.Release(); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Stat(); err != nil {
		t.Fatalf("descriptor opened after first release failed stat after second release: %v", err)
	}
}

// A holder's Release returns after a waiter's abort, even when a pending pipe connection ends during Close.
func TestProcessLockReleaseReturnsAfterAWaitersAbortEveryTime(t *testing.T) {
	for round := range 2000 {
		name := fmt.Sprintf("chord-test-lock-rounds-%d-%d-%d", os.Getpid(), time.Now().UnixNano(), round)
		held, err := ProcessLock(name, chordctx.Background())
		if err != nil {
			t.Fatal(err)
		}
		abort, cancel := chordctx.WithCancel(chordctx.Background())
		var waiting sync.WaitGroup
		waiting.Go(func() { _, _ = ProcessLock(name, abort) })
		// The abort comes at every stage of the waiter's dial.
		time.Sleep(time.Duration(round%40) * 25 * time.Microsecond)
		cancel(errors.New("gave up"))
		waiting.Wait()
		released := make(chan error, 1)
		go func() { released <- held.Release() }()
		select {
		case err := <-released:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("round %d: Release did not return", round)
		}
	}
}

// A waiter that gives up (or dies) closes its connection: the holder forgets it then (`socket.once("close", () =>
// waiters.delete(socket))`), not at its own release.
func TestProcessLockForgetsAWaiterWhoseConnectionClosedBeforeItsOwnRelease(t *testing.T) {
	name := testLockName("forget")
	held, err := ProcessLock(name, chordctx.Background())
	if err != nil {
		t.Fatal(err)
	}
	waiters := func() int {
		held.mu.Lock()
		defer held.mu.Unlock()
		return len(held.waiters)
	}
	abort, cancel := chordctx.WithCancel(chordctx.Background())
	var waiting sync.WaitGroup
	waiting.Go(func() { _, _ = ProcessLock(name, abort) })
	until(t, func() bool { return waiters() == 1 })
	cancel(errors.New("gave up"))
	waiting.Wait()
	until(t, func() bool { return waiters() == 0 }, 2_000)
	if err := held.Release(); err != nil {
		t.Fatal(err)
	}
}

// Ports lock.test.ts "processLockState: reads free before a take and after the release, held meanwhile in this process and in another".
func TestProcessLockStateReadsFreeBeforeTakeAndAfterReleaseHeldMeanwhileInThisAndAnotherProcess(t *testing.T) {
	name := testLockName("state")
	cleanupLockName(t, name)
	state, err := ProcessLockState(name, chordctx.Background())
	if err != nil || state != ProcessLockFree {
		t.Fatalf("ProcessLockState before take = %q, %v; want %q, nil", state, err, ProcessLockFree)
	}
	lock, err := ProcessLock(name, chordctx.Background())
	if err != nil {
		t.Fatal(err)
	}
	state, err = ProcessLockState(name, chordctx.Background())
	if err != nil || state != ProcessLockHeld {
		t.Fatalf("ProcessLockState while held = %q, %v; want %q, nil", state, err, ProcessLockHeld)
	}
	if err := lock.Release(); err != nil {
		t.Fatal(err)
	}
	state, err = ProcessLockState(name, chordctx.Background())
	if err != nil || state != ProcessLockFree {
		t.Fatalf("ProcessLockState after release = %q, %v; want %q, nil", state, err, ProcessLockFree)
	}
	other := spawnLockHolder(t, name, "stay", nil, nil)
	state, err = ProcessLockState(name, chordctx.Background())
	if err != nil || state != ProcessLockHeld {
		t.Fatalf("ProcessLockState while held by other = %q, %v; want %q, nil", state, err, ProcessLockHeld)
	}
	killHolder(t, other, os.Kill)
	state, err = ProcessLockState(name, chordctx.Background())
	if err != nil || state != ProcessLockFree {
		t.Fatalf("ProcessLockState after other killed = %q, %v; want %q, nil", state, err, ProcessLockFree)
	}
}

// Ports lock.test.ts "a holder's death: wakes the waiters already waiting when the holder dies".
func TestProcessLockHoldersDeathWakesWaiters(t *testing.T) {
	name := testLockName("wake")
	cleanupLockName(t, name)
	other := spawnLockHolder(t, name, "stay", nil, nil)
	type res struct {
		lock *ProcessLockHandle
		err  error
	}
	ch := make(chan res, 2)
	for range 2 {
		go func() {
			lock, err := ProcessLock(name, chordctx.Background())
			ch <- res{lock, err}
		}()
	}
	time.Sleep(150 * time.Millisecond)
	killHolder(t, other, os.Kill)
	first := <-ch
	if first.err != nil {
		t.Fatal(first.err)
	}
	if err := first.lock.Release(); err != nil {
		t.Fatal(err)
	}
	second := <-ch
	if second.err != nil {
		t.Fatal(second.err)
	}
	if err := second.lock.Release(); err != nil {
		t.Fatal(err)
	}
}

// Ports lock.test.ts "racing takes: never makes two holders, nor a holder its waiters cannot reach".
func TestProcessLockRacingTakesNeverMakeTwoHolders(t *testing.T) {
	name := testLockName("race")
	dir := t.TempDir()
	marker := filepath.Join(dir, "held")
	racers := make([]*spawnedHolder, 3)
	for i := range racers {
		racers[i] = spawnLockHolder(t, name, "cycle", []string{
			"CHORD_LOCK_HOLDER_TAKES=100",
			"CHORD_LOCK_HOLDER_MARKER=" + marker,
		}, nil)
	}
	done := make(chan struct{})
	var wg sync.WaitGroup
	results := make([]string, len(racers))
	for i, r := range racers {
		wg.Go(func() {
			results[i] = r.next(t)
		})
	}
	go func() {
		wg.Wait()
		close(done)
	}()
	probes := 0
	for {
		select {
		case <-done:
			goto finished
		default:
			state, err := ProcessLockState(name, chordctx.Background())
			if err != nil {
				t.Fatalf("ProcessLockState during race: %v", err)
			}
			if state != ProcessLockHeld && state != ProcessLockFree {
				t.Fatalf("unexpected state %q", state)
			}
			probes++
			time.Sleep(time.Millisecond)
		}
	}
finished:
	for i, got := range results {
		if got != "cycled 0" {
			t.Fatalf("racer %d = %q, want %q", i, got, "cycled 0")
		}
	}
	if probes == 0 {
		t.Fatal("expected at least one probe during racing takes")
	}
}

// Ports lock.test.ts "the location: is the same whatever the environment: a holder with another TMPDIR or empty env is seen and waited for".
func TestProcessLockLocationIsTheSameWhateverTheEnvironment(t *testing.T) {
	otherTmp := t.TempDir()
	cases := []struct {
		label string
		env   []string
	}{
		{"another TMPDIR", append(os.Environ(), "TMPDIR="+otherTmp+"/", "PATH=/nonexistent")},
		{"an empty environment", func() []string {
			if runtime.GOOS == "windows" {
				return []string{"SystemRoot=" + os.Getenv("SystemRoot")}
			}
			return []string{}
		}()},
	}
	for _, tc := range cases {
		t.Run(tc.label, func(t *testing.T) {
			name := testLockName("env-" + strings.ReplaceAll(tc.label, " ", "-"))
			cleanupLockName(t, name)
			other := spawnLockHolder(t, name, "stay", nil, tc.env)
			state, err := ProcessLockState(name, chordctx.Background())
			if err != nil || state != ProcessLockHeld {
				t.Fatalf("ProcessLockState = %q, %v; want %q, nil", state, err, ProcessLockHeld)
			}
			timeout, cancel := context.WithTimeout(chordctx.Background(), 200*time.Millisecond)
			defer cancel()
			if lock, err := ProcessLock(name, timeout); err == nil {
				_ = lock.Release()
				t.Fatal("ProcessLock succeeded while held by holder in different environment")
			}
			killHolder(t, other, os.Kill)
		})
	}
}

// shortLockDir is a fresh temporary directory under /tmp (os.TempDir on Windows) so Unix socket paths fit in sun_path (103 bytes).
func shortLockDir(t *testing.T) string {
	t.Helper()
	base := "/tmp"
	if runtime.GOOS == "windows" {
		base = os.TempDir()
	}
	dir, err := os.MkdirTemp(base, "chord-lock-file-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

// leaveSocketFile leaves a socket file at path as a holder killed without its exit hooks does: a listener that was
// closed without unlinking.
func leaveSocketFile(t *testing.T, path string) {
	t.Helper()
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	listener.(*net.UnixListener).SetUnlinkOnClose(false)
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
}

type blockingCloseListener struct {
	closeCalls   atomic.Int32
	closeEntered chan struct{}
	allowClose   chan struct{}
	closed       chan struct{}
	closeErr     error
}

func (l *blockingCloseListener) Accept() (net.Conn, error) {
	<-l.closed
	return nil, net.ErrClosed
}

func (l *blockingCloseListener) Close() error {
	if l.closeCalls.Add(1) == 1 {
		close(l.closeEntered)
		<-l.allowClose
		close(l.closed)
	}
	return l.closeErr
}

func (l *blockingCloseListener) Addr() net.Addr {
	return nil
}

func TestProcessLockConcurrentReleaseWaitsForFirstCloseAndSharesItsError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		wantErr := errors.New("listener close failed")
		listener := &blockingCloseListener{
			closeEntered: make(chan struct{}),
			allowClose:   make(chan struct{}),
			closed:       make(chan struct{}),
			closeErr:     wantErr,
		}
		lock := newLockHandle(listener, lockLocation{kind: lockAbstract}, -1)

		firstErr := make(chan error, 1)
		go func() {
			firstErr <- lock.Release()
		}()
		<-listener.closeEntered

		secondErr := make(chan error, 1)
		go func() {
			secondErr <- lock.Release()
		}()
		synctest.Wait()

		var gotSecond error
		var secondReturnedEarly bool
		select {
		case gotSecond = <-secondErr:
			secondReturnedEarly = true
		default:
		}

		close(listener.allowClose)
		gotFirst := <-firstErr
		if !secondReturnedEarly {
			gotSecond = <-secondErr
		}

		if secondReturnedEarly {
			t.Fatalf("second Release returned %v before first Close finished", gotSecond)
		}
		if !errors.Is(gotFirst, wantErr) {
			t.Fatalf("first Release = %v, want %v", gotFirst, wantErr)
		}
		if !errors.Is(gotSecond, wantErr) {
			t.Fatalf("second Release = %v, want %v", gotSecond, wantErr)
		}
		if got := listener.closeCalls.Load(); got != 1 {
			t.Fatalf("listener Close calls = %d, want 1", got)
		}
		if err := lock.Release(); !errors.Is(err, wantErr) {
			t.Fatalf("subsequent Release = %v, want %v", err, wantErr)
		}
		if got := listener.closeCalls.Load(); got != 1 {
			t.Fatalf("listener Close calls after subsequent Release = %d, want 1", got)
		}
	})
}
