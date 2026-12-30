// SPDX-License-Identifier: MIT

//go:build !windows

package env

// Tests for kept terminals client API (packages/env/src/terminal.ts, packages/env/test/kept-terminal.test.ts).

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/env/daemon"
)

type mockKeptEntry struct {
	scope      string
	id         string
	pid        int
	tag        any
	cols, rows int
	startedAt  int64
	baseOffset int64 // simulated oldest kept offset (bytes before this were evicted from ring)
	output     []byte
	exitCode   *int
	attached   map[uint32]bool
}

// runMockKeptPtyDaemon is an in-process mock daemon implementing hello.features=["keptPty"] and the kept terminal wire
// ops (pty with keep, ptyAttach, ptyList, ptyClose, ptyWrite, ptyResize, ptyForeground, cancel).
func runMockKeptPtyDaemon(input io.Reader, output io.Writer, token string) int {
	if _, err := fmt.Fprintf(output, "PI-ENV %s\n", token); err != nil {
		return 1
	}
	var (
		mu       sync.Mutex
		nextSeq  = 1
		entries  []*mockKeptEntry
		byKey    = map[string]*mockKeptEntry{}
		byReqID  = map[uint32]*mockKeptEntry{}
		writeOut = func(f *daemon.Frame) error {
			mu.Lock()
			defer mu.Unlock()
			return daemon.WriteFrame(output, f)
		}
	)
	keyOf := func(scope, id string) string { return scope + "\x00" + id }

	for {
		frame, err := daemon.ReadFrame(input)
		if err != nil || frame == nil {
			return 0
		}
		if frame.Kind == daemon.FrameCancel {
			mu.Lock()
			entry := byReqID[frame.ID]
			if entry != nil {
				delete(entry.attached, frame.ID)
				delete(byReqID, frame.ID)
			}
			mu.Unlock()
			_ = writeOut(&daemon.Frame{
				Kind: daemon.FrameError,
				ID:   frame.ID,
				JSON: daemon.Object{"code": "aborted", "message": "aborted"},
			})
			continue
		}
		if frame.Kind != daemon.FrameRequest {
			continue
		}
		obj, _ := frame.JSON.(daemon.Object)
		op, _ := obj["op"].(string)
		switch op {
		case "hello":
			_ = writeOut(&daemon.Frame{
				Kind: daemon.FrameResult,
				ID:   frame.ID,
				JSON: daemon.Object{
					"protocol": 1, "version": "1.9.1", "os": "linux", "arch": "x86_64",
					"home": "/", "separator": "/", "tmpdir": "/tmp", "cwd": "/",
					"driveCwds": daemon.Object{}, "pid": os.Getpid(),
					"features": []string{"keptPty"},
				},
			})

		case "pty":
			cols, _ := obj["cols"].(float64)
			rows, _ := obj["rows"].(float64)
			keepObj, _ := obj["keep"].(daemon.Object)
			if keepObj == nil {
				// Unkept pty: emit started + two chunks without offset to test local offset counting, then exit 0.
				_ = writeOut(&daemon.Frame{Kind: daemon.FrameEvent, ID: frame.ID, JSON: daemon.Object{"kind": "started", "pid": 4242}})
				_ = writeOut(&daemon.Frame{Kind: daemon.FrameEvent, ID: frame.ID, JSON: daemon.Object{"kind": "output"}, Payload: []byte("abc")})
				_ = writeOut(&daemon.Frame{Kind: daemon.FrameEvent, ID: frame.ID, JSON: daemon.Object{"kind": "output"}, Payload: []byte("defgh")})
				_ = writeOut(&daemon.Frame{Kind: daemon.FrameResult, ID: frame.ID, JSON: daemon.Object{"exitCode": 0}})
				continue
			}
			scope, _ := keepObj["scope"].(string)
			tag := keepObj["tag"]
			mu.Lock()
			id := fmt.Sprintf("aaaaaaaaaa%02d", nextSeq)
			pid := 10000 + nextSeq
			nextSeq++
			entry := &mockKeptEntry{
				scope:     scope,
				id:        id,
				pid:       pid,
				tag:       tag,
				cols:      int(cols),
				rows:      int(rows),
				startedAt: 1700000000000 + int64(nextSeq),
				output:    []byte("first\r\n"),
				attached:  map[uint32]bool{frame.ID: true},
			}
			// Special argv hooks for deterministic edge-case tests:
			if argv, ok := obj["argv"].([]any); ok && len(argv) > 0 {
				switch argv[0] {
				case "evicted":
					entry.baseOffset = 100
					entry.output = []byte("kept-tail")
				case "ended":
					code := 7
					entry.exitCode = &code
					entry.output = []byte("bye\r\n")
				}
			}
			entries = append(entries, entry)
			byKey[keyOf(scope, id)] = entry
			byReqID[frame.ID] = entry
			mu.Unlock()

			_ = writeOut(&daemon.Frame{Kind: daemon.FrameEvent, ID: frame.ID, JSON: daemon.Object{"kind": "started", "pid": entry.pid, "kept": entry.id}})
			_ = writeOut(&daemon.Frame{Kind: daemon.FrameEvent, ID: frame.ID, JSON: daemon.Object{"kind": "output", "offset": entry.baseOffset}, Payload: entry.output})
			if entry.exitCode != nil {
				mu.Lock()
				delete(entry.attached, frame.ID)
				delete(byReqID, frame.ID)
				mu.Unlock()
				_ = writeOut(&daemon.Frame{Kind: daemon.FrameResult, ID: frame.ID, JSON: daemon.Object{"exitCode": *entry.exitCode}})
			}

		case "ptyAttach":
			scope, _ := obj["scope"].(string)
			id, _ := obj["id"].(string)
			reqFromFloat, _ := obj["from"].(float64)
			reqFrom := int64(reqFromFloat)
			mu.Lock()
			entry := byKey[keyOf(scope, id)]
			if entry == nil {
				mu.Unlock()
				_ = writeOut(&daemon.Frame{Kind: daemon.FrameError, ID: frame.ID, JSON: daemon.Object{"code": "ENOENT", "message": "unknown terminal"}})
				continue
			}
			end := entry.baseOffset + int64(len(entry.output))
			actualFrom := reqFrom
			skipped := int64(0)
			if actualFrom < entry.baseOffset {
				skipped = entry.baseOffset - actualFrom
				actualFrom = entry.baseOffset
			}
			if actualFrom > end {
				actualFrom = end
			}
			replay := bytes.Clone(entry.output[actualFrom-entry.baseOffset:])
			cols, rows, pid := entry.cols, entry.rows, entry.pid
			exitCode := entry.exitCode
			if exitCode == nil {
				entry.attached[frame.ID] = true
				byReqID[frame.ID] = entry
			}
			mu.Unlock()

			_ = writeOut(&daemon.Frame{
				Kind: daemon.FrameEvent,
				ID:   frame.ID,
				JSON: daemon.Object{
					"kind": "attached", "pid": pid, "cols": cols, "rows": rows,
					"from": actualFrom, "skipped": skipped, "end": end,
				},
			})
			if len(replay) > 0 {
				_ = writeOut(&daemon.Frame{
					Kind:    daemon.FrameEvent,
					ID:      frame.ID,
					JSON:    daemon.Object{"kind": "output", "offset": actualFrom},
					Payload: replay,
				})
			}
			if exitCode != nil {
				_ = writeOut(&daemon.Frame{Kind: daemon.FrameResult, ID: frame.ID, JSON: daemon.Object{"exitCode": *exitCode}})
			}

		case "ptyWrite":
			targetFloat, _ := obj["target"].(float64)
			target := uint32(targetFloat)
			mu.Lock()
			entry := byReqID[target]
			if entry == nil || entry.exitCode != nil {
				mu.Unlock()
				_ = writeOut(&daemon.Frame{Kind: daemon.FrameError, ID: frame.ID, JSON: daemon.Object{"code": "EBADF", "message": "terminal ended"}})
				continue
			}
			offset := entry.baseOffset + int64(len(entry.output))
			entry.output = append(entry.output, frame.Payload...)
			reqIDs := make([]uint32, 0, len(entry.attached))
			for rid := range entry.attached {
				reqIDs = append(reqIDs, rid)
			}
			slices.Sort(reqIDs)
			mu.Unlock()
			for _, rid := range reqIDs {
				_ = writeOut(&daemon.Frame{
					Kind:    daemon.FrameEvent,
					ID:      rid,
					JSON:    daemon.Object{"kind": "output", "offset": offset},
					Payload: frame.Payload,
				})
			}
			_ = writeOut(&daemon.Frame{Kind: daemon.FrameResult, ID: frame.ID, JSON: daemon.Object{}})

		case "ptyResize":
			targetFloat, _ := obj["target"].(float64)
			target := uint32(targetFloat)
			cols, _ := obj["cols"].(float64)
			rows, _ := obj["rows"].(float64)
			mu.Lock()
			entry := byReqID[target]
			if entry == nil || entry.exitCode != nil {
				mu.Unlock()
				_ = writeOut(&daemon.Frame{Kind: daemon.FrameError, ID: frame.ID, JSON: daemon.Object{"code": "EBADF", "message": "terminal ended"}})
				continue
			}
			entry.cols, entry.rows = int(cols), int(rows)
			mu.Unlock()
			_ = writeOut(&daemon.Frame{Kind: daemon.FrameResult, ID: frame.ID, JSON: daemon.Object{}})

		case "ptyForeground":
			targetFloat, _ := obj["target"].(float64)
			target := uint32(targetFloat)
			mu.Lock()
			entry := byReqID[target]
			if entry == nil || entry.exitCode != nil {
				mu.Unlock()
				_ = writeOut(&daemon.Frame{Kind: daemon.FrameError, ID: frame.ID, JSON: daemon.Object{"code": "EBADF", "message": "terminal ended"}})
				continue
			}
			mu.Unlock()
			_ = writeOut(&daemon.Frame{Kind: daemon.FrameResult, ID: frame.ID, JSON: daemon.Object{
				"kind": "job", "pid": 9999, "name": "sleep",
			}})

		case "ptyList":
			scope, _ := obj["scope"].(string)
			mu.Lock()
			list := make([]daemon.Object, 0)
			for _, entry := range entries {
				if entry.scope != scope {
					continue
				}
				var ec any
				if entry.exitCode != nil {
					ec = *entry.exitCode
				}
				list = append(list, daemon.Object{
					"id":        entry.id,
					"pid":       entry.pid,
					"tag":       entry.tag,
					"cols":      entry.cols,
					"rows":      entry.rows,
					"startedAt": entry.startedAt,
					"end":       entry.baseOffset + int64(len(entry.output)),
					"exitCode":  ec,
				})
			}
			mu.Unlock()
			_ = writeOut(&daemon.Frame{Kind: daemon.FrameResult, ID: frame.ID, JSON: daemon.Object{"terminals": list}})

		case "ptyClose":
			scope, _ := obj["scope"].(string)
			id, _ := obj["id"].(string)
			mu.Lock()
			entry := byKey[keyOf(scope, id)]
			if entry == nil {
				mu.Unlock()
				_ = writeOut(&daemon.Frame{Kind: daemon.FrameError, ID: frame.ID, JSON: daemon.Object{"code": "ENOENT", "message": "unknown terminal"}})
				continue
			}
			delete(byKey, keyOf(scope, id))
			entries = slices.DeleteFunc(entries, func(e *mockKeptEntry) bool { return e == entry })
			code := 137
			entry.exitCode = &code
			reqIDs := make([]uint32, 0, len(entry.attached))
			for rid := range entry.attached {
				reqIDs = append(reqIDs, rid)
				delete(byReqID, rid)
			}
			entry.attached = map[uint32]bool{}
			mu.Unlock()
			for _, rid := range reqIDs {
				_ = writeOut(&daemon.Frame{Kind: daemon.FrameResult, ID: rid, JSON: daemon.Object{"exitCode": 137}})
			}
			_ = writeOut(&daemon.Frame{Kind: daemon.FrameResult, ID: frame.ID, JSON: daemon.Object{}})

		default:
			_ = writeOut(&daemon.Frame{Kind: daemon.FrameError, ID: frame.ID, JSON: daemon.Object{"code": "EINVAL", "message": "unknown op " + op}})
		}
	}
}

func mockKeptConnection(t *testing.T) *Connection {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	conn := NewConnection(ConnectionOptions{Command: []string{self, "mock-kept-pty-daemon"}})
	t.Cleanup(conn.Close)
	return conn
}

func TestKeptTerminalOpenListAttachWriteResizeForegroundClose(t *testing.T) {
	t.Parallel()
	conn := mockKeptConnection(t)

	out1 := newCollector()
	term, err := OpenTerminal(background, conn, TerminalOptions{
		Cwd:    "/tmp",
		Cols:   80,
		Rows:   24,
		Keep:   &TerminalKeep{Scope: "s", Tag: map[string]any{"name": "t1"}},
		OnData: out1.onTerminalData,
	})
	if err != nil {
		t.Fatal(err)
	}
	if term.Kept == "" {
		t.Fatal("Kept id is empty")
	}
	if term.Attached != nil {
		t.Fatalf("Attached = %+v, want nil for OpenTerminal", term.Attached)
	}
	out1.waitFor(t, "first\r\n")
	out1.mu.Lock()
	firstOffset := out1.offsets[0]
	out1.mu.Unlock()
	if firstOffset != 0 {
		t.Fatalf("first offset = %d, want 0", firstOffset)
	}

	listed, err := ListTerminals(background, conn, "s")
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 {
		t.Fatalf("ListTerminals = %+v, want 1 terminal", listed)
	}
	if listed[0].ID != term.Kept || listed[0].Pid != term.Pid || listed[0].Cols != 80 || listed[0].Rows != 24 || listed[0].End != 7 || listed[0].ExitCode != nil {
		t.Fatalf("listed[0] = %+v", listed[0])
	}
	if !reflect.DeepEqual(listed[0].Tag, map[string]any{"name": "t1"}) {
		t.Fatalf("listed[0].Tag = %#v", listed[0].Tag)
	}

	// Attach from offset 5 (skips "first", replays "\r\n").
	out2 := newCollector()
	att, err := AttachTerminal(background, conn, AttachTerminalOptions{
		Scope:  "s",
		ID:     term.Kept,
		From:   5,
		OnData: out2.onTerminalData,
	})
	if err != nil {
		t.Fatal(err)
	}
	if att.Kept != term.Kept {
		t.Fatalf("att.Kept = %q, want %q", att.Kept, term.Kept)
	}
	wantAttached := TerminalAttached{From: 5, Skipped: 0, End: 7, Cols: 80, Rows: 24}
	if att.Attached == nil || *att.Attached != wantAttached {
		t.Fatalf("att.Attached = %+v, want %+v", att.Attached, wantAttached)
	}
	out2.waitFor(t, "\r\n")

	// Write and resize through the attachment; both attachments receive live output with offset 7.
	att.Write("second")
	out1.waitFor(t, "second")
	out2.waitFor(t, "second")
	out2.mu.Lock()
	gotOffsets := slices.Clone(out2.offsets)
	out2.mu.Unlock()
	if !slices.Equal(gotOffsets, []int64{5, 7}) {
		t.Fatalf("att offsets = %v, want [5 7]", gotOffsets)
	}

	att.Resize(100, 30)
	// Foreground through attachment.
	fg, err := att.Foreground(background)
	if err != nil {
		t.Fatal(err)
	}
	if fg.Kind != TerminalForegroundJob || fg.Pid != 9999 || fg.Name != "sleep" {
		t.Fatalf("Foreground = %+v, want {Kind:job Pid:9999 Name:sleep}", fg)
	}

	// Verify resize reflected in ListTerminals.
	eventually(t, "resize reflected in ListTerminals", func() bool {
		l, err := ListTerminals(background, conn, "s")
		return err == nil && len(l) == 1 && l[0].Cols == 100 && l[0].Rows == 30
	})

	// Detach on att: Exited fails with aborted, but terminal stays alive and listed.
	att.Detach()
	_, err = att.Exited()
	if remote, ok := errors.AsType[*RemoteError](err); !ok || remote.Code != "aborted" {
		t.Fatalf("att.Exited() err = %v, want RemoteError aborted", err)
	}
	listed, err = ListTerminals(background, conn, "s")
	if err != nil || len(listed) != 1 || listed[0].ExitCode != nil {
		t.Fatalf("after Detach, ListTerminals = %+v, %v", listed, err)
	}

	// Close on kept terminal calls ptyClose and resolves Exited with 137.
	term.Close()
	code, err := term.Exited()
	if err != nil || code != 137 {
		t.Fatalf("term.Exited() = %d, %v; want 137, nil", code, err)
	}
	listed, err = ListTerminals(background, conn, "s")
	if err != nil || len(listed) != 0 {
		t.Fatalf("after Close, ListTerminals = %+v, %v; want empty", listed, err)
	}
}

func TestKeptTerminalSkippedOffsetsAndEndedReplay(t *testing.T) {
	t.Parallel()
	conn := mockKeptConnection(t)

	// Evicted ring prefix: baseOffset=100, output="kept-tail" (9 bytes).
	termEvicted, err := OpenTerminal(background, conn, TerminalOptions{
		Cwd: "/tmp", Argv: []string{"evicted"}, Cols: 80, Rows: 24,
		Keep: &TerminalKeep{Scope: "s"},
	})
	if err != nil {
		t.Fatal(err)
	}
	out := newCollector()
	att, err := AttachTerminal(background, conn, AttachTerminalOptions{
		Scope: "s", ID: termEvicted.Kept, From: 10, OnData: out.onTerminalData,
	})
	if err != nil {
		t.Fatal(err)
	}
	wantAttached := TerminalAttached{From: 100, Skipped: 90, End: 109, Cols: 80, Rows: 24}
	if att.Attached == nil || *att.Attached != wantAttached {
		t.Fatalf("att.Attached = %+v, want %+v", att.Attached, wantAttached)
	}
	out.waitFor(t, "kept-tail")
	if err := CloseTerminal(background, conn, "s", termEvicted.Kept); err != nil {
		t.Fatal(err)
	}

	// Ended program stays listed with exitCode until closed; attaching replays and exits.
	termEnded, err := OpenTerminal(background, conn, TerminalOptions{
		Cwd: "/tmp", Argv: []string{"ended"}, Cols: 80, Rows: 24,
		Keep: &TerminalKeep{Scope: "s"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if code, err := termEnded.Exited(); err != nil || code != 7 {
		t.Fatalf("termEnded.Exited() = %d, %v; want 7, nil", code, err)
	}
	if _, err := termEnded.Foreground(background); remoteCode(err) != "EBADF" {
		t.Fatalf("ended Foreground err = %v, want EBADF", err)
	}
	listed, err := ListTerminals(background, conn, "s")
	if err != nil || len(listed) != 1 || listed[0].ExitCode == nil || *listed[0].ExitCode != 7 {
		t.Fatalf("ended ListTerminals = %+v, %v", listed, err)
	}
	replayOut := newCollector()
	attEnded, err := AttachTerminal(background, conn, AttachTerminalOptions{
		Scope: "s", ID: termEnded.Kept, OnData: replayOut.onTerminalData,
	})
	if err != nil {
		t.Fatal(err)
	}
	if code, err := attEnded.Exited(); err != nil || code != 7 {
		t.Fatalf("attEnded.Exited() = %d, %v; want 7, nil", code, err)
	}
	if got := string(replayOut.bytes()); got != "bye\r\n" {
		t.Fatalf("replay output = %q, want %q", got, "bye\r\n")
	}
	if err := CloseTerminal(background, conn, "s", termEnded.Kept); err != nil {
		t.Fatal(err)
	}
}

func TestKeptTerminalScopesAndUnknownID(t *testing.T) {
	t.Parallel()
	conn := mockKeptConnection(t)

	term, err := OpenTerminal(background, conn, TerminalOptions{
		Cwd: "/tmp", Cols: 80, Rows: 24, Keep: &TerminalKeep{Scope: "a"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if listB, err := ListTerminals(background, conn, "b"); err != nil || len(listB) != 0 {
		t.Fatalf("ListTerminals(b) = %+v, %v; want empty", listB, err)
	}
	if _, err := AttachTerminal(background, conn, AttachTerminalOptions{Scope: "b", ID: term.Kept}); remoteCode(err) != "ENOENT" {
		t.Fatalf("AttachTerminal wrong scope err = %v, want ENOENT", err)
	}
	if err := CloseTerminal(background, conn, "b", term.Kept); remoteCode(err) != "ENOENT" {
		t.Fatalf("CloseTerminal wrong scope err = %v, want ENOENT", err)
	}
	if err := CloseTerminal(background, conn, "a", term.Kept); err != nil {
		t.Fatal(err)
	}
	if err := CloseTerminal(background, conn, "a", term.Kept); remoteCode(err) != "ENOENT" {
		t.Fatalf("second CloseTerminal err = %v, want ENOENT", err)
	}
}

func TestKeptTerminalNotSupportedOnOldDaemon(t *testing.T) {
	t.Parallel()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	conn := NewConnection(ConnectionOptions{Command: []string{self, "old-daemon"}})
	t.Cleanup(conn.Close)

	if _, err := ListTerminals(background, conn, "s"); remoteCode(err) != "not_supported" {
		t.Fatalf("ListTerminals err = %v, want not_supported", err)
	}
	if _, err := AttachTerminal(background, conn, AttachTerminalOptions{Scope: "s", ID: "aaaaaaaaaaaa"}); remoteCode(err) != "not_supported" {
		t.Fatalf("AttachTerminal err = %v, want not_supported", err)
	}
	if err := CloseTerminal(background, conn, "s", "aaaaaaaaaaaa"); remoteCode(err) != "not_supported" {
		t.Fatalf("CloseTerminal err = %v, want not_supported", err)
	}
	if _, err := OpenTerminal(background, conn, TerminalOptions{Cwd: "/", Cols: 80, Rows: 24, Keep: &TerminalKeep{Scope: "s"}}); remoteCode(err) != "not_supported" {
		t.Fatalf("OpenTerminal(Keep) err = %v, want not_supported", err)
	}
}

func TestUnkeptTerminalCountsOutputOffsetsLocally(t *testing.T) {
	t.Parallel()
	conn := mockKeptConnection(t)
	out := newCollector()
	term, err := OpenTerminal(background, conn, TerminalOptions{
		Cwd: "/tmp", Cols: 80, Rows: 24, OnData: out.onTerminalData,
	})
	if err != nil {
		t.Fatal(err)
	}
	if code, err := term.Exited(); err != nil || code != 0 {
		t.Fatalf("Exited = %d, %v", code, err)
	}
	out.mu.Lock()
	gotData := string(out.data)
	gotOffsets := slices.Clone(out.offsets)
	out.mu.Unlock()
	if gotData != "abcdefgh" {
		t.Fatalf("output = %q, want abcdefgh", gotData)
	}
	if !slices.Equal(gotOffsets, []int64{0, 3}) {
		t.Fatalf("offsets = %v, want [0 3]", gotOffsets)
	}
}

func TestKeptTerminalCancelledOpenAbandonsBeforeStart(t *testing.T) {
	t.Parallel()
	conn := mockKeptConnection(t)
	ctx, cancel := context.WithCancel(background)
	cancel()
	if _, err := OpenTerminal(ctx, conn, TerminalOptions{Cwd: "/tmp", Cols: 80, Rows: 24, Keep: &TerminalKeep{Scope: "s"}}); remoteCode(err) != "aborted" {
		t.Fatalf("OpenTerminal(cancelled) err = %v, want RemoteError aborted", err)
	}
	// Small pause to ensure background daemon doesn't hang.
	time.Sleep(10 * time.Millisecond)
}
