package terminals

// Terminals { session } on the server: a session's terminals for a person or an
// agent present in it. Checks the machine rule (Use for a person, Work for an
// agent) on every call naming or opening a terminal.
// Ports apps/p4/plugins/terminals/terminals-object.ts.

import (
	"context"
	"fmt"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness/environments"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// URLTokenIssuer mints a single-use URL token for an attach socket path.
type URLTokenIssuer interface {
	URLToken(ctx context.Context, signIn base.SignInId, path string) (string, error)
}

// CheckUse refuses caller on machine in session unless the machine rule lets them use it, read now.
func CheckUse(world *things.World, session base.SessionId, machine harness.MachineId, caller things.Caller) error {
	ans := environments.MachineAnswerOf(world, base.WorkspaceId(session), machine, caller)
	return environments.CheckMachine(machine, caller, ans)
}

// AdmitPresent checks whether principal is present in session (via things.World).
func AdmitPresent(world *things.World, session base.SessionId, principal data.Principal) error {
	parsed, ok := base.ParsePrincipal(principal)
	if !ok {
		return NotPresentError()
	}
	caller, err := callerOfParsed(parsed)
	if err != nil {
		return NotPresentError()
	}
	if world == nil {
		return NotPresentError()
	}
	answers := world.Answers(string(session), caller)
	if answers[string(session)] == nil {
		return NotPresentError()
	}
	return nil
}

// NotPresentError returns the denial of a caller not present in the session.
func NotPresentError() error {
	return data.Forbidden("terminals: not present in this session", messageToJSON(Message("notPresent")))
}

func nowhereError(session base.SessionId) error {
	return data.Invalid("args", fmt.Sprintf("terminals: session %s works nowhere", session), messageToJSON(Message("nowhere")))
}

func noSignInError() error {
	return data.Forbidden("terminals: attaching needs a sign-in", messageToJSON(Message("noSignIn")))
}

// TerminalsOpenArgs are arguments to TerminalsService.Open.
type TerminalsOpenArgs struct {
	At           *TerminalPlace
	Conversation *harness.ConversationKey
	Name         *string
	Size         TerminalSize
	Scheme       *string
}

// TerminalsService implements the Terminals { session } operations.
type TerminalsService struct {
	Session   base.SessionId
	Principal data.Principal
	Caller    things.Caller
	World     *things.World
	Running   *base.FollowedValue[RunningTerminals]
	Locations SessionLocationsReader
	Tokens    URLTokenIssuer
	Store     *StoreClient
}

// NewTerminalsService creates a TerminalsService after checking session admission.
func NewTerminalsService(
	session base.SessionId,
	principal data.Principal,
	world *things.World,
	running *base.FollowedValue[RunningTerminals],
	locations SessionLocationsReader,
	tokens URLTokenIssuer,
	store *StoreClient,
) (*TerminalsService, error) {
	if err := AdmitPresent(world, session, principal); err != nil {
		return nil, err
	}
	parsed, _ := base.ParsePrincipal(principal)
	caller, err := callerOfParsed(parsed)
	if err != nil {
		return nil, NotPresentError()
	}
	return &TerminalsService{
		Session:   session,
		Principal: principal,
		Caller:    caller,
		World:     world,
		Running:   running,
		Locations: locations,
		Tokens:    tokens,
		Store:     store,
	}, nil
}

func (s *TerminalsService) usable(terminal TerminalId) (*RunningTerminal, *TerminalHost, error) {
	h, err := LiveHost(s.Running.Value())
	if err != nil {
		return nil, nil, err
	}
	found := h.Find(s.Session, terminal)
	if found == nil {
		return nil, nil, NoTerminalError(s.Session, terminal)
	}
	if err := CheckUse(s.World, s.Session, found.Row().Location.Machine, s.Caller); err != nil {
		return nil, nil, err
	}
	return found, h, nil
}

// Screens returns the current TerminalScreen list for this session.
func (s *TerminalsService) Screens() []TerminalScreen {
	val := s.Running.Value()
	if val.Kind != "live" || val.Screens == nil {
		return []TerminalScreen{}
	}
	list := val.Screens[s.Session]
	if list == nil {
		return []TerminalScreen{}
	}
	return list
}

// Terminals lists the session's TerminalRows from the store (or live host when store is nil).
func (s *TerminalsService) Terminals(ctx context.Context) ([]TerminalRow, error) {
	if s.Store != nil {
		var out []TerminalRow
		after := ""
		for {
			page, next, err := s.Store.TerminalsOfSession(ctx, s.Session, 100, after)
			if err != nil {
				return nil, err
			}
			out = append(out, page...)
			if next == "" {
				break
			}
			after = next
		}
		return out, nil
	}
	h, err := LiveHost(s.Running.Value())
	if err != nil {
		return nil, err
	}
	running := h.OfSession(s.Session)
	out := make([]TerminalRow, len(running))
	for i, r := range running {
		out[i] = r.Row().TerminalRowView()
	}
	return out, nil
}

// Open opens a new terminal at args.At or where args.Conversation works.
func (s *TerminalsService) Open(ctx context.Context, args TerminalsOpenArgs) (TerminalId, error) {
	h, err := LiveHost(s.Running.Value())
	if err != nil {
		return "", err
	}
	var location *harness.Location
	if args.At == nil {
		if s.Locations == nil {
			return "", nowhereError(s.Session)
		}
		locs, err := s.Locations.SessionLocations(ctx, s.Session, s.Principal)
		if err != nil {
			return "", err
		}
		location = LocationOf(locs, args.Conversation)
		if location == nil {
			return "", nowhereError(s.Session)
		}
		if err := CheckUse(s.World, s.Session, location.Machine, s.Caller); err != nil {
			return "", err
		}
	} else {
		if err := CheckUse(s.World, s.Session, args.At.Machine, s.Caller); err != nil {
			return "", err
		}
		var folder base.FolderPath
		if args.At.Folder != nil {
			folder = *args.At.Folder
		} else {
			home, err := h.HomeOf(ctx, s.Session, args.At.Machine)
			if err != nil {
				return "", err
			}
			folder = home
		}
		location = &harness.Location{Machine: args.At.Machine, Folder: folder}
	}

	name := ""
	if args.Name != nil {
		name = *args.Name
	}
	scheme := ColorSchemeDark
	if args.Scheme != nil {
		scheme = *args.Scheme
	}
	opened, err := h.Open(Opening{
		Session:  s.Session,
		Location: *location,
		Name:     name,
		Opener:   s.Caller,
		Cols:     args.Size.Cols,
		Rows:     args.Size.Rows,
		Scheme:   scheme,
	})
	if err != nil {
		return "", err
	}
	return opened.Row().Terminal, nil
}

// Attach issues a single-use attach socket URL for terminal.
func (s *TerminalsService) Attach(ctx context.Context, terminal TerminalId) (string, error) {
	if _, _, err := s.usable(terminal); err != nil {
		return "", err
	}
	parsed, ok := base.ParsePrincipal(s.Principal)
	if !ok || parsed.Kind != "person" || parsed.SignIn == "" {
		return "", noSignInError()
	}
	if s.Tokens == nil {
		return "", noSignInError()
	}
	return s.Tokens.URLToken(ctx, parsed.SignIn, FormatAttachPath(s.Session, terminal))
}

// Close closes terminal, returning "busy" when a foreground job runs unless force is true.
func (s *TerminalsService) Close(ctx context.Context, terminal TerminalId, force bool) (Closed, error) {
	closing, h, err := s.usable(terminal)
	if err != nil {
		return Closed{}, err
	}
	if !force {
		if job := h.Foreground(ctx, closing); job != nil {
			return Closed{Kind: "busy", Program: *job}, nil
		}
	}
	if err := h.Close(closing); err != nil {
		return Closed{}, err
	}
	return Closed{Kind: "closed"}, nil
}

// Rename renames terminal ("" clears the name).
func (s *TerminalsService) Rename(ctx context.Context, terminal TerminalId, name string) error {
	target, h, err := s.usable(terminal)
	if err != nil {
		return err
	}
	return h.Rename(ctx, target, name)
}

func callerOfParsed(p base.P4Principal) (things.Caller, error) {
	switch p.Kind {
	case "person":
		return things.PersonCaller(string(p.Person)), nil
	case "worker":
		return things.AgentCaller(string(p.Session)), nil
	case "server":
		return things.ServerCaller(), nil
	default:
		return things.Caller{}, fmt.Errorf("unknown principal kind %q", p.Kind)
	}
}

// Ensure unused host/delta imports remain anchored for Chord admission adapter helpers.
var _ = (*host.Reference)(nil)
var _ = (*delta.JsonObject)(nil)
