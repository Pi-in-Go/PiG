package files

import (
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/environments"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/p4sessions"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/p4things"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

// FilesStart is where browsing or a file search starts. At a machine, nil
// Folder means its home, resolved there by Files.home, never by the reader.
type FilesStart struct {
	Kind    string       `json:"kind"` // loading, at, none
	Machine base.ThingId `json:"machine,omitempty"`
	Folder  *string      `json:"folder,omitempty"`
}

func startAt(location *p4sessions.Location) FilesStart {
	folder := string(location.Folder)
	return FilesStart{Kind: "at", Machine: location.Machine, Folder: &folder}
}

// HomeStart takes the nearest row of the reader's This device listing. A
// refusal, missing device or wrong interface is not permission to guess one.
func HomeStart(devices p4things.WholeHold[p4things.ThingListRow]) FilesStart {
	if devices.Kind == p4things.ListHoldLoading {
		return FilesStart{Kind: "loading"}
	}
	if devices.Kind == p4things.ListHoldReady && len(devices.Rows) != 0 {
		row := devices.Rows[len(devices.Rows)-1]
		machine, ok := things.IdOfInterface(environments.MachineV1, things.IdOfRow{Thing: row.Thing, Implements: row.Implements})
		if ok && isValidMachineSegment(machine) {
			return FilesStart{Kind: "at", Machine: base.ThingId(machine)}
		}
	}
	return FilesStart{Kind: "none"}
}

// ResolveFilesStart takes nearest-last listings filtered to Agent and This
// device. Read the location only for an agent linked right here. The second
// result of location distinguishes a known null location from a pending hold.
func ResolveFilesStart(
	session base.SessionId,
	agents, devices p4things.WholeHold[p4things.ThingListRow],
	location func(base.SessionId, base.ThingId) (*p4sessions.Location, bool),
) FilesStart {
	if agents.Kind == p4things.ListHoldLoading {
		return FilesStart{Kind: "loading"}
	}
	if agents.Kind == p4things.ListHoldReady && len(agents.Rows) != 0 {
		nearest := agents.Rows[len(agents.Rows)-1]
		if nearest.From == nil {
			at, known := location(session, base.ThingId(nearest.Thing))
			if !known {
				return FilesStart{Kind: "loading"}
			}
			if at != nil {
				return startAt(at)
			}
		}
	}
	return HomeStart(devices)
}

// PlaceStart is for a workspace outside a session. Its nearest readable
// session defaults take precedence over This device, even if still loading.
func PlaceStart(defaults *p4sessions.SessionDefaults, known bool, devices p4things.WholeHold[p4things.ThingListRow]) FilesStart {
	if !known {
		return FilesStart{Kind: "loading"}
	}
	if defaults != nil && defaults.Location != nil {
		return startAt(defaults.Location)
	}
	return HomeStart(devices)
}

// ConversationLocation is the page's choice and current run for one conversation.
type ConversationLocation struct {
	Key     p4sessions.ConversationKey
	Running *p4sessions.Location
	Chosen  *p4sessions.Location
}

// ConversationStart follows a subagent's run, then its choice. The main
// conversation always uses the session start, as does a subagent working nowhere.
func ConversationStart(session FilesStart, main *p4sessions.ConversationKey, conversation p4sessions.ConversationKey, where *ConversationLocation) FilesStart {
	key, known := p4sessions.MainConversationOf(main)
	if !known {
		return FilesStart{Kind: "loading"}
	}
	if conversation == key {
		return session
	}
	if where == nil || where.Key != conversation {
		return FilesStart{Kind: "loading"}
	}
	if where.Running != nil {
		return startAt(where.Running)
	}
	if where.Chosen != nil {
		return startAt(where.Chosen)
	}
	return session
}
