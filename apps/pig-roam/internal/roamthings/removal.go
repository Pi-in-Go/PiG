package roamthings

import (
	"context"
	"errors"
	"fmt"
)

// Workspace removal (`pi.things.remove`) and gone notification (`pi.things.gone`) jobs.
// Upstream: apps/p4/src/things/removal.ts.

// Persisted job names for workspace removal and workspace-gone notifications.
var (
	RemoveJobName = PluginID("remove")
	GoneJobName   = PluginID("gone")
)

// RemoveArgs are the persisted arguments for `pi.things.remove`.
type RemoveArgs struct {
	Workspace string `json:"workspace"`
	Kind      string `json:"kind"`
	CrashedIn string `json:"crashedIn,omitempty"`
}

// GoneArgs are the persisted arguments for `pi.things.gone`.
type GoneArgs struct {
	Workspace string `json:"workspace"`
	CrashedIn string `json:"crashedIn,omitempty"`
}

// RemovalStore provides the reads, clears, and workspaceGone hooks used by RemovalRunner.
type RemovalStore interface {
	// Below returns a deepest live descendant of workspace (having no children), or "" if none.
	Below(ctx context.Context, workspace string) (string, error)
	// Clear clears workspace (kind is provided when its line was already cut; else read from line).
	Clear(ctx context.Context, workspace, kind string) error
	// WorkspaceGoneNames returns the kind names currently declaring workspaceGone.
	WorkspaceGoneNames() []string
	// WorkspaceGoneOf looks up kind's workspaceGone hook dynamically at call time.
	WorkspaceGoneOf(kind string) func(ctx context.Context, workspace string) error
	// Incarnation returns the current server process incarnation ID.
	Incarnation() string
	// WaitHookChange blocks until any hook registration changes or ctx is cancelled.
	WaitHookChange(ctx context.Context) error
}

// RemovalRunner runs `pi.things.remove` and `pi.things.gone` jobs over RemovalStore.
type RemovalRunner struct {
	store RemovalStore
}

// NewRemovalRunner creates a RemovalRunner backed by store.
func NewRemovalRunner(store RemovalStore) *RemovalRunner {
	return &RemovalRunner{store: store}
}

// RunRemove clears every descendant of args.Workspace deepest-first, then clears args.Workspace itself.
// If args.CrashedIn matches the current process incarnation, it waits until ctx is cancelled (crash gate).
func (r *RemovalRunner) RunRemove(ctx context.Context, args RemoveArgs) error {
	if args.CrashedIn != "" && args.CrashedIn == r.store.Incarnation() {
		<-ctx.Done()
		return ctx.Err()
	}
	for {
		below, err := r.store.Below(ctx, args.Workspace)
		if err != nil {
			return err
		}
		if below == "" {
			break
		}
		if err := r.store.Clear(ctx, below, ""); err != nil {
			return err
		}
	}
	return r.store.Clear(ctx, args.Workspace, args.Kind)
}

// RunGone notifies every kind declaring workspaceGone that args.Workspace is gone.
// Every hook runs even when one fails; all failures are joined and returned.
// Each hook is looked up dynamically right before calling (skipped if gone).
// If args.CrashedIn matches the current incarnation, it first waits for a hook registration change.
func (r *RemovalRunner) RunGone(ctx context.Context, args GoneArgs) error {
	if args.CrashedIn != "" && args.CrashedIn == r.store.Incarnation() {
		if err := r.store.WaitHookChange(ctx); err != nil {
			return err
		}
	}
	var failed []error
	for _, kind := range r.store.WorkspaceGoneNames() {
		hook := r.store.WorkspaceGoneOf(kind)
		if hook == nil {
			continue
		}
		if err := hook(ctx, args.Workspace); err != nil {
			failed = append(failed, fmt.Errorf("%s's workspaceGone: %w", kind, err))
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("%d workspaceGone hooks failed: %w", len(failed), errors.Join(failed...))
	}
	return nil
}
