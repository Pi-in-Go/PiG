package roamthings

import (
	"context"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

// The Group object and GroupAccess: admitted by GroupAccess ("change" grants `change`,
// "see" grants read-only, "none" denies with notGiven), preserving last-seen info until
// removal denial lands.
// Upstream: apps/p4/src/things/group-object.ts.

// GroupAccessLevel is the level returned by GroupAccess: "none", "see", or "change".
type GroupAccessLevel string

const (
	GroupAccessNone   GroupAccessLevel = "none"
	GroupAccessSee    GroupAccessLevel = "see"
	GroupAccessChange GroupAccessLevel = "change"
)

// GroupInfoView is the live state of Group.info.
type GroupInfoView struct {
	Group     string           `json:"group"`
	Name      string           `json:"name"`
	ManagedBy things.ManagedBy `json:"managedBy"`
}

// GroupAdmission is the admission decision for holding Group.
type GroupAdmission struct {
	Allowed bool
	Granted []string // ["change"] for change, [] for see
	Info    GroupInfoView
	Error   *Error
}

var errGroupDenied = newForbidden(
	"things: this group is not present for you",
	things.Message(things.MsgNotGiven),
)

// GroupAccessLookup resolves a caller's GroupAccessLevel for a group.
type GroupAccessLookup func(group string, caller things.Caller) GroupAccessLevel

// AdmitGroup computes a caller's admission to group using c and accessLookup.
func AdmitGroup(c *Caches, group string, principal Principal, accessLookup GroupAccessLookup) GroupAdmission {
	row, exists := c.Groups[group]
	if !exists {
		return GroupAdmission{Allowed: false, Error: errGroupDenied}
	}
	level := GroupAccessNone
	if accessLookup != nil {
		level = accessLookup(group, CallerOfPrincipal(principal))
	}
	if level == GroupAccessNone {
		return GroupAdmission{Allowed: false, Error: errGroupDenied}
	}
	info := GroupInfoView{Group: group, Name: row.Name, ManagedBy: row.ManagedBy}
	if level == GroupAccessChange {
		return GroupAdmission{Allowed: true, Granted: []string{"change"}, Info: info}
	}
	return GroupAdmission{Allowed: true, Granted: []string{}, Info: info}
}

// GroupObjectStore backs a held GroupObject's members query and mutations.
type GroupObjectStore interface {
	GroupMembers(group string) []things.GroupMemberInfo
	AddToGroup(ctx context.Context, group, person string, source Source, caller things.Caller) error
	RemoveMember(ctx context.Context, group, person string, caller things.Caller) error
	RenameGroup(ctx context.Context, group, name string, caller things.Caller) error
}

// GroupObject represents a held Group object for one admitted principal.
type GroupObject struct {
	c            *Caches
	store        GroupObjectStore
	accessLookup GroupAccessLookup
	group        string
	principal    Principal
	lastInfo     GroupInfoView
}

// HoldGroup admits principal to group and returns a GroupObject or denial error.
func HoldGroup(
	c *Caches,
	store GroupObjectStore,
	accessLookup GroupAccessLookup,
	group string,
	principal Principal,
) (*GroupObject, GroupAdmission, error) {
	adm := AdmitGroup(c, group, principal, accessLookup)
	if !adm.Allowed {
		return nil, adm, adm.Error
	}
	return &GroupObject{
		c:            c,
		store:        store,
		accessLookup: accessLookup,
		group:        group,
		principal:    principal,
		lastInfo:     adm.Info,
	}, adm, nil
}

// Info returns the group's live info, keeping the last seen info if the row disappears
// before denial lands (matches upstream group-object.ts `last` behavior).
func (g *GroupObject) Info() GroupInfoView {
	if row, ok := g.c.Groups[g.group]; ok {
		g.lastInfo = GroupInfoView{Group: g.group, Name: row.Name, ManagedBy: row.ManagedBy}
	}
	return g.lastInfo
}

// Members returns the group's membership rows.
func (g *GroupObject) Members() []things.GroupMemberInfo {
	if g.store == nil {
		return nil
	}
	return g.store.GroupMembers(g.group)
}

// AddMember adds person to the group when the holder has the `change` tick.
func (g *GroupObject) AddMember(ctx context.Context, person string) error {
	if err := g.requireChange(); err != nil {
		return err
	}
	return g.store.AddToGroup(ctx, g.group, person, SourceOfPrincipal(g.principal), CallerOfPrincipal(g.principal))
}

// RemoveMember removes person from the group when the holder has the `change` tick.
func (g *GroupObject) RemoveMember(ctx context.Context, person string) error {
	if err := g.requireChange(); err != nil {
		return err
	}
	return g.store.RemoveMember(ctx, g.group, person, CallerOfPrincipal(g.principal))
}

// RenameGroup renames the group when the holder has the `change` tick.
func (g *GroupObject) RenameGroup(ctx context.Context, name string) error {
	if err := g.requireChange(); err != nil {
		return err
	}
	return g.store.RenameGroup(ctx, g.group, name, CallerOfPrincipal(g.principal))
}

func (g *GroupObject) requireChange() error {
	adm := AdmitGroup(g.c, g.group, g.principal, g.accessLookup)
	if !adm.Allowed || len(adm.Granted) == 0 {
		return errGroupDenied
	}
	return nil
}
