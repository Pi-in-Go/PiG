package terminals

// The terminals host on the server (TerminalHost, one per Pi): every terminal
// of every session as a RunningTerminal, each attached to its machine's kept
// terminal, reattaching across restarts/lost connections with exponential
// backoff, watching sessions for archival/removal, and executing keyed agent
// calls once. Ports apps/p4/plugins/terminals/host.ts.

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/google/uuid"
)

const (
	retryFirstMs = 1000
	retryMaxMs   = 30_000
)

var defaultHostSize = TerminalSize{Cols: 80, Rows: 24}

// Opening describes a terminal to open.
type Opening struct {
	Session  base.SessionId
	Location harness.Location
	Name     string
	Opener   things.Caller
	Cols     int
	Rows     int
	Scheme   string // "light" or "dark"
}

// RunningTerminalsKind is either "live" or "restarting".
type RunningTerminals struct {
	Kind    string
	Host    *TerminalHost
	Screens map[base.SessionId][]TerminalScreen
}

// RunningTerminalsRegistry is the plugin registry `pi.terminals.running` v1.
var RunningTerminalsRegistry = mustRunningTerminalsRegistry()

func mustRunningTerminalsRegistry() registries.Registry[RunningTerminals, RunningTerminals] {
	r, err := registries.DefineRegistry[RunningTerminals, RunningTerminals](PluginID("running"), registries.DefineRegistryOptions{Version: 1})
	if err != nil {
		panic(fmt.Sprintf("terminals: define RunningTerminalsRegistry: %v", err))
	}
	return r
}

// ComposeRunningTerminals returns the single host contribution or "restarting".
func ComposeRunningTerminals(table registries.RegistryTable[RunningTerminals], ctx registries.ComposeContext) (RunningTerminals, error) {
	if len(table) > 1 && ctx.Report != nil {
		plugins := make([]string, len(table))
		for i, entry := range table {
			plugins[i] = entry.Plugin
		}
		ctx.Report(registries.RegistryConflict{
			Message: "only the terminals plugin's host gives this",
			Plugins: plugins,
		})
	}
	if len(table) == 0 {
		return RunningTerminals{Kind: "restarting"}, nil
	}
	return table[0].Value, nil
}

// LiveHost returns the live TerminalHost or an invalid("args") restarting error.
func LiveHost(running RunningTerminals) (*TerminalHost, error) {
	if running.Kind == "live" && running.Host != nil {
		return running.Host, nil
	}
	return nil, data.Invalid(
		"args",
		"terminals: the terminals restart; try again",
		messageToJSON(Message("restarting")),
	)
}

// KeptTerminalInfo describes a kept terminal reported by a machine daemon.
type KeptTerminalInfo struct {
	ID        string
	Tag       any
	StartedAt base.EpochMs
	ExitCode  *int
}

// KeptAttachResult describes a successful attachment to a kept terminal.
type KeptAttachResult struct {
	Remote  RemoteTerminal
	From    int
	End     int
	Skipped int
	Cols    int
	Rows    int
}

// KeptOpenRequest configures opening a new kept terminal on a machine.
type KeptOpenRequest struct {
	CWD    base.FolderPath
	Env    map[string]string
	Cols   int
	Rows   int
	Scope  string
	Tag    KeptTag
	OnData func(bytes []byte, offset int)
}

// KeptAttachRequest configures attaching to an existing kept terminal.
type KeptAttachRequest struct {
	Scope  string
	ID     string
	From   int
	OnData func(bytes []byte, offset int)
}

// KeptTerminals abstracts a machine daemon's kept-terminal operations.
type KeptTerminals interface {
	Open(ctx context.Context, req KeptOpenRequest) (RemoteTerminal, error)
	Attach(ctx context.Context, req KeptAttachRequest) (KeptAttachResult, error)
	List(ctx context.Context, scope string) ([]KeptTerminalInfo, error)
	Close(ctx context.Context, scope, id string) error
}

// MachineEndpoint is a reachable machine's home folder and optional KeptTerminals.
type MachineEndpoint struct {
	Home      base.FolderPath
	Terminals KeptTerminals
}

// MachineReach abstracts reaching a machine from a session.
type MachineReach interface {
	Reach(ctx context.Context, session base.SessionId, machine harness.MachineId) (*MachineEndpoint, error)
}

// RemoteError carries a machine error code (e.g. "ENOENT", "ECONNRESET", "not_supported").
type RemoteError struct {
	Code    string
	Message string
}

func (e *RemoteError) Error() string { return e.Message }

// CodeOf extracts a RemoteError code if present.
func CodeOf(err error) string {
	var re *RemoteError
	if errors.As(err, &re) {
		return re.Code
	}
	return ""
}

// SessionArchivalWatcher checks if a session is archived/removed and watches for session disappearance.
type SessionArchivalWatcher interface {
	IsGone(ctx context.Context, session base.SessionId) (bool, error)
	WatchGone(ctx context.Context, session base.SessionId) <-chan struct{}
}

// WorldSessionWatcher implements SessionArchivalWatcher using *things.World.
type WorldSessionWatcher struct {
	World *things.World
	Poll  time.Duration
}

// IsGone reports whether session is archived or missing in World.
func (w WorldSessionWatcher) IsGone(_ context.Context, session base.SessionId) (bool, error) {
	if w.World == nil {
		return false, nil
	}
	ans := w.World.Answers(string(session), things.ServerCaller())
	if ans[string(session)] == nil {
		return true, nil
	}
	return false, nil
}

// WatchGone emits when session disappears from World until ctx is cancelled.
func (w WorldSessionWatcher) WatchGone(ctx context.Context, session base.SessionId) <-chan struct{} {
	ch := make(chan struct{})
	poll := w.Poll
	if poll <= 0 {
		poll = 250 * time.Millisecond
	}
	go func() {
		defer close(ch)
		ticker := time.NewTicker(poll)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				gone, err := w.IsGone(ctx, session)
				if err == nil && gone {
					return
				}
			}
		}
	}()
	return ch
}

type retryState struct {
	timer *time.Timer
	delay int
}

type followedSession struct {
	terminals map[TerminalId]struct{}
	cancel    context.CancelFunc
}

type inFlightCall struct {
	done   chan struct{}
	result CallResult
	err    error
}

// HostOptions configures a TerminalHost.
type HostOptions struct {
	PiID        string
	Store       *StoreClient
	Reach       MachineReach
	Watcher     SessionArchivalWatcher
	Ghostty     Ghostty
	Published   *base.FollowedValue[RunningTerminals]
	ReportError func(what string, err error)
	Now         func() base.EpochMs
}

// TerminalHost holds every terminal of every session for one life of the host.
type TerminalHost struct {
	mu          sync.Mutex
	piID        string
	store       *StoreClient
	reach       MachineReach
	watcher     SessionArchivalWatcher
	ghostty     Ghostty
	published   *base.FollowedValue[RunningTerminals]
	reportError func(what string, err error)
	now         func() base.EpochMs

	terminals map[TerminalId]*RunningTerminal
	sessions  map[base.SessionId]*followedSession
	retries   map[TerminalId]*retryState
	through   map[TerminalId]KeptTerminals
	calls     map[base.SessionId]map[string]*inFlightCall
	screens   map[base.SessionId][]TerminalScreen

	scope   string
	ctx     context.Context
	cancel  context.CancelFunc
	stopped bool
	wg      sync.WaitGroup
}

// NewTerminalHost constructs a TerminalHost.
func NewTerminalHost(opts HostOptions) *TerminalHost {
	ghostty := opts.Ghostty
	if ghostty == nil {
		ghostty = WazeroGhostty{}
	}
	published := opts.Published
	if published == nil {
		published = base.NewFollowedValue(RunningTerminals{Kind: "restarting"})
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = base.EpochNow
	}
	return &TerminalHost{
		piID:        opts.PiID,
		store:       opts.Store,
		reach:       opts.Reach,
		watcher:     opts.Watcher,
		ghostty:     ghostty,
		published:   published,
		reportError: opts.ReportError,
		now:         nowFn,
		terminals:   make(map[TerminalId]*RunningTerminal),
		sessions:    make(map[base.SessionId]*followedSession),
		retries:     make(map[TerminalId]*retryState),
		through:     make(map[TerminalId]KeptTerminals),
		calls:       make(map[base.SessionId]map[string]*inFlightCall),
		screens:     make(map[base.SessionId][]TerminalScreen),
	}
}

// Published returns the observable RunningTerminals state.
func (h *TerminalHost) Published() *base.FollowedValue[RunningTerminals] {
	return h.published
}

// Scope returns the kept terminals' scope of this Pi on every machine.
func (h *TerminalHost) Scope() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.scope
}

// Start reads stored terminals, reattaches each, and publishes live state under ctx.
func (h *TerminalHost) Start(ctx context.Context) error {
	hostCtx, cancel := context.WithCancel(ctx)
	h.mu.Lock()
	h.ctx = hostCtx
	h.cancel = cancel
	h.scope = PluginID("kept") + ":" + h.piID
	h.mu.Unlock()

	var rows []StoredTerminal
	if h.store != nil {
		after := ""
		for {
			page, next, err := h.store.StoredAll(hostCtx, 100, after)
			if err != nil {
				cancel()
				return err
			}
			rows = append(rows, page...)
			if next == "" {
				break
			}
			after = next
		}
	}

	h.mu.Lock()
	if h.stopped {
		h.mu.Unlock()
		return nil
	}
	for _, row := range rows {
		running := h.holdLocked(row, defaultHostSize)
		r := running
		h.goBackgroundLocked("reattaching", func(bctx context.Context) error {
			return h.reattach(bctx, r, "fresh")
		})
	}
	h.publishLocked("")
	h.mu.Unlock()
	return nil
}

// Stop releases every terminal without closing its kept program, cancels background tasks, and waits for goroutines.
func (h *TerminalHost) Stop() {
	h.mu.Lock()
	if h.stopped {
		h.mu.Unlock()
		h.wg.Wait()
		return
	}
	h.stopped = true
	cancel := h.cancel
	for _, rt := range h.retries {
		rt.timer.Stop()
	}
	h.retries = make(map[TerminalId]*retryState)
	for _, sess := range h.sessions {
		sess.cancel()
	}
	h.sessions = make(map[base.SessionId]*followedSession)
	all := make([]*RunningTerminal, 0, len(h.terminals))
	for _, r := range h.terminals {
		all = append(all, r)
	}
	h.terminals = make(map[TerminalId]*RunningTerminal)
	h.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	for _, r := range all {
		r.Release()
	}
	h.published.Set(RunningTerminals{Kind: "restarting"})
	h.wg.Wait()
}

// Held returns terminal of any session while held.
func (h *TerminalHost) Held(terminal TerminalId) *RunningTerminal {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.terminals[terminal]
}

// Find returns session's terminal, or nil if absent.
func (h *TerminalHost) Find(session base.SessionId, terminal TerminalId) *RunningTerminal {
	h.mu.Lock()
	defer h.mu.Unlock()
	r := h.terminals[terminal]
	if r != nil && r.Row().Session == session {
		return r
	}
	return nil
}

// OfSession returns session's terminals ordered oldest first.
func (h *TerminalHost) OfSession(session base.SessionId) []*RunningTerminal {
	h.mu.Lock()
	sess := h.sessions[session]
	if sess == nil {
		h.mu.Unlock()
		return nil
	}
	out := make([]*RunningTerminal, 0, len(sess.terminals))
	for id := range sess.terminals {
		if r := h.terminals[id]; r != nil {
			out = append(out, r)
		}
	}
	h.mu.Unlock()
	sort.Slice(out, func(i, j int) bool {
		return out[i].Row().OpenedAt < out[j].Row().OpenedAt
	})
	return out
}

// Open opens a new terminal as opening describes, under the host's own context.
func (h *TerminalHost) Open(opening Opening) (*RunningTerminal, error) {
	ctx := h.ownCtx()
	terminals, err := h.keptTerminals(ctx, opening.Session, opening.Location.Machine)
	if err != nil {
		return nil, err
	}
	terminal := TerminalId(uuid.NewString())
	row := StoredTerminal{
		Session:  opening.Session,
		Terminal: terminal,
		Number:   1,
		Name:     opening.Name,
		Location: opening.Location,
		Opener:   opening.Opener,
		OpenedAt: h.now(),
		Run:      TerminalRun{Kind: "running"},
	}
	if h.store != nil {
		inserted, err := h.store.Insert(ctx, opening.Session, terminal, opening.Name, opening.Location, opening.Opener)
		if err != nil {
			return nil, err
		}
		row = inserted
	}

	h.mu.Lock()
	if h.stopped {
		h.mu.Unlock()
		if h.store != nil {
			_ = h.store.Remove(context.Background(), opening.Session, terminal)
		}
		return nil, errors.New("terminals: host stopped")
	}
	running := h.holdLocked(row, TerminalSize{Cols: opening.Cols, Rows: opening.Rows})
	h.publishLocked(opening.Session)
	scope := h.scope
	h.mu.Unlock()

	early := newEarlyBuffer(running)
	scheme := opening.Scheme
	if scheme == "" {
		scheme = ColorSchemeDark
	}
	colorfgbg := "0;15"
	if scheme == ColorSchemeDark {
		colorfgbg = "15;0"
	}
	remote, err := terminals.Open(ctx, KeptOpenRequest{
		CWD: opening.Location.Folder,
		Env: map[string]string{
			"TERM":      "xterm-256color",
			"COLORTERM": "truecolor",
			"COLORFGBG": colorfgbg,
		},
		Cols:   opening.Cols,
		Rows:   opening.Rows,
		Scope:  scope,
		Tag:    tagFor(row),
		OnData: early.onData,
	})
	if err != nil {
		h.let(running)
		if h.store != nil {
			_ = h.store.Remove(ctx, opening.Session, terminal)
		}
		return nil, refusalOfOpen(err)
	}

	kept := remote.KeptID()
	if h.store != nil {
		if err := h.store.SetKept(ctx, opening.Session, terminal, kept); err != nil {
			remote.Detach()
			_ = terminals.Close(ctx, scope, kept)
			h.let(running)
			_ = h.store.Remove(ctx, opening.Session, terminal)
			return nil, err
		}
	}
	running.UpdateRow(func(row *StoredTerminal) { row.Kept = kept })
	running.Attached(remote, Attach{
		Kind:     "continued",
		From:     0,
		LiveFrom: 0,
		Cols:     opening.Cols,
		Rows:     opening.Rows,
	})

	h.mu.Lock()
	h.through[terminal] = terminals
	h.mu.Unlock()

	early.flush()
	h.follow(running, remote)
	return running, nil
}

// Close kills running's kept program and removes its row.
func (h *TerminalHost) Close(running *RunningTerminal) error {
	ctx := h.ownCtx()
	h.kill(ctx, running)
	row := running.Row()
	h.let(running)
	if h.store != nil {
		return h.store.Remove(ctx, row.Session, row.Terminal)
	}
	return nil
}

// Once executes effect at most once per (session, key), deduplicating concurrent reruns
// and rejecting calls begun before a server/host restart.
func (h *TerminalHost) Once(ctx context.Context, session base.SessionId, key string, effect func(ctx context.Context) (CallResult, error)) (CallResult, error) {
	h.mu.Lock()
	calls := h.calls[session]
	if calls == nil {
		calls = make(map[string]*inFlightCall)
		h.calls[session] = calls
	}
	if first, ok := calls[key]; ok {
		h.mu.Unlock()
		select {
		case <-first.done:
			return first.result, first.err
		case <-ctx.Done():
			return CallResult{}, ctx.Err()
		}
	}
	flight := &inFlightCall{done: make(chan struct{})}
	calls[key] = flight
	h.mu.Unlock()

	own := h.ownCtx()
	go func() {
		defer func() {
			close(flight.done)
			h.mu.Lock()
			if cur := h.calls[session]; cur != nil && cur[key] == flight {
				delete(cur, key)
				if len(cur) == 0 {
					delete(h.calls, session)
				}
			}
			h.mu.Unlock()
		}()
		if h.store != nil {
			begun, err := h.store.BeginCall(own, session, key)
			if err != nil {
				flight.err = err
				return
			}
			switch begun.Kind {
			case "done":
				if begun.Result != nil {
					flight.result = *begun.Result
				}
				return
			case "begun":
				flight.err = interruptedError()
				return
			}
		}
		res, err := effect(own)
		if err != nil {
			if h.store != nil {
				_ = h.store.DropCall(own, session, key)
			}
			flight.err = err
			return
		}
		if h.store != nil {
			if err := h.store.EndCall(own, session, key, res); err != nil {
				flight.err = err
				return
			}
		}
		flight.result = res
	}()

	select {
	case <-flight.done:
		return flight.result, flight.err
	case <-ctx.Done():
		return CallResult{}, ctx.Err()
	}
}

// Rename renames running ("" clears the name).
func (h *TerminalHost) Rename(ctx context.Context, running *RunningTerminal, name string) error {
	row := running.Row()
	if h.store != nil {
		if err := h.store.Rename(ctx, row.Session, row.Terminal, name); err != nil {
			return err
		}
	}
	running.UpdateRow(func(row *StoredTerminal) { row.Name = name })
	return nil
}

// HomeOf returns machine's home folder as the server reaches it from session.
func (h *TerminalHost) HomeOf(ctx context.Context, session base.SessionId, machine harness.MachineId) (base.FolderPath, error) {
	ep, err := h.reachMachine(ctx, session, machine)
	if err != nil {
		return "", err
	}
	return ep.Home, nil
}

// ReadTo advances the agents' read cursor of running to readAt.
func (h *TerminalHost) ReadTo(ctx context.Context, running *RunningTerminal, readAt int) error {
	row := running.Row()
	if readAt <= row.ReadAt {
		return nil
	}
	running.UpdateRow(func(row *StoredTerminal) { row.ReadAt = max(row.ReadAt, readAt) })
	if h.store != nil {
		return h.store.SetReadAt(ctx, row.Session, row.Terminal, readAt)
	}
	return nil
}

// Foreground returns the foreground job name of running ("process <pid>" when unnamed), or nil.
func (h *TerminalHost) Foreground(ctx context.Context, running *RunningTerminal) *string {
	att := running.Attachment()
	if att == nil || running.Ended() {
		return nil
	}
	job, err := att.Foreground(ctx)
	if err != nil || job == nil {
		return nil
	}
	name := job.Name
	if name == "" {
		name = fmt.Sprintf("process %d", job.PID)
	}
	return &name
}

// ScreenChanged implements RunningEvents.
func (h *TerminalHost) ScreenChanged(running *RunningTerminal) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.stopped {
		return
	}
	row := running.Row()
	if h.terminals[row.Terminal] == running {
		h.publishLocked(row.Session)
	}
}

func (h *TerminalHost) holdLocked(row StoredTerminal, size TerminalSize) *RunningTerminal {
	running := NewRunningTerminal(row, size, h.ghostty, h)
	h.terminals[row.Terminal] = running
	sess := h.sessions[row.Session]
	if sess == nil {
		watchCtx, cancel := context.WithCancel(h.ctx)
		sess = &followedSession{
			terminals: make(map[TerminalId]struct{}),
			cancel:    cancel,
		}
		h.sessions[row.Session] = sess
		if h.watcher != nil {
			s := row.Session
			h.goBackgroundLocked("following a session", func(_ context.Context) error {
				h.watchSession(watchCtx, s)
				return nil
			})
		}
	}
	sess.terminals[row.Terminal] = struct{}{}
	return running
}

func (h *TerminalHost) let(running *RunningTerminal) {
	row := running.Row()
	running.Close()

	h.mu.Lock()
	delete(h.terminals, row.Terminal)
	delete(h.through, row.Terminal)
	if rt, ok := h.retries[row.Terminal]; ok {
		rt.timer.Stop()
		delete(h.retries, row.Terminal)
	}
	if sess := h.sessions[row.Session]; sess != nil {
		delete(sess.terminals, row.Terminal)
		if len(sess.terminals) == 0 {
			sess.cancel()
			delete(h.sessions, row.Session)
		}
	}
	h.publishLocked("")
	h.mu.Unlock()
}

func (h *TerminalHost) kill(ctx context.Context, running *RunningTerminal) {
	row := running.Row()
	if row.Kept == "" {
		return
	}
	h.mu.Lock()
	var terminals KeptTerminals
	if running.Attachment() != nil {
		terminals = h.through[row.Terminal]
	}
	scope := h.scope
	h.mu.Unlock()

	if terminals == nil {
		var err error
		terminals, err = h.keptTerminals(ctx, row.Session, row.Location.Machine)
		if err != nil {
			if CodeOf(err) != "ENOENT" && h.reportError != nil {
				h.reportError(fmt.Sprintf("terminals: killing %s", row.Terminal), err)
			}
			return
		}
	}
	if err := terminals.Close(ctx, scope, row.Kept); err != nil {
		if CodeOf(err) != "ENOENT" && h.reportError != nil {
			h.reportError(fmt.Sprintf("terminals: killing %s", row.Terminal), err)
		}
	}
}

func (h *TerminalHost) reattach(ctx context.Context, running *RunningTerminal, kind string) error {
	if ctx == nil || h.isStopped() || running.Closed() {
		return nil
	}
	row := running.Row()
	early := newEarlyBuffer(running)
	terminals, err := h.keptTerminals(ctx, row.Session, row.Location.Machine)
	if err != nil {
		if running.Closed() || h.isStopped() {
			return nil
		}
		if CodeOf(err) == "ENOENT" {
			if !running.Ended() {
				return h.ended(running, nil)
			}
			return nil
		}
		h.scheduleRetry(running, kind)
		return nil
	}
	h.mu.Lock()
	scope := h.scope
	h.mu.Unlock()

	kept := row.Kept
	if kept == "" {
		adopted, err := h.adopt(ctx, running, terminals, scope)
		if err != nil {
			if running.Closed() || h.isStopped() {
				return nil
			}
			if CodeOf(err) == "ENOENT" {
				if !running.Ended() {
					return h.ended(running, nil)
				}
				return nil
			}
			h.scheduleRetry(running, kind)
			return nil
		}
		if adopted == "" {
			if !running.Ended() {
				return h.ended(running, nil)
			}
			return nil
		}
		kept = adopted
	}

	from := 0
	if kind != "fresh" {
		from = running.Next()
	}
	res, err := terminals.Attach(ctx, KeptAttachRequest{
		Scope:  scope,
		ID:     kept,
		From:   from,
		OnData: early.onData,
	})
	if err != nil {
		if running.Closed() || h.isStopped() {
			return nil
		}
		if CodeOf(err) == "ENOENT" {
			if !running.Ended() {
				return h.ended(running, nil)
			}
			return nil
		}
		h.scheduleRetry(running, kind)
		return nil
	}
	if running.Closed() {
		res.Remote.Detach()
		return nil
	}
	fresh := kind == "fresh" || res.Skipped > 0
	attKind := "continued"
	if fresh {
		attKind = "fresh"
	}

	h.mu.Lock()
	h.through[row.Terminal] = terminals
	if rt, ok := h.retries[row.Terminal]; ok {
		rt.timer.Stop()
		delete(h.retries, row.Terminal)
	}
	h.mu.Unlock()

	running.Attached(res.Remote, Attach{
		Kind:     attKind,
		From:     res.From,
		LiveFrom: res.End,
		Cols:     res.Cols,
		Rows:     res.Rows,
	})
	early.flush()
	h.follow(running, res.Remote)
	return nil
}

func (h *TerminalHost) adopt(ctx context.Context, running *RunningTerminal, terminals KeptTerminals, scope string) (string, error) {
	row := running.Row()
	list, err := terminals.List(ctx, scope)
	if err != nil {
		return "", err
	}
	for _, entry := range list {
		if tag := TagOf(entry.Tag); tag != nil && tag.Terminal == row.Terminal {
			if h.store != nil {
				if err := h.store.SetKept(ctx, row.Session, row.Terminal, entry.ID); err != nil {
					return "", err
				}
			}
			running.UpdateRow(func(row *StoredTerminal) { row.Kept = entry.ID })
			return entry.ID, nil
		}
	}
	return "", nil
}

func (h *TerminalHost) scheduleRetry(running *RunningTerminal, kind string) {
	row := running.Row()
	h.mu.Lock()
	if h.stopped || running.Closed() {
		h.mu.Unlock()
		return
	}
	prevDelay := retryFirstMs / 2
	if cur, ok := h.retries[row.Terminal]; ok {
		prevDelay = cur.delay
		cur.timer.Stop()
	}
	delay := prevDelay * 2
	if delay > retryMaxMs {
		delay = retryMaxMs
	}
	var timer *time.Timer
	timer = time.AfterFunc(time.Duration(delay)*time.Millisecond, func() {
		h.goBackground("reattaching", func(bctx context.Context) error {
			return h.reattach(bctx, running, kind)
		})
	})
	h.retries[row.Terminal] = &retryState{timer: timer, delay: delay}
	h.mu.Unlock()
}

func (h *TerminalHost) follow(running *RunningTerminal, remote RemoteTerminal) {
	h.goBackground("following terminal exit", func(bctx context.Context) error {
		select {
		case <-bctx.Done():
			return nil
		case exit, ok := <-remote.Exited():
			if running.Attachment() != remote {
				return nil
			}
			if !ok || exit.Err == nil {
				return h.ended(running, exit.ExitCode)
			}
			if h.isStopped() {
				return nil
			}
			if CodeOf(exit.Err) == "ECONNRESET" {
				return h.ended(running, nil)
			}
			running.Detached()
			h.scheduleRetry(running, "continued")
			return nil
		}
	})
}

func (h *TerminalHost) ended(running *RunningTerminal, exitCode *int) error {
	ctx := h.ownCtx()
	if ctx == nil {
		return nil
	}
	row := running.Row()
	if !running.Closed() {
		run := TerminalRun{
			Kind:     "ended",
			At:       h.now(),
			ExitCode: exitCode,
		}
		running.end(exitCode, func(row *StoredTerminal) { row.Run = run })
	}
	if h.store != nil {
		return h.store.SetEnded(ctx, row.Session, row.Terminal, exitCode)
	}
	return nil
}

func (h *TerminalHost) watchSession(ctx context.Context, session base.SessionId) {
	if h.watcher == nil {
		return
	}
	select {
	case <-ctx.Done():
		return
	case <-h.watcher.WatchGone(ctx, session):
		if ctx.Err() != nil {
			return
		}
		gone, err := h.watcher.IsGone(ctx, session)
		if err != nil || !gone {
			return
		}
		h.closeSession(h.ownCtx(), session)
	}
}

func (h *TerminalHost) closeSession(ctx context.Context, session base.SessionId) {
	for _, running := range h.OfSession(session) {
		h.kill(ctx, running)
		h.let(running)
	}
	if h.store != nil {
		_ = h.store.Clear(ctx, session)
	}
}

func (h *TerminalHost) keptTerminals(ctx context.Context, session base.SessionId, machine harness.MachineId) (KeptTerminals, error) {
	ep, err := h.reachMachine(ctx, session, machine)
	if err != nil {
		return nil, err
	}
	if ep.Terminals == nil {
		return nil, noKeptTerminalsError(machine)
	}
	return ep.Terminals, nil
}

func (h *TerminalHost) reachMachine(ctx context.Context, session base.SessionId, machine harness.MachineId) (*MachineEndpoint, error) {
	if h.reach == nil {
		return nil, unreachableError(machine, nil)
	}
	ep, err := h.reach.Reach(ctx, session, machine)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, unreachableError(machine, err)
	}
	if ep == nil {
		return nil, unreachableError(machine, nil)
	}
	return ep, nil
}

func (h *TerminalHost) publishLocked(session base.SessionId) {
	if h.stopped {
		return
	}
	screens := make(map[base.SessionId][]TerminalScreen, len(h.screens))
	var sessions []base.SessionId
	if session == "" {
		for s := range h.sessions {
			sessions = append(sessions, s)
		}
	} else {
		for k, v := range h.screens {
			screens[k] = v
		}
		sessions = []base.SessionId{session}
	}
	for _, s := range sessions {
		sess := h.sessions[s]
		if sess == nil {
			delete(screens, s)
			continue
		}
		var list []*RunningTerminal
		for id := range sess.terminals {
			if r := h.terminals[id]; r != nil && !r.Ended() {
				list = append(list, r)
			}
		}
		sort.Slice(list, func(i, j int) bool {
			return list[i].Row().OpenedAt < list[j].Row().OpenedAt
		})
		if len(list) == 0 {
			delete(screens, s)
			continue
		}
		shown := make([]TerminalScreen, len(list))
		for i, r := range list {
			shown[i] = r.Screen()
		}
		screens[s] = shown
	}
	h.screens = screens
	h.published.Set(RunningTerminals{
		Kind:    "live",
		Host:    h,
		Screens: screens,
	})
}

func (h *TerminalHost) goBackground(what string, fn func(ctx context.Context) error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.goBackgroundLocked(what, fn)
}

func (h *TerminalHost) goBackgroundLocked(what string, fn func(ctx context.Context) error) {
	if h.stopped {
		return
	}
	ctx := h.ctx
	h.wg.Add(1)

	go func() {
		defer h.wg.Done()
		if err := fn(ctx); err != nil {
			if !h.isStopped() && ctx.Err() == nil && h.reportError != nil {
				h.reportError("terminals: "+what, err)
			}
		}
	}()
}

func (h *TerminalHost) ownCtx() context.Context {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.ctx
}

func (h *TerminalHost) isStopped() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.stopped
}

type earlyChunk struct {
	bytes  []byte
	offset int
}

type earlyBuffer struct {
	mu      sync.Mutex
	running *RunningTerminal
	held    []earlyChunk
	flushed bool // set once held is empty: until then output joins it, in order
}

func newEarlyBuffer(running *RunningTerminal) *earlyBuffer {
	return &earlyBuffer{running: running}
}

func (e *earlyBuffer) onData(bytes []byte, offset int) {
	e.mu.Lock()
	if e.flushed {
		e.mu.Unlock()
		e.running.Output(bytes, offset)
		return
	}
	cp := make([]byte, len(bytes))
	copy(cp, bytes)
	e.held = append(e.held, earlyChunk{bytes: cp, offset: offset})
	e.mu.Unlock()
}

func (e *earlyBuffer) flush() {
	for {
		e.mu.Lock()
		held := e.held
		e.held = nil
		e.flushed = len(held) == 0
		e.mu.Unlock()
		if len(held) == 0 {
			return
		}
		for _, c := range held {
			e.running.Output(c.bytes, c.offset)
		}
	}
}

func tagFor(row StoredTerminal) KeptTag {
	folder := row.Location.Folder
	return KeptTag{
		Owner:    KeptOwner{Kind: "session", Session: row.Session},
		Terminal: row.Terminal,
		Number:   row.Number,
		Name:     row.Name,
		Folder:   &folder,
	}
}

func refusalOfOpen(err error) error {
	if CodeOf(err) == "not_supported" {
		return noKeptTerminalsOfError(err)
	}
	return err
}

func unreachableError(machine harness.MachineId, err error) error {
	why := ""
	if err != nil {
		why = ": " + err.Error()
	}
	return data.Invalid(
		"args",
		fmt.Sprintf("terminals: machine %s can't be reached%s", machine, why),
		messageToJSON(Message("unreachable")),
	)
}

func interruptedError() error {
	return data.Invalid(
		"args",
		"terminals: a restart of the server or of the terminals plugin cut this call off; list or read to see its effect",
		messageToJSON(Message("interrupted")),
	)
}

func noKeptTerminalsError(machine harness.MachineId) error {
	return data.Invalid(
		"args",
		fmt.Sprintf("terminals: machine %s can't keep terminals (no pi-env daemon)", machine),
		messageToJSON(Message("noKeptTerminals")),
	)
}

func noKeptTerminalsOfError(err error) error {
	why := ""
	if err != nil {
		why = err.Error()
	}
	return data.Invalid(
		"args",
		fmt.Sprintf("terminals: the machine's pi-env daemon can't keep terminals: %s", why),
		messageToJSON(Message("noKeptTerminals")),
	)
}
