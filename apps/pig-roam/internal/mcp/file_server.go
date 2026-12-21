package mcp

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/durable/env"
	pigmcp "github.com/Pi-in-Go/PiG/mcp"
)

// MachineProgram specifies a stdio program started via MachineProcessStarter.
// Upstream: @earendil-works/p4/v1/worker/environments (`MachineProcessStarter`).
type MachineProgram struct {
	Argv     []string
	Env      map[string]string
	OnStdout func([]byte)
	OnStderr func([]byte)
}

// MachineProcessStarter starts a process at an ExecutionEnv location.
// Upstream: @earendil-works/p4/v1/worker/environments (`MachineProcessStarter`).
type MachineProcessStarter interface {
	Start(ctx context.Context, execEnv env.ExecutionEnv, program MachineProgram) (pigmcp.McpPipe, error)
}

// MachineProcessStarterFunc adapts a function into MachineProcessStarter.
type MachineProcessStarterFunc func(ctx context.Context, execEnv env.ExecutionEnv, program MachineProgram) (pigmcp.McpPipe, error)

func (f MachineProcessStarterFunc) Start(ctx context.Context, execEnv env.ExecutionEnv, program MachineProgram) (pigmcp.McpPipe, error) {
	return f(ctx, execEnv, program)
}

// FileServerSources supplies the open harness and machine process starter at each attempt.
// Upstream: apps/p4/plugins/mcp/file-server.ts:48-51.
type FileServerSources struct {
	Harness func() FileServersHarness
	Starter func() MachineProcessStarter
}

// FileServerEvents notifies the owner when a run's tools or status changes.
// Upstream: apps/p4/plugins/mcp/file-server.ts:54.
type FileServerEvents struct {
	Tools  func()
	Status func()
}

type noMachineError struct{}

func (noMachineError) Error() string {
	return "mcp: the agents can't work on this machine here"
}

// FileServerRun manages one `mcp.json` stdio server's attempts at one location.
// Upstream: apps/p4/plugins/mcp/file-server.ts:63-258.
type FileServerRun struct {
	Server   FileServer
	location harness.Location
	sources  FileServerSources
	events   FileServerEvents

	mu           sync.Mutex
	status       McpStatus
	listing      *Listing
	live         *pigmcp.Client
	waiters      map[chan struct{}]struct{}
	firstSettled chan struct{}
	firstOnce    sync.Once
	cancelRun    context.CancelFunc
	runDone      chan struct{}
	started      bool
	stopped      bool
}

// NewFileServerRun creates a FileServerRun for server at location.
func NewFileServerRun(
	server FileServer,
	location harness.Location,
	sources FileServerSources,
	events FileServerEvents,
) *FileServerRun {
	return &FileServerRun{
		Server:       server,
		location:     location,
		sources:      sources,
		events:       events,
		status:       firstConnectStatus,
		waiters:      make(map[chan struct{}]struct{}),
		firstSettled: make(chan struct{}),
	}
}

// Status returns the run's current McpStatus.
func (r *FileServerRun) Status() McpStatus {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.status
}

// Listing returns the run's last Listing (nil if none yet).
func (r *FileServerRun) Listing() *Listing {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.listing
}

// Starting reports whether the server is on its first connect with no listing yet.
// Upstream: apps/p4/plugins/mcp/file-server.ts:101-103.
func (r *FileServerRun) Starting() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.listing == nil && FirstConnect(r.status)
}

// Start begins the attempt loop under own. Once.
// Upstream: apps/p4/plugins/mcp/file-server.ts:106-109.
func (r *FileServerRun) Start(own context.Context) {
	if own == nil {
		own = context.Background()
	}
	r.mu.Lock()
	if r.started {
		r.mu.Unlock()
		return
	}
	r.started = true
	runCtx, cancel := context.WithCancel(own)
	done := make(chan struct{})
	r.cancelRun = cancel
	r.runDone = done
	r.mu.Unlock()

	go func() {
		defer close(done)
		r.runLoop(runCtx)
	}()
}

// Stop cancels all attempts and waits for the active program to exit. Safe to repeat.
// Upstream: apps/p4/plugins/mcp/file-server.ts:112-124.
func (r *FileServerRun) Stop() {
	r.mu.Lock()
	if !r.started {
		r.stopped = true
		r.resolveFirstLocked()
		r.notifyWaitersLocked()
		r.mu.Unlock()
		return
	}
	r.stopped = true
	cancel := r.cancelRun
	done := r.runDone
	r.notifyWaitersLocked()
	r.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
	r.mu.Lock()
	r.resolveFirstLocked()
	hadListing := r.listing != nil
	r.listing = nil
	r.mu.Unlock()
	if hadListing && r.events.Tools != nil {
		r.events.Tools()
	}
}

// Settled blocks until the first attempt connects, fails, stops, or ctx cancels.
// Upstream: apps/p4/plugins/mcp/file-server.ts:127-129.
func (r *FileServerRun) Settled(ctx context.Context) error {
	select {
	case <-r.firstSettled:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Call invokes tool with args, waiting out an active connecting state; returns an
// invalid-args error if disconnected or stopped.
// Upstream: apps/p4/plugins/mcp/file-server.ts:135-154.
func (r *FileServerRun) Call(ctx context.Context, tool string, args map[string]any) (any, error) {
	for {
		r.mu.Lock()
		stopped := r.stopped
		status := r.status
		client := r.live
		if stopped || status.Kind != "connecting" {
			r.mu.Unlock()
			if stopped || client == nil {
				details := ""
				if !stopped {
					if prob := StatusProblem(status); prob != nil {
						details = prob.Details
					}
				}
				suffix := ""
				if details != "" {
					suffix = ": " + details
				}
				return nil, invalidArgsError(
					fmt.Sprintf(`mcp: the MCP server "%s" is not connected%s`, r.Server.Name, suffix),
					Message("notConnected"),
				)
			}
			res, err := client.CallTool(ctx, tool, args, pigmcp.RequestOptions{})
			if err != nil {
				var mcpErr *pigmcp.McpError
				if !errors.As(err, &mcpErr) {
					r.mu.Lock()
					l := r.listing
					r.mu.Unlock()
					if l != nil && l.Check != nil {
						l.Check()
					}
				}
				return nil, err
			}
			return res, nil
		}
		ch := make(chan struct{})
		r.waiters[ch] = struct{}{}
		r.mu.Unlock()

		select {
		case <-ch:
		case <-ctx.Done():
			r.mu.Lock()
			delete(r.waiters, ch)
			r.mu.Unlock()
			return nil, ctx.Err()
		}
	}
}

func (r *FileServerRun) resolveFirstLocked() {
	r.firstOnce.Do(func() {
		close(r.firstSettled)
	})
}

func (r *FileServerRun) notifyWaitersLocked() {
	for ch := range r.waiters {
		close(ch)
		delete(r.waiters, ch)
	}
}

func (r *FileServerRun) setStatus(status McpStatus) {
	r.mu.Lock()
	wasStarting := r.listing == nil && FirstConnect(r.status)
	r.status = status
	if status.Kind != "connecting" {
		r.resolveFirstLocked()
	}
	nowStarting := r.listing == nil && FirstConnect(r.status)
	r.notifyWaitersLocked()
	r.mu.Unlock()

	if r.events.Status != nil {
		r.events.Status()
	}
	if wasStarting && !nowStarting && r.events.Tools != nil {
		r.events.Tools()
	}
}

func (r *FileServerRun) runLoop(ctx context.Context) {
	pause := FirstPauseMs
	for ctx.Err() == nil {
		pause = r.attemptOnce(ctx, pause)
	}
}

func (r *FileServerRun) attemptOnce(ctx context.Context, pause time.Duration) time.Duration {
	r.setStatus(McpStatus{Kind: "connecting", Problem: StatusProblem(r.Status())})

	var transport *pigmcp.PipeTransport
	var client *pigmcp.Client
	var lasted time.Duration
	var failure error

	execEnv, err := r.envForAttempt(ctx)
	if err != nil {
		failure = err
	} else {
		starter := r.sources.Starter()
		if starter == nil {
			failure = errors.New("mcp: no program starts while the machine part is not here")
		} else {
			argv := make([]string, 0, 1+len(r.Server.Args))
			argv = append(argv, r.Server.Command)
			argv = append(argv, r.Server.Args...)
			envCopy := make(map[string]string, len(r.Server.Env))
			for k, v := range r.Server.Env {
				envCopy[k] = v
			}

			transport = pigmcp.NewPipeTransport(pigmcp.PipeTransportOptions{
				Open: func(handlers pigmcp.McpPipeHandlers) (pigmcp.McpPipe, error) {
					return starter.Start(ctx, execEnv, MachineProgram{
						Argv:     argv,
						Env:      envCopy,
						OnStdout: handlers.OnStdout,
						OnStderr: handlers.OnStderr,
					})
				},
				MaxStderrBytes: stdioMaxStderrBytes,
			})

			reqTimeout := 0
			if r.Server.TimeoutMs != nil {
				reqTimeout = *r.Server.TimeoutMs
			}
			client = pigmcp.NewClient(pigmcp.ClientOptions{
				Implementation: pigmcp.Implementation{
					Name:    ClientInfo.Name,
					Title:   ClientInfo.Title,
					Version: ClientInfo.Version,
				},
				Protocol:         pigmcp.McpProtocolMode(r.Server.Protocol),
				RequestTimeoutMs: reqTimeout,
			})
			if _, err := client.Connect(ctx, transport); err != nil {
				failure = err
			} else {
				since := time.Now()
				liveClient := client
				failure = FollowTools(ctx, liveClient, pigmcp.StatelessProtocolVersion, func(listing Listing) {
					r.listed(liveClient, listing)
				})
				lasted = time.Since(since)
			}
		}
	}

	r.mu.Lock()
	r.live = nil
	r.mu.Unlock()
	if client != nil {
		_ = client.Close()
	}

	if ctx.Err() != nil {
		return FirstPauseMs
	}
	stderr := ""
	if transport != nil {
		stderr = transport.Stderr()
	}
	var problem Problem
	if failure != nil {
		problem = fileProblemOf(failure, stderr)
	} else {
		problem = ClosedProblem(stderr)
	}
	r.setStatus(McpStatus{Kind: "failed", Problem: &problem})
	return PauseAfter(ctx, lasted, pause)
}

func (r *FileServerRun) listed(client *pigmcp.Client, listing Listing) {
	r.mu.Lock()
	r.listing = &listing
	r.live = client
	alreadyConnected := r.status.Kind == "connected"
	r.mu.Unlock()

	if r.events.Tools != nil {
		r.events.Tools()
	}
	if !alreadyConnected {
		r.setStatus(connectedStatus)
	}
}

func (r *FileServerRun) envForAttempt(ctx context.Context) (env.ExecutionEnv, error) {
	if r.sources.Harness == nil {
		return nil, noMachineError{}
	}
	h := r.sources.Harness()
	if h == nil {
		return nil, noMachineError{}
	}
	at, err := h.Env(ctx, r.location)
	if err != nil {
		return nil, err
	}
	if at == nil {
		return nil, noMachineError{}
	}
	if r.Server.Cwd == nil {
		return at, nil
	}
	folder, err := at.AbsolutePath(ctx, *r.Server.Cwd)
	if err != nil {
		return nil, err
	}
	there, err := h.Env(ctx, harness.Location{
		Machine: r.location.Machine,
		Folder:  base.FolderPath(folder),
	})
	if err != nil {
		return nil, err
	}
	if there == nil {
		return nil, noMachineError{}
	}
	return there, nil
}

func fileProblemOf(err error, stderr string) Problem {
	var nm noMachineError
	if errors.As(err, &nm) {
		return Problem{Message: Message("noMachine"), Details: ""}
	}
	return ProblemOf(err, "stdio", stderr)
}
