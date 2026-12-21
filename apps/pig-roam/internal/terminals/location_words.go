package terminals

// Where a terminal runs or opens, in plain words: the machine's name and the
// folder ("This device · ~/webshop"), with ~/… below home and deep folders
// shortened to their last two segments.
// Ports the pure formatting logic of apps/p4/plugins/terminals/location-words.ts.

import (
	"fmt"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
)

// PlaceWords holds short display text and full path tooltip text for a terminal place.
type PlaceWords struct {
	Text string
	Full string
}

// MachineEntry names a machine for location formatting.
type MachineEntry struct {
	Machine harness.MachineId
	Name    string
}

const (
	homeTilde    = "~"
	keptSegments = 2
)

// FormatFolderWords formats place's folder relative to home (nil if unknown).
func FormatFolderWords(place *TerminalPlace, home *base.FolderPath) *PlaceWords {
	if place == nil {
		return nil
	}
	if place.Folder == nil {
		return &PlaceWords{Text: homeTilde, Full: homeTilde}
	}
	below := BelowHome(*place.Folder, home)
	return &PlaceWords{Text: LastSegments(below), Full: below}
}

// FormatLocationWords formats place with its machine name from machines (falling back to "a machine no longer here").
func FormatLocationWords(place *TerminalPlace, home *base.FolderPath, machines []MachineEntry) *PlaceWords {
	folder := FormatFolderWords(place, home)
	if place == nil || folder == nil || machines == nil {
		return nil
	}
	name := EnglishMessages["machineGone"]
	for _, m := range machines {
		if m.Machine == place.Machine {
			name = m.Name
			break
		}
	}
	return &PlaceWords{
		Text: fmt.Sprintf("%s · %s", name, folder.Text),
		Full: fmt.Sprintf("%s · %s", name, folder.Full),
	}
}

// BelowHome formats folder as "~" or "~/…" when it equals home or is inside home.
func BelowHome(folder base.FolderPath, home *base.FolderPath) string {
	f := string(folder)
	if home == nil {
		return f
	}
	h := string(*home)
	if f == h {
		return homeTilde
	}
	if strings.HasPrefix(f, h+"/") {
		return homeTilde + f[len(h):]
	}
	return f
}

// LastSegments trims a deep folder ("~/…" or from root) to its last two segments after "…/".
func LastSegments(folder string) string {
	segments := strings.Split(folder, "/")
	if len(segments) <= keptSegments+1 {
		return folder
	}
	kept := strings.Join(segments[len(segments)-keptSegments:], "/")
	if segments[0] == homeTilde {
		return homeTilde + "/…/" + kept
	}
	return "…/" + kept
}
