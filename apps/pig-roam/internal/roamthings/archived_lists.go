package roamthings

import (
	"slices"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

// The archive list of a workspace W: archived workspaces below W whose parent is live,
// skipping archived/removed subtrees via range seeks over pathText, and evaluating
// restore-time access (including closesSession Private closure).
// Upstream: apps/p4/src/things/archived-lists.ts.

// ArchivedSeekRows is the batch size per path range seek (matches upstream SEEK_ROWS = 64).
const ArchivedSeekRows = 64

// ArchivedListRow is one row returned by ArchivedRows.
type ArchivedListRow struct {
	Workspace  string `json:"workspace"`
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	Parent     string `json:"parent"`
	ArchivedAt int64  `json:"archivedAt"`
}

// ArchivedWorkspaceRecord represents one archived workspace row stored on disk.
type ArchivedWorkspaceRecord struct {
	Workspace  string
	Kind       string
	Name       string
	Parent     string
	PathText   string
	Private    bool
	ArchivedAt int64
}

// ArchivedRoleRecord represents one role row (live or archived) stored on disk.
type ArchivedRoleRecord struct {
	At         string
	PartyKey   string
	Role       Role
	Extras     []string
	ArchivedAt int64
}

// ArchivedStoreReader provides the range-indexed reads needed by ArchivedRows.
type ArchivedStoreReader interface {
	// PageArchivedPaths returns up to limit archived workspaces with from <= pathText < end,
	// ordered ascending by pathText.
	PageArchivedPaths(from, end string, limit int) []ArchivedWorkspaceRecord
	// RolesFor returns role rows (live or archived) where at in ids and partyKey in parties.
	RolesFor(ids, parties []string) []ArchivedRoleRecord
	// RolesByAgentKeys returns all role rows whose partyKey is in agentKeys.
	RolesByAgentKeys(agentKeys []string) []ArchivedRoleRecord
	// PlaceOf returns the living/archived workspace holding `at` (if thing) or `at` itself (if workspace).
	PlaceOf(at string) string
	// ArchivedWorkspace returns the disk workspace row for id (if any).
	ArchivedWorkspace(id string) (*ArchivedWorkspaceRecord, bool)
}

// ArchivedRead identifies which workspace's archive list is being read and for whom.
type ArchivedRead struct {
	Workspace string
	Caller    things.Caller
	OnPath    func(workspace string) bool
}

// ArchivedFound holds the unsorted archived rows visible to the reader and the set of
// places/things whose changes affect restore closure.
type ArchivedFound struct {
	Rows    []ArchivedListRow
	Depends map[string]struct{}
}

// PastPath returns the smallest pathText strictly greater than every path in the subtree of path.
// Because pathText ends with `/` (`a/b/`), replacing the trailing `/` with `0` (`a/b0`) bounds the prefix range.
func PastPath(path []string) string {
	return strings.Join(path, "/") + "0"
}

// ClosesSession reports whether a restored role row naming a session's agents forces that session Private:
// any non-none role sitting at a place other than session itself.
func ClosesSession(role Role, place, session string) bool {
	return role != RoleNone && place != session
}

// ArchivedRows computes the archive list rows and restore-closure dependencies for read.
func ArchivedRows(store ArchivedStoreReader, reads ListReads, read ArchivedRead) ArchivedFound {
	empty := ArchivedFound{Rows: nil, Depends: make(map[string]struct{})}
	line, ok := reads.C.Workspaces[read.Workspace]
	if !ok {
		return empty
	}
	if _, ok := reads.Rules.WalkOf(read.Workspace); !ok {
		return empty
	}
	who := reads.Rules.Who(read.Caller)
	found := archivedTops(store, reads, line.PathText)

	var lines []ArchivedWorkspaceRecord
	for _, rec := range found {
		onPath := read.OnPath != nil && read.OnPath(rec.Parent)
		if onPath || reads.Rules.PresentAt(rec.Parent, who) {
			lines = append(lines, rec)
		}
	}
	if len(lines) == 0 {
		return empty
	}

	parties := make([]string, 0, 1+len(who.Parties.Groups))
	parties = append(parties, who.Parties.Own)
	parties = append(parties, who.Parties.Groups...)

	ids := make([]string, len(lines))
	for i, l := range lines {
		ids[i] = l.Workspace
	}

	archivedRoles := make(map[RoleRowKey]RoleRowView)
	for _, r := range store.RolesFor(ids, parties) {
		archivedRoles[RoleRowKey{At: r.At, PartyKey: r.PartyKey}] = RoleRowView{
			Role:   r.Role,
			Extras: r.Extras,
		}
	}

	closed, depends := closedByRestore(store, reads.C, lines)
	var rows []ArchivedListRow
	for _, rec := range lines {
		parentWalk, ok := reads.Rules.WalkOf(rec.Parent)
		if !ok {
			continue
		}
		_, willClose := closed[rec.Workspace]
		steps := make([]WalkStep, 0, 1+len(parentWalk))
		steps = append(steps, WalkStep{At: rec.Workspace, Private: rec.Private || willClose})
		steps = append(steps, parentWalk...)
		rowOf := func(at, key string) (RoleRowView, bool) {
			if at == rec.Workspace {
				v, ok := archivedRoles[RoleRowKey{At: at, PartyKey: key}]
				return v, ok
			}
			live, ok := reads.C.Roles[RoleRowKey{At: at, PartyKey: key}]
			if !ok {
				return RoleRowView{}, false
			}
			return RoleRowView{Role: live.Role, Extras: live.Extras}, true
		}
		if RoleAt(who.Parties, steps, rowOf).Role != RoleNone {
			rows = append(rows, ArchivedListRow{
				Workspace:  rec.Workspace,
				Kind:       rec.Kind,
				Name:       rec.Name,
				Parent:     rec.Parent,
				ArchivedAt: rec.ArchivedAt,
			})
		}
	}
	return ArchivedFound{Rows: rows, Depends: depends}
}

func archivedTops(store ArchivedStoreReader, reads ListReads, under string) []ArchivedWorkspaceRecord {
	var tops []ArchivedWorkspaceRecord
	underPath := things.PathOf(under)
	below := len(underPath)
	end := PastPath(underPath)
	from := under
	for {
		if reads.ArchivedSeek != nil {
			reads.ArchivedSeek()
		}
		items := store.PageArchivedPaths(from, end, ArchivedSeekRows)
		for _, rec := range items {
			if rec.PathText < from {
				continue
			}
			path := things.PathOf(rec.PathText)
			dead := -1
			for i := below; i < len(path); i++ {
				if _, live := reads.C.Workspaces[path[i]]; !live {
					dead = i
					break
				}
			}
			if dead < 0 {
				continue
			}
			if dead == len(path)-1 {
				tops = append(tops, rec)
			}
			from = PastPath(path[:dead+1])
		}
		if len(items) < ArchivedSeekRows {
			return tops
		}
	}
}

func closedByRestore(
	store ArchivedStoreReader,
	c *Caches,
	lines []ArchivedWorkspaceRecord,
) (map[string]struct{}, map[string]struct{}) {
	byID := make(map[string]ArchivedWorkspaceRecord, len(lines))
	ids := make([]string, len(lines))
	for i, l := range lines {
		byID[l.Workspace] = l
		ids[i] = l.Workspace
	}
	closed := make(map[string]struct{})
	depends := make(map[string]struct{})
	for _, row := range store.RolesByAgentKeys(AgentKeysOf(ids)) {
		session := SessionOfAgent(row.PartyKey)
		line, ok := byID[session]
		if !ok {
			continue
		}
		place := store.PlaceOf(row.At)
		depends[row.At] = struct{}{}
		depends[place] = struct{}{}
		if row.ArchivedAt != line.ArchivedAt || !ClosesSession(row.Role, place, line.Workspace) {
			continue
		}
		_, placeLive := c.Workspaces[place]
		back := placeLive
		if !back {
			if diskWS, ok := store.ArchivedWorkspace(place); ok && diskWS.ArchivedAt == line.ArchivedAt {
				back = true
			}
		}
		if back {
			closed[line.Workspace] = struct{}{}
		}
	}
	return closed, depends
}

// MemoryArchivedStore is a simple in-memory ArchivedStoreReader useful in unit tests and services.
type MemoryArchivedStore struct {
	Workspaces map[string]ArchivedWorkspaceRecord
	Roles      []ArchivedRoleRecord
	Places     map[string]string // thing -> workspace
}

func (m *MemoryArchivedStore) PageArchivedPaths(from, end string, limit int) []ArchivedWorkspaceRecord {
	var out []ArchivedWorkspaceRecord
	for _, w := range m.Workspaces {
		if w.ArchivedAt != NotArchived && w.PathText >= from && w.PathText < end {
			out = append(out, w)
		}
	}
	slices.SortFunc(out, func(a, b ArchivedWorkspaceRecord) int {
		return strings.Compare(a.PathText, b.PathText)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

func (m *MemoryArchivedStore) RolesFor(ids, parties []string) []ArchivedRoleRecord {
	var out []ArchivedRoleRecord
	for _, r := range m.Roles {
		if slices.Contains(ids, r.At) && slices.Contains(parties, r.PartyKey) {
			out = append(out, r)
		}
	}
	return out
}

func (m *MemoryArchivedStore) RolesByAgentKeys(agentKeys []string) []ArchivedRoleRecord {
	var out []ArchivedRoleRecord
	for _, r := range m.Roles {
		if slices.Contains(agentKeys, r.PartyKey) {
			out = append(out, r)
		}
	}
	return out
}

func (m *MemoryArchivedStore) PlaceOf(at string) string {
	if ws, ok := m.Places[at]; ok {
		return ws
	}
	return at
}

func (m *MemoryArchivedStore) ArchivedWorkspace(id string) (*ArchivedWorkspaceRecord, bool) {
	w, ok := m.Workspaces[id]
	if !ok {
		return nil, false
	}
	cp := w
	return &cp, true
}
