package roamthings

// A thing's role for a caller (rule (c)):
//   X = L:     roleAt(L) (walked from the thing's own rows)
//   X below L: thingNone ? none : roleAt(X) = none ? none : max(min(roleAt(X), Participant), roleAt(L))
// Upstream: apps/p4/src/things/thing-rung.ts.

// OpenedThrough indicates whether a thing is opened at its home workspace or from a workspace below it.
type OpenedThrough struct {
	Kind    string     // "home" | "below"
	Through RoleAnswer // valid when Kind == "below"
}

// OpenedAtHome returns an OpenedThrough for opening a thing at its own living workspace.
func OpenedAtHome() OpenedThrough { return OpenedThrough{Kind: "home"} }

// OpenedBelow returns an OpenedThrough for opening a thing from a workspace below where it lives.
func OpenedBelow(through RoleAnswer) OpenedThrough {
	return OpenedThrough{Kind: "below", Through: through}
}

// HomeWalkOf prepends the thing (never private) as the first step before placeWalk.
func HomeWalkOf(thing string, placeWalk []WalkStep) []WalkStep {
	walk := make([]WalkStep, 0, 1+len(placeWalk))
	walk = append(walk, WalkStep{At: thing, Private: false})
	walk = append(walk, placeWalk...)
	return walk
}

// ThingSide captures a caller's answer on a thing's own side and whether a None row on
// the thing itself decided it (which takes them out from every side).
type ThingSide struct {
	Home      RoleAnswer
	ThingNone bool
}

// ThingSideOf derives ThingSide from the caller's home answer and the thing's own rows for their parties.
func ThingSideOf(home RoleAnswer, rows []RoleRowView) ThingSide {
	if home.Role != RoleNone {
		return ThingSide{Home: home, ThingNone: false}
	}
	for _, row := range rows {
		if row.Role == RoleNone {
			return ThingSide{Home: home, ThingNone: true}
		}
	}
	return ThingSide{Home: home, ThingNone: false}
}

// ThingRole computes the caller's effective role on a thing opened as specified.
// Through a place below, plugin roles come only from the home side.
func ThingRole(side ThingSide, opened OpenedThrough) RoleAnswer {
	if opened.Kind == "home" {
		return side.Home
	}
	if side.ThingNone {
		return NoRole
	}
	if opened.Through.Role == RoleNone {
		return NoRole
	}
	capped := LowerRole(opened.Through.Role, RoleParticipant)
	role := HigherRole(side.Home.Role, capped)
	if role == side.Home.Role {
		return side.Home
	}
	return RoleAnswer{
		Role:    role,
		Extras:  side.Home.Extras,
		Decided: opened.Through.Decided,
	}
}
