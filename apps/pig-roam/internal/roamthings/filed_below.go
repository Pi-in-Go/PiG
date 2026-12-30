package roamthings

import (
	"slices"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

// FiledBelow indexes workspace IDs under each of their ancestors from their lines'
// path texts, allowing keyed lookup of everything below a workspace without walking the tree.
// Upstream: apps/p4/src/things/filed-below.ts.
type FiledBelow struct {
	below     map[string]map[string]struct{}
	ancestors map[string][]string
}

// NewFiledBelow returns an empty FiledBelow index.
func NewFiledBelow() *FiledBelow {
	return &FiledBelow{
		below:     make(map[string]map[string]struct{}),
		ancestors: make(map[string][]string),
	}
}

// Size reports how many workspaces are currently filed.
func (f *FiledBelow) Size() int {
	return len(f.ancestors)
}

// Has reports whether id is filed.
func (f *FiledBelow) Has(id string) bool {
	_, ok := f.ancestors[id]
	return ok
}

// Under returns the set of workspace IDs filed below workspace.
// Callers must not mutate the returned map.
func (f *FiledBelow) Under(workspace string) map[string]struct{} {
	if set, ok := f.below[workspace]; ok {
		return set
	}
	return nil
}

// Within reports whether id, if filed, is workspace itself or filed below it.
func (f *FiledBelow) Within(id, workspace string) bool {
	anc, ok := f.ancestors[id]
	if !ok {
		return false
	}
	return id == workspace || slices.Contains(anc, workspace)
}

// File files id under its line's ancestors from c (re-filing if already filed).
// A workspace without a line in c is filed with no ancestors.
func (f *FiledBelow) File(id string, c *Caches) {
	f.Unfile(id)
	var anc []string
	if line, ok := c.Workspaces[id]; ok {
		path := things.PathOf(line.PathText)
		if len(path) > 0 {
			anc = path[:len(path)-1]
		}
	}
	for _, at := range anc {
		AddTo(f.below, at, id)
	}
	f.ancestors[id] = anc
}

// Unfile removes id from its ancestors' sets.
func (f *FiledBelow) Unfile(id string) {
	for _, at := range f.ancestors[id] {
		RemoveFrom(f.below, at, id)
	}
	delete(f.ancestors, id)
}

// Clear drops all filings.
func (f *FiledBelow) Clear() {
	clear(f.below)
	clear(f.ancestors)
}
