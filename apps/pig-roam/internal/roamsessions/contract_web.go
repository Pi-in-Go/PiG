package roamsessions

import "github.com/Pi-in-Go/PiG/chord/next/contracts"

// The sessions plugin's page contract tokens and props data types.
// Browser UI components (`.tsx`) and stylesheets (`.module.css`) stay out of scope;
// this file keeps the component tokens and prop shapes as plain Go data.
// Upstream: apps/p4/plugins/sessions/contract.web.ts.

var (
	// SessionMarkToken is the status mark component token (`pi.sessions.session-mark`).
	SessionMarkToken = PluginID("session-mark")
	// FirstLoginToken is the first-login ask component token (`pi.sessions.first-login`).
	FirstLoginToken = PluginID("first-login")
	// LocationPickerToken is the folder picker component token (`pi.sessions.location-picker`).
	LocationPickerToken = PluginID("location-picker")
	// StartLocationPickerToken is the start-composer location picker token (`pi.sessions.start-location-picker`).
	StartLocationPickerToken = PluginID("start-location-picker")
	// SessionLocationToken is the session header location line token (`pi.sessions.session-location`).
	SessionLocationToken = PluginID("session-location")
)

// SessionMarkProps is what SessionMark takes: the row's status fields.
// Upstream: apps/p4/plugins/sessions/contract.web.ts (`SessionMarkProps`).
type SessionMarkProps struct {
	Row RowStatus
}

// FirstLoginProps is what FirstLogin takes.
// Upstream: apps/p4/plugins/sessions/contract.web.ts (`FirstLogin`).
type FirstLoginProps struct {
	Workspace  WorkspaceID
	ImportCard any
}

// LocationPickerLook selects the visual variant of LocationPicker.
type LocationPickerLook string

const (
	LocationPickerPill LocationPickerLook = "pill"
	LocationPickerRow  LocationPickerLook = "row"
	LocationPickerLine LocationPickerLook = "line"
)

// LocationPickerProps is what LocationPicker takes.
// Upstream: apps/p4/plugins/sessions/contract.web.ts (`LocationPickerProps`).
type LocationPickerProps struct {
	Workspace WorkspaceID
	Value     *Location
	OnChange  func(location Location)
	Empty     *contracts.MessageData
	Look      LocationPickerLook
}

// StartLocationPickerProps is what StartLocationPicker takes.
// Upstream: apps/p4/plugins/sessions/contract.web.ts (`StartLocationPicker`).
type StartLocationPickerProps struct {
	Workspace WorkspaceID
	Value     *Location
	OnChange  func(location *Location)
}

// SessionLocationProps is what SessionLocation takes.
// Upstream: apps/p4/plugins/sessions/contract.web.ts (`SessionLocation`).
type SessionLocationProps struct {
	Session      SessionID
	Conversation *ConversationKey
}
