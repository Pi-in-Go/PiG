package prompt

import (
	"fmt"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// Ported from apps/p4/plugins/prompt/listed-location.ts.

// HomeFolder denotes the machine's home folder in ListedFolder params (listed-location.ts:16).
const HomeFolder = ""

// Parameter bounds for ListedMachine and ListedFolder (listed-location.ts:10-13).
const (
	ListedMachineMin = 1
	ListedMachineMax = 200
	ListedFolderMax  = 4096
)

// ListedMachineSchema validates a machine thing ID param (listed-location.ts:10).
var ListedMachineSchema = contracts.Str(contracts.Min(ListedMachineMin), contracts.Max(ListedMachineMax))

// ListedFolderSchema validates a folder param: a full path starting with "/" or "" for home (listed-location.ts:13).
var ListedFolderSchema = contracts.Str(contracts.Max(ListedFolderMax), contracts.Pattern("^(/|$)"))

// ValidateListedMachine checks that machine satisfies ListedMachineSchema bounds.
func ValidateListedMachine(machine string) error {
	if len(machine) < ListedMachineMin || len(machine) > ListedMachineMax {
		return fmt.Errorf("prompt: listed machine length %d out of bounds [%d..%d]", len(machine), ListedMachineMin, ListedMachineMax)
	}
	return nil
}

// ValidateListedFolder checks that folder is either HomeFolder ("") or an absolute "/..." path within ListedFolderMax.
func ValidateListedFolder(folder string) error {
	if len(folder) > ListedFolderMax {
		return fmt.Errorf("prompt: listed folder length %d exceeds %d", len(folder), ListedFolderMax)
	}
	if folder != HomeFolder && !strings.HasPrefix(folder, "/") {
		return fmt.Errorf("prompt: listed folder %q must be empty or start with '/'", folder)
	}
	return nil
}

// LocationKey builds the map key for a harness.Location: "<machine>\n<folder>" (listed-location.ts:19-21).
func LocationKey(loc harness.Location) string {
	return string(loc.Machine) + "\n" + string(loc.Folder)
}
