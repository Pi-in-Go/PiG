package roamthings

import (
	"slices"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

// Server-side list objects and their admission policies (`AdmitPresent`, `AdmitSharer`,
// `AdmitStanding`, `AdmitOwner`, `Locate`, `ThingPlace`, `ArchivedList`, `RolePlaces`).
// Upstream: apps/p4/src/things/list-objects.ts.

// DefaultListPageSize is the number of rows a paged list's first page and each `more` take.
const DefaultListPageSize = 50

// List source contract names under pi.things.
var (
	ThingRowsSourceName     = PluginID("thing-rows")
	ShareRowsSourceName     = PluginID("share-rows")
	LinkRowsSourceName      = PluginID("link-rows")
	PickerRowsSourceName    = PluginID("picker-rows")
	ManagedRowsSourceName   = PluginID("managed-rows")
	ArchivedRowsSourceName  = PluginID("archived-rows")
	PiLinkRowsSourceName    = PluginID("pi-link-rows")
	PiGroupRowsSourceName   = PluginID("pi-group-rows")
	PiPersonRowsSourceName  = PluginID("pi-person-rows")
	RolePlaceRowsSourceName = PluginID("role-place-rows")
	LocatedSourceName       = PluginID("located")
	PlacedSourceName        = PluginID("placed")
)

// ListAdmission is the admission outcome for any list or keyed object.
type ListAdmission struct {
	Allowed bool
	Error   *Error
}

var (
	errListDenied    = newForbidden("things: nothing given here", things.Message(things.MsgNotGiven))
	errListNotAParty = newForbidden("things: this list is a person's or an agent's", things.Message(things.MsgNotGiven))
)

// AdmitPresent admits principal iff they have an own answer (are present) in workspace.
func AdmitPresent(provider WorkspaceAccessProvider, workspace string, principal Principal) ListAdmission {
	id := provider.ResolveWorkspaceID(workspace)
	if provider.OwnAnswer(id, CallerOfPrincipal(principal)) != nil {
		return ListAdmission{Allowed: true}
	}
	return ListAdmission{Allowed: false, Error: errListDenied}
}

// AdmitSharer admits principal iff their own answer in workspace includes the `share` tick.
func AdmitSharer(provider WorkspaceAccessProvider, workspace string, principal Principal) ListAdmission {
	id := provider.ResolveWorkspaceID(workspace)
	own := provider.OwnAnswer(id, CallerOfPrincipal(principal))
	if own != nil && slices.Contains(own.Ticks, "share") {
		return ListAdmission{Allowed: true}
	}
	return ListAdmission{Allowed: false, Error: errListDenied}
}

// AdmitStanding admits principal iff they are present OR inert (onPath) in workspace.
func AdmitStanding(provider WorkspaceAccessProvider, workspace string, principal Principal) ListAdmission {
	id := provider.ResolveWorkspaceID(workspace)
	caller := CallerOfPrincipal(principal)
	if provider.OwnAnswer(id, caller) != nil || provider.OnPath(id, caller) {
		return ListAdmission{Allowed: true}
	}
	return ListAdmission{Allowed: false, Error: errListDenied}
}

// AdmitPartyStanding admits only person or worker principals who have standing (present or inert)
// in workspace; server principals are denied with errListNotAParty (used by ArchivedList & RolePlaces).
func AdmitPartyStanding(provider WorkspaceAccessProvider, workspace string, principal Principal) ListAdmission {
	if principal.Kind == "server" {
		return ListAdmission{Allowed: false, Error: errListNotAParty}
	}
	return AdmitStanding(provider, workspace, principal)
}

// AdmitLocate admits iff locateAnswer.Kind != "denied".
func AdmitLocate(locateAnswer things.LocateAnswer) ListAdmission {
	if locateAnswer.Kind == "denied" || locateAnswer.Kind == "" {
		return ListAdmission{Allowed: false, Error: errListDenied}
	}
	return ListAdmission{Allowed: true}
}

// AdmitThingPlace admits iff placed.Kind == "ready".
func AdmitThingPlace(placed PlacedAnswer) ListAdmission {
	if placed.Kind != "ready" {
		return ListAdmission{Allowed: false, Error: errListDenied}
	}
	return ListAdmission{Allowed: true}
}

// ParseKindsParam parses a comma-joined RolePlaces kinds parameter ("" -> nil).
func ParseKindsParam(kindsCSV string) []string {
	if kindsCSV == "" {
		return nil
	}
	return strings.Split(kindsCSV, ",")
}
