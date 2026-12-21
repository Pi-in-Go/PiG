package terminals

// TerminalTools { session } on the server: the session's terminals for its
// own agents (the session's worker while the session is live). Checks the
// machine rule (Work) on the terminal's machine, deduplicates keyed writes via
// TerminalHost.Once, encodes tmux key names in the terminal's current modes
// (pausing briefly after a lone Escape), and returns plain-text output or
// full-screen capture. Ports apps/p4/plugins/terminals/tools-object.ts.

import (
	"bytes"
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/data"
)

const (
	// MaxAgentTerminals is the maximum terminals the agents may have running in one session at once.
	MaxAgentTerminals = 8

	escByte       = 0x1b
	escapePauseMs = 100
	toolCols      = 120
	toolRows      = 40
)

// AdmitOwnWorker checks that principal is session's own worker and agents are present in session.
func AdmitOwnWorker(world *things.World, session base.SessionId, principal data.Principal) error {
	parsed, ok := base.ParsePrincipal(principal)
	if !ok || parsed.Kind != "worker" || parsed.Session != session {
		return notItsWorkerError()
	}
	if world == nil {
		return notItsWorkerError()
	}
	answers := world.Answers(string(session), things.AgentCaller(string(session)))
	if answers[string(session)] == nil {
		return notItsWorkerError()
	}
	return nil
}

// TerminalToolsService implements TerminalTools { session } on the server.
type TerminalToolsService struct {
	Session   base.SessionId
	Agents    things.Caller
	Principal data.Principal
	World     *things.World
	Running   *base.FollowedValue[RunningTerminals]
	Locations SessionLocationsReader
}

// NewTerminalToolsService creates a TerminalToolsService after verifying worker admission.
func NewTerminalToolsService(
	session base.SessionId,
	principal data.Principal,
	world *things.World,
	running *base.FollowedValue[RunningTerminals],
	locations SessionLocationsReader,
) (*TerminalToolsService, error) {
	if err := AdmitOwnWorker(world, session, principal); err != nil {
		return nil, err
	}
	return &TerminalToolsService{
		Session:   session,
		Agents:    things.AgentCaller(string(session)),
		Principal: principal,
		World:     world,
		Running:   running,
		Locations: locations,
	}, nil
}

// List lists the session's terminals with foreground job info.
func (s *TerminalToolsService) List(ctx context.Context) ([]ListedWindow, error) {
	h, err := LiveHost(s.Running.Value())
	if err != nil {
		return nil, err
	}
	rows := h.OfSession(s.Session)
	out := make([]ListedWindow, 0, len(rows))
	for _, each := range rows {
		row := each.Row()
		win := s.windowRow(ctx, h, each)
		opener := "person"
		if row.Opener.Kind == "agent" {
			opener = "agent"
		}
		out = append(out, ListedWindow{
			Window:     win.Window,
			Terminal:   win.Terminal,
			Running:    win.Running,
			Foreground: win.Foreground,
			ExitCode:   win.ExitCode,
			Name:       row.Name,
			Location:   row.Location,
			Opener:     opener,
		})
	}
	return out, nil
}

// ToolsOpenArgs are arguments for TerminalToolsService.Open.
type ToolsOpenArgs struct {
	Key      string
	Location harness.Location
	Name     *string
	Command  *string
	Wait     *TerminalWait
}

// Open opens a terminal once per key on a worked-on machine, types Command after ShellReady, and reads from 0.
func (s *TerminalToolsService) Open(ctx context.Context, args ToolsOpenArgs) (ToolRead, error) {
	h, err := LiveHost(s.Running.Value())
	if err != nil {
		return ToolRead{}, err
	}
	if s.Locations == nil {
		return ToolRead{}, notWorkedOnError()
	}
	locs, err := s.Locations.SessionLocations(ctx, s.Session, s.Principal)
	if err != nil {
		return ToolRead{}, err
	}
	if !WorksOn(locs, args.Location.Machine) {
		return ToolRead{}, notWorkedOnError()
	}
	if err := CheckUse(s.World, s.Session, args.Location.Machine, s.Agents); err != nil {
		return ToolRead{}, err
	}
	done, err := h.Once(ctx, s.Session, args.Key, func(ownCtx context.Context) (CallResult, error) {
		count := 0
		for _, each := range h.OfSession(s.Session) {
			if each.Row().Opener.Kind == "agent" && !each.Ended() {
				count++
			}
		}
		if count >= MaxAgentTerminals {
			return CallResult{}, tooManyTerminalsError()
		}
		name := ""
		if args.Name != nil {
			name = *args.Name
		}
		opened, err := h.Open(Opening{
			Session:  s.Session,
			Location: args.Location,
			Name:     name,
			Opener:   s.Agents,
			Cols:     toolCols,
			Rows:     toolRows,
			Scheme:   ColorSchemeDark,
		})
		if err != nil {
			return CallResult{}, err
		}
		if args.Command != nil {
			ShellReady(ownCtx, opened)
			opened.Write([]byte(*args.Command + "\r"))
		}
		return CallResult{Kind: "opened", Terminal: opened.Row().Terminal}, nil
	})
	if err != nil {
		return ToolRead{}, err
	}
	return s.readAfter(ctx, done, nil, args.Wait)
}

// ToolsSendArgs are arguments for TerminalToolsService.Send.
type ToolsSendArgs struct {
	Key    string
	Target WindowTarget
	Keys   []string
	From   *int
	Wait   *TerminalWait
}

// Send types keys once per key, then reads from args.From or the sent offset.
func (s *TerminalToolsService) Send(ctx context.Context, args ToolsSendArgs) (ToolRead, error) {
	h, err := LiveHost(s.Running.Value())
	if err != nil {
		return ToolRead{}, err
	}
	target, err := s.usable(h, args.Target)
	if err != nil {
		return ToolRead{}, err
	}
	done, err := h.Once(ctx, s.Session, args.Key, func(ownCtx context.Context) (CallResult, error) {
		if target.Ended() {
			return CallResult{}, windowEndedError()
		}
		row := target.Row()
		sentAt := row.ReadAt
		if err := TypeKeys(ownCtx, target, args.Keys); err != nil {
			return CallResult{}, err
		}
		return CallResult{Kind: "sent", Terminal: row.Terminal, From: sentAt}, nil
	})
	if err != nil {
		return ToolRead{}, err
	}
	return s.readAfter(ctx, done, args.From, args.Wait)
}

// Read returns plain-text output (or alternate screen) from args.From or the terminal's readAt cursor.
func (s *TerminalToolsService) Read(ctx context.Context, target WindowTarget, from *int, wait *TerminalWait) (ToolRead, error) {
	h, err := LiveHost(s.Running.Value())
	if err != nil {
		return ToolRead{}, err
	}
	found, err := s.usable(h, target)
	if err != nil {
		return ToolRead{}, err
	}
	start := found.Row().ReadAt
	if from != nil {
		start = *from
	}
	return s.read(ctx, h, found, start, wait)
}

// Cursor returns the terminal's id and current readAt offset.
func (s *TerminalToolsService) Cursor(_ context.Context, target WindowTarget) (TerminalId, int, error) {
	h, err := LiveHost(s.Running.Value())
	if err != nil {
		return "", 0, err
	}
	found, err := s.usable(h, target)
	if err != nil {
		return "", 0, err
	}
	row := found.Row()
	return row.Terminal, row.ReadAt, nil
}

// Capture returns the terminal's screen with up to scrollback lines before it.
func (s *TerminalToolsService) Capture(ctx context.Context, target WindowTarget, scrollback int) (ToolWindow, string, error) {
	h, err := LiveHost(s.Running.Value())
	if err != nil {
		return ToolWindow{}, "", err
	}
	found, err := s.usable(h, target)
	if err != nil {
		return ToolWindow{}, "", err
	}
	output := ""
	if !found.Closed() {
		output = CaptureScreen(found.VT(), scrollback)
	}
	return s.windowRow(ctx, h, found), output, nil
}

// Close closes target once per key.
func (s *TerminalToolsService) Close(ctx context.Context, key string, target WindowTarget) (int, TerminalId, error) {
	h, err := LiveHost(s.Running.Value())
	if err != nil {
		return 0, "", err
	}
	done, err := h.Once(ctx, s.Session, key, func(_ context.Context) (CallResult, error) {
		found, err := s.usable(h, target)
		if err != nil {
			return CallResult{}, err
		}
		row := found.Row()
		if err := h.Close(found); err != nil {
			return CallResult{}, err
		}
		return CallResult{Kind: "closed", Window: row.Number, Terminal: row.Terminal}, nil
	})
	if err != nil {
		return 0, "", err
	}
	return done.Window, done.Terminal, nil
}

func (s *TerminalToolsService) usable(h *TerminalHost, target WindowTarget) (*RunningTerminal, error) {
	found, err := targetOf(h, s.Session, target)
	if err != nil {
		return nil, err
	}
	if err := CheckUse(s.World, s.Session, found.Row().Location.Machine, s.Agents); err != nil {
		return nil, err
	}
	return found, nil
}

func (s *TerminalToolsService) readAfter(ctx context.Context, done CallResult, from *int, wait *TerminalWait) (ToolRead, error) {
	h, err := LiveHost(s.Running.Value())
	if err != nil {
		return ToolRead{}, err
	}
	// Once may return a prior result for the key. Authorize the machine
	// that actually owns the output, not just this attempt's arguments.
	found, err := s.usable(h, WindowTarget{Kind: "terminal", Terminal: done.Terminal})
	if err != nil {
		return ToolRead{}, err
	}
	start := 0
	if from != nil {
		start = *from
	} else if done.Kind == "sent" {
		start = done.From
	}
	return s.read(ctx, h, found, start, wait)
}

func (s *TerminalToolsService) read(ctx context.Context, h *TerminalHost, running *RunningTerminal, from int, wait *TerminalWait) (ToolRead, error) {
	waited := ""
	if wait != nil {
		w, err := WaitFor(ctx, running, from, *wait)
		if err != nil {
			if ctx.Err() != nil {
				return ToolRead{}, err
			}
			return ToolRead{}, badPatternError()
		}
		waited = w
		if err := CheckUse(s.World, s.Session, running.Row().Location.Machine, s.Agents); err != nil {
			return ToolRead{}, err
		}
	}
	raw, skipped := running.Ring().Since(from)
	if err := h.ReadTo(ctx, running, running.Ring().End()); err != nil {
		return ToolRead{}, err
	}
	plain := PlainText(string(raw))
	plainRunes := []rune(plain)
	cut := 0
	if len(plainRunes) > ToolOutputChars {
		cut = len(plainRunes) - ToolOutputChars
	}
	screen := !running.Closed() && !running.Ended() && running.VT().AlternateScreen()
	out := string(plainRunes[cut:])
	if screen {
		out = CaptureScreen(running.VT(), 0)
	}
	win := s.windowRow(ctx, h, running)
	return ToolRead{
		Window:     win.Window,
		Terminal:   win.Terminal,
		Running:    win.Running,
		Foreground: win.Foreground,
		ExitCode:   win.ExitCode,
		Output:     out,
		Screen:     screen,
		Skipped:    skipped + cut,
		Waited:     waited,
	}, nil
}

func (s *TerminalToolsService) windowRow(ctx context.Context, h *TerminalHost, running *RunningTerminal) ToolWindow {
	row := running.Row()
	fg := h.Foreground(ctx, running)
	var exitCode *int
	if row.Run.Kind == "ended" && row.Run.ExitCode != nil {
		c := *row.Run.ExitCode
		exitCode = &c
	}
	return ToolWindow{
		Window:     row.Number,
		Terminal:   row.Terminal,
		Running:    row.Run.Kind == "running",
		Foreground: fg,
		ExitCode:   exitCode,
	}
}

func targetOf(h *TerminalHost, session base.SessionId, target WindowTarget) (*RunningTerminal, error) {
	switch target.Kind {
	case "terminal":
		found := h.Find(session, target.Terminal)
		if found == nil {
			return nil, noWindowError(string(target.Terminal))
		}
		return found, nil
	case "window":
		own := h.OfSession(session)
		if target.WindowNum != nil {
			num := *target.WindowNum
			for _, each := range own {
				if each.Row().Number == num {
					return each, nil
				}
			}
			return nil, noWindowError(strconv.Itoa(num))
		}
		name := ""
		if target.WindowName != nil {
			name = *target.WindowName
		}
		for _, each := range own {
			if each.Row().Name == name {
				return each, nil
			}
		}
		return nil, noWindowError(name)
	default:
		return nil, noWindowError("")
	}
}

// TypeKeys encodes tmux key names in running's current modes (and literal text
// otherwise) and writes them, pausing after a lone Escape before following keys.
func TypeKeys(ctx context.Context, running *RunningTerminal, keys []string) error {
	var pending bytes.Buffer
	vt := running.VT()
	for i, key := range keys {
		press := TmuxKey(key)
		var chunk []byte
		if press == nil {
			chunk = []byte(key)
		} else {
			encoded, ok := vt.EncodeKey(*press)
			if !ok {
				return unknownKeyError(key)
			}
			chunk = encoded
		}
		pending.Write(chunk)
		if len(chunk) == 1 && chunk[0] == escByte && i < len(keys)-1 {
			running.Write(append([]byte(nil), pending.Bytes()...))
			pending.Reset()
			timer := time.NewTimer(escapePauseMs * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}
	}
	if pending.Len() > 0 {
		running.Write(append([]byte(nil), pending.Bytes()...))
	}
	return nil
}

func notItsWorkerError() error {
	return data.Forbidden("terminals: a session's own agents only")
}

func notWorkedOnError() error {
	return data.Invalid("args", "terminals: no conversation of this session works on that machine", messageToJSON(Message("notWorkedOn")))
}

func tooManyTerminalsError() error {
	return data.Invalid(
		"args",
		fmt.Sprintf("terminals: the agents have %d terminals running in this session already: close one first", MaxAgentTerminals),
		messageToJSON(Message("tooManyTerminals", MaxAgentTerminals)),
	)
}

func windowEndedError() error {
	return data.Invalid("args", "terminals: the program in this window has ended", messageToJSON(Message("windowEnded")))
}

func noWindowError(name string) error {
	return data.Invalid("args", fmt.Sprintf("terminals: no window %s in this session", name), messageToJSON(Message("noWindow", name)))
}

func unknownKeyError(key string) error {
	return data.Invalid("args", fmt.Sprintf("terminals: %s is no key", key), messageToJSON(Message("unknownKey", key)))
}

func badPatternError() error {
	return data.Invalid("args", "terminals: the pattern is no JavaScript regular expression", messageToJSON(Message("badPattern")))
}
