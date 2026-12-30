package env

// Ports packages/env/src/terminal.ts

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
)

// terminalWriteChunk is the most input sent in one frame: larger input goes to the daemon in several writes; frames
// are at most 16 MiB.
const terminalWriteChunk = 1024 * 1024

// TerminalKeep keeps a terminal's program running on the machine when the connection ends, for a later AttachTerminal.
type TerminalKeep struct {
	// Scope is who sees the terminal: ListTerminals, AttachTerminal and CloseTerminal of the same scope.
	Scope string
	// Tag is any JSON value, reported by ListTerminals.
	Tag any
}

// TerminalOptions configure OpenTerminal.
type TerminalOptions struct {
	// Cwd is the working directory of the program; it must exist.
	Cwd string
	// Argv is the program and its arguments. Nil is the user's shell: on Unix `SHELL` (in Env or the daemon's
	// environment) as a login shell; on Windows OpenSSH's `DefaultShell`, else PowerShell 7 on `PATH`, Windows
	// PowerShell, then `ComSpec`.
	Argv []string
	// Env is added to the daemon's environment, or is the whole environment with InheritEnv false. Set `TERM` here.
	Env        map[string]string
	InheritEnv *bool
	Cols, Rows int
	// Keep keeps the program running when the connection ends (daemons with feature `keptPty`); the terminal's Kept is
	// its id.
	Keep *TerminalKeep
	// OnData receives the terminal's raw output, in order, with the offset of its first byte in the terminal's output
	// since start, on the connection's reader.
	OnData func(bytes []byte, offset int64)
}

// TerminalAttached is where an attachment to a kept terminal starts.
type TerminalAttached struct {
	// From is the offset of the first byte it delivers: the requested one, or the oldest kept if that is later.
	From int64
	// Skipped counts the bytes after the requested offset that are no longer kept.
	Skipped int64
	// End is the output's end when it attached: output before this offset is replay, from this offset on it is live.
	End  int64
	Cols int
	Rows int
}

// AttachTerminalOptions configure AttachTerminal.
type AttachTerminalOptions struct {
	Scope string
	// ID is the kept terminal's id (RemoteTerminal.Kept, KeptTerminal.ID).
	ID string
	// From delivers output from this offset on (0: all that is kept).
	From int64
	// OnData receives output from From on, as for OpenTerminal.
	OnData func(bytes []byte, offset int64)
}

// KeptTerminal is a kept terminal as ListTerminals reports it.
type KeptTerminal struct {
	ID  string `json:"id"`
	Pid int    `json:"pid"`
	// Tag is the tag it was opened with; nil without one.
	Tag  any `json:"tag"`
	Cols int `json:"cols"`
	Rows int `json:"rows"`
	// StartedAt is when it started, in milliseconds since the epoch.
	StartedAt int64 `json:"startedAt"`
	// End is the offset after its last output byte.
	End int64 `json:"end"`
	// ExitCode is the program's exit code; nil while it runs.
	ExitCode *int `json:"exitCode"`
}

// TerminalForegroundKind distinguishes what is in front of a terminal.
type TerminalForegroundKind string

const (
	// TerminalForegroundProgram means the terminal's own program is in front (e.g. a shell at its prompt).
	TerminalForegroundProgram TerminalForegroundKind = "program"
	// TerminalForegroundJob means a job the program started is in front (Pid and optional Name are set).
	TerminalForegroundJob TerminalForegroundKind = "job"
	// TerminalForegroundUnknown means the system cannot tell (Windows, which has no process groups): a job may be running.
	TerminalForegroundUnknown TerminalForegroundKind = "unknown"
)

// TerminalForeground is what is in front of a terminal: its program itself (a shell at its prompt), a job the program
// started (its process group id, and its leader's name if the system tells), or unknown where the system can't tell
// (Windows, which has no process groups): a job may be running there.
type TerminalForeground struct {
	Kind TerminalForegroundKind
	Pid  int
	Name string
}

// TerminalRequest is where a terminal's request runs, for its follow-up requests.
type TerminalRequest struct {
	Connection *Connection
	ID         uint32
	Session    int
	Abort      context.CancelFunc
	// KeptScope and KeptID identify a kept terminal when KeptID is non-empty.
	KeptScope string
	KeptID    string
}

// RemoteTerminal is a program running in a pseudo-terminal of a pi-env daemon. An unkept terminal ends when the
// program exits, Close kills it, or the connection is lost (the daemon then kills it). A kept terminal's program keeps
// running when the attachment ends (Detach, a lost connection); Close kills it.
type RemoteTerminal struct {
	// Pid is the program's process id on the daemon's machine.
	Pid int
	// Kept is a kept terminal's id, or "" for an unkept terminal.
	Kept string
	// Attached is where an attachment of AttachTerminal started; nil for OpenTerminal.
	Attached *TerminalAttached

	request TerminalRequest

	// exited delivers how the terminal ended once; settle latches it so Exited can be called any number of times.
	exited  <-chan TerminalExit
	settle  sync.Once
	settled TerminalExit
}

// TerminalExit is how a terminal ended: its exit code, or the daemon's error: code `aborted` after Detach (and after
// Close of an unkept terminal), `ECONNRESET` when a kept terminal's holder died before its program.
type TerminalExit struct {
	ExitCode int
	Err      error
}

// NewRemoteTerminal is the terminal of the running `pty` or `ptyAttach` request of a daemon session, as upstream's
// constructor takes it. exited delivers how the request settled, once; request.Abort ends the request. OpenTerminal
// and AttachTerminal are how terminals are started or attached.
func NewRemoteTerminal(request TerminalRequest, pid int, exited <-chan TerminalExit, attached *TerminalAttached) *RemoteTerminal {
	return &RemoteTerminal{
		Pid:      pid,
		Kept:     request.KeptID,
		Attached: attached,
		request:  request,
		exited:   exited,
	}
}

// Exited blocks until the terminal ended and returns the exit code. It is upstream's `exited` promise, which may be awaited
// any number of times. It fails with the daemon's error: code `aborted` after Detach (and after Close of an unkept
// terminal), `ECONNRESET` when a kept terminal's holder died before its program.
func (t *RemoteTerminal) Exited() (int, error) {
	t.settle.Do(func() { t.settled = <-t.exited })
	return t.settled.ExitCode, t.settled.Err
}

// Write sends input, a string (sent as UTF-8) or []byte; once the terminal has ended, input is dropped. Any other value
// sends nothing, as upstream's `bytes.length` loop does for a value that has no length.
func (t *RemoteTerminal) Write(data any) {
	var bytes []byte
	switch typed := data.(type) {
	case string:
		bytes = []byte(typed)
	case []byte:
		bytes = typed
	}
	for offset := 0; offset < len(bytes); offset += terminalWriteChunk {
		t.send("ptyWrite", Json{}, bytes[offset:min(offset+terminalWriteChunk, len(bytes))])
	}
}

// Resize changes the size; the program receives SIGWINCH (on Windows, a console buffer size event).
func (t *RemoteTerminal) Resize(cols, rows int) {
	t.send("ptyResize", Json{"cols": cols, "rows": rows}, nil)
}

// Close kills the program and everything in its session. A kept terminal is closed for good (CloseTerminal): Exited
// then resolves with the killed program's exit code once its output was delivered. This call does not wait for
// confirmation. For teardown, call CloseTerminal before closing the connection.
func (t *RemoteTerminal) Close() {
	if t.request.KeptID == "" {
		t.request.Abort()
		return
	}
	//portlint:allow ctxbackground upstream's close() fires closeTerminal without a caller signal and ignores errors
	//portlint:allow golifetime ends when CloseTerminal settles (reply or connection loss)
	go func() {
		_ = CloseTerminal(context.Background(), t.request.Connection, t.request.KeptScope, t.request.KeptID) //portlint:allow ctxbackground best-effort kept-terminal cleanup runs on Close without caller context
	}()
}

// Detach ends this attachment; a kept terminal's program keeps running. An unkept terminal is killed, as by Close.
func (t *RemoteTerminal) Detach() {
	t.request.Abort()
}

// Foreground reports what is in the terminal's foreground: the program itself, a job it started (what a shell runs,
// such as an editor), or unknown (Windows). Fails once the terminal has ended.
func (t *RemoteTerminal) Foreground(ctx context.Context) (TerminalForeground, error) {
	reply, err := t.request.Connection.Request(ctx, "ptyForeground", Json{"target": t.request.ID}, RequestOptions{Session: t.request.Session})
	if err != nil {
		return TerminalForeground{}, err
	}
	// Wire input, as docs/protocol.md has it.
	kind, _ := reply.JSON["kind"].(string)
	if kind != "job" {
		return TerminalForeground{Kind: TerminalForegroundKind(kind)}, nil
	}
	pid, _ := reply.JSON["pid"].(float64)
	name, _ := reply.JSON["name"].(string)
	//portlint:allow numbers pid is a process group id the daemon read as a C int (daemon/src/pty.rs:unix::foreground)
	return TerminalForeground{Kind: TerminalForegroundJob, Pid: int(pid), Name: name}, nil
}

// send sends an operation on the terminal without waiting: a terminal that ended or a lost connection is
// reported by Exited. Calls in a row leave in order, so keystrokes never swap.
func (t *RemoteTerminal) send(op string, request Json, payload []byte) {
	body := Json{"target": t.request.ID}
	maps.Copy(body, request)
	//portlint:allow ctxbackground upstream's request() takes no signal for these operations (terminal.ts:#send): they are not cancelled
	t.request.Connection.Start(context.Background(), op, body, RequestOptions{Session: t.request.Session, Payload: payload})
}

// requireTerminals fails with `not_supported` when the daemon cannot run terminals: a Windows daemon released before
// them (feature `pty`; Unix daemons always could).
func requireTerminals(ctx context.Context, connection *Connection) error {
	info, err := connection.Info(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return err
	}
	if info.OS == "windows" && !slices.Contains(info.Features, "pty") {
		return NewRemoteError(Json{
			"code":    "not_supported",
			"message": "The pi-env daemon cannot run terminals on Windows; update it",
		})
	}
	return nil
}

// requireKept fails with `not_supported` when the daemon was released before kept terminals (on Windows, before Windows' ones).
func requireKept(ctx context.Context, connection *Connection) error {
	info, err := connection.Info(ctx)
	if err != nil {
		return err
	}
	if !slices.Contains(info.Features, "keptPty") {
		return NewRemoteError(Json{
			"code":    "not_supported",
			"message": "The pi-env daemon cannot keep terminals; update it",
		})
	}
	return nil
}

// followTerminal runs op (`pty` or `ptyAttach`) and returns its terminal once `started` or `attached` arrives. Output
// offsets of unkept terminals are counted here; kept terminals' come from the daemon.
func followTerminal(
	ctx context.Context,
	connection *Connection,
	op string,
	body Json,
	onData func(bytes []byte, offset int64),
	scope *string,
) (*RemoteTerminal, error) {
	//portlint:allow ctxbackground the terminal's lifetime is its own AbortController (terminal.ts:follow), which Close/Detach aborts
	//portlint:allow ctxmapping the caller's context only abandons the open/attach: upstream takes no signal, so the request outlives it
	requestContext, cancel := context.WithCancel(context.Background())
	// started carries the opened/attached terminal from the connection's reader.
	started := make(chan *RemoteTerminal, 1)
	// The channel carries upstream's `exited` promise: it settles with the request, which a lost connection also settles.
	exited := make(chan TerminalExit, 1)
	var (
		id      uint32
		session int
		counted int64
	)
	call := connection.Start(requestContext, op, body, RequestOptions{
		OnStart: func(requestID uint32, requestSession int) { id, session = requestID, requestSession },
		OnEvent: func(event Json, payload []byte) {
			switch event["kind"] {
			case "output":
				offset := counted
				if reported, ok := event["offset"].(float64); ok {
					//portlint:allow numbers offset is the daemon's u64 byte offset since start
					offset = int64(reported)
				}
				counted = offset + int64(len(payload))
				if onData != nil {
					onData(payload, offset)
				}
			case "started", "attached":
				keptID, _ := event["kept"].(string)
				if keptID == "" {
					keptID, _ = body["id"].(string)
				}
				req := TerminalRequest{
					Connection: connection,
					ID:         id,
					Session:    session,
					Abort:      cancel,
				}
				if scope != nil && keptID != "" {
					req.KeptScope = *scope
					req.KeptID = keptID
				}
				var attached *TerminalAttached
				if event["kind"] == "attached" {
					from, _ := event["from"].(float64)
					skipped, _ := event["skipped"].(float64)
					end, _ := event["end"].(float64)
					cols, _ := event["cols"].(float64)
					rows, _ := event["rows"].(float64)
					//portlint:allow numbers attached offsets and dimensions come from the daemon's kept terminal state
					attached = &TerminalAttached{
						From:    int64(from),    //portlint:allow numbers daemon wire protocol returns integer byte offset
						Skipped: int64(skipped), //portlint:allow numbers daemon wire protocol returns integer skipped count
						End:     int64(end),     //portlint:allow numbers daemon wire protocol returns integer end offset
						Cols:    int(cols),      //portlint:allow numbers daemon wire protocol returns integer column count
						Rows:    int(rows),      //portlint:allow numbers daemon wire protocol returns integer row count
					}
				}
				pid, _ := event["pid"].(float64)
				//portlint:allow numbers pid is the daemon's u32 process id (daemon/src/pty.rs:run)
				terminal := NewRemoteTerminal(req, int(pid), exited, attached)
				select {
				case started <- terminal:
				default:
				}
			}
		},
	})
	//portlint:allow golifetime ends when the call settles, which the reply or the loss of the connection causes, as the promise settles
	go func() {
		reply, err := call.Wait()
		exitCode, _ := reply.JSON["exitCode"].(float64)
		//portlint:allow numbers exitCode is the daemon's i64 exit_code (daemon/src/sys/unix.rs:298-304); terminal.ts passes it through
		exited <- TerminalExit{ExitCode: int(exitCode), Err: err}
	}()
	// Failing before it started rejects the open; afterwards, Exited carries it.
	select {
	case terminal := <-started:
		return terminal, nil
	case <-call.done:
		select {
		case terminal := <-started:
			return terminal, nil
		default:
		}
		cancel()
		if _, err := call.Wait(); err != nil {
			return nil, err
		}
		return nil, errors.New("The terminal ended before it started")
	case <-ctx.Done():
		cancel()
		return nil, ctx.Err()
	}
}

// OpenTerminal starts a program in a new pseudo-terminal of the daemon behind connection. Fails with `not_supported`
// when the daemon cannot run terminals (a Windows daemon released before them) or, with Keep, cannot keep them. It
// returns once the program runs; a failure before that, such as a missing directory, is the error. The terminal
// outlives ctx: cancelling ctx only abandons the open, and kills an unkept program that was starting.
func OpenTerminal(ctx context.Context, connection *Connection, options TerminalOptions) (*RemoteTerminal, error) {
	if options.Keep != nil {
		if err := requireKept(ctx, connection); err != nil {
			return nil, err
		}
	} else if err := requireTerminals(ctx, connection); err != nil {
		return nil, err
	}
	body := Json{"cwd": options.Cwd, "cols": options.Cols, "rows": options.Rows}
	if options.Argv != nil {
		body["argv"] = options.Argv
	}
	if options.Env != nil {
		body["env"] = options.Env
	}
	if options.InheritEnv != nil {
		body["inheritEnv"] = *options.InheritEnv
	}
	var scope *string
	if options.Keep != nil {
		keep := Json{"scope": options.Keep.Scope}
		if options.Keep.Tag != nil {
			keep["tag"] = options.Keep.Tag
		}
		body["keep"] = keep
		s := options.Keep.Scope
		scope = &s
	}
	return followTerminal(ctx, connection, "pty", body, options.OnData, scope)
}

// AttachTerminal attaches to a kept terminal: the kept output from From on, then live output, until the program ended
// and its output was delivered. Fails with `ENOENT` for an unknown id, `not_supported` when the daemon cannot keep
// terminals.
func AttachTerminal(ctx context.Context, connection *Connection, options AttachTerminalOptions) (*RemoteTerminal, error) {
	if err := requireKept(ctx, connection); err != nil {
		return nil, err
	}
	body := Json{"scope": options.Scope, "id": options.ID, "from": options.From}
	scope := options.Scope
	return followTerminal(ctx, connection, "ptyAttach", body, options.OnData, &scope)
}

// ListTerminals returns the kept terminals of scope, oldest first, ended ones included until they are closed.
func ListTerminals(ctx context.Context, connection *Connection, scope string) ([]KeptTerminal, error) {
	if err := requireKept(ctx, connection); err != nil {
		return nil, err
	}
	reply, err := connection.Request(ctx, "ptyList", Json{"scope": scope}, RequestOptions{})
	if err != nil {
		return nil, err
	}
	rawList, _ := reply.JSON["terminals"].([]any)
	terminals := make([]KeptTerminal, 0, len(rawList))
	for _, item := range rawList {
		entry, ok := item.(Json)
		if !ok {
			continue
		}
		id, _ := entry["id"].(string)
		pid, _ := entry["pid"].(float64)
		cols, _ := entry["cols"].(float64)
		rows, _ := entry["rows"].(float64)
		startedAt, _ := entry["startedAt"].(float64)
		end, _ := entry["end"].(float64)
		var exitCode *int
		if code, ok := entry["exitCode"].(float64); ok {
			//portlint:allow numbers exitCode is the daemon's i64 exit code when ended
			v := int(code)
			exitCode = &v
		}
		//portlint:allow numbers kept terminal fields come from the daemon's ptyList reply
		terminals = append(terminals, KeptTerminal{
			ID:        id,
			Pid:       int(pid), //portlint:allow numbers daemon wire protocol returns integer pid
			Tag:       entry["tag"],
			Cols:      int(cols),        //portlint:allow numbers daemon wire protocol returns integer column count
			Rows:      int(rows),        //portlint:allow numbers daemon wire protocol returns integer row count
			StartedAt: int64(startedAt), //portlint:allow numbers daemon wire protocol returns integer timestamp
			End:       int64(end),       //portlint:allow numbers daemon wire protocol returns integer end offset
			ExitCode:  exitCode,
		})
	}
	return terminals, nil
}

// CloseTerminal kills a kept terminal's program and everything in its session, and forgets its output; `ENOENT` for an
// unknown id.
func CloseTerminal(ctx context.Context, connection *Connection, scope, id string) error {
	if err := requireKept(ctx, connection); err != nil {
		return err
	}
	_, err := connection.Request(ctx, "ptyClose", Json{"scope": scope, "id": id}, RequestOptions{})
	return err
}
