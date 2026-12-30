package things

import (
	"slices"
	"testing"
)

func TestHangingFromExcludesCutSubtreesAndOrdersParentBeforeChild(t *testing.T) {
	lines := []SubtreeLine{
		{Workspace: "child-ok", Kind: "k.session", Parent: "top", PathText: "/pi/top/child-ok/"},
		{Workspace: "orphan", Kind: "k.session", Parent: "cut-mid", PathText: "/pi/top/cut-mid/orphan/"},
		{Workspace: "top", Kind: "k.project", Parent: "pi", PathText: "/pi/top/"},
		{Workspace: "grandchild", Kind: "k.session", Parent: "child-ok", PathText: "/pi/top/child-ok/grandchild/"},
	}
	got := HangingFrom("top", lines)
	want := []ChangedWorkspace{
		{Workspace: "top", Kind: "k.project"},
		{Workspace: "child-ok", Kind: "k.session"},
		{Workspace: "grandchild", Kind: "k.session"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("HangingFrom = %+v, want %+v", got, want)
	}
}

func TestChunkWorkspaceChangeSplitsAtMax(t *testing.T) {
	ws := make([]ChangedWorkspace, WorkspaceChangeMax+3)
	for i := range ws {
		ws[i] = ChangedWorkspace{Workspace: "w", Kind: "k"}
	}
	chunks := ChunkWorkspaceChange(WorkspaceChange{
		Change:     WorkspaceChangeArchived,
		Top:        "top",
		Workspaces: ws,
	})
	if len(chunks) != 2 || len(chunks[0].Workspaces) != WorkspaceChangeMax || len(chunks[1].Workspaces) != 3 {
		t.Fatalf("unexpected chunks: %d (%d, %d)", len(chunks), len(chunks[0].Workspaces), len(chunks[1].Workspaces))
	}
	if chunks[0].Top != "top" || chunks[1].Top != "top" {
		t.Fatalf("chunk tops = %q, %q", chunks[0].Top, chunks[1].Top)
	}
}

func TestWorldArchiveRestoreRemoveRecordWorkspaceChanges(t *testing.T) {
	w, _, _, _ := openTestWorld(t)
	owner := PersonCaller(w.MachineOwner())
	piID := w.Pi()

	proj, err := w.MakeWorkspace(owner, piID, WorkspaceKindPlain, "proj", nil, Without{})
	if err != nil {
		t.Fatalf("MakeWorkspace proj: %v", err)
	}
	sess, err := w.MakeWorkspace(owner, proj, WorkspaceKindPlain, "sess", nil, Without{})
	if err != nil {
		t.Fatalf("MakeWorkspace sess: %v", err)
	}

	// Archive proj -> records archived change with proj first, then sess.
	if _, err := w.ArchiveWorkspace(owner, piID, proj, true); err != nil {
		t.Fatalf("ArchiveWorkspace(true): %v", err)
	}
	changes := w.DrainWorkspaceChanges()
	if len(changes) != 1 || changes[0].Change != WorkspaceChangeArchived || changes[0].Top != proj {
		t.Fatalf("archive changes = %+v", changes)
	}
	wantSubtree := []ChangedWorkspace{
		{Workspace: proj, Kind: WorkspaceKindPlain},
		{Workspace: sess, Kind: WorkspaceKindPlain},
	}
	if !slices.Equal(changes[0].Workspaces, wantSubtree) {
		t.Fatalf("archived workspaces = %+v, want %+v", changes[0].Workspaces, wantSubtree)
	}

	// Restore proj -> records restored change with proj and sess.
	if _, err := w.ArchiveWorkspace(owner, piID, proj, false); err != nil {
		t.Fatalf("ArchiveWorkspace(false): %v", err)
	}
	changes = w.DrainWorkspaceChanges()
	if len(changes) != 1 || changes[0].Change != WorkspaceChangeRestored || changes[0].Top != proj {
		t.Fatalf("restore changes = %+v", changes)
	}
	if !slices.Equal(changes[0].Workspaces, wantSubtree) {
		t.Fatalf("restored workspaces = %+v, want %+v", changes[0].Workspaces, wantSubtree)
	}

	// Remove sess -> records removed change.
	if err := w.RemoveWorkspace(owner, proj, sess); err != nil {
		t.Fatalf("RemoveWorkspace: %v", err)
	}
	changes = w.DrainWorkspaceChanges()
	if len(changes) != 1 || changes[0].Change != WorkspaceChangeRemoved || changes[0].Top != sess {
		t.Fatalf("remove changes = %+v", changes)
	}
	if !slices.Equal(changes[0].Workspaces, []ChangedWorkspace{{Workspace: sess, Kind: WorkspaceKindPlain}}) {
		t.Fatalf("removed workspaces = %+v", changes[0].Workspaces)
	}
}
