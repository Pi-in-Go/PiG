package roamthings

// Who wins: a party's rung at a place from the role rows on the walk from that place up to Pi.
// Upstream: apps/p4/src/things/role-at.ts.

// WalkStep is one step of a walk: a place (or thing as first step) and whether rows from above stop there.
type WalkStep struct {
	At      string
	Private bool
}

// RoleRowView is a role row as the walk rule reads it.
type RoleRowView struct {
	Role   Role
	Extras []string
}

// CallerParties names whom a caller counts as: their own party key and their groups' party keys.
type CallerParties struct {
	Own    string
	Groups []string
}

// DecidingRow identifies the place (or thing) and party key of the row that decided the role.
type DecidingRow struct {
	At       string
	PartyKey string
}

// RoleAnswer is a caller's resolved role at a walk's start.
type RoleAnswer struct {
	Role    Role
	Extras  []string
	Decided *DecidingRow
}

// NoRole is the answer for a caller with no role (not present).
var NoRole = RoleAnswer{Role: RoleNone, Extras: nil, Decided: nil}

// RoleAt resolves parties' role at walk[0] (walk ordered nearest-first up to Pi),
// reading each row through rowOf(at, partyKey).
func RoleAt(
	parties CallerParties,
	walk []WalkStep,
	rowOf func(at, partyKey string) (RoleRowView, bool),
) RoleAnswer {
	keys := make([]string, 0, 1+len(parties.Groups))
	keys = append(keys, parties.Own)
	keys = append(keys, parties.Groups...)

	if adminAns, ok := adminOnWalk(keys, walk, rowOf); ok {
		return adminAns
	}
	reach := walkReach(walk)
	own, hasOwn := nearestRow(parties.Own, walk, reach, rowOf)
	if hasOwn && own.row.Role == RoleNone {
		return NoRole
	}
	before := reach
	if hasOwn {
		before = own.index
	}
	group, hasGroup := nearestGroups(parties.Groups, walk, before, rowOf)
	if !hasGroup {
		if !hasOwn {
			return NoRole
		}
		return answerOf(own.row, own.at, parties.Own)
	}
	if !hasOwn {
		return group
	}
	// A nearer group row only raises; plugin roles of both rows add up.
	extras := unionStrings(own.row.Extras, group.Extras)
	if HigherRole(own.row.Role, group.Role) == own.row.Role {
		ans := answerOf(own.row, own.at, parties.Own)
		ans.Extras = extras
		return ans
	}
	group.Extras = extras
	return group
}

type foundRow struct {
	row   RoleRowView
	index int
	at    string
}

func adminOnWalk(
	keys []string,
	walk []WalkStep,
	rowOf func(at, partyKey string) (RoleRowView, bool),
) (RoleAnswer, bool) {
	for _, step := range walk {
		for _, key := range keys {
			if row, ok := rowOf(step.At, key); ok && row.Role == RoleAdmin {
				return RoleAnswer{
					Role:    RoleAdmin,
					Extras:  nil,
					Decided: &DecidingRow{At: step.At, PartyKey: key},
				}, true
			}
		}
	}
	return RoleAnswer{}, false
}

func walkReach(walk []WalkStep) int {
	for i, step := range walk {
		if step.Private {
			return i + 1
		}
	}
	return len(walk)
}

func nearestRow(
	key string,
	walk []WalkStep,
	reach int,
	rowOf func(at, partyKey string) (RoleRowView, bool),
) (foundRow, bool) {
	for i := 0; i < reach; i++ {
		if row, ok := rowOf(walk[i].At, key); ok {
			return foundRow{row: row, index: i, at: walk[i].At}, true
		}
	}
	return foundRow{}, false
}

func nearestGroups(
	groups []string,
	walk []WalkStep,
	before int,
	rowOf func(at, partyKey string) (RoleRowView, bool),
) (RoleAnswer, bool) {
	var best *foundRow
	var bestKey string
	var extras []string
	for _, key := range groups {
		found, ok := nearestRow(key, walk, before, rowOf)
		if !ok || found.row.Role == RoleNone {
			continue
		}
		if best == nil || found.index < best.index {
			f := found
			best = &f
			bestKey = key
			extras = found.row.Extras
		} else if found.index == best.index {
			extras = unionStrings(extras, found.row.Extras)
			if HigherRole(found.row.Role, best.row.Role) != best.row.Role {
				f := found
				best = &f
				bestKey = key
			}
		}
	}
	if best == nil {
		return RoleAnswer{}, false
	}
	return RoleAnswer{
		Role:    best.row.Role,
		Extras:  extras,
		Decided: &DecidingRow{At: best.at, PartyKey: bestKey},
	}, true
}

func answerOf(row RoleRowView, at, partyKey string) RoleAnswer {
	return RoleAnswer{
		Role:    row.Role,
		Extras:  row.Extras,
		Decided: &DecidingRow{At: at, PartyKey: partyKey},
	}
}

func unionStrings(a, b []string) []string {
	if len(b) == 0 {
		return a
	}
	if len(a) == 0 {
		return b
	}
	seen := make(map[string]struct{}, len(a)+len(b))
	out := make([]string, 0, len(a)+len(b))
	for _, s := range a {
		if _, ok := seen[s]; !ok {
			seen[s] = struct{}{}
			out = append(out, s)
		}
	}
	for _, s := range b {
		if _, ok := seen[s]; !ok {
			seen[s] = struct{}{}
			out = append(out, s)
		}
	}
	return out
}
