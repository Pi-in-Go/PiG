package base

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/chord/nextnode/workers"
)

func shortTempDir(t *testing.T, prefix string) string {
	t.Helper()
	// Use /tmp on Unix so socket paths stay well below macOS's 103-byte limit.
	baseDir := os.TempDir()
	if runtime.GOOS != "windows" {
		if _, err := os.Stat("/tmp"); err == nil {
			baseDir = "/tmp"
		}
	}
	dir, err := os.MkdirTemp(baseDir, prefix)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func staleSocketAt(t *testing.T, path string) {
	t.Helper()
	_ = os.Remove(path)
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatalf("create stale socket: %v", err)
	}
	if uln, ok := ln.(*net.UnixListener); ok {
		uln.SetUnlinkOnClose(false)
	}
	_ = ln.Close()
}

// Ports apps/p4/test/local-socket.test.ts:47
func TestLocalSocketSingleHolderAndRelease(t *testing.T) {
	dir := shortTempDir(t, "p4-sock-")
	path := filepath.Join(dir, "server.sock")
	ctx := context.Background()

	first, err := TakeSocket(path, ctx, func(req any) (any, error) {
		return map[string]any{"echo": req}, nil
	})
	if err != nil {
		t.Fatalf("TakeSocket first: %v", err)
	}
	if first.Kind != TakeTaken {
		t.Fatalf("expected taken, got %s", first.Kind)
	}
	defer first.Socket.Release()

	second, err := TakeSocket(path, ctx, nil)
	if err != nil {
		t.Fatalf("TakeSocket while held: %v", err)
	}
	if second.Kind != TakeHeld {
		t.Fatalf("expected held, got %s", second.Kind)
	}

	reply, err := Exchange(path, map[string]any{"kind": "status"}, AskTimeout)
	if err != nil {
		t.Fatalf("Exchange: %v", err)
	}
	if reply.Kind != ReplyAnswered {
		t.Fatalf("expected answered, got %s", reply.Kind)
	}
	ansMap, _ := reply.Answer.(map[string]any)
	echoMap, _ := ansMap["echo"].(map[string]any)
	if echoMap["kind"] != "status" {
		t.Fatalf("unexpected echo: %#v", reply.Answer)
	}

	if err := first.Socket.Release(); err != nil {
		t.Fatalf("Release: %v", err)
	}
	after, err := Exchange(path, map[string]any{"kind": "status"}, AskTimeout)
	if err != nil || after.Kind != ReplyNone {
		t.Fatalf("expected ReplyNone after release, got (%v, %v)", after, err)
	}

	third, err := TakeSocket(path, ctx, nil)
	if err != nil || third.Kind != TakeTaken {
		t.Fatalf("expected retake after release, got (%v, %v)", third, err)
	}
	_ = third.Socket.Release()

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected empty dir after release, found %d entries", len(entries))
	}
}

// Ports apps/p4/test/local-socket.test.ts:65 (D8 concurrent takeover of stale socket)
func TestLocalSocketConcurrentStaleTakeover(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX atomic rename takeover test")
	}
	dir := shortTempDir(t, "p4-sock-")
	path := filepath.Join(dir, "server.sock")
	ctx := context.Background()

	for round := 0; round < 15; round++ {
		staleSocketAt(t, path)
		const racers = 4
		results := make([]Taken, racers)
		errs := make([]error, racers)
		var wg sync.WaitGroup
		for i := 0; i < racers; i++ {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				results[idx], errs[idx] = TakeSocket(path, ctx, func(_ any) (any, error) {
					return idx, nil
				})
			}(i)
		}
		wg.Wait()

		var winners []HeldSocket
		for i := 0; i < racers; i++ {
			if errs[i] != nil {
				t.Fatalf("round %d racer %d error: %v", round, i, errs[i])
			}
			if results[i].Kind == TakeTaken {
				winners = append(winners, results[i].Socket)
			}
		}
		if len(winners) != 1 {
			for _, w := range winners {
				_ = w.Release()
			}
			t.Fatalf("round %d: expected exactly 1 winner, got %d", round, len(winners))
		}
		rep, err := Exchange(path, map[string]any{}, AskTimeout)
		if err != nil || rep.Kind != ReplyAnswered {
			_ = winners[0].Release()
			t.Fatalf("round %d: winner did not answer: (%v, %v)", round, rep, err)
		}
		_ = winners[0].Release()
	}
}

// Ports apps/p4/test/local-socket.test.ts:80
func TestLocalSocketReleaseRemovesOnlyOwnInode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX inode check")
	}
	dir := shortTempDir(t, "p4-sock-")
	path := filepath.Join(dir, "server.sock")
	ctx := context.Background()

	first, err := TakeSocket(path, ctx, func(_ any) (any, error) { return "first", nil })
	if err != nil || first.Kind != TakeTaken {
		t.Fatalf("first take: (%v, %v)", first, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	second, err := TakeSocket(path, ctx, func(_ any) (any, error) { return "second", nil })
	if err != nil || second.Kind != TakeTaken {
		t.Fatalf("second take: (%v, %v)", second, err)
	}
	defer second.Socket.Release()

	// Releasing first must not remove second's socket file.
	_ = first.Socket.Release()
	rep, err := Exchange(path, map[string]any{}, AskTimeout)
	if err != nil || rep.Kind != ReplyAnswered || rep.Answer != "second" {
		t.Fatalf("expected second still answering, got (%v, %v)", rep, err)
	}
	_ = second.Socket.Release()
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected socket removed after second release, err=%v", err)
	}
}

// Ports apps/p4/test/local-socket.test.ts:94
func TestLocalSocketRefusesRegularFile(t *testing.T) {
	dir := shortTempDir(t, "p4-sock-")
	path := filepath.Join(dir, "server.sock")
	if err := os.WriteFile(path, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := TakeSocket(path, context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "is not a socket") {
		t.Fatalf("expected 'is not a socket' error, got %v", err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || entries[0].Name() != "server.sock" {
		t.Fatalf("expected original file left untouched, got %v", entries)
	}
}

// Ports apps/p4/test/local-socket.test.ts:103
func TestLocalSocketCancelWhileWaitingForGuard(t *testing.T) {
	dir := shortTempDir(t, "p4-sock-")
	path := filepath.Join(dir, "server.sock")

	guard, err := workers.ProcessLock("p4-socket:"+path, context.Background())
	if err != nil {
		t.Fatalf("ProcessLock: %v", err)
	}
	defer guard.Release()

	cancellable, cancel := context.WithCancelCause(context.Background())
	errCh := make(chan error, 1)
	go func() {
		_, err := TakeSocket(path, cancellable, nil)
		errCh <- err
	}()
	time.Sleep(50 * time.Millisecond)
	cancel(errors.New("gave up"))

	select {
	case err := <-errCh:
		if err == nil || !strings.Contains(err.Error(), "gave up") {
			t.Fatalf("expected 'gave up' error, got %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("TakeSocket did not abort on context cancel")
	}

	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatalf("expected no temp socket left behind, found %d", len(entries))
	}
}

// A Windows pipe need not buffer writes. Read the complete request before sending even a deliberately malformed or partial reply, as the real holder does.
func answerRawRequest(t *testing.T, ln net.Listener, reply func(net.Conn) error) {
	t.Helper()
	done := make(chan error, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			done <- err
			return
		}
		line, err := bufio.NewReader(c).ReadString('\n')
		if err == nil && line != "{}\n" {
			err = fmt.Errorf("unexpected request: %q", line)
		}
		if err == nil {
			err = reply(c)
		}
		done <- errors.Join(err, c.Close())
	}()
	t.Cleanup(func() {
		if err := <-done; err != nil {
			t.Errorf("raw socket holder: %v", err)
		}
	})
}

// Ports apps/p4/test/local-socket.test.ts:127,143,150,178,190
func TestLocalSocketExchangeEdgeCases(t *testing.T) {
	dir := shortTempDir(t, "p4-sock-")
	ctx := context.Background()

	// Non-JSON answer from handler returns failed answer and holder continues.
	path1 := filepath.Join(dir, "nonjson.sock")
	calls := 0
	taken1, err := TakeSocket(path1, ctx, func(_ any) (any, error) {
		calls++
		if calls == 1 {
			return make(chan int), nil // unmarshalable to JSON
		}
		return "fine", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer taken1.Socket.Release()

	rep1, err := Exchange(path1, map[string]any{}, AskTimeout)
	if err != nil || rep1.Kind != ReplyAnswered {
		t.Fatalf("expected answered failed payload, got (%v, %v)", rep1, err)
	}
	m, _ := rep1.Answer.(map[string]any)
	if m["kind"] != "failed" || !strings.Contains(fmt.Sprint(m["error"]), "no JSON") {
		t.Fatalf("unexpected failed answer: %#v", m)
	}
	rep2, err := Exchange(path1, map[string]any{}, AskTimeout)
	if err != nil || rep2.Kind != ReplyAnswered || rep2.Answer != "fine" {
		t.Fatalf("holder should continue after non-JSON answer, got (%v, %v)", rep2, err)
	}

	// Raw holder sending invalid JSON -> Exchange returns error matching "answered no JSON".
	path2 := filepath.Join(dir, "badraw.sock")
	ln2, err := listenRawHolder(path2)
	if err != nil {
		t.Fatal(err)
	}
	defer ln2.Close()
	answerRawRequest(t, ln2, func(c net.Conn) error {
		_, err := c.Write([]byte("not json\n"))
		return err
	})
	if _, err := Exchange(path2, map[string]any{}, AskTimeout); err == nil || !strings.Contains(err.Error(), "answered no JSON") {
		t.Fatalf("expected 'answered no JSON' error, got %v", err)
	}

	// UTF-8 multi-byte character split across chunks stays intact.
	path3 := filepath.Join(dir, "utf8.sock")
	ln3, err := listenRawHolder(path3)
	if err != nil {
		t.Fatal(err)
	}
	defer ln3.Close()
	rawLine, _ := json.Marshal("Grüße")
	rawLine = append(rawLine, '\n')
	answerRawRequest(t, ln3, func(c net.Conn) error {
		if _, err := c.Write(rawLine[:4]); err != nil {
			return err
		}
		time.Sleep(15 * time.Millisecond)
		_, err := c.Write(rawLine[4:])
		return err
	})
	rep3, err := Exchange(path3, map[string]any{}, AskTimeout)
	if err != nil || rep3.Kind != ReplyAnswered || rep3.Answer != "Grüße" {
		t.Fatalf("expected Grüße across split reads, got (%v, %v)", rep3, err)
	}

	// Silent holder vs no holder, including 0ms timeout clamped to 1ms.
	silentDir := shortTempDir(t, "p4-sil-")
	silent, err := TakeSocket(ServerSocketPath(silentDir), ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []time.Duration{0, 50 * time.Millisecond} {
		rep, err := AskServer(silentDir, ServerRequest{Kind: "status"}, d)
		if err != nil || rep.Kind != ReplySilent {
			t.Fatalf("timeout %v: expected ReplySilent, got (%v, %v)", d, rep, err)
		}
	}
	_ = silent.Socket.Release()
	noneRep, err := AskServer(silentDir, ServerRequest{Kind: "status"}, 50*time.Millisecond)
	if err != nil || noneRep.Kind != ReplyNone {
		t.Fatalf("expected ReplyNone after release, got (%v, %v)", noneRep, err)
	}

	// Overall deadline respected even when holder trickles bytes without newline.
	path4 := filepath.Join(dir, "trickle.sock")
	ln4, err := listenRawHolder(path4)
	if err != nil {
		t.Fatal(err)
	}
	defer ln4.Close()
	answerRawRequest(t, ln4, func(c net.Conn) error {
		for range 40 {
			if _, err := c.Write([]byte(" ")); err != nil {
				return nil // Exchange closes the connection at its deadline.
			}
			time.Sleep(10 * time.Millisecond)
		}
		return nil
	})
	start := time.Now()
	trickleRep, err := Exchange(path4, map[string]any{}, 100*time.Millisecond)
	if err != nil || trickleRep.Kind != ReplySilent {
		t.Fatalf("expected ReplySilent on trickling holder, got (%v, %v)", trickleRep, err)
	}
	if time.Since(start) > time.Second {
		t.Fatalf("overall deadline was not respected: took %v", time.Since(start))
	}
}
