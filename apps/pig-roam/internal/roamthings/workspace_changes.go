package roamthings

import (
	"context"
	"errors"
	"slices"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

// Telling plugins what commits did to workspaces (`WorkspaceChanges`).
// Upstream: apps/roam/src/things/workspace-changes.ts (be1a6231, 0410a281).

// TellWorkspaceChangesJobName is the persisted job name `pi.things.tell-workspace-changes`.
var TellWorkspaceChangesJobName = PluginID("tell-workspace-changes")

// WorkspaceChangeMax is the most workspaces one WorkspaceChange names.
const WorkspaceChangeMax = things.WorkspaceChangeMax

// ErrOwnersChanged is returned by a write's check when the handlers' owners changed since it queued its changes.
var ErrOwnersChanged = errors.New("things: the workspace changes' handlers changed during the write")

// ChangedWorkspace is a workspace changed by an archive, restore, or removal, with its workspace kind.
type ChangedWorkspace = things.ChangedWorkspace

// WorkspaceChange is what one commit did to workspaces, told to plugins.
type WorkspaceChange = things.WorkspaceChange

// WorkspaceChangeHandler is one plugin's handler for archived, restored, and removed workspaces.
type WorkspaceChangeHandler struct {
	Owner   string
	Changed func(ctx context.Context, change WorkspaceChange) error
}

// TellWorkspaceChangesArgs are the persisted arguments for `pi.things.tell-workspace-changes`.
type TellWorkspaceChangesArgs struct {
	Owner     string `json:"owner"`
	CrashedIn string `json:"crashedIn,omitempty"`
}

// ArchivedOfEntry reports whether a workspace is archived now; removed workspaces are omitted.
type ArchivedOfEntry struct {
	Workspace string
	Archived  bool
}

// WorkspaceChangesStore provides handler lookup, queue access, and current workspace standing.
type WorkspaceChangesStore interface {
	// Handlers returns the currently contributed handlers keyed by owner.
	Handlers() map[string]WorkspaceChangeHandler
	// WaitHandler blocks until owner has a contributed handler or ctx is cancelled.
	WaitHandler(ctx context.Context, owner string) error
	// WaitHandlerChange blocks until owner's handler registration changes or ctx is cancelled.
	WaitHandlerChange(ctx context.Context, owner string) error
	// ArchivedOf reports whether each workspace is currently archived (removed workspaces omitted).
	ArchivedOf(ctx context.Context, workspaces []string) ([]ArchivedOfEntry, error)
	// NextChange returns the head queued WorkspaceChange for owner (ok=false when queue is empty).
	NextChange(ctx context.Context, owner string) (seq int64, change WorkspaceChange, ok bool, err error)
	// DeleteChange removes the acknowledged head entry for owner after its handler succeeded.
	DeleteChange(ctx context.Context, owner string, seq int64) error
	// Incarnation returns the current server process incarnation ID.
	Incarnation() string
}

// SameOwners reports whether a and b hold handlers of the exact same set of owners.
func SameOwners(a, b map[string]WorkspaceChangeHandler) bool {
	if len(a) != len(b) {
		return false
	}
	for owner := range a {
		if _, ok := b[owner]; !ok {
			return false
		}
	}
	return true
}

// StillHolding narrows change to only the workspaces it still holds for now:
// - removed: all workspaces (final)
// - archived: those not live again (still archived, or removed since)
// - restored: those currently live
func StillHolding(ctx context.Context, change WorkspaceChange, store WorkspaceChangesStore) (WorkspaceChange, error) {
	if change.Change == things.WorkspaceChangeRemoved {
		return change, nil
	}
	ids := make([]string, len(change.Workspaces))
	for i, cw := range change.Workspaces {
		ids[i] = cw.Workspace
	}
	standing, err := store.ArchivedOf(ctx, ids)
	if err != nil {
		return WorkspaceChange{}, err
	}
	archived := make(map[string]bool, len(standing))
	present := make(map[string]bool, len(standing))
	for _, entry := range standing {
		present[entry.Workspace] = true
		archived[entry.Workspace] = entry.Archived
	}
	kept := make([]ChangedWorkspace, 0, len(change.Workspaces))
	for _, cw := range change.Workspaces {
		switch change.Change {
		case things.WorkspaceChangeArchived:
			// Archived or removed since (i.e. not live again).
			if !present[cw.Workspace] || archived[cw.Workspace] {
				kept = append(kept, cw)
			}
		case things.WorkspaceChangeRestored:
			// Currently live.
			if present[cw.Workspace] && !archived[cw.Workspace] {
				kept = append(kept, cw)
			}
		}
	}
	if len(kept) == len(change.Workspaces) {
		return change, nil
	}
	return WorkspaceChange{
		Change:     change.Change,
		Top:        change.Top,
		Workspaces: slices.Clone(kept),
	}, nil
}

// WorkspaceChangesRunner drains one owner's workspace-change queue in commit order.
type WorkspaceChangesRunner struct {
	store WorkspaceChangesStore
}

// NewWorkspaceChangesRunner creates a WorkspaceChangesRunner backed by store.
func NewWorkspaceChangesRunner(store WorkspaceChangesStore) *WorkspaceChangesRunner {
	return &WorkspaceChangesRunner{store: store}
}

// Run drains args.Owner's queue one change at a time in commit order:
//   - If CrashedIn matches the current incarnation, waits for a handler change first.
//   - For each head change, waits for the owner's handler, narrows via StillHolding (skipping if empty),
//     looks up the handler right before calling, and deletes the head entry only after it succeeds.
func (r *WorkspaceChangesRunner) Run(ctx context.Context, args TellWorkspaceChangesArgs) error {
	if args.CrashedIn != "" && args.CrashedIn == r.store.Incarnation() {
		if err := r.store.WaitHandlerChange(ctx, args.Owner); err != nil {
			return err
		}
	}
	for {
		seq, change, ok, err := r.store.NextChange(ctx, args.Owner)
		if err != nil {
			return err
		}
		if !ok {
			return nil
		}
		if err := r.tellOnce(ctx, args.Owner, change); err != nil {
			return err
		}
		if err := r.store.DeleteChange(ctx, args.Owner, seq); err != nil {
			return err
		}
	}
}

func (r *WorkspaceChangesRunner) tellOnce(ctx context.Context, owner string, change WorkspaceChange) error {
	for {
		if err := r.store.WaitHandler(ctx, owner); err != nil {
			return err
		}
		told, err := StillHolding(ctx, change, r.store)
		if err != nil {
			return err
		}
		if len(told.Workspaces) == 0 {
			return nil
		}
		handler, ok := r.store.Handlers()[owner]
		if !ok || handler.Changed == nil {
			continue
		}
		return handler.Changed(ctx, told)
	}
}
