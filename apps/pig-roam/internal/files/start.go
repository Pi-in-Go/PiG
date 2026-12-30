package files

import (
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/environments"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamsessions"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamthings"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

// FilesStart is where browsing or a file search starts. At a machine, nil
// Folder means its home, resolved there by Files.home, never by the reader.
type FilesStart struct {
	Kind    string       `json:"kind"` // loading, at, none
	Machine base.ThingId `json:"machine,omitempty"`
	Folder  *string      `json:"folder,omitempty"`
}

func startAt(location *roamsessions.Location) FilesStart {
	folder := string(location.Folder)
	return FilesStart{Kind: "at", Machine: location.Machine, Folder: &folder}
}

// HomeStart takes the nearest row of the reader's This device listing. A
// refusal, missing device or wrong interface is not permission to guess one.
func HomeStart(devices roamthings.WholeHold[roamthings.ThingListRow]) FilesStart {
	if devices.Kind == roamthings.ListHoldLoading {
		return FilesStart{Kind: "loading"}
	}
	if devices.Kind == roamthings.ListHoldReady && len(devices.Rows) != 0 {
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
	agents, devices roamthings.WholeHold[roamthings.ThingListRow],
	location func(base.SessionId, base.ThingId) (*roamsessions.Location, bool),
) FilesStart {
	if agents.Kind == roamthings.ListHoldLoading {
		return FilesStart{Kind: "loading"}
	}
	if agents.Kind == roamthings.ListHoldReady && len(agents.Rows) != 0 {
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
func PlaceStart(defaults *roamsessions.SessionDefaults, known bool, devices roamthings.WholeHold[roamthings.ThingListRow]) FilesStart {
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
	Key     roamsessions.ConversationKey
	Running *roamsessions.Location
	Chosen  *roamsessions.Location
}

// ConversationStart follows a subagent's run, then its choice. The main
// conversation always uses the session start, as does a subagent working nowhere.
func ConversationStart(session FilesStart, main *roamsessions.ConversationKey, conversation roamsessions.ConversationKey, where *ConversationLocation) FilesStart {
	key, known := roamsessions.MainConversationOf(main)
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
