package roamthings

import (
	"slices"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

// Incremental view of all live workspaces at or below `under` where a caller has a role
// (`RolePlaces`), tracking roots, subtree rebuilds, path-name patches, and telemetry counts.
// Upstream: apps/p4/src/things/role-places.ts.

// Telemetry metric names counted by RolePlacesView.
var (
	RolePlacesGrantsMetric = PluginID("role-places-grants")
	RolePlacesLinesMetric  = PluginID("role-places-lines")
	RolePlacesPathsMetric  = PluginID("role-places-paths")
)

// RolePlaceStep is one workspace step on a RolePlaceRow's path.
type RolePlaceStep struct {
	Workspace string `json:"workspace"`
	Name      string `json:"name"`
}

// RolePlaceRow is one row of RolePlaces.
type RolePlaceRow struct {
	Workspace string          `json:"workspace"`
	Kind      string          `json:"kind"`
	Name      string          `json:"name"`
	Role      Role            `json:"role"`
	Path      []RolePlaceStep `json:"path"`
}

// RolePlacesSource configures one RolePlacesView.
type RolePlacesSource struct {
	Under string
	Asker things.Caller
	Kinds []string
	Makes string // optional kind name
}

// RolePlacesChange describes what one commit changed for a held RolePlacesView.
type RolePlacesChange struct {
	Groups  bool
	At      map[string]struct{} // pathTexts of changed role rows or moved/private/kind-changed lines
	Renamed map[string]struct{} // workspace IDs renamed only
}

// RolePlacesView incrementally maintains RolePlaceRows for one source.
type RolePlacesView struct {
	Source  RolePlacesSource
	reads   ListReads
	count   func(metric string, n int)
	isLeaf  func(workspaceKind string) bool
	who     WhoInfo
	roots   []*WorkspaceLine
	byRoot  map[string][]string
	rows    map[string]RolePlaceRow
	onPatch func(changedKeys []string, rows map[string]RolePlaceRow)
}

// NewRolePlacesView creates a RolePlacesView over reads and source.
func NewRolePlacesView(
	reads ListReads,
	source RolePlacesSource,
	isLeaf func(workspaceKind string) bool,
	count func(metric string, n int),
	onPatch func(changedKeys []string, rows map[string]RolePlaceRow),
) *RolePlacesView {
	return &RolePlacesView{
		Source:  source,
		reads:   reads,
		count:   count,
		isLeaf:  isLeaf,
		who:     reads.Rules.Who(source.Asker),
		byRoot:  make(map[string][]string),
		rows:    make(map[string]RolePlaceRow),
		onPatch: onPatch,
	}
}

// Roots returns the current roots in path order.
func (v *RolePlacesView) Roots() []*WorkspaceLine {
	return slices.Clone(v.roots)
}

// Rows returns all current rows sorted by workspace key.
func (v *RolePlacesView) Rows() []RolePlaceRow {
	out := make([]RolePlaceRow, 0, len(v.rows))
	for _, r := range v.rows {
		out = append(out, r)
	}
	slices.SortFunc(out, func(a, b RolePlaceRow) int {
		return strings.Compare(a.Workspace, b.Workspace)
	})
	return out
}

// Start computes initial roots and rows and returns them sorted by workspace key.
func (v *RolePlacesView) Start() []RolePlaceRow {
	v.roots = v.rootsNow()
	keys := make(map[string]struct{})
	for _, root := range v.roots {
		v.build(root, keys)
	}
	return v.Rows()
}

// Apply incrementally updates roots, affected subtrees, and renamed path segments.
// Returns the sorted list of workspace keys that changed.
func (v *RolePlacesView) Apply(change RolePlacesChange) []string {
	keys := make(map[string]struct{})
	if change.Groups {
		v.who = v.reads.Rules.Who(v.Source.Asker)
	}
	if change.Groups || len(change.At) > 0 {
		before := make(map[string]struct{}, len(v.roots))
		for _, r := range v.roots {
			before[r.Workspace] = struct{}{}
		}
		v.roots = v.rootsNow()
		now := make(map[string]struct{}, len(v.roots))
		for _, r := range v.roots {
			now[r.Workspace] = struct{}{}
		}
		var built []*WorkspaceLine
		for _, root := range v.roots {
			_, wasRoot := before[root.Workspace]
			if change.Groups || !wasRoot || touchesRoot(root, change.At) {
				built = append(built, root)
			}
		}
		// Drop all removed/rebuilt roots before rebuilding any (a workspace moved across roots belongs to the new one).
		for rootID := range before {
			if _, stays := now[rootID]; !stays {
				v.drop(rootID, keys)
			}
		}
		for _, root := range built {
			v.drop(root.Workspace, keys)
		}
		for _, root := range built {
			v.build(root, keys)
		}
	}
	for ws := range change.Renamed {
		v.rename(ws, keys)
	}
	if len(keys) == 0 {
		return nil
	}
	changed := make([]string, 0, len(keys))
	for k := range keys {
		changed = append(changed, k)
	}
	slices.Sort(changed)
	if v.onPatch != nil {
		v.onPatch(changed, v.rows)
	}
	return changed
}

func (v *RolePlacesView) addCount(metric string, n int) {
	if v.count != nil && n > 0 {
		v.count(metric, n)
	}
}

func (v *RolePlacesView) rootsNow() []*WorkspaceLine {
	under, ok := v.reads.C.Workspaces[v.Source.Under]
	if !ok {
		return nil
	}
	if v.reads.Rules.RoleAt(v.who, under.Workspace).Role != RoleNone {
		return []*WorkspaceLine{under}
	}
	readCount := 0
	places := v.reads.Rules.Offering(v.who, func() { readCount++ })
	v.addCount(RolePlacesGrantsMetric, readCount)
	var roots []*WorkspaceLine
	for _, line := range places {
		if line.Workspace == under.Workspace || !strings.HasPrefix(line.PathText, under.PathText) {
			continue
		}
		if len(roots) == 0 || !strings.HasPrefix(line.PathText, roots[len(roots)-1].PathText) {
			roots = append(roots, line)
		}
	}
	return roots
}

func (v *RolePlacesView) build(root *WorkspaceLine, keys map[string]struct{}) {
	rootAnc := things.PathOf(root.PathText)
	if len(rootAnc) > 0 {
		rootAnc = rootAnc[:len(rootAnc)-1]
	}
	path := make([]RolePlaceStep, 0, len(rootAnc)+4)
	for _, ws := range rootAnc {
		name := ""
		if line, ok := v.reads.C.Workspaces[ws]; ok {
			name = line.Name
		}
		path = append(path, RolePlaceStep{Workspace: ws, Name: name})
	}
	v.addCount(RolePlacesPathsMetric, len(path))

	var ids []string
	var visit func(line *WorkspaceLine)
	visit = func(line *WorkspaceLine) {
		v.addCount(RolePlacesLinesMetric, 1)
		path = append(path, RolePlaceStep{Workspace: line.Workspace, Name: line.Name})
		role := v.reads.Rules.RoleAt(v.who, line.Workspace).Role
		if role != RoleNone && v.askedKind(line.Kind) && v.allowsMake(line, role) {
			v.addCount(RolePlacesPathsMetric, len(path))
			v.rows[line.Workspace] = RolePlaceRow{
				Workspace: line.Workspace,
				Kind:      line.Kind,
				Name:      line.Name,
				Role:      role,
				Path:      slices.Clone(path),
			}
			ids = append(ids, line.Workspace)
			keys[line.Workspace] = struct{}{}
		}
		for _, child := range v.reads.C.WorkspaceChildren(line.Workspace) {
			visit(child)
		}
		path = path[:len(path)-1]
	}
	visit(root)
	v.byRoot[root.Workspace] = ids
}

func (v *RolePlacesView) drop(rootID string, keys map[string]struct{}) {
	for _, ws := range v.byRoot[rootID] {
		delete(v.rows, ws)
		keys[ws] = struct{}{}
	}
	delete(v.byRoot, rootID)
}

func (v *RolePlacesView) rename(workspace string, keys map[string]struct{}) {
	line, ok := v.reads.C.Workspaces[workspace]
	if !ok {
		return
	}
	at := len(things.PathOf(line.PathText)) - 1
	if at < 0 {
		return
	}
	step := RolePlaceStep{Workspace: workspace, Name: line.Name}
	patch := func(id string) {
		row, ok := v.rows[id]
		if !ok || at >= len(row.Path) {
			return
		}
		newPath := slices.Clone(row.Path)
		newPath[at] = step
		v.addCount(RolePlacesPathsMetric, len(newPath))
		row.Path = newPath
		if id == workspace {
			row.Name = line.Name
		}
		v.rows[id] = row
		keys[id] = struct{}{}
	}
	var below func(id string)
	below = func(id string) {
		patch(id)
		for _, child := range v.reads.C.WorkspaceChildren(id) {
			below(child.Workspace)
		}
	}
	for _, root := range v.roots {
		if strings.HasPrefix(root.PathText, line.PathText) {
			for _, id := range v.byRoot[root.Workspace] {
				patch(id)
			}
		} else if strings.HasPrefix(line.PathText, root.PathText) {
			below(workspace)
		}
	}
}

func (v *RolePlacesView) allowsMake(line *WorkspaceLine, role Role) bool {
	if v.Source.Makes == "" {
		return true
	}
	containerHasChildren := true
	if v.isLeaf != nil {
		containerHasChildren = !v.isLeaf(line.Kind)
	}
	return v.reads.Rules.MayMakeKind(v.Source.Makes, role, v.who.Audience, containerHasChildren)
}

func (v *RolePlacesView) askedKind(kind string) bool {
	return len(v.Source.Kinds) == 0 || slices.Contains(v.Source.Kinds, kind)
}

func touchesRoot(root *WorkspaceLine, at map[string]struct{}) bool {
	for path := range at {
		if strings.HasPrefix(root.PathText, path) || strings.HasPrefix(path, root.PathText) {
			return true
		}
	}
	return false
}
