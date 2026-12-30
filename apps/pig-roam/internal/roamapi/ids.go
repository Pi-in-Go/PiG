// Package roamapi ports upstream apps/p4/src/api/v1/ into Go:
// shared types, branded IDs, plugin name/contract builders, host & runtime contracts,
// web route/history/sheet/held/links/popup/viewport state, and worker scope/admission helpers.
package roamapi

import (
	"regexp"
	"time"

	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// Branded ID types (apps/p4/src/api/v1/shared/ids.ts).
type (
	WorkspaceID        string
	SessionID          string
	ThingID            string
	ThingOrWorkspaceID string
	PersonID           string
	GroupID            string
	PartyKey           string
	CallerKey          string
	SourceKey          string
	ItemKey            string
	ManagedByKey       string
	SelectionRowKey    string
	KindName           string
	PluginName         string
	PluginPath         string
	EpochMs            int64
	FolderPath         string
	SignInID           string
	WorkspacePath      string
	ViewID             string
)

// ID constants (apps/p4/src/api/v1/shared/ids.ts:103,123,130).
const (
	// NoTime is a time column's value while nothing happened yet (0, before every real time; never NULL).
	NoTime EpochMs = 0

	// PiWorkspace is Pi's root workspace ID.
	PiWorkspace WorkspaceID = ""

	// ViewIDPattern is the regex pattern (without lookahead) for a view's or app's ID.
	// Up to 256 chars; dot-separated kebab-case parts each starting with a lowercase letter.
	ViewIDPattern = `^[a-z][a-z0-9]*(-[a-z0-9]+)*(\.[a-z][a-z0-9]*(-[a-z0-9]+)*)*$`
)

var (
	viewIDRegex     = regexp.MustCompile(ViewIDPattern)
	folderPathRegex = regexp.MustCompile(`^/`)
)

// Schema builders matching upstream shared/ids.ts.
var (
	WorkspaceIDSchema        = contracts.Str()
	SessionIDSchema          = contracts.Str()
	ThingIDSchema            = contracts.Str()
	ThingOrWorkspaceIDSchema = contracts.Str()
	PersonIDSchema           = contracts.Str()
	GroupIDSchema            = contracts.Str()
	PartyKeySchema           = contracts.Str()
	CallerKeySchema          = contracts.Str()
	SourceKeySchema          = contracts.Str()
	ItemKeySchema            = contracts.Str()
	ManagedByKeySchema       = contracts.Str()
	SelectionRowKeySchema    = contracts.Str()
	KindNameSchema           = contracts.Str()
	PluginNameSchema         = contracts.Str()
	PluginPathSchema         = contracts.Str()
	EpochMsSchema            = contracts.Int()
	FolderPathSchema         = contracts.Str(contracts.Min(1), contracts.Max(4096), contracts.Pattern(`^/`))
	SignInIDSchema           = contracts.Str()
	WorkspacePathSchema      = contracts.Str()
	ViewIDSchema             = contracts.Str(contracts.Min(1), contracts.Max(256), contracts.Pattern(ViewIDPattern))
)

// EpochNow returns the current time in milliseconds since the Unix epoch.
func EpochNow() EpochMs {
	return EpochMs(time.Now().UnixMilli())
}

// EpochOf converts a millisecond timestamp to EpochMs.
func EpochOf(ms int64) EpochMs {
	return EpochMs(ms)
}

// EpochPlus returns at + ms milliseconds.
func EpochPlus(at EpochMs, ms int64) EpochMs {
	return EpochMs(int64(at) + ms)
}

// IsValidViewID reports whether s matches ViewIDPattern and is 1..256 bytes.
func IsValidViewID(s string) bool {
	return len(s) >= 1 && len(s) <= 256 && viewIDRegex.MatchString(s)
}

// IsValidFolderPath reports whether s is a valid POSIX FolderPath (1..4096 bytes starting with /).
func IsValidFolderPath(s string) bool {
	return len(s) >= 1 && len(s) <= 4096 && folderPathRegex.MatchString(s)
}

// SessionAsWorkspace converts a SessionID into its underlying WorkspaceID.
func SessionAsWorkspace(id SessionID) WorkspaceID {
	return WorkspaceID(id)
}

// WorkspaceAsOrThing converts a WorkspaceID to ThingOrWorkspaceID.
func WorkspaceAsOrThing(id WorkspaceID) ThingOrWorkspaceID {
	return ThingOrWorkspaceID(id)
}

// ThingAsOrWorkspace converts a ThingID to ThingOrWorkspaceID.
func ThingAsOrWorkspace(id ThingID) ThingOrWorkspaceID {
	return ThingOrWorkspaceID(id)
}
