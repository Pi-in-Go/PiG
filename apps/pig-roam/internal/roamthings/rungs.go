package roamthings

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// Rungs and plugin roles.
// Upstream: apps/p4/src/things/rungs.ts.

// Rung is one of the four ordered access rungs: viewer < participant < editor < admin.
type Rung string

const (
	RungViewer      Rung = "viewer"
	RungParticipant Rung = "participant"
	RungEditor      Rung = "editor"
	RungAdmin       Rung = "admin"
)

// Rungs lists the four rungs, lowest first.
var Rungs = []Rung{RungViewer, RungParticipant, RungEditor, RungAdmin}

// Valid reports whether r is one of the four valid rungs.
func (r Rung) Valid() bool {
	return rankOf(r) >= 0
}

// Role is a row's role: one of the four rungs, or RoleNone (party removed there and below).
type Role string

const (
	RoleNone        Role = "none"
	RoleViewer      Role = "viewer"
	RoleParticipant Role = "participant"
	RoleEditor      Role = "editor"
	RoleAdmin       Role = "admin"
)

// Valid reports whether r is RoleNone or a valid Rung.
func (r Role) Valid() bool {
	return r == RoleNone || rankOf(Rung(r)) >= 0
}

// PluginRole is a plugin-declared extra role (`<plugin>.<short>`).
type PluginRole struct {
	Kind  string                `json:"kind"` // "plugin-role"
	Name  string                `json:"name"`
	Label contracts.MessageData `json:"label"`
}

// NewPluginRole makes a PluginRole named name with label.
func NewPluginRole(name string, label contracts.MessageData) PluginRole {
	return PluginRole{Kind: "plugin-role", Name: name, Label: label}
}

// RoleValue is a plugin role as plain data (name and label).
type RoleValue struct {
	Name  string                `json:"name"`
	Label contracts.MessageData `json:"label"`
}

// PartyReach is one party kind's normalized reach: lowest rung and plugin role names.
type PartyReach struct {
	Rung  Rung     `json:"rung"`
	Roles []string `json:"roles"`
}

// Reach is a tick's normalized atLeast: one PartyReach for people and one for agents.
type Reach struct {
	People PartyReach `json:"people"`
	Agents PartyReach `json:"agents"`
}

// AdminReach is the default reach for a tick declared without atLeast.
var AdminReach = Reach{
	People: PartyReach{Rung: RungAdmin, Roles: []string{}},
	Agents: PartyReach{Rung: RungAdmin, Roles: []string{}},
}

// PartyRungs is a rung per party kind (`make.atLeast` normalized).
type PartyRungs struct {
	People Rung `json:"people"`
	Agents Rung `json:"agents"`
}

// AtLeastEntry is one entry of a PartyAtLeast list: either a Rung or a PluginRole.
type AtLeastEntry struct {
	Rung       Rung
	PluginRole *PluginRole
}

// RungEntry creates an AtLeastEntry naming a rung.
func RungEntry(r Rung) AtLeastEntry { return AtLeastEntry{Rung: r} }

// PluginRoleEntry creates an AtLeastEntry naming a plugin role.
func PluginRoleEntry(pr PluginRole) AtLeastEntry { return AtLeastEntry{PluginRole: &pr} }

// PartyAtLeast describes who has a tick for one party kind: either a single rung
// or a list of rungs and plugin roles.
type PartyAtLeast struct {
	Rung    Rung
	Entries []AtLeastEntry
}

// SingleRung returns a PartyAtLeast naming one rung.
func SingleRung(r Rung) PartyAtLeast { return PartyAtLeast{Rung: r} }

// EntryList returns a PartyAtLeast naming a list of rungs and/or plugin roles.
func EntryList(entries ...AtLeastEntry) PartyAtLeast { return PartyAtLeast{Entries: entries} }

// AtLeast describes who has a tick: either one PartyAtLeast for both people and agents,
// or separate People and Agents specs.
type AtLeast struct {
	Shared *PartyAtLeast
	People *PartyAtLeast
	Agents *PartyAtLeast
}

// SharedAtLeast constructs an AtLeast applying the same reach to people and agents.
func SharedAtLeast(p PartyAtLeast) *AtLeast { return &AtLeast{Shared: &p} }

// PerPartyAtLeast constructs an AtLeast with separate people and agents reaches.
func PerPartyAtLeast(people, agents PartyAtLeast) *AtLeast {
	return &AtLeast{People: &people, Agents: &agents}
}

// ReachOf normalizes atLeast (nil -> AdminReach) into a Reach.
// Returns an error if any rung entry is invalid.
func ReachOf(atLeast *AtLeast, what string) (Reach, error) {
	if atLeast == nil {
		return AdminReach, nil
	}
	if atLeast.Shared != nil {
		both, err := partyReachOf(*atLeast.Shared, what)
		if err != nil {
			return Reach{}, err
		}
		return Reach{People: both, Agents: both}, nil
	}
	if atLeast.People == nil || atLeast.Agents == nil {
		return Reach{}, fmt.Errorf("%s: per-party atLeast requires both people and agents", what)
	}
	people, err := partyReachOf(*atLeast.People, what+".people")
	if err != nil {
		return Reach{}, err
	}
	agents, err := partyReachOf(*atLeast.Agents, what+".agents")
	if err != nil {
		return Reach{}, err
	}
	return Reach{People: people, Agents: agents}, nil
}

func partyReachOf(p PartyAtLeast, what string) (PartyReach, error) {
	entries := p.Entries
	if entries == nil {
		entries = []AtLeastEntry{{Rung: p.Rung}}
	}
	rung := RungAdmin
	roles := []string{}
	for _, entry := range entries {
		if entry.PluginRole != nil {
			roles = append(roles, entry.PluginRole.Name)
			continue
		}
		if err := checkRung(string(entry.Rung), what); err != nil {
			return PartyReach{}, err
		}
		if rankOf(entry.Rung) < rankOf(rung) {
			rung = entry.Rung
		}
	}
	return PartyReach{Rung: rung, Roles: roles}, nil
}

// RolesOf extracts every plugin role named across atLeasts, once by name (last label wins,
// preserving insertion order like JS Map).
func RolesOf(atLeasts []*AtLeast) []RoleValue {
	byName := make(map[string]int)
	var out []RoleValue
	addFrom := func(p *PartyAtLeast) {
		if p == nil || p.Entries == nil {
			return
		}
		for _, e := range p.Entries {
			if e.PluginRole == nil {
				continue
			}
			rv := RoleValue{Name: e.PluginRole.Name, Label: e.PluginRole.Label}
			if idx, ok := byName[rv.Name]; ok {
				out[idx] = rv
			} else {
				byName[rv.Name] = len(out)
				out = append(out, rv)
			}
		}
	}
	for _, al := range atLeasts {
		if al == nil {
			continue
		}
		if al.Shared != nil {
			addFrom(al.Shared)
		} else {
			addFrom(al.People)
			addFrom(al.Agents)
		}
	}
	return out
}

// MergedRoles merges earlier and later RoleValue slices by name, later labels replacing earlier ones.
func MergedRoles(earlier, later []RoleValue) []RoleValue {
	if len(later) == 0 {
		return earlier
	}
	byName := make(map[string]int, len(earlier)+len(later))
	out := make([]RoleValue, 0, len(earlier)+len(later))
	for _, r := range earlier {
		if idx, ok := byName[r.Name]; ok {
			out[idx] = r
		} else {
			byName[r.Name] = len(out)
			out = append(out, r)
		}
	}
	for _, r := range later {
		if idx, ok := byName[r.Name]; ok {
			out[idx] = r
		} else {
			byName[r.Name] = len(out)
			out = append(out, r)
		}
	}
	return out
}

// RungAtLeast is a kind's make.atLeast: either one shared rung or separate people/agents rungs.
type RungAtLeast struct {
	Shared Rung
	Per    *PartyRungs
}

// PartyRungsOf normalizes a RungAtLeast into PartyRungs, validating every rung.
func PartyRungsOf(atLeast RungAtLeast, what string) (PartyRungs, error) {
	if atLeast.Per == nil {
		if err := checkRung(string(atLeast.Shared), what); err != nil {
			return PartyRungs{}, err
		}
		return PartyRungs{People: atLeast.Shared, Agents: atLeast.Shared}, nil
	}
	if err := checkRung(string(atLeast.Per.People), what+".people"); err != nil {
		return PartyRungs{}, err
	}
	if err := checkRung(string(atLeast.Per.Agents), what+".agents"); err != nil {
		return PartyRungs{}, err
	}
	return *atLeast.Per, nil
}

func checkRung(value, what string) error {
	if rankOf(Rung(value)) < 0 {
		b, _ := json.Marshal(value)
		return fmt.Errorf("%s: atLeast names %s, no rung", what, string(b))
	}
	return nil
}

// SameReach reports whether two reaches are identical for both people and agents.
func SameReach(a, b Reach) bool {
	return SamePartyReach(a.People, b.People) && SamePartyReach(a.Agents, b.Agents)
}

// SamePartyReach reports whether two party reaches have the same rung and plugin roles.
func SamePartyReach(a, b PartyReach) bool {
	if a.Rung != b.Rung || len(a.Roles) != len(b.Roles) {
		return false
	}
	for _, role := range a.Roles {
		if !slices.Contains(b.Roles, role) {
			return false
		}
	}
	return true
}

// Reaches reports whether rung is at or above of.
func Reaches(rung, of Rung) bool {
	return rankOf(rung) >= rankOf(of)
}

// HigherRole returns the higher of two roles (RoleNone is below every rung).
func HigherRole(a, b Role) Role {
	if roleRank(a) >= roleRank(b) {
		return a
	}
	return b
}

// LowerRole returns the lower of two roles (RoleNone is below every rung).
func LowerRole(a, b Role) Role {
	if roleRank(a) <= roleRank(b) {
		return a
	}
	return b
}

func roleRank(role Role) int {
	if role == RoleNone {
		return -1
	}
	return rankOf(Rung(role))
}

func rankOf(rung Rung) int {
	switch rung {
	case RungViewer:
		return 0
	case RungParticipant:
		return 1
	case RungEditor:
		return 2
	case RungAdmin:
		return 3
	default:
		return -1
	}
}
