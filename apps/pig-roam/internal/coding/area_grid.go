package coding

import (
	"encoding/json"
	"maps"
	"slices"
)

// Upstream apps/p4/plugins/coding/area-grid.ts: a session's area as the coding
// app keeps it: the pane tree holding the transcript (never closed) and the
// views opened (a side entry of SessionParts or a thing by its id), each view's
// last piece, the group that last took a view other than the transcript
// (`LastThing`), and the views new to the person (`Unseen`).

// AreaViewKind distinguishes a side part view from a thing view.
type AreaViewKind string

const (
	AreaViewPart  AreaViewKind = "part"
	AreaViewThing AreaViewKind = "thing"
)

// AreaView is a view of the area other than the transcript, with its last piece.
type AreaView struct {
	Kind  AreaViewKind `json:"kind"`
	Part  string       `json:"part,omitempty"`
	Thing string       `json:"thing,omitempty"`
	Piece []string     `json:"piece"`
}

// MarshalJSON encodes AreaView matching upstream's exact JSON shape.
func (v AreaView) MarshalJSON() ([]byte, error) {
	piece := v.Piece
	if piece == nil {
		piece = []string{}
	}
	if v.Kind == AreaViewPart {
		return json.Marshal(struct {
			Kind  AreaViewKind `json:"kind"`
			Part  string       `json:"part"`
			Piece []string     `json:"piece"`
		}{AreaViewPart, v.Part, piece})
	}
	return json.Marshal(struct {
		Kind  AreaViewKind `json:"kind"`
		Thing string       `json:"thing"`
		Piece []string     `json:"piece"`
	}{AreaViewThing, v.Thing, piece})
}

// AreaGrid is a session's area state.
type AreaGrid struct {
	Tree      PaneNode            `json:"tree"`
	Views     map[PaneID]AreaView `json:"views"`
	LastThing PaneGroupID         `json:"lastThing"` // "" encodes as null
	Unseen    []PaneID            `json:"unseen"`
}

// MarshalJSON encodes AreaGrid with `lastThing: null` when empty and empty maps/slices non-null.
func (g AreaGrid) MarshalJSON() ([]byte, error) {
	var last *string
	if g.LastThing != "" {
		s := string(g.LastThing)
		last = &s
	}
	views := g.Views
	if views == nil {
		views = map[PaneID]AreaView{}
	}
	unseen := g.Unseen
	if unseen == nil {
		unseen = []PaneID{}
	}
	return json.Marshal(struct {
		Tree      PaneNode            `json:"tree"`
		Views     map[PaneID]AreaView `json:"views"`
		LastThing *string             `json:"lastThing"`
		Unseen    []PaneID            `json:"unseen"`
	}{g.Tree, views, last, unseen})
}

// TranscriptPane is the transcript's pane id.
const TranscriptPane PaneID = "transcript"

// TranscriptShare is the transcript's share of the area when the first view splits off to its right.
const TranscriptShare = 0.6

// TranscriptAboveShare is the transcript's share of the height when a view placed `below` splits off under it.
const TranscriptAboveShare = 0.65

// areaKeyPrefix is the coding plugin's name for its session areas' records.
var areaKeyPrefix = PluginID("session")

// FreshArea returns a fresh area containing the transcript alone.
func FreshArea() AreaGrid {
	return AreaGrid{
		Tree:      PaneTree(TranscriptPane),
		Views:     map[PaneID]AreaView{},
		LastThing: "",
		Unseen:    []PaneID{},
	}
}

// AreaGridKey returns the storage key for session's conversation area.
// An empty conversation denotes the main conversation.
func AreaGridKey(session string, conversation string) string {
	if conversation == "" {
		return areaKeyPrefix + ":" + session
	}
	return areaKeyPrefix + ":" + session + ":" + conversation
}

// PaneOfView returns the pane id of view: `side:<part>` or `thing:<thing>`.
func PaneOfView(view AreaView) PaneID {
	if view.Kind == AreaViewPart {
		return PaneID("side:" + view.Part)
	}
	return PaneID("thing:" + view.Thing)
}

// OpenViewOptions configures OpenView.
type OpenViewOptions struct {
	Focus        bool
	FocusedGroup PaneGroupID // "" when undefined
	Placement    SidePlacement
}

// OpenView opens view in grid according to upstream's placement rule.
func OpenView(grid AreaGrid, view AreaView, opts OpenViewOptions) AreaGrid {
	pane := PaneOfView(view)
	views := cloneViews(grid.Views)
	viewCopy := cloneAreaView(view)
	views[pane] = viewCopy

	if _, exists := GroupOf(grid.Tree, pane); exists {
		tree := grid.Tree
		if opts.Focus {
			tree = ActivatePane(grid.Tree, pane)
		}
		return AreaGrid{
			Tree:      tree,
			Views:     views,
			LastThing: grid.LastThing,
			Unseen:    clonePaneIDs(grid.Unseen),
		}
	}

	unseen := clonePaneIDs(grid.Unseen)
	if !opts.Focus {
		unseen = append(unseen, pane)
	}

	// A view under the transcript is no group other views join: LastThing stays unchanged.
	if opts.Placement == PlacementBelow {
		return AreaGrid{
			Tree:      belowTranscript(grid.Tree, pane),
			Views:     views,
			LastThing: grid.LastThing,
			Unseen:    unseen,
		}
	}

	groups := GroupsOf(grid.Tree)
	var into *PaneNode
	if grid.LastThing != "" {
		for i := range groups {
			if groups[i].PaneGroup == grid.LastThing {
				into = &groups[i]
				break
			}
		}
	}
	if into == nil {
		for i := range groups {
			if !slices.Contains(groups[i].Tabs, TranscriptPane) {
				into = &groups[i]
				break
			}
		}
	}

	// A view apart from the last group keeps it in sight; its own group is not LastThing.
	if opts.Placement == PlacementApart && into != nil {
		return AreaGrid{
			Tree:      underGroup(grid.Tree, into.PaneGroup, pane),
			Views:     views,
			LastThing: grid.LastThing,
			Unseen:    unseen,
		}
	}

	var tree PaneNode
	if into == nil {
		tree = firstSplit(OpenPane(grid.Tree, pane, TranscriptPane))
	} else {
		active := opts.Focus || into.PaneGroup != opts.FocusedGroup
		tree = withTab(grid.Tree, into.PaneGroup, pane, active)
	}
	lastThing := grid.LastThing
	if g, ok := GroupOf(tree, pane); ok {
		lastThing = g.PaneGroup
	}
	return AreaGrid{
		Tree:      tree,
		Views:     views,
		LastThing: lastThing,
		Unseen:    unseen,
	}
}

func belowTranscript(tree PaneNode, pane PaneID) PaneNode {
	transcriptGroup, ok := GroupOf(tree, TranscriptPane)
	if !ok {
		return tree
	}
	placed := SplitPane(OpenPane(tree, pane, TranscriptPane), pane, transcriptGroup.PaneGroup, EdgeBottom)
	restored := placed
	for _, group := range GroupsOf(tree) {
		if group.Active != "" {
			restored = ActivatePane(restored, group.Active)
		}
	}
	paneGroup, ok := GroupOf(restored, pane)
	if !ok {
		return restored
	}
	return withShare(restored, transcriptGroup.PaneGroup, paneGroup.PaneGroup, TranscriptAboveShare)
}

func underGroup(tree PaneNode, group PaneGroupID, pane PaneID) PaneNode {
	return SplitPane(withTab(tree, group, pane, false), pane, group, EdgeBottom)
}

func withShare(tree PaneNode, first, second PaneGroupID, share float64) PaneNode {
	if tree.Kind == PaneKindGroup {
		return tree
	}
	for at := 0; at+1 < len(tree.Children); at++ {
		c1 := tree.Children[at]
		c2 := tree.Children[at+1]
		if c1.Kind == PaneKindGroup && c1.PaneGroup == first && c2.Kind == PaneKindGroup && c2.PaneGroup == second {
			sizes := slices.Clone(tree.Sizes)
			both := sizes[at] + sizes[at+1]
			sizes[at] = both * share
			sizes[at+1] = both * (1 - share)
			tree.Sizes = sizes
			return tree
		}
	}
	children := make([]PaneNode, len(tree.Children))
	for i, child := range tree.Children {
		children[i] = withShare(child, first, second, share)
	}
	tree.Children = children
	return tree
}

func firstSplit(tree PaneNode) PaneNode {
	if tree.Kind == PaneKindSplit {
		tree.Sizes = []float64{TranscriptShare, 1 - TranscriptShare}
	}
	return tree
}

func withTab(tree PaneNode, group PaneGroupID, pane PaneID, active bool) PaneNode {
	if tree.Kind == PaneKindSplit {
		children := make([]PaneNode, len(tree.Children))
		for i, child := range tree.Children {
			children[i] = withTab(child, group, pane, active)
		}
		tree.Children = children
		return tree
	}
	if tree.PaneGroup != group {
		return tree
	}
	tree.Tabs = append(slices.Clone(tree.Tabs), pane)
	if active {
		tree.Active = pane
	}
	return tree
}

// Arranged updates grid with the person's arrangement tree: a view other than
// the transcript that moved into another group makes that group LastThing.
func Arranged(grid AreaGrid, tree PaneNode) AreaGrid {
	before := map[PaneID]PaneGroupID{}
	for _, group := range GroupsOf(grid.Tree) {
		for _, pane := range group.Tabs {
			before[pane] = group.PaneGroup
		}
	}
	lastThing := grid.LastThing
	for _, group := range GroupsOf(tree) {
		moved := false
		for _, pane := range group.Tabs {
			if pane != TranscriptPane && before[pane] != group.PaneGroup {
				moved = true
				break
			}
		}
		if moved {
			lastThing = group.PaneGroup
			break
		}
	}
	return AreaGrid{
		Tree:      tree,
		Views:     cloneViews(grid.Views),
		LastThing: lastThing,
		Unseen:    clonePaneIDs(grid.Unseen),
	}
}

// CloseViews removes closed views from grid (the transcript is never closed),
// returning the updated grid and the next focused pane (TranscriptPane when nothing else is left).
func CloseViews(grid AreaGrid, closed []PaneID, focused PaneID) (AreaGrid, PaneID) {
	gone := map[PaneID]bool{}
	filtered := make([]PaneID, 0, len(closed))
	for _, pane := range closed {
		if pane != TranscriptPane && !gone[pane] {
			gone[pane] = true
			filtered = append(filtered, pane)
		}
	}
	nextTree, nextFocus := ClosePanes(grid.Tree, filtered, focused)
	views := map[PaneID]AreaView{}
	for pane, view := range grid.Views {
		if !gone[pane] {
			views[pane] = cloneAreaView(view)
		}
	}
	lastThing := PaneGroupID("")
	if grid.LastThing != "" {
		for _, g := range GroupsOf(nextTree) {
			if g.PaneGroup == grid.LastThing {
				lastThing = grid.LastThing
				break
			}
		}
	}
	unseen := make([]PaneID, 0, len(grid.Unseen))
	for _, pane := range grid.Unseen {
		if !gone[pane] {
			unseen = append(unseen, pane)
		}
	}
	if nextFocus == "" {
		nextFocus = TranscriptPane
	}
	return AreaGrid{
		Tree:      nextTree,
		Views:     views,
		LastThing: lastThing,
		Unseen:    unseen,
	}, nextFocus
}

// AreaFocusKind distinguishes transcript focus from view focus.
type AreaFocusKind string

const (
	AreaFocusTranscript AreaFocusKind = "transcript"
	AreaFocusView       AreaFocusKind = "view"
)

// AreaFocus is what the address focuses in a session's area.
type AreaFocus struct {
	Kind AreaFocusKind
	View AreaView // used when Kind == AreaFocusView
}

// TranscriptFocus is the focus pointing at the transcript.
var TranscriptFocus = AreaFocus{Kind: AreaFocusTranscript}

// WithFocused applies focus (with optional placement for a newly opened side part)
// to grid. Returns (updatedGrid, changed); when changed is false, nothing changed
// so callers can skip persisting the stored grid.
func WithFocused(grid AreaGrid, focus AreaFocus, placement SidePlacement) (AreaGrid, bool) {
	if focus.Kind == AreaFocusTranscript {
		if g, ok := GroupOf(grid.Tree, TranscriptPane); ok && g.Active == TranscriptPane {
			return grid, false
		}
		return AreaGrid{
			Tree:      ActivatePane(grid.Tree, TranscriptPane),
			Views:     cloneViews(grid.Views),
			LastThing: grid.LastThing,
			Unseen:    clonePaneIDs(grid.Unseen),
		}, true
	}
	focused := focus.View
	pane := PaneOfView(focused)
	group, inTree := GroupOf(grid.Tree, pane)
	kept, hasKept := grid.Views[pane]
	if inTree && group.Active == pane && hasKept && sameAreaView(kept, focused) && !slices.Contains(grid.Unseen, pane) {
		return grid, false
	}
	opened := OpenView(grid, focused, OpenViewOptions{Focus: true, Placement: placement})
	unseen := make([]PaneID, 0, len(opened.Unseen))
	for _, each := range opened.Unseen {
		if each != pane {
			unseen = append(unseen, each)
		}
	}
	opened.Unseen = unseen
	return opened, true
}

// Seen marks pane as shown (removes it from Unseen). Returns (updated, changed).
func Seen(grid AreaGrid, pane PaneID) (AreaGrid, bool) {
	if !slices.Contains(grid.Unseen, pane) {
		return grid, false
	}
	unseen := make([]PaneID, 0, len(grid.Unseen)-1)
	for _, each := range grid.Unseen {
		if each != pane {
			unseen = append(unseen, each)
		}
	}
	return AreaGrid{
		Tree:      grid.Tree,
		Views:     cloneViews(grid.Views),
		LastThing: grid.LastThing,
		Unseen:    unseen,
	}, true
}

// WithPiece updates pane's piece in grid. Returns (updated, changed).
func WithPiece(grid AreaGrid, pane PaneID, piece []string) (AreaGrid, bool) {
	view, ok := grid.Views[pane]
	if !ok || SamePiece(view.Piece, piece) {
		return grid, false
	}
	views := cloneViews(grid.Views)
	view.Piece = slices.Clone(piece)
	if view.Piece == nil {
		view.Piece = []string{}
	}
	views[pane] = view
	return AreaGrid{
		Tree:      grid.Tree,
		Views:     views,
		LastThing: grid.LastThing,
		Unseen:    clonePaneIDs(grid.Unseen),
	}, true
}

// ViewEntry pairs a PaneID with its AreaView.
type ViewEntry struct {
	Pane PaneID
	View AreaView
}

// ViewEntries returns grid's views with their pane ids in tree order (then any extras).
func ViewEntries(grid AreaGrid) []ViewEntry {
	out := make([]ViewEntry, 0, len(grid.Views))
	seen := map[PaneID]bool{}
	for _, pane := range PanesOf(grid.Tree) {
		if v, ok := grid.Views[pane]; ok {
			out = append(out, ViewEntry{Pane: pane, View: v})
			seen[pane] = true
		}
	}
	for pane, v := range grid.Views {
		if !seen[pane] {
			out = append(out, ViewEntry{Pane: pane, View: v})
		}
	}
	return out
}

// SamePiece reports whether two pieces hold the same segments in order.
func SamePiece(a, b []string) bool {
	return slices.Equal(a, b)
}

func sameAreaView(a, b AreaView) bool {
	if !SamePiece(a.Piece, b.Piece) || a.Kind != b.Kind {
		return false
	}
	if a.Kind == AreaViewPart {
		return a.Part == b.Part
	}
	return a.Thing == b.Thing
}

// ParseAreaGrid reads a stored area JSON value (a trust boundary): its tree
// must hold the transcript, each view key must match its own pane id and shape;
// only views present in both are kept, and LastThing/Unseen only where still present.
// Legacy fields such as `conversation` are ignored so old stored records read as main's.
func ParseAreaGrid(value any) (AreaGrid, bool) {
	obj, ok := value.(map[string]any)
	if !ok {
		return AreaGrid{}, false
	}
	parsedTree, ok := ParsePaneTree(obj["tree"])
	if !ok {
		return AreaGrid{}, false
	}
	rawViews, ok := obj["views"].(map[string]any)
	if !ok {
		return AreaGrid{}, false
	}
	read := map[PaneID]AreaView{}
	for key, stored := range rawViews {
		view, ok := parseStoredAreaView(stored)
		if ok && string(PaneOfView(view)) == key {
			read[PaneID(key)] = view
		}
	}
	kept, ok := KeepPanes(parsedTree, func(pane PaneID) bool {
		if pane == TranscriptPane {
			return true
		}
		_, exists := read[pane]
		return exists
	})
	if !ok {
		return AreaGrid{}, false
	}
	if _, hasTranscript := GroupOf(kept, TranscriptPane); !hasTranscript {
		return AreaGrid{}, false
	}
	panes := map[PaneID]bool{}
	for _, p := range PanesOf(kept) {
		panes[p] = true
	}
	groups := map[PaneGroupID]bool{}
	for _, g := range GroupsOf(kept) {
		groups[g.PaneGroup] = true
	}
	views := map[PaneID]AreaView{}
	for pane, view := range read {
		if panes[pane] {
			views[pane] = view
		}
	}
	lastThing := PaneGroupID("")
	if s, ok := obj["lastThing"].(string); ok && groups[PaneGroupID(s)] {
		lastThing = PaneGroupID(s)
	}
	unseen := []PaneID{}
	if rawUnseen, ok := obj["unseen"].([]any); ok {
		for _, item := range rawUnseen {
			if s, ok := item.(string); ok && panes[PaneID(s)] {
				unseen = append(unseen, PaneID(s))
			}
		}
	}
	return AreaGrid{
		Tree:      kept,
		Views:     views,
		LastThing: lastThing,
		Unseen:    unseen,
	}, true
}

func parseStoredAreaView(value any) (AreaView, bool) {
	obj, ok := value.(map[string]any)
	if !ok {
		return AreaView{}, false
	}
	rawPiece, ok := obj["piece"].([]any)
	if !ok {
		return AreaView{}, false
	}
	piece := make([]string, len(rawPiece))
	for i, seg := range rawPiece {
		s, ok := seg.(string)
		if !ok {
			return AreaView{}, false
		}
		piece[i] = s
	}
	switch obj["kind"] {
	case string(AreaViewPart):
		part, ok := obj["part"].(string)
		if !ok || part == "" {
			return AreaView{}, false
		}
		return AreaView{Kind: AreaViewPart, Part: part, Piece: piece}, true
	case string(AreaViewThing):
		thing, ok := obj["thing"].(string)
		if !ok || thing == "" {
			return AreaView{}, false
		}
		return AreaView{Kind: AreaViewThing, Thing: thing, Piece: piece}, true
	default:
		return AreaView{}, false
	}
}

func cloneAreaView(v AreaView) AreaView {
	piece := slices.Clone(v.Piece)
	if piece == nil {
		piece = []string{}
	}
	v.Piece = piece
	return v
}

func cloneViews(in map[PaneID]AreaView) map[PaneID]AreaView {
	out := make(map[PaneID]AreaView, len(in))
	maps.Copy(out, in)
	for k, v := range out {
		out[k] = cloneAreaView(v)
	}
	return out
}

func clonePaneIDs(in []PaneID) []PaneID {
	if in == nil {
		return []PaneID{}
	}
	return slices.Clone(in)
}
