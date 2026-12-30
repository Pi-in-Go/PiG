package roamthings

import (
	"slices"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

// Watch dispatch for paths-to-presence watches and open archive lists.
// Upstream: apps/p4/src/things/list-watches.ts.

// PathsWatch tracks one open paths-to-presence watch filed by person and party keys.
type PathsWatch struct {
	Person  string // empty for an agent (whose party keys never change)
	Parties []string
	Ask     func()
}

// ArchivedWatch tracks one open archive list filed by workspace, person, party keys,
// and agent-row dependency places/things.
type ArchivedWatch struct {
	PathsWatch
	Workspace string
	Depends   map[string]struct{}
}

// ChangedRoleRow records one changed role row's party key and resolved workspace ("" if gone).
type ChangedRoleRow struct {
	Party string
	Place string // "" if place went in the commit
}

// WatchedChanges captures the commit delta inspected by ListWatches.Apply.
type WatchedChanges struct {
	Parties map[string]struct{}
	Rows    []ChangedRoleRow
	Persons map[string]struct{}
	Lines   []WorkspaceLineChange
	Things  map[string]struct{}
}

// ListWatches files PathsWatch and ArchivedWatch instances and wakes only affected watches
// once per commit.
type ListWatches struct {
	paths            map[*PathsWatch]struct{}
	byParty          map[string]map[*PathsWatch]struct{}
	byPerson         map[string]map[*PathsWatch]struct{}
	archived         map[string]map[*ArchivedWatch]struct{}
	archivedByParty  map[string]map[*ArchivedWatch]struct{}
	archivedByPerson map[string]map[*ArchivedWatch]struct{}
	archivedByDepend map[string]map[*ArchivedWatch]struct{}
}

// NewListWatches returns an empty ListWatches registry.
func NewListWatches() *ListWatches {
	return &ListWatches{
		paths:            make(map[*PathsWatch]struct{}),
		byParty:          make(map[string]map[*PathsWatch]struct{}),
		byPerson:         make(map[string]map[*PathsWatch]struct{}),
		archived:         make(map[string]map[*ArchivedWatch]struct{}),
		archivedByParty:  make(map[string]map[*ArchivedWatch]struct{}),
		archivedByPerson: make(map[string]map[*ArchivedWatch]struct{}),
		archivedByDepend: make(map[string]map[*ArchivedWatch]struct{}),
	}
}

// Empty reports whether no paths or archive watches are currently registered.
func (lw *ListWatches) Empty() bool {
	return len(lw.paths) == 0 && len(lw.archived) == 0
}

// Paths files watch under its person and parties and returns a detach callback.
func (lw *ListWatches) Paths(watch *PathsWatch) func() {
	lw.paths[watch] = struct{}{}
	if watch.Person != "" {
		AddTo(lw.byPerson, watch.Person, watch)
	}
	for _, party := range watch.Parties {
		AddTo(lw.byParty, party, watch)
	}
	return func() {
		delete(lw.paths, watch)
		if watch.Person != "" {
			RemoveFrom(lw.byPerson, watch.Person, watch)
		}
		for _, party := range watch.Parties {
			RemoveFrom(lw.byParty, party, watch)
		}
	}
}

// ArchivedList files watch under its workspace, person, parties, and initial depends,
// returning a detach callback.
func (lw *ListWatches) ArchivedList(watch *ArchivedWatch) func() {
	AddTo(lw.archived, watch.Workspace, watch)
	if watch.Person != "" {
		AddTo(lw.archivedByPerson, watch.Person, watch)
	}
	for _, party := range watch.Parties {
		AddTo(lw.archivedByParty, party, watch)
	}
	for dep := range watch.Depends {
		AddTo(lw.archivedByDepend, dep, watch)
	}
	return func() {
		RemoveFrom(lw.archived, watch.Workspace, watch)
		if watch.Person != "" {
			RemoveFrom(lw.archivedByPerson, watch.Person, watch)
		}
		for _, party := range watch.Parties {
			RemoveFrom(lw.archivedByParty, party, watch)
		}
		for dep := range watch.Depends {
			RemoveFrom(lw.archivedByDepend, dep, watch)
		}
	}
}

// DependsOn updates an archive watch's dependency set.
func (lw *ListWatches) DependsOn(watch *ArchivedWatch, depends map[string]struct{}) {
	for dep := range watch.Depends {
		RemoveFrom(lw.archivedByDepend, dep, watch)
	}
	watch.Depends = depends
	for dep := range watch.Depends {
		AddTo(lw.archivedByDepend, dep, watch)
	}
}

// Archived asks every archive list at or above any workspace in under, each once.
func (lw *ListWatches) Archived(under map[string]struct{}, above func(workspace string) []string) {
	asked := make(map[*ArchivedWatch]struct{})
	for changed := range under {
		for _, ws := range above(changed) {
			for watch := range lw.archived[ws] {
				asked[watch] = struct{}{}
			}
		}
	}
	for watch := range asked {
		if watch.Ask != nil {
			watch.Ask()
		}
	}
}

// Apply wakes every paths and archive watch reached by changes, each at most once,
// refiling party keys for any changed person.
func (lw *ListWatches) Apply(
	changes WatchedChanges,
	partiesOf func(person string) []string,
	above func(workspace string) []string,
) {
	askedPaths := make(map[*PathsWatch]struct{})
	askedArchived := make(map[*ArchivedWatch]struct{})

	for person := range changes.Persons {
		newParties := partiesOf(person)
		for watch := range lw.byPerson[person] {
			refilePathsWatch(lw.byParty, watch, newParties)
			askedPaths[watch] = struct{}{}
		}
		for watch := range lw.archivedByPerson[person] {
			refileArchivedWatch(lw.archivedByParty, watch, newParties)
			askedArchived[watch] = struct{}{}
		}
	}
	for party := range changes.Parties {
		for watch := range lw.byParty[party] {
			askedPaths[watch] = struct{}{}
		}
	}

	var movedOrGone []WorkspaceLineChange
	for _, ch := range changes.Lines {
		if ch.Before != nil && (ch.After == nil || linePlacedChanged(ch.Before, ch.After)) {
			movedOrGone = append(movedOrGone, ch)
		}
	}
	if len(movedOrGone) > 0 {
		for watch := range lw.paths {
			askedPaths[watch] = struct{}{}
		}
	}
	if len(lw.archived) > 0 {
		changedIDs := make(map[string]struct{}, len(movedOrGone))
		for _, ch := range movedOrGone {
			changedIDs[ch.Before.Workspace] = struct{}{}
		}
		var topmost []WorkspaceLineChange
		for _, ch := range movedOrGone {
			if _, parentChanged := changedIDs[ch.Before.Parent]; !parentChanged {
				topmost = append(topmost, ch)
			}
		}
		lw.askArchived(changes, topmost, above, askedArchived)
	}

	for watch := range askedPaths {
		if watch.Ask != nil {
			watch.Ask()
		}
	}
	for watch := range askedArchived {
		if watch.Ask != nil {
			watch.Ask()
		}
	}
}

func (lw *ListWatches) askArchived(
	changes WatchedChanges,
	topmostLines []WorkspaceLineChange,
	above func(workspace string) []string,
	asked map[*ArchivedWatch]struct{},
) {
	reaches := make(map[string]map[string]struct{})
	reach := func(ws string) map[string]struct{} {
		if set, ok := reaches[ws]; ok {
			return set
		}
		set := make(map[string]struct{})
		for _, a := range above(ws) {
			set[a] = struct{}{}
		}
		reaches[ws] = set
		return set
	}
	related := func(ws string, path []string) bool {
		if len(path) == 0 {
			return false
		}
		if slices.Contains(path, ws) {
			return true
		}
		_, ok := reach(ws)[path[len(path)-1]]
		return ok
	}

	for _, ch := range topmostLines {
		was := things.PathOf(ch.Before.PathText)
		var is []string
		if ch.After != nil {
			is = things.PathOf(ch.After.PathText)
		}
		for ws, watches := range lw.archived {
			if related(ws, was) || (len(is) > 0 && related(ws, is)) {
				for watch := range watches {
					asked[watch] = struct{}{}
				}
			}
		}
	}
	for _, row := range changes.Rows {
		filed := lw.archivedByParty[row.Party]
		if len(filed) == 0 {
			continue
		}
		var path []string
		if row.Place != "" {
			anc := slices.Clone(above(row.Place))
			slices.Reverse(anc)
			path = anc
		}
		for watch := range filed {
			if row.Place == "" || related(watch.Workspace, path) {
				asked[watch] = struct{}{}
			}
		}
	}
	if len(lw.archivedByDepend) == 0 {
		return
	}
	for _, ch := range changes.Lines {
		if ch.Before != nil && ch.After != nil && !lineMoved(ch.Before, ch.After) {
			continue
		}
		ws := ""
		if ch.After != nil {
			ws = ch.After.Workspace
		} else if ch.Before != nil {
			ws = ch.Before.Workspace
		}
		for watch := range lw.archivedByDepend[ws] {
			asked[watch] = struct{}{}
		}
	}
	for thing := range changes.Things {
		for watch := range lw.archivedByDepend[thing] {
			asked[watch] = struct{}{}
		}
	}
}

func refilePathsWatch(byParty map[string]map[*PathsWatch]struct{}, watch *PathsWatch, parties []string) {
	for _, p := range watch.Parties {
		RemoveFrom(byParty, p, watch)
	}
	watch.Parties = slices.Clone(parties)
	for _, p := range watch.Parties {
		AddTo(byParty, p, watch)
	}
}

func refileArchivedWatch(byParty map[string]map[*ArchivedWatch]struct{}, watch *ArchivedWatch, parties []string) {
	for _, p := range watch.Parties {
		RemoveFrom(byParty, p, watch)
	}
	watch.Parties = slices.Clone(parties)
	for _, p := range watch.Parties {
		AddTo(byParty, p, watch)
	}
}

func linePlacedChanged(before, after *WorkspaceLine) bool {
	return lineMoved(before, after) || before.Private != after.Private
}

func lineMoved(before, after *WorkspaceLine) bool {
	return before.Parent != after.Parent || before.PathText != after.PathText
}
