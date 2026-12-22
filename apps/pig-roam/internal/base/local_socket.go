package base

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"path/filepath"
	"runtime"
	"sync"
	"time"
)

// Socket timeouts and limits (apps/p4/src/local-socket.ts:122-153).
const (
	GuardTimeout = 10 * time.Second
	AskTimeout   = 5 * time.Second
)

// MaxSocketPathBytes is the longest UNIX socket path this OS binds
// (108 on Linux/Android, 103 elsewhere; apps/p4/src/local-socket.ts:152).
var MaxSocketPathBytes = maxSocketPathBytes()

func maxSocketPathBytes() int {
	if runtime.GOOS == "linux" || runtime.GOOS == "android" {
		return 108
	}
	return 103
}

// HeldSocket represents an acquired local socket lock + RPC server.
type HeldSocket interface {
	Release() error
}

// SocketAnswer handles one JSON request on a held socket and returns one JSON answer.
type SocketAnswer func(request any) (any, error)

// TakeKind is the result tag of TakeSocket.
type TakeKind string

const (
	TakeTaken TakeKind = "taken"
	TakeHeld  TakeKind = "held"
)

// Taken is the outcome of TakeSocket (apps/p4/src/local-socket.ts:37).
type Taken struct {
	Kind   TakeKind
	Socket HeldSocket
}

// ServerRequest is sent over server.sock (apps/p4/src/local-socket.ts:40).
type ServerRequest struct {
	Kind string `json:"kind"`           // "status" | "command"
	Name string `json:"name,omitempty"` // for kind == "command"
}

// ServerAnswer is returned over server.sock (apps/p4/src/local-socket.ts:59).
type ServerAnswer struct {
	Kind      string  `json:"kind"` // "starting" | "running" | "answer" | "unknown" | "failed" | "invalid"
	PID       int     `json:"pid,omitempty"`
	Workers   []int   `json:"workers,omitempty"`
	Port      int     `json:"port,omitempty"`
	Version   string  `json:"version,omitempty"`
	StartedAt EpochMs `json:"startedAt,omitempty"`
	Value     any     `json:"value,omitempty"`
	Name      string  `json:"name,omitempty"`
	Error     string  `json:"error,omitempty"`
}

// SupervisorRequest is sent over supervisor.sock (apps/p4/src/local-socket.ts:67).
type SupervisorRequest struct {
	Kind string `json:"kind"` // "status" | "stop"
}

// SupervisorAnswer is returned over supervisor.sock (apps/p4/src/local-socket.ts:70).
type SupervisorAnswer struct {
	Kind   string `json:"kind"` // "supervising" | "stopping" | "invalid"
	PID    int    `json:"pid,omitempty"`
	Server *int   `json:"server"`
}

// ReplyKind tags the outcome of asking a socket holder (apps/p4/src/local-socket.ts:77).
type ReplyKind string

const (
	ReplyNone     ReplyKind = "none"
	ReplySilent   ReplyKind = "silent"
	ReplyAnswered ReplyKind = "answered"
)

// Reply is the outcome of Exchange / AskServer / AskSupervisor.
type Reply[A any] struct {
	Kind   ReplyKind
	Answer A
}

// ServerSocketPath returns <dataDir>/server.sock.
func ServerSocketPath(dataDir string) string {
	return filepath.Join(dataDir, "server.sock")
}

// SupervisorSocketPath returns <dataDir>/supervisor.sock.
func SupervisorSocketPath(dataDir string) string {
	return filepath.Join(dataDir, "supervisor.sock")
}

// CheckSocketPaths verifies that supervisor.sock (the longest socket path in dataDir)
// fits within MaxSocketPathBytes on POSIX systems (apps/p4/src/local-socket.ts:155).
func CheckSocketPaths(dataDir string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	p := SupervisorSocketPath(dataDir)
	if len(p) <= MaxSocketPathBytes {
		return nil
	}
	return fmt.Errorf(
		"pig-roam: the socket path %s is %d bytes, longer than the %d this system allows; use a data directory with a shorter path",
		p, len(p), MaxSocketPathBytes,
	)
}

// AskServer sends a ServerRequest over <dataDir>/server.sock and validates the answer shape.
func AskServer(dataDir string, req ServerRequest, timeout time.Duration) (Reply[ServerAnswer], error) {
	rawReply, err := Exchange(ServerSocketPath(dataDir), req, timeout)
	if err != nil {
		return Reply[ServerAnswer]{}, err
	}
	if rawReply.Kind != ReplyAnswered {
		return Reply[ServerAnswer]{Kind: rawReply.Kind}, nil
	}
	ans, ok := parseServerAnswer(rawReply.Answer)
	if !ok {
		b, _ := json.Marshal(rawReply.Answer)
		s := string(b)
		if len(s) > 200 {
			s = s[:200]
		}
		return Reply[ServerAnswer]{}, fmt.Errorf("pig-roam: %s answered %s", ServerSocketPath(dataDir), s)
	}
	return Reply[ServerAnswer]{Kind: ReplyAnswered, Answer: ans}, nil
}

// AskSupervisor sends a SupervisorRequest over <dataDir>/supervisor.sock and validates the answer shape.
func AskSupervisor(dataDir string, req SupervisorRequest, timeout time.Duration) (Reply[SupervisorAnswer], error) {
	rawReply, err := Exchange(SupervisorSocketPath(dataDir), req, timeout)
	if err != nil {
		return Reply[SupervisorAnswer]{}, err
	}
	if rawReply.Kind != ReplyAnswered {
		return Reply[SupervisorAnswer]{Kind: rawReply.Kind}, nil
	}
	ans, ok := parseSupervisorAnswer(rawReply.Answer)
	if !ok {
		b, _ := json.Marshal(rawReply.Answer)
		s := string(b)
		if len(s) > 200 {
			s = s[:200]
		}
		return Reply[SupervisorAnswer]{}, fmt.Errorf("pig-roam: %s answered %s", SupervisorSocketPath(dataDir), s)
	}
	return Reply[SupervisorAnswer]{Kind: ReplyAnswered, Answer: ans}, nil
}

// Exchange sends request as one JSON line to the socket at path and reads one JSON line back
// within timeout (clamped to at least 1ms). Returns ReplyNone if nobody holds the socket or
// the holder closes before answering, ReplySilent if timeout expires (apps/p4/src/local-socket.ts:169).
func Exchange(path string, request any, timeout time.Duration) (Reply[any], error) {
	if timeout < time.Millisecond {
		timeout = time.Millisecond
	}
	deadline := time.Now().Add(timeout)
	conn, err := dialLocalSocket(path, deadline)
	if err != nil {
		if isNobodyErr(err) || isGoneErr(err) {
			return Reply[any]{Kind: ReplyNone}, nil
		}
		if isTimeoutErr(err) {
			return Reply[any]{Kind: ReplySilent}, nil
		}
		return Reply[any]{}, err
	}
	defer conn.Close()

	// One overall deadline for the entire exchange (not reset per chunk).
	_ = conn.SetDeadline(deadline)

	payload, err := json.Marshal(request)
	if err != nil {
		return Reply[any]{}, err
	}
	payload = append(payload, '\n')
	if _, err := conn.Write(payload); err != nil {
		if isGoneErr(err) || isNobodyErr(err) {
			return Reply[any]{Kind: ReplyNone}, nil
		}
		if isTimeoutErr(err) {
			return Reply[any]{Kind: ReplySilent}, nil
		}
		return Reply[any]{}, err
	}

	reader := bufio.NewReader(conn)
	line, err := reader.ReadBytes('\n')
	if err != nil {
		if isTimeoutErr(err) {
			return Reply[any]{Kind: ReplySilent}, nil
		}
		if errors.Is(err, io.EOF) || isGoneErr(err) {
			return Reply[any]{Kind: ReplyNone}, nil
		}
		return Reply[any]{}, err
	}
	if len(line) > 0 && line[len(line)-1] == '\n' {
		line = line[:len(line)-1]
	}
	var value any
	if err := json.Unmarshal(line, &value); err != nil {
		return Reply[any]{}, fmt.Errorf("pig-roam: %s answered no JSON", path)
	}
	return Reply[any]{Kind: ReplyAnswered, Answer: value}, nil
}

func serveLocalSocket(ln net.Listener, answer SocketAnswer, trackOpen func(net.Conn, bool)) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		trackOpen(conn, true)
		go func(c net.Conn) {
			if answer == nil {
				// Silent holder: keep connection open until Release() closes it.
				buf := make([]byte, 256)
				for {
					if _, err := c.Read(buf); err != nil {
						break
					}
				}
				trackOpen(c, false)
				_ = c.Close()
				return
			}
			defer func() {
				trackOpen(c, false)
				_ = c.Close()
			}()
			reader := bufio.NewReader(c)
			line, err := reader.ReadBytes('\n')
			if err != nil {
				return
			}
			if len(line) > 0 && line[len(line)-1] == '\n' {
				line = line[:len(line)-1]
			}
			var req any
			if err := json.Unmarshal(line, &req); err != nil {
				_, _ = c.Write([]byte(`{"kind":"invalid"}` + "\n"))
				return
			}
			val, err := answer(req)
			if err != nil {
				out, _ := json.Marshal(map[string]any{"kind": "failed", "error": err.Error()})
				_, _ = c.Write(append(out, '\n'))
				return
			}
			out, err := json.Marshal(val)
			if err != nil {
				failOut, _ := json.Marshal(map[string]any{
					"kind":  "failed",
					"error": fmt.Sprintf("the answer is no JSON: %v", err),
				})
				_, _ = c.Write(append(failOut, '\n'))
				return
			}
			_, _ = c.Write(append(out, '\n'))
		}(conn)
	}
}

type openConnTracker struct {
	mu    sync.Mutex
	conns map[net.Conn]struct{}
}

func newOpenConnTracker() *openConnTracker {
	return &openConnTracker{conns: make(map[net.Conn]struct{})}
}

func (t *openConnTracker) track(c net.Conn, add bool) {
	t.mu.Lock()
	if add {
		t.conns[c] = struct{}{}
	} else {
		delete(t.conns, c)
	}
	t.mu.Unlock()
}

func (t *openConnTracker) closeAll() {
	t.mu.Lock()
	conns := make([]net.Conn, 0, len(t.conns))
	for c := range t.conns {
		conns = append(conns, c)
	}
	t.mu.Unlock()
	for _, c := range conns {
		_ = c.Close()
	}
}

func isTimeoutErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

func parseServerAnswer(v any) (ServerAnswer, bool) {
	m, ok := v.(map[string]any)
	if !ok || m == nil {
		return ServerAnswer{}, false
	}
	kind, _ := m["kind"].(string)
	switch kind {
	case "starting":
		pid, ok1 := asPID(m["pid"])
		workers, ok2 := asPIDs(m["workers"])
		if !ok1 || !ok2 {
			return ServerAnswer{}, false
		}
		return ServerAnswer{Kind: "starting", PID: pid, Workers: workers}, true
	case "running":
		pid, ok1 := asPID(m["pid"])
		workers, ok2 := asPIDs(m["workers"])
		portF, ok3 := m["port"].(float64)
		ver, ok4 := m["version"].(string)
		atF, ok5 := m["startedAt"].(float64)
		if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 {
			return ServerAnswer{}, false
		}
		if portF != float64(int(portF)) || portF <= 0 || portF > 65535 {
			return ServerAnswer{}, false
		}
		return ServerAnswer{
			Kind:      "running",
			PID:       pid,
			Workers:   workers,
			Port:      int(portF),
			Version:   ver,
			StartedAt: EpochMs(int64(atF)),
		}, true
	case "answer":
		val, exists := m["value"]
		if !exists {
			return ServerAnswer{}, false
		}
		return ServerAnswer{Kind: "answer", Value: val}, true
	case "unknown":
		name, ok := m["name"].(string)
		if !ok {
			return ServerAnswer{}, false
		}
		return ServerAnswer{Kind: "unknown", Name: name}, true
	case "failed":
		errStr, ok := m["error"].(string)
		if !ok {
			return ServerAnswer{}, false
		}
		return ServerAnswer{Kind: "failed", Error: errStr}, true
	case "invalid":
		return ServerAnswer{Kind: "invalid"}, true
	default:
		return ServerAnswer{}, false
	}
}

func parseSupervisorAnswer(v any) (SupervisorAnswer, bool) {
	m, ok := v.(map[string]any)
	if !ok || m == nil {
		return SupervisorAnswer{}, false
	}
	kind, _ := m["kind"].(string)
	switch kind {
	case "supervising":
		pid, ok := asPID(m["pid"])
		if !ok {
			return SupervisorAnswer{}, false
		}
		rawSrv, exists := m["server"]
		if !exists {
			return SupervisorAnswer{}, false
		}
		if rawSrv == nil {
			return SupervisorAnswer{Kind: "supervising", PID: pid, Server: nil}, true
		}
		spid, ok := asPID(rawSrv)
		if !ok {
			return SupervisorAnswer{}, false
		}
		return SupervisorAnswer{Kind: "supervising", PID: pid, Server: &spid}, true
	case "stopping":
		return SupervisorAnswer{Kind: "stopping"}, true
	case "invalid":
		return SupervisorAnswer{Kind: "invalid"}, true
	default:
		return SupervisorAnswer{}, false
	}
}

func asPID(v any) (int, bool) {
	f, ok := v.(float64)
	if !ok || f != float64(int(f)) || int(f) <= 1 {
		return 0, false
	}
	return int(f), true
}

func asPIDs(v any) ([]int, bool) {
	arr, ok := v.([]any)
	if !ok {
		return nil, false
	}
	out := make([]int, len(arr))
	for i, item := range arr {
		p, ok := asPID(item)
		if !ok {
			return nil, false
		}
		out[i] = p
	}
	return out, true
}
