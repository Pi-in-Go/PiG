package env

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	durableenv "github.com/Pi-in-Go/PiG/durable/env"
)

func TestConnectionRemoteInfoParsesDataHomeAndExe(t *testing.T) {
	t.Parallel()
	conn := newScriptedTransportConnection(t, func(op string, id uint32, _ Json, _ []byte, send func(byte, uint32, Json, []byte)) {
		if op == "hello" {
			send(frameResult, id, Json{
				"protocol": 1, "version": "1.12.0", "os": "windows", "arch": "x86_64",
				"home": `C:\Users\ada`, "dataHome": `D:\Local`, "tmpdir": `C:\Temp`,
				"separator": `\`, "cwd": `C:\work`, "pid": 42,
				"exe":      `D:\Local\Pi\tools\pi-env.exe`,
				"features": []string{"process", "pty", "stagedWrite"},
			}, nil)
		}
	})
	info, err := conn.Info(context.Background())
	if err != nil {
		t.Fatalf("Info: %v", err)
	}
	if info.DataHome != `D:\Local` {
		t.Errorf("DataHome = %q, want %q", info.DataHome, `D:\Local`)
	}
	if info.Exe != `D:\Local\Pi\tools\pi-env.exe` {
		t.Errorf("Exe = %q, want %q", info.Exe, `D:\Local\Pi\tools\pi-env.exe`)
	}
	if got := RemoteUploadsDir(info); got != `D:\Local\Pi\uploads` {
		t.Errorf("RemoteUploadsDir = %q, want %q", got, `D:\Local\Pi\uploads`)
	}
}

func TestConnectionSilenceLimitAppliesOnlyAfterHello(t *testing.T) {
	// Modifies package-level timing variables; do not run in parallel.
	origPing, origSilence, origStart := pingInterval, silenceLimit, startTimeout
	pingInterval = 15 * time.Millisecond
	silenceLimit = 60 * time.Millisecond
	startTimeout = 250 * time.Millisecond
	t.Cleanup(func() {
		pingInterval, silenceLimit, startTimeout = origPing, origSilence, origStart
	})

	newSlowConn := func() (*Connection, func()) {
		var answerMu sync.Mutex
		var answerFn func()
		conn := NewConnection(ConnectionOptions{
			Transport: func(_ context.Context, token string, events TransportEvents) (Transport, error) {
				var buf []byte
				var helloID uint32
				var gotHello bool
				answerMu.Lock()
				answerFn = func() {
					events.Data([]byte("PI-ENV " + token + "\n"))
					frame, _ := encodeFrame(frameResult, helloID, Json{
						"protocol": 1, "version": "test", "os": "linux", "arch": "x86_64",
						"home": "/", "tmpdir": "/tmp", "separator": "/", "cwd": "/", "pid": 1,
					}, nil)
					events.Data(frame)
				}
				answerMu.Unlock()
				return &scriptedTransport{
					write: func(data []byte) {
						answerMu.Lock()
						buf = append(buf, data...)
						for len(buf) >= 4 {
							length := int(binary.BigEndian.Uint32(buf[0:4]))
							if len(buf) < 4+length {
								break
							}
							frame := buf[4 : 4+length]
							buf = buf[4+length:]
							if frame[0] == frameRequest && !gotHello {
								helloID = binary.BigEndian.Uint32(frame[1:5])
								gotHello = true
							}
						}
						answerMu.Unlock()
					},
					close: func() { events.End(nil) },
				}, nil
			},
		})
		t.Cleanup(conn.Close)
		return conn, func() {
			answerMu.Lock()
			fn := answerFn
			answerMu.Unlock()
			if fn != nil {
				fn()
			}
		}
	}

	t.Run("daemon taking longer than silenceLimit to answer hello succeeds", func(t *testing.T) {
		conn, answer := newSlowConn()
		done := make(chan error, 1)
		go func() {
			_, err := conn.Info(context.Background())
			done <- err
		}()
		// Wait longer than silenceLimit (60ms) but shorter than startTimeout (250ms).
		time.Sleep(110 * time.Millisecond)
		answer()
		if err := <-done; err != nil {
			t.Fatalf("Info failed when hello arrived after silenceLimit: %v", err)
		}
	})

	t.Run("start fails after startTimeout without hello", func(t *testing.T) {
		conn, _ := newSlowConn()
		_, err := conn.Info(context.Background())
		if !IsConnectionLost(err) {
			t.Fatalf("err = %v, want connection lost", err)
		}
	})

	t.Run("ready daemon silent past silenceLimit is torn down", func(t *testing.T) {
		conn, answer := newSlowConn()
		done := make(chan error, 1)
		go func() {
			_, err := conn.Info(context.Background())
			done <- err
		}()
		time.Sleep(25 * time.Millisecond)
		answer()
		if err := <-done; err != nil {
			t.Fatalf("Info: %v", err)
		}
		// Now the daemon is ready and silent; a request should time out with "pi-env connection timed out".
		_, err := conn.Request(context.Background(), "lstat", Json{"path": "/"}, RequestOptions{})
		if !IsConnectionLost(err) || err.Error() != "pi-env connection timed out" {
			t.Fatalf("err = %v, want pi-env connection timed out", err)
		}
	})
}

func TestRemoteExecutionEnvStagedWrites(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	large := bytes.Repeat([]byte{'x'}, 1_500_017)

	type stagedEntry struct {
		path   string
		size   int
		buf    []byte
		closed bool
	}

	newStagedConn := func(t *testing.T, advertiseStaged bool, onChunk func(op string, body Json)) (*Connection, *[]string) {
		t.Helper()
		var mu sync.Mutex
		var ops []string
		staged := map[uint64]*stagedEntry{}
		openFiles := map[uint64]*os.File{}
		var nextHandle uint64 = 1

		features := []string{"process"}
		if advertiseStaged {
			features = append(features, "stagedWrite")
		}
		conn := newScriptedTransportConnection(t, func(op string, id uint32, body Json, payload []byte, send func(byte, uint32, Json, []byte)) {
			mu.Lock()
			ops = append(ops, op)
			mu.Unlock()
			switch op {
			case "hello":
				send(frameResult, id, Json{
					"protocol": 1, "version": "test", "os": runtime.GOOS, "arch": runtime.GOARCH,
					"home": dir, "tmpdir": dir, "separator": string(os.PathSeparator), "cwd": dir, "pid": 1,
					"features": features,
				}, nil)
			case "write":
				p, _ := body["path"].(string)
				if body["stage"] == true {
					sizeFloat, _ := body["size"].(float64)
					size := int(sizeFloat)
					buf := make([]byte, size)
					copy(buf, payload)
					mu.Lock()
					h := nextHandle
					nextHandle++
					staged[h] = &stagedEntry{path: p, size: size, buf: buf}
					mu.Unlock()
					send(frameResult, id, Json{"handle": h}, nil)
					return
				}
				if body["keep"] == true {
					flags := os.O_CREATE | os.O_WRONLY
					if body["append"] == true {
						flags |= os.O_APPEND
					} else {
						flags |= os.O_TRUNC
					}
					f, err := os.OpenFile(p, flags, 0o644)
					if err != nil {
						send(frameError, id, Json{"code": "EIO", "message": err.Error()}, nil)
						return
					}
					_, _ = f.Write(payload)
					mu.Lock()
					h := nextHandle
					nextHandle++
					openFiles[h] = f
					mu.Unlock()
					send(frameResult, id, Json{"handle": h}, nil)
					return
				}
				_ = os.WriteFile(p, payload, 0o644)
				send(frameResult, id, Json{}, nil)
			case "stageChunk":
				if onChunk != nil {
					onChunk(op, body)
				}
				h := uint64(body["handle"].(float64))
				off := int(body["offset"].(float64))
				mu.Lock()
				entry := staged[h]
				if entry != nil {
					copy(entry.buf[off:], payload)
				}
				mu.Unlock()
				send(frameResult, id, Json{}, nil)
			case "writeChunk":
				if onChunk != nil {
					onChunk(op, body)
				}
				h := uint64(body["handle"].(float64))
				mu.Lock()
				f := openFiles[h]
				mu.Unlock()
				if f != nil {
					_, _ = f.Write(payload)
				}
				send(frameResult, id, Json{}, nil)
			case "commit":
				h := uint64(body["handle"].(float64))
				mu.Lock()
				entry := staged[h]
				delete(staged, h)
				mu.Unlock()
				if entry == nil {
					send(frameError, id, Json{"code": "EBADF", "message": "unknown handle"}, nil)
					return
				}
				_ = os.WriteFile(entry.path, entry.buf, 0o644)
				send(frameResult, id, Json{}, nil)
			case "close":
				h := uint64(body["handle"].(float64))
				mu.Lock()
				if entry, ok := staged[h]; ok {
					entry.closed = true
					delete(staged, h)
				}
				if f, ok := openFiles[h]; ok {
					_ = f.Close()
					delete(openFiles, h)
				}
				mu.Unlock()
				send(frameResult, id, Json{}, nil)
			}
		})
		return conn, &ops
	}

	t.Run("stages large writeFile and commits without extra close", func(t *testing.T) {
		conn, ops := newStagedConn(t, true, nil)
		env := NewRemoteExecutionEnv(RemoteExecutionEnvOptions{Connection: conn, ID: "test", Cwd: dir})
		file := filepath.Join(dir, "staged.bin")
		if err := env.WriteFile(context.Background(), file, large); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		got, err := os.ReadFile(file)
		if err != nil || !bytes.Equal(got, large) {
			t.Fatalf("file content mismatch: len=%d err=%v", len(got), err)
		}
		var sawStage, sawCommit, sawClose bool
		for _, op := range *ops {
			switch op {
			case "stageChunk":
				sawStage = true
			case "commit":
				sawCommit = true
			case "close":
				sawClose = true
			}
		}
		if !sawStage || !sawCommit || sawClose {
			t.Fatalf("ops = %v; want stageChunk+commit and no close", *ops)
		}
	})

	t.Run("abort midway leaves existing file intact", func(t *testing.T) {
		file := filepath.Join(dir, "abort.txt")
		if err := os.WriteFile(file, []byte("before\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		var once sync.Once
		conn, _ := newStagedConn(t, true, func(_ string, _ Json) {
			once.Do(cancel)
		})
		env := NewRemoteExecutionEnv(RemoteExecutionEnvOptions{Connection: conn, ID: "test", Cwd: dir})
		err := env.WriteFile(ctx, file, large)
		fileErr, ok := errors.AsType[*durableenv.FileError](err)
		if !ok || fileErr.Code != durableenv.FileErrorAborted {
			t.Fatalf("err = %v, want FileError aborted", err)
		}
		got, _ := os.ReadFile(file)
		if string(got) != "before\n" {
			t.Fatalf("file after abort = %q, want %q", got, "before\n")
		}
	})

	t.Run("falls back to writeChunk when daemon lacks stagedWrite", func(t *testing.T) {
		conn, ops := newStagedConn(t, false, nil)
		env := NewRemoteExecutionEnv(RemoteExecutionEnvOptions{Connection: conn, ID: "test", Cwd: dir})
		file := filepath.Join(dir, "unstaged.bin")
		if err := env.WriteFile(context.Background(), file, large); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		got, err := os.ReadFile(file)
		if err != nil || !bytes.Equal(got, large) {
			t.Fatalf("file content mismatch: len=%d err=%v", len(got), err)
		}
		var sawWriteChunk, sawStageChunk bool
		for _, op := range *ops {
			if op == "writeChunk" {
				sawWriteChunk = true
			}
			if op == "stageChunk" {
				sawStageChunk = true
			}
		}
		if !sawWriteChunk || sawStageChunk {
			t.Fatalf("ops = %v; want writeChunk and no stageChunk", *ops)
		}
	})
}

func TestTerminalRequireTerminalsAndForegroundUnknown(t *testing.T) {
	t.Parallel()
	t.Run("Windows daemon without pty feature fails with not_supported", func(t *testing.T) {
		t.Parallel()
		conn := newScriptedTransportConnection(t, func(op string, id uint32, _ Json, _ []byte, send func(byte, uint32, Json, []byte)) {
			if op == "hello" {
				send(frameResult, id, Json{
					"protocol": 1, "version": "1.10.0", "os": "windows", "arch": "x86_64",
					"home": `C:\Users\ada`, "tmpdir": `C:\Temp`, "separator": `\`, "cwd": `C:\`, "pid": 1,
				}, nil)
			}
		})
		_, err := OpenTerminal(context.Background(), conn, TerminalOptions{Cwd: `C:\`, Cols: 80, Rows: 24})
		if remoteCode(err) != "not_supported" {
			t.Fatalf("err = %v, want not_supported", err)
		}
	})

	t.Run("Windows daemon with pty feature succeeds and reports unknown foreground", func(t *testing.T) {
		t.Parallel()
		conn := newScriptedTransportConnection(t, func(op string, id uint32, _ Json, _ []byte, send func(byte, uint32, Json, []byte)) {
			switch op {
			case "hello":
				send(frameResult, id, Json{
					"protocol": 1, "version": "1.12.0", "os": "windows", "arch": "x86_64",
					"home": `C:\Users\ada`, "tmpdir": `C:\Temp`, "separator": `\`, "cwd": `C:\`, "pid": 1,
					"features": []string{"pty"},
				}, nil)
			case "pty":
				send(frameEvent, id, Json{"kind": "started", "pid": 555}, nil)
			case "ptyForeground":
				send(frameResult, id, Json{"kind": "unknown"}, nil)
			case "__cancel":
				send(frameError, id, Json{"code": "aborted", "message": "aborted"}, nil)
			}
		})
		term, err := OpenTerminal(context.Background(), conn, TerminalOptions{Cwd: `C:\`, Cols: 80, Rows: 24})
		if err != nil {
			t.Fatalf("OpenTerminal: %v", err)
		}
		t.Cleanup(term.Close)
		fg, err := term.Foreground(context.Background())
		if err != nil {
			t.Fatalf("Foreground: %v", err)
		}
		if fg.Kind != TerminalForegroundUnknown {
			t.Fatalf("Foreground = %+v, want kind=unknown", fg)
		}
	})
}

var _ = json.Marshal
