package roamthings

import (
	"context"
	"slices"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

// The Workspace object: admitted as present (with internal `present`, workspace ticks,
// and `make` when makes is non-empty), inert (on-path ancestor, granted nothing, minimal info),
// or denied with notGiven.
// Upstream: apps/p4/src/things/workspace-object.ts.

// WorkspaceObjectInfo is the state returned by Workspace.info (present vs inert shape).
type WorkspaceObjectInfo struct {
	Present     bool             `json:"present"`
	Workspace   string           `json:"workspace"`
	Name        string           `json:"name"`
	Kind        string           `json:"kind"`
	Parent      *string          `json:"parent"`
	OpensWith   *OpensWith       `json:"opensWith"`
	Private     bool             `json:"private,omitempty"`
	ShowsThings bool             `json:"showsThings,omitempty"`
	TouchedAt   int64            `json:"touchedAt,omitempty"`
	Attention   things.Attention `json:"attention,omitempty"`
	Summary     any              `json:"summary,omitempty"`
}

// PresentInfo projects LineInfo for a present holder of workspace.
func PresentInfo(workspace string, line *LineInfo) WorkspaceObjectInfo {
	if line == nil {
		return WorkspaceObjectInfo{
			Present:     true,
			Workspace:   workspace,
			Name:        "",
			Kind:        NoKind,
			Parent:      nil,
			OpensWith:   nil,
			Private:     false,
			ShowsThings: true,
			TouchedAt:   0,
			Attention:   things.AttentionNone,
			Summary:     nil,
		}
	}
	return WorkspaceObjectInfo{
		Present:     true,
		Workspace:   workspace,
		Name:        line.Name,
		Kind:        line.Kind,
		Parent:      line.Parent,
		OpensWith:   line.OpensWith,
		Private:     line.Private,
		ShowsThings: line.ShowsThings,
		TouchedAt:   line.TouchedAt,
		Attention:   line.Attention,
		Summary:     line.Summary,
	}
}

// InertInfo projects LineInfo for an inert (on-path) holder of workspace (no facts or defaults).
func InertInfo(workspace string, line *LineInfo) WorkspaceObjectInfo {
	if line == nil {
		return WorkspaceObjectInfo{
			Present:   false,
			Workspace: workspace,
			Name:      "",
			Kind:      NoKind,
			Parent:    nil,
			OpensWith: nil,
		}
	}
	return WorkspaceObjectInfo{
		Present:   false,
		Workspace: workspace,
		Name:      line.Name,
		Kind:      line.Kind,
		Parent:    line.Parent,
		OpensWith: line.OpensWith,
	}
}

// WorkspaceOwnAnswer is the caller's own answer on a workspace (ticks and makes).
type WorkspaceOwnAnswer struct {
	Ticks []string
	Makes []string
}

// WorkspaceAccessProvider supplies resolved Pi ID, Gives own answer, and OnPath for AdmitWorkspace.
type WorkspaceAccessProvider interface {
	ResolveWorkspaceID(named string) string
	OwnAnswer(workspace string, caller things.Caller) *WorkspaceOwnAnswer
	OnPath(workspace string, caller things.Caller) bool
}

// WorkspaceAdmission is the admission result for holding Workspace.
type WorkspaceAdmission struct {
	Allowed   bool
	Workspace string
	Granted   []string
	Error     *Error
}

var errWorkspaceDenied = newForbidden("things: nothing given here", things.Message(things.MsgNotGiven))

// AdmitWorkspace admits principal to named workspace ("" resolves to Pi):
// - present -> granted ownAnswer.Ticks (which includes "present" and optionally "make")
// - inert on path -> granted []
// - otherwise -> denied with notGiven.
func AdmitWorkspace(provider WorkspaceAccessProvider, named string, principal Principal) WorkspaceAdmission {
	id := provider.ResolveWorkspaceID(named)
	caller := CallerOfPrincipal(principal)
	if own := provider.OwnAnswer(id, caller); own != nil {
		return WorkspaceAdmission{
			Allowed:   true,
			Workspace: id,
			Granted:   slices.Clone(own.Ticks),
		}
	}
	if provider.OnPath(id, caller) {
		return WorkspaceAdmission{
			Allowed:   true,
			Workspace: id,
			Granted:   []string{},
		}
	}
	return WorkspaceAdmission{Allowed: false, Error: errWorkspaceDenied}
}

// WorkspaceInviteArgs configures WorkspaceObject.Invite.
type WorkspaceInviteArgs struct {
	Target  *string // optional thing ID
	Role    Role
	Uses    *int
	Expires *int64
	Note    string
	Group   string
}

// WorkspaceInviteResult is returned by WorkspaceObject.Invite (`url` = `/invite#<link>`).
type WorkspaceInviteResult struct {
	URL    string `json:"url"`
	Invite string `json:"invite"`
}

// WorkspaceObjectStore is the backing store called by WorkspaceObject methods.
type WorkspaceObjectStore interface {
	LineInfo(workspace string) *LineInfo
	Children(workspace string, caller things.Caller) []things.ChildRow
	MakeThing(ctx context.Context, kind, workspace, name string, input any, by Source, caller things.Caller) (string, error)
	MakeWorkspace(ctx context.Context, kind, workspace, name string, input any, by Source, caller things.Caller) (string, error)
	RemoveThing(ctx context.Context, workspace, thing string, caller things.Caller) error
	MoveThing(ctx context.Context, workspace, from, thing string, caller things.Caller) error
	SetArchived(ctx context.Context, parent, workspace string, archived bool, caller things.Caller) error
	RemoveWorkspace(ctx context.Context, parent, workspace string, caller things.Caller) error
	MoveWorkspace(ctx context.Context, parent, workspace, to string, caller things.Caller) error
	MoveReport(ctx context.Context, parent, workspace, to string, caller things.Caller) (*things.MoveReport, error)
	RenameWorkspace(ctx context.Context, workspace, name string, caller things.Caller) error
	SetOpensWith(ctx context.Context, workspace string, opensWith *OpensWith, caller things.Caller) error
	RenameThing(ctx context.Context, workspace, thing, name string, caller things.Caller) error
	SetView(ctx context.Context, workspace, thing, view string, caller things.Caller) error
	SetSwitch(ctx context.Context, workspace, thing string, shown bool, caller things.Caller) error
	SetDefaults(ctx context.Context, workspace string, showsThings bool, caller things.Caller) error
	SetRole(ctx context.Context, workspace string, thing *string, party things.Party, role Role, extras []string, source, by Source, caller things.Caller) error
	UnsetRole(ctx context.Context, workspace string, thing *string, party things.Party, caller things.Caller) error
	SetPrivate(ctx context.Context, workspace string, closed bool, caller things.Caller) error
	CreateInvite(ctx context.Context, workspace string, args WorkspaceInviteArgs, by Source, caller things.Caller) (inviteID, link string, err error)
	RevokeInvite(ctx context.Context, workspace, invite string, removePeople bool, caller things.Caller) error
	MakeWorkspaceGroup(ctx context.Context, workspace, name string, caller things.Caller) (string, error)
	RemoveGroup(ctx context.Context, workspace, group string, caller things.Caller) error
}

// WorkspaceObject represents a held Workspace object for one admitted principal.
type WorkspaceObject struct {
	provider  WorkspaceAccessProvider
	store     WorkspaceObjectStore
	workspace string
	principal Principal
	granted   []string
}

// HoldWorkspace admits principal to named workspace and returns a WorkspaceObject or denial.
func HoldWorkspace(
	provider WorkspaceAccessProvider,
	store WorkspaceObjectStore,
	named string,
	principal Principal,
) (*WorkspaceObject, WorkspaceAdmission, error) {
	adm := AdmitWorkspace(provider, named, principal)
	if !adm.Allowed {
		return nil, adm, adm.Error
	}
	return &WorkspaceObject{
		provider:  provider,
		store:     store,
		workspace: adm.Workspace,
		principal: principal,
		granted:   adm.Granted,
	}, adm, nil
}

// WorkspaceID returns the resolved workspace ID.
func (w *WorkspaceObject) WorkspaceID() string { return w.workspace }

// HasTick reports whether tick is currently granted to this holder.
func (w *WorkspaceObject) HasTick(tick string) bool {
	return slices.Contains(w.granted, tick)
}

// Info returns PresentInfo when `present` is granted, else InertInfo.
func (w *WorkspaceObject) Info() WorkspaceObjectInfo {
	line := w.store.LineInfo(w.workspace)
	if w.HasTick("present") {
		return PresentInfo(w.workspace, line)
	}
	return InertInfo(w.workspace, line)
}

// Children returns the workspace's visible children for this caller.
func (w *WorkspaceObject) Children() []things.ChildRow {
	return w.store.Children(w.workspace, CallerOfPrincipal(w.principal))
}

// Makes returns the kinds offered to make in this workspace (empty slice if none or inert).
func (w *WorkspaceObject) Makes() []string {
	if !w.HasTick("present") {
		return []string{}
	}
	if own := w.provider.OwnAnswer(w.workspace, CallerOfPrincipal(w.principal)); own != nil && len(own.Makes) > 0 {
		return slices.Clone(own.Makes)
	}
	return []string{}
}

func (w *WorkspaceObject) requireTick(tick string) error {
	if !w.HasTick(tick) {
		return newForbidden("things: tick not granted: " + tick)
	}
	return nil
}

// MakeThing creates a thing in this workspace (requires `make` tick).
func (w *WorkspaceObject) MakeThing(ctx context.Context, kind, name string, input any) (string, error) {
	if err := w.requireTick("make"); err != nil {
		return "", err
	}
	return w.store.MakeThing(ctx, kind, w.workspace, name, input, ActorOfPrincipal(w.principal), CallerOfPrincipal(w.principal))
}

// MakeWorkspace creates a child workspace in this workspace (requires `make` tick).
func (w *WorkspaceObject) MakeWorkspace(ctx context.Context, kind, name string, input any) (string, error) {
	if err := w.requireTick("make"); err != nil {
		return "", err
	}
	return w.store.MakeWorkspace(ctx, kind, w.workspace, name, input, ActorOfPrincipal(w.principal), CallerOfPrincipal(w.principal))
}

// RemoveThing deletes thing from this workspace (requires `move` tick).
func (w *WorkspaceObject) RemoveThing(ctx context.Context, thing string) error {
	if err := w.requireTick("move"); err != nil {
		return err
	}
	return w.store.RemoveThing(ctx, w.workspace, thing, CallerOfPrincipal(w.principal))
}

// MoveThing moves thing from `from` into this workspace (requires `move` tick).
func (w *WorkspaceObject) MoveThing(ctx context.Context, thing, from string) error {
	if err := w.requireTick("move"); err != nil {
		return err
	}
	return w.store.MoveThing(ctx, w.workspace, from, thing, CallerOfPrincipal(w.principal))
}

// ArchiveWorkspace archives or restores child workspace below (requires `move` tick).
func (w *WorkspaceObject) ArchiveWorkspace(ctx context.Context, below string, archived bool) error {
	if err := w.requireTick("move"); err != nil {
		return err
	}
	return w.store.SetArchived(ctx, w.workspace, below, archived, CallerOfPrincipal(w.principal))
}

// RemoveWorkspace permanently removes child workspace below (requires `move` tick).
func (w *WorkspaceObject) RemoveWorkspace(ctx context.Context, below string) error {
	if err := w.requireTick("move"); err != nil {
		return err
	}
	return w.store.RemoveWorkspace(ctx, w.workspace, below, CallerOfPrincipal(w.principal))
}

// MoveWorkspace moves child workspace below to `to` (requires `move` tick).
func (w *WorkspaceObject) MoveWorkspace(ctx context.Context, below, to string) error {
	if err := w.requireTick("move"); err != nil {
		return err
	}
	return w.store.MoveWorkspace(ctx, w.workspace, below, to, CallerOfPrincipal(w.principal))
}

// MoveReport previews moving child workspace below to `to` (requires `move` tick).
func (w *WorkspaceObject) MoveReport(ctx context.Context, below, to string) (*things.MoveReport, error) {
	if err := w.requireTick("move"); err != nil {
		return nil, err
	}
	return w.store.MoveReport(ctx, w.workspace, below, to, CallerOfPrincipal(w.principal))
}

// SetName renames this workspace (requires `rename` tick).
func (w *WorkspaceObject) SetName(ctx context.Context, name string) error {
	if err := w.requireTick("rename"); err != nil {
		return err
	}
	return w.store.RenameWorkspace(ctx, w.workspace, name, CallerOfPrincipal(w.principal))
}

// SetOpensWith changes what this workspace opens with (requires `rename` tick).
func (w *WorkspaceObject) SetOpensWith(ctx context.Context, opensWith *OpensWith) error {
	if err := w.requireTick("rename"); err != nil {
		return err
	}
	return w.store.SetOpensWith(ctx, w.workspace, opensWith, CallerOfPrincipal(w.principal))
}

// RenameThing renames a thing living here (requires `rename` tick).
func (w *WorkspaceObject) RenameThing(ctx context.Context, thing, name string) error {
	if err := w.requireTick("rename"); err != nil {
		return err
	}
	return w.store.RenameThing(ctx, w.workspace, thing, name, CallerOfPrincipal(w.principal))
}

// SetView sets a thing's default view (nil -> NoView) (requires `rename` tick).
func (w *WorkspaceObject) SetView(ctx context.Context, thing string, view *string) error {
	if err := w.requireTick("rename"); err != nil {
		return err
	}
	v := NoView
	if view != nil {
		v = *view
	}
	return w.store.SetView(ctx, w.workspace, thing, v, CallerOfPrincipal(w.principal))
}

// HideThing hides or shows a thing from above in this workspace (requires `hide` tick).
func (w *WorkspaceObject) HideThing(ctx context.Context, thing string, shown bool) error {
	if err := w.requireTick("hide"); err != nil {
		return err
	}
	return w.store.SetSwitch(ctx, w.workspace, thing, shown, CallerOfPrincipal(w.principal))
}

// SetShowsThings sets whether things from above inherit here by default (requires `hide` tick).
func (w *WorkspaceObject) SetShowsThings(ctx context.Context, shown bool) error {
	if err := w.requireTick("hide"); err != nil {
		return err
	}
	return w.store.SetDefaults(ctx, w.workspace, shown, CallerOfPrincipal(w.principal))
}

// SetRole sets a role row at this workspace or on an optional thing (requires `share` tick).
func (w *WorkspaceObject) SetRole(ctx context.Context, party things.Party, role Role, extras []string, thing *string) error {
	if err := w.requireTick("share"); err != nil {
		return err
	}
	return w.store.SetRole(ctx, w.workspace, thing, party, role, extras, SourceOfPrincipal(w.principal), ActorOfPrincipal(w.principal), CallerOfPrincipal(w.principal))
}

// UnsetRole removes a role row at this workspace or on an optional thing (requires `share` tick).
func (w *WorkspaceObject) UnsetRole(ctx context.Context, party things.Party, thing *string) error {
	if err := w.requireTick("share"); err != nil {
		return err
	}
	return w.store.UnsetRole(ctx, w.workspace, thing, party, CallerOfPrincipal(w.principal))
}

// SetPrivate toggles whether this workspace is Private (requires `share` tick).
func (w *WorkspaceObject) SetPrivate(ctx context.Context, closed bool) error {
	if err := w.requireTick("share"); err != nil {
		return err
	}
	return w.store.SetPrivate(ctx, w.workspace, closed, CallerOfPrincipal(w.principal))
}

// Invite creates an invite link for this workspace or an optional thing (requires `share` tick).
func (w *WorkspaceObject) Invite(ctx context.Context, args WorkspaceInviteArgs) (WorkspaceInviteResult, error) {
	if err := w.requireTick("share"); err != nil {
		return WorkspaceInviteResult{}, err
	}
	id, link, err := w.store.CreateInvite(ctx, w.workspace, args, ActorOfPrincipal(w.principal), CallerOfPrincipal(w.principal))
	if err != nil {
		return WorkspaceInviteResult{}, err
	}
	return WorkspaceInviteResult{URL: InvitePath + "#" + link, Invite: id}, nil
}

// RevokeInvite revokes an open invite link (requires `share` tick).
func (w *WorkspaceObject) RevokeInvite(ctx context.Context, invite string, removePeople bool) error {
	if err := w.requireTick("share"); err != nil {
		return err
	}
	return w.store.RevokeInvite(ctx, w.workspace, invite, removePeople, CallerOfPrincipal(w.principal))
}

// MakeGroup creates a workspace-managed group (requires `share` tick).
func (w *WorkspaceObject) MakeGroup(ctx context.Context, name string) (string, error) {
	if err := w.requireTick("share"); err != nil {
		return "", err
	}
	return w.store.MakeWorkspaceGroup(ctx, w.workspace, name, CallerOfPrincipal(w.principal))
}

// RemoveGroup deletes a workspace-managed group (requires `share` tick).
func (w *WorkspaceObject) RemoveGroup(ctx context.Context, group string) error {
	if err := w.requireTick("share"); err != nil {
		return err
	}
	return w.store.RemoveGroup(ctx, w.workspace, group, CallerOfPrincipal(w.principal))
}
