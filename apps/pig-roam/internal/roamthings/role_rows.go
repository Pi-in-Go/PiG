package roamthings

import (
	"fmt"
	"slices"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

// Role row writes, system rows, setup-agent Private enforcement, and refusal checks.
// Upstream: apps/p4/src/things/role-rows.ts.

// RoleRowArgs describes a role row written to the store.
type RoleRowArgs struct {
	At     string
	Party  things.Party
	Role   Role
	Extras []string
	Source Source
	By     Source
}

// SystemRowOf describes a system-written role row ("owner", "maker", or "own-agents").
type SystemRowOf struct {
	Kind    string       // "owner" | "maker" | "own-agents"
	Pi      string       // kind == "owner"
	Person  things.Party // kind == "owner"
	At      string       // kind == "maker"
	By      Source       // kind == "maker"
	Session string       // kind == "own-agents"
}

// RoleWrites performs role row mutations against Caches (plus optional archived lookup),
// enforcing the setup-agent Private rule.
type RoleWrites struct {
	c          *Caches
	isArchived func(at, partyKey string) bool
}

// NewRoleWrites constructs a RoleWrites over c.
func NewRoleWrites(c *Caches, isArchived ...func(at, partyKey string) bool) *RoleWrites {
	var arch func(at, partyKey string) bool
	if len(isArchived) > 0 {
		arch = isArchived[0]
	}
	return &RoleWrites{c: c, isArchived: arch}
}

// Put writes row, replacing any existing row for (at, party). If party is an agent
// with a non-none role outside its own session, that session workspace is marked Private.
func (rw *RoleWrites) Put(row RoleRowArgs) {
	rw.c.PutRole(RoleLine{
		At:        row.At,
		PartyKey:  things.PartyKey(row.Party),
		Party:     row.Party,
		Role:      row.Role,
		Extras:    slices.Clone(row.Extras),
		Source:    row.Source,
		SourceKey: SourceKey(row.Source),
		By:        row.By,
	})
	if row.Party.Kind == "agent" && row.Role != RoleNone {
		rw.privateOutside(row.Party.Session, rw.placeOf(row.At))
	}
}

// ThingMoved enforces the Private rule for every session whose agents have a non-none
// role on thing after thing moved to place.
func (rw *RoleWrites) ThingMoved(thing, place string) {
	for _, r := range rw.c.RolesHere(thing) {
		if r.Party.Kind == "agent" && r.Role != RoleNone {
			rw.privateOutside(r.Party.Session, place)
		}
	}
}

// Remove deletes party's live role row at `at` (leaving archived rows untouched).
func (rw *RoleWrites) Remove(at string, party things.Party) {
	key := RoleKey(at, party)
	if rw.isArchived != nil && rw.isArchived(key.At, key.PartyKey) {
		return
	}
	delete(rw.c.Roles, key)
}

// SystemRow writes the system's role row for of:
// - owner: (pi, person, Admin)
// - maker: (at, makerParty(by), Admin) — skipped for plugins/server
// - own-agents: (session, agent(session), Editor)
func (rw *RoleWrites) SystemRow(of SystemRowOf) {
	switch of.Kind {
	case "owner":
		rw.Put(systemRowArgs(of.Pi, of.Person, RoleAdmin, SystemRowOwner))
	case "maker":
		maker, ok := MakerParty(of.By)
		if !ok {
			return
		}
		rw.Put(systemRowArgs(of.At, maker, RoleAdmin, SystemRowMaker))
	case "own-agents":
		agents := things.AgentParty(of.Session)
		rw.Put(systemRowArgs(of.Session, agents, RoleEditor, SystemRowOwnAgents))
	}
}

func (rw *RoleWrites) placeOf(at string) string {
	if place, ok := rw.c.Places[at]; ok {
		return place.Workspace
	}
	return at
}

func (rw *RoleWrites) privateOutside(session, place string) {
	if place == session {
		return
	}
	if line, ok := rw.c.Workspaces[session]; ok && !line.Private {
		line.Private = true
	}
}

func systemRowArgs(at string, party things.Party, role Role, as SystemRowKind) RoleRowArgs {
	sys := Source{Kind: "system", As: as}
	return RoleRowArgs{
		At:     at,
		Party:  party,
		Role:   role,
		Extras: []string{},
		Source: sys,
		By:     sys,
	}
}

// MakerParty returns the Party who made something as by (person or agent); returns ok=false
// for plugin, server, or other automated sources.
func MakerParty(by Source) (things.Party, bool) {
	switch by.Kind {
	case "person":
		return things.PersonParty(by.Person), true
	case "agent":
		return things.AgentParty(by.Session), true
	default:
		return things.Party{}, false
	}
}

// RowAt identifies whether a role row targets a workspace or a thing.
type RowAt struct {
	Kind      string // "workspace" | "thing"
	Workspace string
	Thing     string
}

// RoleRowRefusal validates whether party may be given a role row at `at`:
// - a workspace-managed group may only be named at or below its managing workspace
// - an owner's own row at Pi may never be changed directly.
func RoleRowRefusal(c Reads, at RowAt, party things.Party) error {
	var place string
	hasPlace := false
	if at.Kind == "workspace" {
		place = at.Workspace
		hasPlace = true
	} else if p, ok := c.Places[at.Thing]; ok {
		place = p.Workspace
		hasPlace = true
	}
	if party.Kind == "group" && hasPlace {
		if g, ok := c.Groups[party.Group]; ok && !UsableAt(c, place, g.ManagedBy) {
			return OutsideSubtree(party, place)
		}
	}
	if at.Kind == "workspace" && party.Kind == "person" {
		person := c.Persons[party.Person]
		ws := c.Workspaces[at.Workspace]
		if person != nil && person.Owner == 1 && ws != nil && ws.Parent == NoParent {
			return newInvalid(
				fmt.Sprintf("things: %s's role in PiG Roam is the owner's", things.PartyKey(party)),
				things.Message(things.MessageKey("ownerRow")),
			)
		}
	}
	return nil
}

// OpenRefusal refuses unsetting Private on workspace when its session's agents hold any
// non-none role row outside workspace (at another workspace or on a thing living elsewhere).
func OpenRefusal(c Reads, workspace string) error {
	agentsKey := things.PartyKey(things.AgentParty(workspace))
	for _, r := range c.RolesByParty(agentsKey) {
		if r.Role == RoleNone || r.At == workspace {
			continue
		}
		if p, ok := c.Places[r.At]; ok && p.Workspace == workspace {
			continue
		}
		return newInvalid(
			fmt.Sprintf("things: %s's agents have a role outside it: it stays Private", workspace),
			things.Message(things.MessageKey("staysPrivate")),
		)
	}
	return nil
}

// UsableAt reports whether a group managed by managedBy may be named at workspace:
// non-workspace managers are usable anywhere; workspace managers only at or below managing workspace.
func UsableAt(c Reads, workspace string, managedBy things.ManagedBy) bool {
	if managedBy.Kind != "workspace" {
		return true
	}
	for at := workspace; at != NoParent; {
		line, ok := c.Workspaces[at]
		if !ok {
			return false
		}
		if at == managedBy.Workspace {
			return true
		}
		at = line.Parent
	}
	return false
}

// OutsideSubtree builds the invalid-args error for naming a workspace-managed group outside its subtree.
func OutsideSubtree(party things.Party, workspace string) error {
	return newInvalid(
		fmt.Sprintf("things: %s is managed by another workspace: not usable in %s", things.PartyKey(party), workspace),
		things.Message(things.MessageKey("groupOutsideSubtree")),
	)
}

// RoleKey returns the composite key for party's role row at `at`.
func RoleKey(at string, party things.Party) RoleRowKey {
	return RoleRowKey{At: at, PartyKey: things.PartyKey(party)}
}
