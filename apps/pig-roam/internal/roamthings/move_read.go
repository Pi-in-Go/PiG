package roamthings

import (
	"context"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

// Reading and executing workspace/thing moves from the page.
// Upstream: apps/p4/src/things/move-read.ts.

// MoveTarget identifies one workspace move.
type MoveTarget struct {
	Parent    string
	Workspace string
	Kind      string
	To        string
}

// MoveReportSummary is the report returned by Workspace.moveReport.
type MoveReportSummary struct {
	Things           []things.LostThing
	UnseenThings     int
	Parties          []things.LostParty
	UnseenParties    int
	GroupUsesRoles   int
	GroupUsesInvites int
	Choices          []ChoiceCount
}

// ReadMove bundles a move's report and its options' offers for one destination.
type ReadMove struct {
	Report MoveReportSummary
	Offers []MoveOffer
}

// MoveWorkspaceHandle represents the Move tick methods on a held Workspace.
type MoveWorkspaceHandle struct {
	HasMove       bool
	MoveReport    func(ctx context.Context, workspace, to string) (MoveReportSummary, error)
	MoveWorkspace func(ctx context.Context, workspace, to string) error
	MoveThing     func(ctx context.Context, thing, from string) error
	Release       func()
}

// WorkspaceOpener holds a workspace for the duration of a move call.
type WorkspaceOpener func(ctx context.Context, workspace string) (MoveWorkspaceHandle, error)

// MoveIn checks that handle has the `move` tick, returning a forbidden error with mayNotMoveWorkspace otherwise.
func MoveIn(handle MoveWorkspaceHandle) (MoveWorkspaceHandle, error) {
	if !handle.HasMove {
		return MoveWorkspaceHandle{}, newForbidden(
			"things: no Move where it is now",
			things.Message(things.MessageKey("mayNotMoveWorkspace")),
		)
	}
	return handle, nil
}

// ReadMoveReport holds target.Parent's workspace, reads its MoveReport, collects option offers, and releases the hold.
func ReadMoveReport(ctx context.Context, open WorkspaceOpener, options []MoveOption, target MoveTarget) (ReadMove, error) {
	ref, err := open(ctx, target.Parent)
	if err != nil {
		return ReadMove{}, err
	}
	if ref.Release != nil {
		defer ref.Release()
	}
	moving, err := MoveIn(ref)
	if err != nil {
		return ReadMove{}, err
	}
	report, err := moving.MoveReport(ctx, target.Workspace, target.To)
	if err != nil {
		return ReadMove{}, err
	}
	offers, err := OffersOf(ctx, options, MoveOfferArgs{
		Workspace: target.Workspace,
		Kind:      target.Kind,
		To:        target.To,
	})
	if err != nil {
		return ReadMove{}, err
	}
	return ReadMove{Report: report, Offers: offers}, nil
}

// MoveFrom moves workspace from right below parent to right below to.
func MoveFrom(ctx context.Context, open WorkspaceOpener, parent, workspace, to string) error {
	ref, err := open(ctx, parent)
	if err != nil {
		return err
	}
	if ref.Release != nil {
		defer ref.Release()
	}
	moving, err := MoveIn(ref)
	if err != nil {
		return err
	}
	return moving.MoveWorkspace(ctx, workspace, to)
}

// MoveThingTo moves thing living in `from` to `to` through `to`'s Workspace.
func MoveThingTo(ctx context.Context, open WorkspaceOpener, thing, from, to string) error {
	ref, err := open(ctx, to)
	if err != nil {
		return err
	}
	if ref.Release != nil {
		defer ref.Release()
	}
	moving, err := MoveIn(ref)
	if err != nil {
		return err
	}
	return moving.MoveThing(ctx, thing, from)
}

// WorkspaceKindLeafView is the subset of WorkspaceKindView checked by MayGo.
type WorkspaceKindLeafView struct {
	Leaf bool
}

// MovedWorkspaceInfo identifies the workspace being moved for MayGo.
type MovedWorkspaceInfo struct {
	Kind   string
	Parent string
}

// MoveDestinationInfo identifies a candidate destination workspace for MayGo.
type MoveDestinationInfo struct {
	Workspace string
	Kind      string
	Move      bool
}

// MayGo reports whether moved may be moved into destination given registered workspace kinds.
func MayGo(kinds map[string]WorkspaceKindLeafView, moved MovedWorkspaceInfo, dest MoveDestinationInfo) bool {
	if _, movedKnown := kinds[moved.Kind]; !movedKnown {
		return false
	}
	holds, destKnown := kinds[dest.Kind]
	return dest.Move && dest.Workspace != moved.Parent && destKnown && !holds.Leaf
}

// TakesNothing reports whether report takes no things, parties, group uses, or stored choices.
func TakesNothing(report MoveReportSummary) bool {
	return len(report.Things) == 0 &&
		report.UnseenThings == 0 &&
		len(report.Parties) == 0 &&
		report.UnseenParties == 0 &&
		report.GroupUsesRoles+report.GroupUsesInvites == 0 &&
		len(report.Choices) == 0
}
