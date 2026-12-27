package env

// Ports packages/env/src/daemon-commands.ts

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	durableenv "github.com/Pi-in-Go/PiG/durable/env"

	"github.com/Pi-in-Go/PiG/internal/jsnumber"
	"github.com/Pi-in-Go/PiG/internal/jsstring"
)

// DaemonCommandsOptions configure how a daemon runs commands: the shell of string commands, and variables added to
// those that inherit.
type DaemonCommandsOptions struct {
	ShellPath string
	// ShellEnv is added to the environment of every command that inherits it, like NodeExecutionEnv's ShellEnv.
	ShellEnv map[string]string
}

// CommandCwd resolves the working directory where a command runs, using the environment's own path rules.
type CommandCwd func(ctx context.Context) (string, error)

// DaemonCommandsExecutionEnv is LocalExecutionEnv with its commands in the daemon too: files stay local (the daemon's
// file calls copy local ones, a round trip slower), Exec and Cleanup are the daemon's. The connection belongs to the
// caller, as for LocalExecutionEnv.
type DaemonCommandsExecutionEnv struct {
	*LocalExecutionEnv
	commands *DaemonCommands
}

var _ durableenv.ExecutionEnv = (*DaemonCommandsExecutionEnv)(nil)

// NewDaemonCommandsExecutionEnv returns a LocalExecutionEnv that runs commands through options.Connection.
func NewDaemonCommandsExecutionEnv(options LocalExecutionEnvOptions) *DaemonCommandsExecutionEnv {
	local := NewLocalExecutionEnv(options)
	env := &DaemonCommandsExecutionEnv{
		LocalExecutionEnv: local,
		commands: NewDaemonCommands(options.Connection, DaemonCommandsOptions{
			ShellPath: options.ShellPath,
			ShellEnv:  options.ShellEnv,
		}),
	}
	env.Self = env
	return env
}

// Exec runs command in the daemon, resolving its working directory with local path rules.
func (e *DaemonCommandsExecutionEnv) Exec(ctx context.Context, command any, options *durableenv.ShellExecOptions) (durableenv.ShellExecResult, error) {
	cwd := e.Cwd()
	if options != nil && options.Cwd != "" {
		cwd = options.Cwd
	}
	folder := func(resolveCtx context.Context) (string, error) {
		return e.AbsolutePath(resolveCtx, cwd)
	}
	return e.commands.Exec(ctx, command, options, folder)
}

// Cleanup kills commands running in the daemon and cleans up the underlying local environment.
func (e *DaemonCommandsExecutionEnv) Cleanup(ctx context.Context) error {
	e.commands.Cleanup()
	return e.LocalExecutionEnv.Cleanup(ctx)
}

// DaemonCommands runs commands for one environment through a daemon, with ExecutionEnv's Exec and Cleanup rules.
type DaemonCommands struct {
	connection *Connection
	shellPath  string
	shellEnv   map[string]string

	mu      sync.Mutex
	running map[uint32]int
}

// NewDaemonCommands returns a DaemonCommands runner for connection and options.
func NewDaemonCommands(connection *Connection, options DaemonCommandsOptions) *DaemonCommands {
	return &DaemonCommands{
		connection: connection,
		shellPath:  options.ShellPath,
		shellEnv:   options.ShellEnv,
		running:    map[uint32]int{},
	}
}

// Exec runs ExecutionEnv.Exec in the daemon, in the folder cwd resolves (within the timeout).
func (d *DaemonCommands) Exec(ctx context.Context, command any, options *durableenv.ShellExecOptions, cwd CommandCwd) (durableenv.ShellExecResult, error) {
	if ctx.Err() != nil {
		return durableenv.ShellExecResult{}, durableenv.NewExecutionError(durableenv.ExecutionErrorAborted, "aborted", nil)
	}
	if options == nil {
		options = &durableenv.ShellExecOptions{}
	}
	if timeout := options.Timeout; timeout != nil {
		if math.IsNaN(*timeout) || math.IsInf(*timeout, 0) || *timeout <= 0 {
			return durableenv.ShellExecResult{}, durableenv.NewExecutionError(durableenv.ExecutionErrorTimeout, "Invalid timeout: must be a finite number of seconds", nil)
		}
		if *timeout*1000 > maxTimeoutMs {
			return durableenv.ShellExecResult{}, durableenv.NewExecutionError(durableenv.ExecutionErrorTimeout, "Invalid timeout: maximum is "+jsnumber.String(maxTimeoutSeconds)+" seconds", nil)
		}
	}
	inheritEnv := options.InheritEnv == nil || *options.InheritEnv
	environment := Json{}
	if inheritEnv {
		for key, value := range d.shellEnv {
			environment[strings.ToValidUTF8(key, "\ufffd")] = value
		}
	}
	for key, value := range options.Env {
		environment[strings.ToValidUTF8(key, "\ufffd")] = value
	}
	request := Json{"env": environment, "inheritEnv": inheritEnv}
	switch typed := command.(type) {
	case string:
		request["command"] = typed
	case []string:
		request["argv"] = slices.Clone(typed)
	default:
		return durableenv.ShellExecResult{}, durableenv.NewExecutionError(durableenv.ExecutionErrorSpawnError, fmt.Sprintf("command must be a string or []string, not %T", command), nil)
	}
	if d.shellPath != "" {
		request["shellPath"] = d.shellPath
	}
	if options.Timeout != nil {
		request["timeoutMs"] = *options.Timeout * 1000
	}
	if options.Spill != nil {
		request["spill"] = Json{"afterBytes": options.Spill.AfterBytes, "afterLines": options.Spill.AfterLines}
	}
	if window := options.Window; window != nil {
		request["window"] = Json{"maxBytes": window.MaxBytes, "maxLines": window.MaxLines, "minIntervalMs": window.MinIntervalMs, "bytesPerSecond": window.BytesPerSecond}
	}

	var (
		stateMu       sync.Mutex
		callbackError *durableenv.ExecutionError
		settled       bool
		running       uint32
		hasRunning    bool
	)
	// The request's own context: cancelled by the caller's, or by a failing callback.
	//portlint:allow ctxmapping the request's own controller, aborted by the caller's signal or a failing callback (daemon-commands.ts:111-113)
	requestContext, cancel := context.WithCancel(context.Background())
	defer cancel()
	stopForwarding := context.AfterFunc(ctx, cancel)
	defer stopForwarding()
	// The daemon enforces the timeout once it runs the command. This timer also covers starting the connection and a
	// daemon that stopped answering (a rebooting host), so the call ends on time whatever the daemon does.
	var timedOut atomic.Bool
	if options.Timeout != nil {
		//portlint:allow numbers the timeout was validated above as a finite, positive number of seconds within maxTimeoutMs, so the Duration conversion cannot overflow (daemon-commands.ts exec: timeout * 1000)
		timer := time.AfterFunc(time.Duration(*options.Timeout*float64(time.Second)), func() {
			if requestContext.Err() != nil {
				return
			}
			timedOut.Store(true)
			cancel()
		})
		defer timer.Stop()
	}
	stopped := func() *durableenv.ExecutionError {
		if timedOut.Load() {
			return execTimeout(options.Timeout)
		}
		return durableenv.NewExecutionError(durableenv.ExecutionErrorAborted, "aborted", nil)
	}
	folder, err := cwd(requestContext)
	if err != nil {
		if requestContext.Err() != nil {
			return durableenv.ShellExecResult{}, stopped()
		}
		return durableenv.ShellExecResult{}, durableenv.NewExecutionError(durableenv.ExecutionErrorUnknown, err.Error(), nil)
	}
	// Pi reads controller.signal.aborted here; a caller's context that ended is forwarded to requestContext by its AfterFunc, which may not have run yet.
	if requestContext.Err() != nil || ctx.Err() != nil {
		return durableenv.ShellExecResult{}, stopped()
	}
	request["cwd"] = folder
	onEvent := func(event Json, payload []byte) {
		stateMu.Lock()
		skip := settled || callbackError != nil
		stateMu.Unlock()
		if skip || event["kind"] != "output" {
			return
		}
		text := jsstring.FromUTF8(payload)
		if text == "" || options.OnOutput == nil {
			return
		}
		info := durableenv.ShellOutputInfo{Stream: durableenv.ShellStdout}
		if event["stream"] == "stderr" {
			info.Stream = durableenv.ShellStderr
		}
		if skipped, ok := event["skipped"].(Json); ok {
			bytes, _ := skipped["bytes"].(float64)
			newlines, _ := skipped["newlines"].(float64)
			//portlint:allow numbers skipped counts are the daemon's u64 integers (daemon/src/window.rs:188-189); daemon-commands.ts:157 passes them through
			info.Skipped = &durableenv.ShellOutputSkip{Bytes: int(bytes), Newlines: int(newlines), EndsWithNewline: skipped["endsWithNewline"] == true}
		}
		if err := callOnOutput(options.OnOutput, ctx, text, info); err != nil {
			stateMu.Lock()
			callbackError = durableenv.NewExecutionError(durableenv.ExecutionErrorCallbackError, err.Error(), err)
			stateMu.Unlock()
			cancel()
		}
	}
	defer func() {
		stateMu.Lock()
		settled = true
		current, started := running, hasRunning
		stateMu.Unlock()
		if started {
			d.mu.Lock()
			delete(d.running, current)
			d.mu.Unlock()
		}
	}()
	reply, err := d.connection.Request(requestContext, "exec", request, RequestOptions{
		OnEvent: onEvent,
		OnStart: func(id uint32, session int) {
			stateMu.Lock()
			running, hasRunning = id, true
			stateMu.Unlock()
			d.mu.Lock()
			d.running[id] = session
			d.mu.Unlock()
		},
	})
	stateMu.Lock()
	failedCallback := callbackError
	stateMu.Unlock()
	if failedCallback != nil {
		return durableenv.ShellExecResult{}, failedCallback
	}
	if err != nil {
		return durableenv.ShellExecResult{}, execFailure(err, options.Timeout, stopped)
	}
	exitCode, _ := reply.JSON["exitCode"].(float64)
	//portlint:allow numbers exitCode is the daemon's i64 exit_code (daemon/src/sys/unix.rs:298-304); daemon-commands.ts:171 passes it through
	result := durableenv.ShellExecResult{ExitCode: int(exitCode)}
	if spill, ok := reply.JSON["spillPath"].(string); ok {
		result.SpillPath = spill
	}
	return result, nil
}

// Cleanup kills the running commands without aborting them, so they settle with their killed status, as Node's do.
func (d *DaemonCommands) Cleanup() {
	d.mu.Lock()
	running := d.running
	d.running = map[uint32]int{}
	d.mu.Unlock()
	for id, session := range running {
		d.connection.Kill(id, session)
	}
}

// callOnOutput delivers text to the caller's callback; a panic is what a throw is upstream.
func callOnOutput(onOutput func(context.Context, string, durableenv.ShellOutputInfo), ctx context.Context, text string, info durableenv.ShellOutputInfo) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = durableenv.ToError(recovered)
		}
	}()
	onOutput(ctx, text, info)
	return nil
}

// execFailure maps the daemon's error of a command to an ExecutionError.
func execFailure(err error, timeout *float64, stopped func() *durableenv.ExecutionError) *durableenv.ExecutionError {
	remote, ok := errors.AsType[*RemoteError](err)
	if !ok {
		return durableenv.NewExecutionError(durableenv.ExecutionErrorUnknown, err.Error(), nil)
	}
	var failure *durableenv.ExecutionError
	switch remote.Code {
	case "timeout":
		failure = execTimeout(timeout)
	case "aborted":
		failure = stopped()
	case "shell_unavailable", "spawn_error":
		failure = durableenv.NewExecutionError(durableenv.ExecutionErrorCode(remote.Code), remote.Message, nil)
	default:
		failure = durableenv.NewExecutionError(durableenv.ExecutionErrorUnknown, remote.Message, nil)
	}
	if spill, ok := remote.Fields["spillPath"].(string); ok {
		failure.SpillPath = spill
	}
	// This call's own timer may have cancelled the command first, which the daemon then reports as `aborted`.
	exitCode, hasExitCode := remote.Fields["exitCode"].(float64)
	exitedAfterMs, hasExitedAfterMs := remote.Fields["exitedAfterMs"].(float64)
	if failure.Code == durableenv.ExecutionErrorTimeout && hasExitCode && hasExitedAfterMs {
		//portlint:allow numbers exitCode is the daemon's i64 exit code
		failure.Exited = &durableenv.ExecutionExited{ExitCode: int(exitCode), AfterMs: exitedAfterMs}
	}
	return failure
}

// execTimeout is the error of a command that ran past its timeout.
func execTimeout(timeout *float64) *durableenv.ExecutionError {
	seconds := "undefined"
	if timeout != nil {
		seconds = jsnumber.String(*timeout)
	}
	return durableenv.NewExecutionError(durableenv.ExecutionErrorTimeout, "timeout:"+seconds, nil)
}
