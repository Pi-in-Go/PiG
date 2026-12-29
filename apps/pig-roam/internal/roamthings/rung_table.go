package roamthings

import (
	"fmt"
	"slices"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

// A kind's rung table: for each rung and audience the ticks it has (closed over gives),
// and for each plugin role the ticks it adds.
// Upstream: apps/p4/src/things/rung-table.ts.

// Audience identifies whether a rung table is queried for people or a session's agents.
type Audience string

const (
	AudiencePeople Audience = "people"
	AudienceAgents Audience = "agents"
)

// TableTick is a tick as fed into RungTableOf.
type TableTick struct {
	Name    string         `json:"name"`
	For     things.TickFor `json:"for"`
	AtLeast Reach          `json:"atLeast"`
	Gives   []string       `json:"gives"`
}

// RungTable holds precomputed closed tick sets per audience/rung and per audience/plugin-role.
type RungTable struct {
	Rungs map[Audience]map[Rung]map[string]struct{}
	Roles map[Audience]map[string]map[string]struct{}
}

// EmptyRungTable returns a RungTable with no ticks for any rung or role.
func EmptyRungTable() *RungTable {
	t, _ := RungTableOf(nil, "")
	return t
}

// RungTableOf builds and validates a kind or interface's rung table from ticks.
// Refuses a one-audience tick whose atLeast differs per audience, and refuses any
// tick that gives another tick at a higher rung for that audience.
func RungTableOf(ticks []TableTick, what string) (*RungTable, error) {
	byName := make(map[string]TableTick, len(ticks))
	for _, tick := range ticks {
		byName[tick.Name] = tick
	}
	if err := checkTableParties(ticks, what); err != nil {
		return nil, err
	}
	if err := checkTableClosed(ticks, byName, AudiencePeople, what); err != nil {
		return nil, err
	}
	if err := checkTableClosed(ticks, byName, AudienceAgents, what); err != nil {
		return nil, err
	}
	return &RungTable{
		Rungs: map[Audience]map[Rung]map[string]struct{}{
			AudiencePeople: rungsFor(ticks, byName, AudiencePeople),
			AudienceAgents: rungsFor(ticks, byName, AudienceAgents),
		},
		Roles: map[Audience]map[string]map[string]struct{}{
			AudiencePeople: rolesFor(ticks, byName, AudiencePeople),
			AudienceAgents: rolesFor(ticks, byName, AudienceAgents),
		},
	}, nil
}

// TicksAt returns the ticks rung has for audience in table, plus any ticks added by extras.
func TicksAt(table *RungTable, rung Rung, audience Audience, extras ...string) map[string]struct{} {
	if table == nil {
		return map[string]struct{}{}
	}
	base := table.Rungs[audience][rung]
	var added []map[string]struct{}
	for _, role := range extras {
		if set, ok := table.Roles[audience][role]; ok && len(set) > 0 {
			added = append(added, set)
		}
	}
	if len(added) == 0 {
		if base == nil {
			return map[string]struct{}{}
		}
		return base
	}
	all := make(map[string]struct{}, len(base))
	for tick := range base {
		all[tick] = struct{}{}
	}
	for _, set := range added {
		for tick := range set {
			all[tick] = struct{}{}
		}
	}
	return all
}

func audienceCovers(forWhom things.TickFor, audience Audience) bool {
	if audience == AudiencePeople {
		return things.Covers(forWhom, things.TickForPeople)
	}
	return things.Covers(forWhom, things.TickForAgents)
}

func reachFor(r Reach, audience Audience) PartyReach {
	if audience == AudiencePeople {
		return r.People
	}
	return r.Agents
}

func checkTableParties(ticks []TableTick, what string) error {
	for _, tick := range ticks {
		if tick.For != things.TickForAll && !SamePartyReach(tick.AtLeast.People, tick.AtLeast.Agents) {
			return fmt.Errorf("%s.ticks.%s: for %s only, so its atLeast is one for both", what, tick.Name, tick.For)
		}
	}
	return nil
}

func checkTableClosed(ticks []TableTick, byName map[string]TableTick, audience Audience, what string) error {
	for _, tick := range ticks {
		if !audienceCovers(tick.For, audience) {
			continue
		}
		rung := reachFor(tick.AtLeast, audience).Rung
		for _, given := range tick.Gives {
			target, ok := byName[given]
			if !ok {
				continue
			}
			needs := reachFor(target.AtLeast, audience).Rung
			if !Reaches(rung, needs) {
				return fmt.Errorf(
					"%s.ticks.%s: at %s for %s, gives %q, which is at %s: a rung's ticks are closed",
					what, tick.Name, rung, audience, given, needs,
				)
			}
		}
	}
	return nil
}

func rungsFor(ticks []TableTick, byName map[string]TableTick, audience Audience) map[Rung]map[string]struct{} {
	own := make([]TableTick, 0, len(ticks))
	for _, tick := range ticks {
		if audienceCovers(tick.For, audience) {
			own = append(own, tick)
		}
	}
	out := make(map[Rung]map[string]struct{}, len(Rungs))
	for _, rung := range Rungs {
		var granted []TableTick
		for _, tick := range own {
			if Reaches(rung, reachFor(tick.AtLeast, audience).Rung) {
				granted = append(granted, tick)
			}
		}
		out[rung] = tickClosure(granted, byName)
	}
	return out
}

func rolesFor(ticks []TableTick, byName map[string]TableTick, audience Audience) map[string]map[string]struct{} {
	roles := make(map[string]map[string]struct{})
	own := make([]TableTick, 0, len(ticks))
	seenRoles := make(map[string]struct{})
	var roleNames []string
	for _, tick := range ticks {
		if !audienceCovers(tick.For, audience) {
			continue
		}
		own = append(own, tick)
		for _, role := range reachFor(tick.AtLeast, audience).Roles {
			if _, ok := seenRoles[role]; !ok {
				seenRoles[role] = struct{}{}
				roleNames = append(roleNames, role)
			}
		}
	}
	for _, role := range roleNames {
		var granted []TableTick
		for _, tick := range own {
			if slices.Contains(reachFor(tick.AtLeast, audience).Roles, role) {
				granted = append(granted, tick)
			}
		}
		roles[role] = tickClosure(granted, byName)
	}
	return roles
}

func tickClosure(granted []TableTick, byName map[string]TableTick) map[string]struct{} {
	if len(granted) == 0 {
		return map[string]struct{}{}
	}
	all := make(map[string]struct{}, len(granted))
	stack := make([]string, len(granted))
	for i, tick := range granted {
		stack[i] = tick.Name
	}
	for len(stack) > 0 {
		name := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if _, ok := all[name]; ok {
			continue
		}
		all[name] = struct{}{}
		for _, given := range byName[name].Gives {
			if _, isTick := byName[given]; isTick {
				stack = append(stack, given)
			}
		}
	}
	return all
}
