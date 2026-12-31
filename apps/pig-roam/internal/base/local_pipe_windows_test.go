//go:build windows

// SPDX-License-Identifier: MIT

package base

import (
	"bufio"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Microsoft/go-winio"
)

func TestWindowsPipeFirstHolderReleaseAndRetake(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "server.sock")
	ctx := context.Background()

	first, err := TakeSocket(path, ctx, func(req any) (any, error) {
		return map[string]any{"holder": "first", "echo": req}, nil
	})
	if err != nil {
		t.Fatalf("TakeSocket first: %v", err)
	}
	if first.Kind != TakeTaken {
		t.Fatalf("first.Kind = %s, want %s", first.Kind, TakeTaken)
	}
	t.Cleanup(func() { _ = first.Socket.Release() })

	key1, err := readPipeKey(path)
	if err != nil || len(key1) != 64 {
		t.Fatalf("readPipeKey(first) = (%q, %v), want 64-char key", key1, err)
	}

	// Second taker while first holds the pipe gets TakeHeld.
	contender, err := TakeSocket(path, ctx, nil)
	if err != nil {
		t.Fatalf("TakeSocket while held: %v", err)
	}
	if contender.Kind != TakeHeld {
		t.Fatalf("contender.Kind = %s, want %s", contender.Kind, TakeHeld)
	}

	reply, err := Exchange(path, map[string]any{"kind": "status"}, AskTimeout)
	if err != nil || reply.Kind != ReplyAnswered {
		t.Fatalf("Exchange(first) = (%#v, %v), want answered", reply, err)
	}
	ansMap, _ := reply.Answer.(map[string]any)
	if ansMap["holder"] != "first" {
		t.Fatalf("unexpected answer from first holder: %#v", reply.Answer)
	}

	// Release frees the pipe and removes its key file.
	if err := first.Socket.Release(); err != nil {
		t.Fatalf("first.Release: %v", err)
	}
	afterKey, err := readPipeKey(path)
	if err != nil || afterKey != "" {
		t.Fatalf("readPipeKey after release = (%q, %v), want empty", afterKey, err)
	}
	noneReply, err := Exchange(path, map[string]any{"kind": "status"}, AskTimeout)
	if err != nil || noneReply.Kind != ReplyNone {
		t.Fatalf("Exchange after release = (%#v, %v), want ReplyNone", noneReply, err)
	}

	// Retake writes a fresh key and answers.
	second, err := TakeSocket(path, ctx, func(_ any) (any, error) {
		return "second", nil
	})
	if err != nil || second.Kind != TakeTaken {
		t.Fatalf("retake = (%#v, %v), want taken", second, err)
	}
	t.Cleanup(func() { _ = second.Socket.Release() })

	key2, err := readPipeKey(path)
	if err != nil || len(key2) != 64 || key2 == key1 {
		t.Fatalf("readPipeKey(second) = (%q, %v), want new 64-char key != %q", key2, err, key1)
	}
	reply2, err := Exchange(path, map[string]any{}, AskTimeout)
	if err != nil || reply2.Kind != ReplyAnswered || reply2.Answer != "second" {
		t.Fatalf("Exchange(second) = (%#v, %v), want \"second\"", reply2, err)
	}
}

func TestWindowsPipeScopeAndNameSeparation(t *testing.T) {
	dirA := t.TempDir()
	dirB := t.TempDir()
	ctx := context.Background()

	srvA := ServerSocketPath(dirA)
	supA := SupervisorSocketPath(dirA)
	srvB := ServerSocketPath(dirB)

	hSrvA, err := TakeSocket(srvA, ctx, func(_ any) (any, error) { return "srvA", nil })
	if err != nil || hSrvA.Kind != TakeTaken {
		t.Fatalf("TakeSocket(srvA) = (%#v, %v)", hSrvA, err)
	}
	t.Cleanup(func() { _ = hSrvA.Socket.Release() })

	hSupA, err := TakeSocket(supA, ctx, func(_ any) (any, error) { return "supA", nil })
	if err != nil || hSupA.Kind != TakeTaken {
		t.Fatalf("TakeSocket(supA) = (%#v, %v)", hSupA, err)
	}
	t.Cleanup(func() { _ = hSupA.Socket.Release() })

	hSrvB, err := TakeSocket(srvB, ctx, func(_ any) (any, error) { return "srvB", nil })
	if err != nil || hSrvB.Kind != TakeTaken {
		t.Fatalf("TakeSocket(srvB) = (%#v, %v)", hSrvB, err)
	}
	t.Cleanup(func() { _ = hSrvB.Socket.Release() })

	for _, tc := range []struct {
		path string
		want string
	}{
		{srvA, "srvA"},
		{supA, "supA"},
		{srvB, "srvB"},
	} {
		rep, err := Exchange(tc.path, map[string]any{}, AskTimeout)
		if err != nil || rep.Kind != ReplyAnswered || rep.Answer != tc.want {
			t.Fatalf("Exchange(%s) = (%#v, %v), want %q", tc.path, rep, err, tc.want)
		}
	}
}

func TestWindowsPipeUppercasePathMatchesHolder(t *testing.T) {
	dir := t.TempDir()
	lowerPath := filepath.Join(dir, "server.sock")
	upperPath := strings.ToUpper(lowerPath)
	ctx := context.Background()

	if pipeOf(upperPath) != pipeOf(lowerPath) {
		t.Fatalf("pipeOf differs by case: %q vs %q", pipeOf(upperPath), pipeOf(lowerPath))
	}

	taken, err := TakeSocket(lowerPath, ctx, func(_ any) (any, error) {
		return "matched", nil
	})
	if err != nil || taken.Kind != TakeTaken {
		t.Fatalf("TakeSocket(lowerPath) = (%#v, %v)", taken, err)
	}
	t.Cleanup(func() { _ = taken.Socket.Release() })

	contender, err := TakeSocket(upperPath, ctx, nil)
	if err != nil || contender.Kind != TakeHeld {
		t.Fatalf("TakeSocket(upperPath) = (%#v, %v), want TakeHeld", contender, err)
	}

	rep, err := Exchange(upperPath, map[string]any{"kind": "status"}, AskTimeout)
	if err != nil || rep.Kind != ReplyAnswered || rep.Answer != "matched" {
		t.Fatalf("Exchange(upperPath) = (%#v, %v), want \"matched\"", rep, err)
	}
}

func TestWindowsPipeLongPathStartAndAsk(t *testing.T) {
	longDir := filepath.Join(
		t.TempDir(),
		strings.Repeat("a", 30),
		strings.Repeat("b", 30),
		strings.Repeat("c", 30),
	)
	if err := os.MkdirAll(longDir, 0o700); err != nil {
		t.Fatalf("MkdirAll(longDir): %v", err)
	}
	sockPath := ServerSocketPath(longDir)
	if len(sockPath) <= MaxSocketPathBytes {
		t.Fatalf("expected long path > %d bytes, got %d (%q)", MaxSocketPathBytes, len(sockPath), sockPath)
	}
	if err := CheckSocketPaths(longDir); err != nil {
		t.Fatalf("CheckSocketPaths(longDir) unexpected error: %v", err)
	}

	taken, err := TakeSocket(sockPath, context.Background(), func(_ any) (any, error) {
		return map[string]any{
			"kind":      "running",
			"pid":       4321,
			"workers":   []int{5678},
			"port":      8799,
			"version":   "1.0.0",
			"startedAt": 1000,
		}, nil
	})
	if err != nil || taken.Kind != TakeTaken {
		t.Fatalf("TakeSocket(longDir) = (%#v, %v)", taken, err)
	}
	t.Cleanup(func() { _ = taken.Socket.Release() })

	rawRep, err := Exchange(sockPath, ServerRequest{Kind: "status"}, AskTimeout)
	if err != nil || rawRep.Kind != ReplyAnswered {
		t.Fatalf("Exchange(longDir) = (%#v, %v), want answered", rawRep, err)
	}

	srvRep, err := AskServer(longDir, ServerRequest{Kind: "status"}, AskTimeout)
	if err != nil || srvRep.Kind != ReplyAnswered {
		t.Fatalf("AskServer(longDir) = (%#v, %v), want answered", srvRep, err)
	}
	if srvRep.Answer.Kind != "running" || srvRep.Answer.PID != 4321 || srvRep.Answer.Port != 8799 {
		t.Fatalf("unexpected ServerAnswer: %#v", srvRep.Answer)
	}

	if err := taken.Socket.Release(); err != nil {
		t.Fatalf("Release(longDir): %v", err)
	}
	after, err := AskServer(longDir, ServerRequest{Kind: "status"}, AskTimeout)
	if err != nil || after.Kind != ReplyNone {
		t.Fatalf("AskServer after release = (%#v, %v), want ReplyNone", after, err)
	}
}

func TestWindowsPipeUnprovenHolderReceivesNoJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "server.sock")

	ln, err := winio.ListenPipe(pipeOf(path), nil)
	if err != nil {
		t.Fatalf("winio.ListenPipe: %v", err)
	}

	var (
		mu       sync.Mutex
		received []string
		wg       sync.WaitGroup
	)
	wg.Go(func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			wg.Go(func() {
				defer c.Close()
				_ = c.SetDeadline(time.Now().Add(2 * time.Second))
				r := bufio.NewReader(c)
				first, err := r.ReadString('\n')
				if err != nil {
					return
				}
				mu.Lock()
				received = append(received, strings.TrimSuffix(first, "\n"))
				mu.Unlock()

				// Answer with a bogus proof.
				_, _ = c.Write([]byte(strings.Repeat("0", 64) + "\n"))

				// Drain any further data to detect whether the client leaked JSON.
				rest, _ := io.ReadAll(r)
				if len(rest) > 0 {
					mu.Lock()
					received = append(received, string(rest))
					mu.Unlock()
				}
			})
		}
	})
	closeListener := sync.OnceFunc(func() {
		_ = ln.Close()
		wg.Wait()
	})
	t.Cleanup(closeListener)

	if err := os.WriteFile(filepath.Join(dir, "server.key"), []byte(strings.Repeat("a", 64)), 0o600); err != nil {
		t.Fatalf("write synthetic key: %v", err)
	}

	taken, err := TakeSocket(path, context.Background(), nil)
	if err != nil || taken.Kind != TakeHeld {
		t.Fatalf("TakeSocket while unproven holder listens = (%#v, %v), want TakeHeld", taken, err)
	}

	rep, err := Exchange(path, map[string]any{"kind": "command", "name": "synthetic-secret"}, AskTimeout)
	if err != nil {
		t.Fatalf("Exchange(unproven): %v", err)
	}
	if rep.Kind != ReplyUnproven {
		t.Fatalf("Exchange(unproven).Kind = %s, want %s", rep.Kind, ReplyUnproven)
	}

	closeListener()

	mu.Lock()
	lines := append([]string(nil), received...)
	mu.Unlock()

	if len(lines) != 2 {
		t.Fatalf("expected 2 nonce attempts from unproven exchange, got %d: %#v", len(lines), lines)
	}
	if lines[0] == lines[1] {
		t.Fatal("reused a nonce after a rejected proof")
	}
	for i, line := range lines {
		if !validNonce(line) {
			t.Fatalf("line %d sent to unproven holder was not a valid nonce: %q", i, line)
		}
		if strings.Contains(line, "synthetic-secret") || strings.Contains(line, "{") {
			t.Fatalf("JSON request leaked to unproven holder in line %d: %q", i, line)
		}
	}
}

func TestWindowsPipeServerRejectsNonNonceFirstLine(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "server.sock")

	taken, err := TakeSocket(path, context.Background(), func(_ any) (any, error) {
		return "answer", nil
	})
	if err != nil || taken.Kind != TakeTaken {
		t.Fatalf("TakeSocket = (%#v, %v)", taken, err)
	}
	t.Cleanup(func() { _ = taken.Socket.Release() })

	timeout := 2 * time.Second
	conn, err := winio.DialPipe(pipeOf(path), &timeout)
	if err != nil {
		t.Fatalf("DialPipe: %v", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))

	if _, err := conn.Write([]byte("{\"kind\":\"status\"}\n")); err != nil {
		t.Fatalf("write non-nonce: %v", err)
	}
	said, _ := io.ReadAll(conn)
	if len(said) != 0 {
		t.Fatalf("server wrote %q to non-nonce client, want nothing", string(said))
	}
}
