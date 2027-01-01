package subprocess

import (
	"context"
	"errors"
	"math"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/extensions/sdk/json"
	"github.com/Pi-in-Go/PiG/tui"
)

// terminalHandoff coordinates tui.stop()/tui.start(), the tui.terminal of a
// Node extension's ctx.ui.custom and tui.getShowHardwareCursor().
// Only the takeover that stopped the UI, named by its connection and lease, can start its terminal or resume it.
// The host takes the terminal back when that connection closes or the host
// clears it, so the user is never stranded in raw or suspended mode.
type terminalHandoff struct {
	// bridge is the UIBridge this handoff belongs to, which a connection remembers while its takeover is here (Conn.terminalHolder).
	bridge *UIBridge
	// mu admits one operation at a time. It is held while the owner loop suspends or resumes the terminal, so the owner check of a connection's read path does not take it.
	mu    sync.Mutex
	owner atomic.Pointer[Conn] // written under mu
	// stopping is set while a stop is in progress, which has no owner until the UI is suspended.
	stopping atomic.Bool
	// takeover is the runtime's name for the owner's tui.stop(), set before owner: one connection can hold the terminal again after the host took it back, while the component of the earlier takeover still runs.
	takeover atomic.Uint64
	// writeMu is held by a write of the owner and by the release that ends its ownership, so no write of a former owner follows the release.
	writeMu sync.Mutex
	lease   context.Context // of the current owner, under mu
	resume  func(reply context.Context, untaken func() []string) (columns, rows int, err error)
	// unread is the current lease's, read by the connection's read path and by a caller that must not wait for mu to revoke the lease.
	unread atomic.Pointer[terminalUnread]
	// resets counts ResetExtensionUI, which may run while a takeover is not yet stored.
	resets atomic.Uint64
	// A drainInput holds mu for as long as it was asked to wait. drainMu orders its registration against the calls of its takeover that end it: drain cancels
	// the registered one, and ending counts the calls that want mu, so that one which looked before the drain registered ends it too.
	drainMu sync.Mutex
	drain   context.CancelFunc
	ending  int
}

// pig additive (D19): terminalBacklog is how much untaken input an owner may have before the host reads no more for it. Pi's unread bytes stay on stdin the same way.
const terminalBacklog = 4096

// terminalUnread is the input one takeover's terminal received and its runtime has not said it took. Pi's unread bytes stay on stdin for the next reader;
// these have left it, so the host keeps them for that reader.
type terminalUnread struct {
	mu sync.Mutex
	// outbound holds what the lease's terminal received until the lease's goroutine sends it.
	outbound chan<- *Envelope
	// revoke ends the lease.
	revoke context.CancelFunc
	// room, set while the reader is held at terminalBacklog, closes when the runtime has taken some.
	room   chan struct{}
	seq    uint64
	frames []terminalInput // oldest first
	// generation is the terminal.start() the frames were last sent to.
	generation uint64
}

// send queues frame for the runtime and keeps its input until the runtime has taken it. A non-nil result closes when the reader may read on.
func (u *terminalUnread) send(frame terminalInput) <-chan struct{} {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.seq++
	frame.Seq = u.seq
	if frame.Data != "" {
		u.frames = append(u.frames, frame)
	}
	queueTerminalFrame(u.outbound, u.revoke, NotifyTerminalInput, frame)
	if len(u.frames) < terminalBacklog {
		return nil
	}
	if u.room == nil {
		u.room = make(chan struct{})
	}
	return u.room
}

// start sends what an earlier terminal.start() did not take to this one, ahead of anything read for it.
func (u *terminalUnread) start(generation uint64) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.generation == generation {
		return
	}
	u.generation = generation
	for i := range u.frames {
		u.frames[i].Generation = generation
		queueTerminalFrame(u.outbound, u.revoke, NotifyTerminalInput, u.frames[i])
	}
}

// taken drops the input up to seq, which the runtime delivered or nobody will, lets a held reader on once there is room and returns what it dropped.
func (u *terminalUnread) taken(seq uint64) []terminalInput {
	u.mu.Lock()
	defer u.mu.Unlock()
	n := 0
	for n < len(u.frames) && u.frames[n].Seq <= seq {
		n++
	}
	dropped := u.frames[:n]
	u.frames = u.frames[n:]
	if u.room != nil && len(u.frames) < terminalBacklog {
		close(u.room) //portlint:allow doubleclose u.mu is held and the channel is nil'd at once; the next hold makes a new one
		u.room = nil
	}
	return dropped
}

// handoffTerminal is the interactive UI's side of the handoff.
type handoffTerminal interface {
	// SuspendExtensionTerminal returns tui.start(). It asks untaken, once nothing more goes to the owner, for what was typed for it and never taken, which the host reads first.
	// reply is the context of the call that tui.start() answers: what must not begin before that answer is left to it (extension.AfterCallerSettles).
	SuspendExtensionTerminal(ctx context.Context, preserveScreen bool) (func(reply context.Context, untaken func() []string) (columns, rows int, err error), error)
	// WriteHandedOffTerminal writes for the owner while it holds the terminal and drops the data afterwards.
	WriteHandedOffTerminal(data string)
	StartExtensionTerminal(ctx context.Context, onInput func(data string, kittyProtocolActive bool) <-chan struct{}, onResize func(columns, rows int)) (int, int, error)
	StopExtensionTerminal(ctx context.Context) error
	DrainExtensionTerminal(ctx context.Context, maxWait, idleWait time.Duration) error
	RestoreExtensionTerminal(ctx context.Context, before, after string) error
}

// The blank func fields make these not comparable: each comparable one costs an equality function in the binary.
type terminalRequest struct {
	_              [0]func()
	Action         string  `json:"action"`
	PreserveScreen bool    `json:"preserveScreen,omitempty"`
	MaxMs          float64 `json:"maxMs,omitempty"`
	IdleMs         float64 `json:"idleMs,omitempty"`
	Before         string  `json:"before,omitempty"`
	After          string  `json:"after,omitempty"`
	Lease          uint64  `json:"lease,omitempty"`
	// Generation names the terminal.start() of this connection. What the host sends it carries the name, so the runtime drops what was queued for an earlier one.
	Generation uint64            `json:"generation,omitempty"`
	Status     tui.ProgramStatus `json:"status"`
	// Command and Content are an externalEditor's.
	Command string `json:"command,omitempty"`
	Content string `json:"content,omitempty"`
}

type terminalSize struct {
	Columns    int    `json:"columns"`
	Rows       int    `json:"rows"`
	Generation uint64 `json:"generation,omitempty"`
}

type terminalInput struct {
	_                   [0]func()
	Data                string `json:"data"`
	KittyProtocolActive bool   `json:"kittyProtocolActive"`
	Generation          uint64 `json:"generation,omitempty"`
	// Seq numbers the input of one takeover; the runtime names the last it took (ui.terminal.ack).
	Seq uint64 `json:"seq,omitempty"`
}

// givesBackTerminal reports whether call gives back what a takeover holds, which does nothing once the host took it back. The bridge answers it also for an invalidated generation.
func givesBackTerminal(call *CallPayload) bool {
	var request terminalRequest
	if call.Method != "ui.terminal" || json.Unmarshal(call.Args, &request) != nil {
		return false
	}
	switch request.Action {
	case "start", "terminalStop", "drain", "restoreOnExit":
		return true
	}
	return false
}

func (h *terminalHandoff) isOwner(owner *Conn) bool {
	return owner != nil && h.owner.Load() == owner
}

// holds reports whether the takeover lease of owner has the terminal.
func (h *terminalHandoff) holds(owner *Conn, lease uint64) bool {
	return h.isOwner(owner) && h.takeover.Load() == lease
}

// write is the terminal.write of a takeover while the terminal is handed off; anyone else's is dropped.
func (h *terminalHandoff) write(owner *Conn, lease uint64, ui extension.UIContext, data string) {
	h.writeMu.Lock()
	defer h.writeMu.Unlock()
	if writer, ok := ui.(interface{ WriteHandedOffTerminal(string) }); ok && h.holds(owner, lease) {
		writer.WriteHandedOffTerminal(data)
	}
}

// taken is the runtime's acknowledgement of the input up to seq.
func (h *terminalHandoff) taken(owner *Conn, lease, seq uint64) {
	if unread := h.unread.Load(); unread != nil && h.holds(owner, lease) {
		unread.taken(seq)
	}
}

// reset takes the terminal back for ResetExtensionUI, also from a takeover that is not stored yet.
func (h *terminalHandoff) reset() {
	h.resets.Add(1)
	h.reclaim(h.owner.Load())
}

// queueTerminalFrame queues what a started terminal receives and never waits: the owner loop calls it, and only that loop can take the terminal back from an owner that stopped reading. outbound and revoke are of one lease, so a callback that outlives its lease fills a queue nothing sends from and ends nothing but that lease.
func queueTerminalFrame(outbound chan<- *Envelope, revoke context.CancelFunc, method string, args any) {
	data, err := json.Marshal(args)
	if err != nil {
		return
	}
	select {
	// pig divergence (D56): nothing is dropped silently, a full queue means an extension that stopped reading, and it loses the terminal.
	case outbound <- &Envelope{Type: MsgNotify, Notify: &NotifyPayload{Method: method, Args: data}}:
	default:
		revoke()
	}
}

// reclaim takes the terminal back from owner, which the host is clearing. It does not wait: the caller may be the owner loop, which an operation in progress waits for.
func (h *terminalHandoff) reclaim(owner *Conn) {
	if h.isOwner(owner) {
		if unread := h.unread.Load(); unread != nil {
			unread.revoke()
		}
	}
}

func (h *terminalHandoff) handle(ctx context.Context, ui extension.UIContext, owner *Conn, args json.RawMessage, editor bool) (*CallResultPayload, error) {
	var request terminalRequest
	if err := json.Unmarshal(args, &request); err != nil {
		return nil, err
	}
	// editor is the method ui.externalEditor, which starts off its lane: the edit is its one action, and ui.terminal, whose lane the runtime's synchronous calls wait in, has none.
	if editor != (request.Action == "externalEditor") {
		return nil, errors.New("unknown terminal operation")
	}
	switch request.Action {
	case "getShowHardwareCursor":
		getter, ok := ui.(interface{ GetShowHardwareCursor() bool })
		enabled := ok && getter.GetShowHardwareCursor()
		return &CallResultPayload{Result: json.RawMessage(`{"showHardwareCursor":` + strconv.FormatBool(enabled) + `}`)}, nil
	case "setProgramStatus":
		// A status of a former takeover, or of a bystander while another holds the terminal, is dropped as its writes are.
		setter, ok := ui.(interface{ SetExtensionProgramStatus(tui.ProgramStatus) })
		if ok && (h.holds(owner, request.Lease) || h.owner.Load() == nil && request.Lease == 0) {
			setter.SetExtensionProgramStatus(request.Status)
		}
		return &CallResultPayload{}, nil
	case "stop", "start", "terminalStart", "terminalStop", "drain", "restoreOnExit", "externalEditor":
	default:
		return nil, errors.New("unknown terminal operation")
	}
	serve := terminalServer.Load()
	if owner == nil || serve == nil && (request.Action == "stop" || request.Action == "terminalStart" || request.Action == "externalEditor") {
		return nil, errNoTerminal
	}
	if serve == nil {
		// Nothing was ever taken over, so there is nothing to give back.
		return &CallResultPayload{}, nil
	}
	return (*serve)(h, ctx, ui, owner, &request)
}

var errNoTerminal = errors.New("terminal handoff requires an interactive UI")

type terminalServe func(*terminalHandoff, context.Context, extension.UIContext, *Conn, *terminalRequest) (*CallResultPayload, error)

// terminalServer is terminalHandoff.serve once EnableTerminalHandoff ran. The bridge reaches the handoff's code only through it, so a program with no terminal to
// hand over does not link it.
var terminalServer atomic.Pointer[terminalServe]

// EnableTerminalHandoff lets tui.stop() of an extension take over the terminal of a UI that has one; without it the call is refused. The interactive mode calls
// it. It is safe to call more than once and from any goroutine.
func EnableTerminalHandoff() {
	serve := terminalServe((*terminalHandoff).serve)
	terminalServer.Store(&serve)
}

// serve is what handle does with a terminal.
func (h *terminalHandoff) serve(ctx context.Context, ui extension.UIContext, owner *Conn, request *terminalRequest) (*CallResultPayload, error) {
	if request.Action == "externalEditor" {
		return serveExternalEditor(ctx, ui, request)
	}
	terminal, ok := ui.(handoffTerminal)
	// The bridge of a replaced Session is detached from the UI, and what its extensions give back is still served: start releases, the rest is nothing to do.
	if !ok && (request.Action == "stop" || request.Action == "terminalStart") {
		return nil, errNoTerminal
	}
	// Another call of its takeover ends a drain, as Pi's stop() and start() wait for none.
	if request.Action != "stop" && request.Action != "drain" && h.holds(owner, request.Lease) {
		h.endDrain(1)
		defer h.endDrain(-1)
	}
	// A stop is refused while a takeover holds the terminal, whose drain may hold the lock for long, or while another stop is in progress: its caller still has
	// the TUI. Otherwise it waits for the lock: what holds it then ends, such as the look of a released lease's goroutine.
	if request.Action == "stop" {
		if h.owner.Load() != nil {
			return nil, errors.New("terminal already handed off")
		}
		if !h.stopping.CompareAndSwap(false, true) {
			return nil, errors.New("terminal is busy")
		}
		defer h.stopping.Store(false)
	}
	// The runtime sends one start per stop and does not repeat a refused one, so start waits for the operation in progress.
	h.mu.Lock()
	defer h.mu.Unlock()
	if request.Action == "stop" {
		if h.owner.Load() != nil {
			return nil, errors.New("terminal already handed off")
		}
		resets := h.resets.Load()
		resume, err := terminal.SuspendExtensionTerminal(ctx, request.PreserveScreen)
		if err != nil {
			return nil, err
		}
		lease, revoke := context.WithCancel(context.WithoutCancel(ctx))
		// Room for the untaken input twice, queued and sent again to the next terminal.start, and the sizes between.
		outbound := make(chan *Envelope, 2*terminalBacklog)
		h.resume, h.lease = resume, lease
		h.unread.Store(&terminalUnread{outbound: outbound, revoke: revoke})
		h.takeover.Store(request.Lease)
		h.owner.Store(owner)
		owner.terminalHolder.Store(h.bridge)
		// A reset during the suspend, or the connection's retirement, found no owner to take the terminal from. A call cancelled meanwhile has no caller left to give it back.
		if h.resets.Load() != resets || owner.terminalRetired.Load() || ctx.Err() != nil {
			//portlint:allow ctxmapping the context only names a tui.start() to answer, and there is none; the stop's would leave the kept keys to its reply
			_, _, err := h.release(context.Background(), false)
			return &CallResultPayload{}, errors.Join(err, context.Cause(ctx))
		}
		go func() {
			for lease.Err() == nil {
				select {
				case <-lease.Done():
				case <-owner.Done():
					revoke()
				case envelope := <-outbound:
					// The wait for room ends with the lease; a connection that closed ends the lease on the next turn.
					_ = owner.SendContext(lease, envelope)
				}
			}
			h.mu.Lock()
			defer h.mu.Unlock()
			if h.lease == lease {
				//portlint:allow ctxbackground no call is answered here: a context of the stop would leave the kept keys to a reply already sent, and they would never run
				_, _, _ = h.release(context.Background(), false)
			}
		}()
		return &CallResultPayload{}, nil
	}
	if !h.holds(owner, request.Lease) {
		// Giving back what a takeover no longer holds is nothing to do: the host may have taken the terminal back already. A former takeover names its lease, so it is answered whoever holds the terminal now.
		if current := h.owner.Load(); request.Action != "terminalStart" && (request.Lease != 0 || current == nil || current == owner) {
			return &CallResultPayload{}, nil
		}
		return nil, errors.New("extension does not own the terminal")
	}
	if !ok && request.Action != "start" {
		return &CallResultPayload{}, nil
	}
	unread := h.unread.Load()
	switch request.Action {
	case "start":
		columns, rows, err := h.release(ctx, true)
		if err != nil {
			return nil, err
		}
		return terminalResult(terminalSize{Columns: columns, Rows: rows})
	case "terminalStart":
		outbound, revoke := unread.outbound, unread.revoke
		unread.start(request.Generation)
		columns, rows, err := terminal.StartExtensionTerminal(ctx,
			func(data string, kittyProtocolActive bool) <-chan struct{} {
				return unread.send(terminalInput{Data: data, KittyProtocolActive: kittyProtocolActive, Generation: request.Generation})
			},
			func(columns, rows int) {
				queueTerminalFrame(outbound, revoke, NotifyTerminalResize, terminalSize{Columns: columns, Rows: rows, Generation: request.Generation})
			})
		if err != nil {
			return nil, err
		}
		return terminalResult(terminalSize{Columns: columns, Rows: rows})
	case "terminalStop":
		return &CallResultPayload{}, terminal.StopExtensionTerminal(ctx)
	case "restoreOnExit":
		return &CallResultPayload{}, terminal.RestoreExtensionTerminal(ctx, request.Before, request.After)
	default:
		// The drain ends with the lease too: a dead or cleared owner does not keep the input discarded for the wait it asked for.
		drain, cancel := context.WithCancel(ctx)
		defer cancel()
		defer context.AfterFunc(h.lease, cancel)()
		h.registerDrain(cancel)
		defer h.registerDrain(nil)
		err := terminal.DrainExtensionTerminal(drain, time.Duration(request.MaxMs*float64(time.Millisecond)), time.Duration(request.IdleMs*float64(time.Millisecond)))
		// Pi's drainInput resolves however its terminal goes on, and an unawaited rejection would end the runtime.
		if errors.Is(err, context.Canceled) && ctx.Err() == nil {
			err = nil
		}
		return &CallResultPayload{}, err
	}
}

// serveExternalEditor runs the external editor of an ExtensionEditorComponent that a Node extension shows. content is absent from the result unless the editor completed.
func serveExternalEditor(ctx context.Context, ui extension.UIContext, request *terminalRequest) (*CallResultPayload, error) {
	editor, ok := ui.(interface {
		RunExternalEditor(context.Context, string, string) (*string, string, error)
	})
	if !ok {
		return nil, errNoTerminal
	}
	extension.CallInitiated(ctx)
	content, failure, err := editor.RunExternalEditor(ctx, request.Command, request.Content)
	if err != nil {
		return nil, err
	}
	return terminalResult(struct {
		Content *string `json:"content,omitempty"`
		Failure string  `json:"failure,omitempty"`
	}{content, failure})
}

func terminalResult(value any) (*CallResultPayload, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	return &CallResultPayload{Result: data}, nil
}

// endDrain adds waiting to the calls that want mu and, while there are any, ends the registered drain.
func (h *terminalHandoff) endDrain(waiting int) {
	h.drainMu.Lock()
	defer h.drainMu.Unlock()
	h.ending += waiting
	if h.ending > 0 && h.drain != nil {
		h.drain()
	}
}

// registerDrain makes cancel end the drain the caller is about to run, at once when a call already waits for it. nil forgets it.
func (h *terminalHandoff) registerDrain(cancel context.CancelFunc) {
	h.drainMu.Lock()
	h.drain = cancel
	h.drainMu.Unlock()
	h.endDrain(0)
}

// release ends the current lease and gives the terminal back. reply is the context of the start it answers, if it answers one. keep hands the untaken input to the resume, which asks for it once nothing more reaches the owner; a revoked takeover loses it.
func (h *terminalHandoff) release(reply context.Context, keep bool) (columns, rows int, err error) {
	resume := h.resume
	keep = keep && h.lease.Err() == nil
	h.owner.Load().terminalHolder.CompareAndSwap(h.bridge, nil)
	h.writeMu.Lock()
	h.owner.Store(nil)
	h.writeMu.Unlock()
	unread := h.unread.Swap(nil)
	unread.revoke()
	h.resume, h.lease = nil, nil
	return resume(reply, func() (data []string) {
		for _, frame := range unread.taken(math.MaxUint64) {
			if keep {
				data = append(data, frame.Data)
			}
		}
		return data
	})
}
