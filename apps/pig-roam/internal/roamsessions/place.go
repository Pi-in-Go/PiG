package roamsessions

import (
	"context"
	"fmt"
	"strings"

	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// Where an agent asks to work: a full folder path and a machine by its id or
// by a name exactly one machine of the session has (left out: the one the
// conversation works on now), and its resolution to a Location with the
// machine's name.
// Upstream: apps/p4/plugins/sessions/place.ts.

// PlaceInputSchema is the wire schema for PlaceInput: either
// `{ folder: "^/" (1..4096), machine?: str (1..200) }` or `null`.
// Upstream: apps/p4/plugins/sessions/place.ts (`PlaceInput`).
var PlaceInputSchema = contracts.Union([]contracts.Schema{
	contracts.Obj(
		contracts.Prop("folder", contracts.Str(contracts.Min(1), contracts.Max(4096), contracts.Pattern(`^/`))),
		contracts.Prop("machine", contracts.Opt(contracts.Str(contracts.Min(1), contracts.Max(200)))),
	),
	contracts.Nul(),
})

// PlaceInput is a non-null location requested by an agent tool.
// A nil *PlaceInput represents `null` (working nowhere).
type PlaceInput struct {
	Folder  string `json:"folder"`
	Machine string `json:"machine,omitempty"`
}

// MachineRow is one machine available in a workspace (id and display name).
type MachineRow struct {
	Machine MachineID `json:"machine"`
	Name    string    `json:"name"`
}

// ResolvedPlace is a validated Location paired with its machine's display name.
type ResolvedPlace struct {
	Location Location `json:"location"`
	Name     string   `json:"name"`
}

// MachinesLookup returns the machines available in workspace.
type MachinesLookup interface {
	Machines(ctx context.Context, workspace WorkspaceID) ([]MachineRow, error)
}

// MachinesLookupFunc adapts a function to MachinesLookup.
type MachinesLookupFunc func(ctx context.Context, workspace WorkspaceID) ([]MachineRow, error)

// Machines implements MachinesLookup.
func (f MachinesLookupFunc) Machines(ctx context.Context, workspace WorkspaceID) ([]MachineRow, error) {
	return f(ctx, workspace)
}

// ResolvePlace resolves to against rows and the conversation's current location now.
// Matches upstream apps/p4/plugins/sessions/place.ts (`placeOf`):
//   - folder must be 1..4096 bytes starting with "/".
//   - wanted machine is to.Machine if non-empty, else now.Machine if now != nil;
//     otherwise refused with invalid("args", ...).
//   - matches machine by exact ID first; if none matches by ID, matches by Name.
//   - refused with invalid("args", ...) if 0 or >1 machines match.
func ResolvePlace(rows []MachineRow, to PlaceInput, now *Location) (ResolvedPlace, error) {
	if len(to.Folder) == 0 || len(to.Folder) > 4096 || !strings.HasPrefix(to.Folder, "/") {
		return ResolvedPlace{}, invalidArgs("sessions: folder must be a full path starting with /", Message("notFullPath"))
	}
	if len(to.Machine) > 200 {
		return ResolvedPlace{}, invalidArgs("sessions: machine name or id too long")
	}
	wanted := to.Machine
	if wanted == "" && now != nil {
		wanted = string(now.Machine)
	}
	if wanted == "" {
		return ResolvedPlace{}, invalidArgs("sessions: you work nowhere now: give `location.machine` (an id or a name)")
	}
	var named []MachineRow
	for _, row := range rows {
		if string(row.Machine) == wanted {
			named = []MachineRow{row}
			break
		}
	}
	if len(named) == 0 {
		for _, row := range rows {
			if row.Name == wanted {
				named = append(named, row)
			}
		}
	}
	if len(named) == 0 {
		return ResolvedPlace{}, invalidArgs(fmt.Sprintf("sessions: no machine here is named or has the id %q", wanted))
	}
	if len(named) > 1 {
		return ResolvedPlace{}, invalidArgs(fmt.Sprintf("sessions: %d machines here are named %q: give its id", len(named), wanted))
	}
	chosen := named[0]
	return ResolvedPlace{
		Location: Location{
			Machine: chosen.Machine,
			Folder:  FolderPath(to.Folder),
		},
		Name: chosen.Name,
	}, nil
}

// PlaceOf fetches the machines of workspace via lookup and resolves to against
// them and now.
// Upstream: apps/p4/plugins/sessions/place.ts (`placeOf`).
func PlaceOf(
	ctx context.Context,
	lookup MachinesLookup,
	workspace WorkspaceID,
	to PlaceInput,
	now *Location,
) (ResolvedPlace, error) {
	if lookup == nil {
		return ResolvedPlace{}, invalidArgs("sessions: nil machines lookup")
	}
	rows, err := lookup.Machines(ctx, workspace)
	if err != nil {
		return ResolvedPlace{}, err
	}
	return ResolvePlace(rows, to, now)
}
