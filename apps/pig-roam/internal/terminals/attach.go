package terminals

// The attach socket (/x/pi.terminals/attach/<session>/<terminal>, AttachPath):
// a page's live view of one terminal (Viewer). Validates session and terminal
// params, checks live host and person access (closing with CloseForbidden if
// machine Use is absent or withdrawn, CloseGone if terminal is missing,
// CloseRestart if restarting). Ports apps/p4/plugins/terminals/attach.ts.

import (
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness/environments"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/data"
)

// AttachRequest carries the parsed route params and caller principal for an attach WebSocket.
type AttachRequest struct {
	Session   string
	Terminal  string
	Principal data.Principal
}

// AttachConnection validates an attach socket request and starts a Viewer when
// authorized, returning the Viewer (or nil if rejected and closed).
func AttachConnection(
	socket WebSocketHandle,
	req AttachRequest,
	running RunningTerminals,
	world *things.World,
) *Viewer {
	if req.Session == "" || !IsValidTerminalId(req.Terminal) {
		socket.Close(CloseGone, "gone")
		return nil
	}
	if running.Kind != "live" || running.Host == nil {
		socket.Close(CloseRestart, "restart")
		return nil
	}
	session := base.SessionId(req.Session)
	terminalID := TerminalId(req.Terminal)
	terminal := running.Host.Find(session, terminalID)
	parsed, ok := base.ParsePrincipal(req.Principal)
	if terminal == nil || !ok || parsed.Kind != "person" {
		socket.Close(CloseGone, "gone")
		return nil
	}
	caller := things.PersonCaller(string(parsed.Person))
	if err := AdmitPresent(world, session, req.Principal); err != nil {
		socket.Close(CloseForbidden, "forbidden")
		return nil
	}
	if err := CheckUse(world, session, terminal.Row().Location.Machine, caller); err != nil {
		socket.Close(CloseForbidden, "forbidden")
		return nil
	}
	v := NewViewer(socket, terminal)
	v.Start()
	return v
}

// IsMachineUsable reports whether caller can still use terminal's machine in session.
func IsMachineUsable(world *things.World, session base.SessionId, terminal *RunningTerminal, caller things.Caller) bool {
	if terminal == nil {
		return false
	}
	ans := environments.MachineAnswerOf(world, base.WorkspaceId(session), terminal.Row().Location.Machine, caller)
	return environments.MachineAvailable(caller, ans)
}
