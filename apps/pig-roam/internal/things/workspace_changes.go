package things

import (
	"slices"
	"strings"
)

// Workspace change notifications for plugins keeping per-workspace state outside the things store.
// Upstream: apps/roam/src/things/contract.server.ts, archive.ts, workspace-changes.ts (be1a6231, 0410a281).

// JobWorkspaceChanges is the durable job name `pi.things.tell-workspace-changes`.
const JobWorkspaceChanges = "pi.things.tell-workspace-changes"

// WorkspaceChangeMax is the maximum number of workspaces named in a single WorkspaceChange.
// Larger archives or restores are split into sequential changes with the same Top.
const WorkspaceChangeMax = 500

// WorkspaceChangeKind is what a commit did to workspaces: "archived", "restored", or "removed".
type WorkspaceChangeKind string

const (
	WorkspaceChangeArchived WorkspaceChangeKind = "archived"
	WorkspaceChangeRestored WorkspaceChangeKind = "restored"
	WorkspaceChangeRemoved  WorkspaceChangeKind = "removed"
)

// ChangedWorkspace is one workspace changed by an archive, restore, or removal, with its workspace kind.
type ChangedWorkspace struct {
	Workspace string `json:"workspace"`
	Kind      string `json:"kind"`
}

// WorkspaceChange describes what one commit did to workspaces, told to plugins in commit order.
type WorkspaceChange struct {
	Change     WorkspaceChangeKind `json:"change"`
	Top        string              `json:"top"`
	Workspaces []ChangedWorkspace  `json:"workspaces"`
}

// SubtreeLine is a workspace row of a subtree as HangingFrom reads it.
type SubtreeLine struct {
	Workspace string
	Kind      string
	Parent    string
	PathText  string
}

// HangingFrom returns the lines of a subtree rooted at top that still hang from top by standing lines,
// top first, each after its parent (path order). A line below a cut workspace (waiting for its removal
// sweep) is excluded.
// Upstream: apps/roam/src/things/archive.ts (0410a281).
func HangingFrom(top string, lines []SubtreeLine) []ChangedWorkspace {
	byPath := slices.Clone(lines)
	slices.SortFunc(byPath, func(a, b SubtreeLine) int {
		return strings.Compare(a.PathText, b.PathText)
	})
	hanging := make(map[string]bool, len(byPath))
	told := make([]ChangedWorkspace, 0, len(byPath))
	for _, line := range byPath {
		if line.Workspace != top && !hanging[line.Parent] {
			continue
		}
		hanging[line.Workspace] = true
		told = append(told, ChangedWorkspace{Workspace: line.Workspace, Kind: line.Kind})
	}
	return told
}

// ChunkWorkspaceChange splits a WorkspaceChange into chunks of at most WorkspaceChangeMax workspaces.
func ChunkWorkspaceChange(change WorkspaceChange) []WorkspaceChange {
	if len(change.Workspaces) == 0 {
		return nil
	}
	if len(change.Workspaces) <= WorkspaceChangeMax {
		return []WorkspaceChange{{
			Change:     change.Change,
			Top:        change.Top,
			Workspaces: slices.Clone(change.Workspaces),
		}}
	}
	out := make([]WorkspaceChange, 0, (len(change.Workspaces)+WorkspaceChangeMax-1)/WorkspaceChangeMax)
	for at := 0; at < len(change.Workspaces); at += WorkspaceChangeMax {
		end := min(at+WorkspaceChangeMax, len(change.Workspaces))
		out = append(out, WorkspaceChange{
			Change:     change.Change,
			Top:        change.Top,
			Workspaces: slices.Clone(change.Workspaces[at:end]),
		})
	}
	return out
}

func (w *World) recordWorkspaceChangeLocked(change WorkspaceChange) {
	chunks := ChunkWorkspaceChange(change)
	for _, chunk := range chunks {
		w.pendingWorkspaceChanges = append(w.pendingWorkspaceChanges, chunk)
		w.pendingJobs = append(w.pendingJobs, JobRecord{
			Kind: JobWorkspaceChanges,
			Payload: map[string]any{
				"change":     string(chunk.Change),
				"top":        chunk.Top,
				"workspaces": chunk.Workspaces,
			},
		})
	}
}

// DrainWorkspaceChanges returns and clears all queued WorkspaceChanges in commit order.
func (w *World) DrainWorkspaceChanges() []WorkspaceChange {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := w.pendingWorkspaceChanges
	w.pendingWorkspaceChanges = nil
	return out
}
