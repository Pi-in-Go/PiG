package roamthings

// Where a thing lives (`ThingPlace`), a keyed live read answering the workspace
// a thing lives in for a caller let in on it there, or one unified `denied`.
// Upstream: apps/p4/src/things/thing-place.ts.

// ThingPlaceContractName is the remote contract name `pi.things.thing-place` (v1).
var ThingPlaceContractName = PluginID("thing-place")

// NowhereWorkspace is the sentinel workspace value emitted on a denied ThingPlace frame.
const NowhereWorkspace = ""

// PlacedAnswer is the World's answer for one thing and caller.
type PlacedAnswer struct {
	Kind      string `json:"kind"` // "ready" | "denied"
	Workspace string `json:"workspace,omitempty"`
}

// PlacedReady returns a ready PlacedAnswer naming workspace.
func PlacedReady(workspace string) PlacedAnswer {
	return PlacedAnswer{Kind: "ready", Workspace: workspace}
}

// PlacedDenied returns a denied PlacedAnswer.
func PlacedDenied() PlacedAnswer {
	return PlacedAnswer{Kind: "denied"}
}

// WorkspaceOrNowhere returns the answer's workspace when ready, else NowhereWorkspace.
func (a PlacedAnswer) WorkspaceOrNowhere() string {
	if a.Kind == "ready" {
		return a.Workspace
	}
	return NowhereWorkspace
}
