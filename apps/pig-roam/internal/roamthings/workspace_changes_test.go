package roamthings

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

type stubWorkspaceChangesStore struct {
	handlers    map[string]WorkspaceChangeHandler
	archived    map[string]bool // absent = removed
	queue       map[string][]queuedChange
	incarnation string
	deleted     []int64
}

type queuedChange struct {
	seq    int64
	change WorkspaceChange
}

func (s *stubWorkspaceChangesStore) Handlers() map[string]WorkspaceChangeHandler { return s.handlers }
func (s *stubWorkspaceChangesStore) WaitHandler(ctx context.Context, owner string) error {
	if _, ok := s.handlers[owner]; ok {
		return nil
	}
	return ctx.Err()
}
func (s *stubWorkspaceChangesStore) WaitHandlerChange(ctx context.Context, _ string) error {
	return ctx.Err()
}
func (s *stubWorkspaceChangesStore) ArchivedOf(_ context.Context, workspaces []string) ([]ArchivedOfEntry, error) {
	out := make([]ArchivedOfEntry, 0, len(workspaces))
	for _, ws := range workspaces {
		if arch, ok := s.archived[ws]; ok {
			out = append(out, ArchivedOfEntry{Workspace: ws, Archived: arch})
		}
	}
	return out, nil
}
func (s *stubWorkspaceChangesStore) NextChange(_ context.Context, owner string) (int64, WorkspaceChange, bool, error) {
	q := s.queue[owner]
	if len(q) == 0 {
		return 0, WorkspaceChange{}, false, nil
	}
	return q[0].seq, q[0].change, true, nil
}
func (s *stubWorkspaceChangesStore) DeleteChange(_ context.Context, owner string, seq int64) error {
	s.deleted = append(s.deleted, seq)
	q := s.queue[owner]
	if len(q) > 0 && q[0].seq == seq {
		s.queue[owner] = q[1:]
	}
	return nil
}
func (s *stubWorkspaceChangesStore) Incarnation() string { return s.incarnation }

func TestWorkspaceChangesRunnerStillHoldingAndOrder(t *testing.T) {
	var seen []WorkspaceChange
	store := &stubWorkspaceChangesStore{
		incarnation: "inc-1",
		archived: map[string]bool{
			"w-live":     false,
			"w-archived": true,
			// "w-removed" omitted -> removed
		},
		queue: map[string][]queuedChange{
			"rc.scratch": {
				{
					seq: 1,
					// Archive change: w-live was restored since (filtered out), w-archived and w-removed still hold.
					change: WorkspaceChange{
						Change: things.WorkspaceChangeArchived,
						Top:    "w-archived",
						Workspaces: []ChangedWorkspace{
							{Workspace: "w-live", Kind: "k"},
							{Workspace: "w-archived", Kind: "k"},
							{Workspace: "w-removed", Kind: "k"},
						},
					},
				},
				{
					seq: 2,
					// Restore change: only w-archived (not live) -> narrowed to empty, skipped without calling handler!
					change: WorkspaceChange{
						Change:     things.WorkspaceChangeRestored,
						Top:        "w-archived",
						Workspaces: []ChangedWorkspace{{Workspace: "w-archived", Kind: "k"}},
					},
				},
				{
					seq: 3,
					// Removed change: always delivered verbatim.
					change: WorkspaceChange{
						Change:     things.WorkspaceChangeRemoved,
						Top:        "w-removed",
						Workspaces: []ChangedWorkspace{{Workspace: "w-removed", Kind: "k"}},
					},
				},
			},
		},
	}
	store.handlers = map[string]WorkspaceChangeHandler{
		"rc.scratch": {
			Owner: "rc.scratch",
			Changed: func(_ context.Context, change WorkspaceChange) error {
				seen = append(seen, change)
				return nil
			},
		},
	}

	runner := NewWorkspaceChangesRunner(store)
	if err := runner.Run(context.Background(), TellWorkspaceChangesArgs{Owner: "rc.scratch"}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !slices.Equal(store.deleted, []int64{1, 2, 3}) {
		t.Fatalf("deleted seqs = %v, want [1 2 3]", store.deleted)
	}
	if len(seen) != 2 {
		t.Fatalf("seen %d changes, want 2: %+v", len(seen), seen)
	}
	wantFirst := []ChangedWorkspace{{Workspace: "w-archived", Kind: "k"}, {Workspace: "w-removed", Kind: "k"}}
	if seen[0].Change != things.WorkspaceChangeArchived || !slices.Equal(seen[0].Workspaces, wantFirst) {
		t.Fatalf("seen[0] = %+v, want archived %+v", seen[0], wantFirst)
	}
	if seen[1].Change != things.WorkspaceChangeRemoved || len(seen[1].Workspaces) != 1 || seen[1].Workspaces[0].Workspace != "w-removed" {
		t.Fatalf("seen[1] = %+v", seen[1])
	}
}

func TestWorkspaceChangesRunnerKeepsHeadOnHandlerErrorAndSameOwners(t *testing.T) {
	boom := errors.New("boom")
	store := &stubWorkspaceChangesStore{
		incarnation: "inc-1",
		archived:    map[string]bool{"w1": true},
		queue: map[string][]queuedChange{
			"p.a": {{seq: 10, change: WorkspaceChange{
				Change:     things.WorkspaceChangeRemoved,
				Top:        "w1",
				Workspaces: []ChangedWorkspace{{Workspace: "w1", Kind: "k"}},
			}}},
		},
		handlers: map[string]WorkspaceChangeHandler{
			"p.a": {Owner: "p.a", Changed: func(context.Context, WorkspaceChange) error { return boom }},
		},
	}
	runner := NewWorkspaceChangesRunner(store)
	if err := runner.Run(context.Background(), TellWorkspaceChangesArgs{Owner: "p.a"}); !errors.Is(err, boom) {
		t.Fatalf("Run err = %v, want boom", err)
	}
	if len(store.deleted) != 0 || len(store.queue["p.a"]) != 1 {
		t.Fatalf("head entry must remain queued after handler error")
	}

	a := map[string]WorkspaceChangeHandler{"p.a": {Owner: "p.a"}}
	b := map[string]WorkspaceChangeHandler{"p.a": {Owner: "p.a"}}
	c := map[string]WorkspaceChangeHandler{"p.a": {Owner: "p.a"}, "p.b": {Owner: "p.b"}}
	if !SameOwners(a, b) || SameOwners(a, c) {
		t.Fatal("SameOwners mismatch")
	}
}
