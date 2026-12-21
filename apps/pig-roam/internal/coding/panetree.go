package coding

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
)

// This file is the pane tree the coding app's session areas keep. Upstream it is
// the layout plugin's `tree.ts` (apps/p4/plugins/layout/tree.ts), imported by
// `area-grid.ts`; the coding package carries its own copy of the pure tree
// functions it needs so it does not depend on another package's in-flight port.
//
// A node is a split (a row or a column of nodes, each with its share of the
// size) or a group (tabs of panes by id, one of them active). Every change keeps
// the tree tidy: a group that loses its last pane goes, a split left with one
// node becomes that node, a split inside a split of its direction merges into
// it, and shares always add up to 1.

// PaneID is a pane's id, as its host names it. The empty id is never a pane.
type PaneID string

// PaneGroupID is a group's id in its tree.
type PaneGroupID string

// NodeKind tells a split from a group.
type NodeKind string

// The two kinds of tree node.
const (
	PaneKindSplit NodeKind = "split"
	PaneKindGroup NodeKind = "group"
)

// Direction is a split's axis: its children side by side (row) or stacked (column).
type Direction string

// The two split directions.
const (
	Row    Direction = "row"
	Column Direction = "column"
)

// PaneEdge is where a pane dropped on a group's body splits it: the new group's side.
type PaneEdge string

// The four edges.
const (
	EdgeLeft   PaneEdge = "left"
	EdgeRight  PaneEdge = "right"
	EdgeTop    PaneEdge = "top"
	EdgeBottom PaneEdge = "bottom"
)

// MinShare is the smallest share a node of a split keeps when its divider is dragged.
const MinShare = 0.1

// firstGroup is the id of a tree's first group (`g1`; a split's new group is
// `g<n>`, one past the largest).
const firstGroup PaneGroupID = "g1"

// PaneNode is a node of a pane layout's tree: a split (Direction, Children,
// Sizes) or a group (PaneGroup, Tabs, Active; the empty Active is `null`).
type PaneNode struct {
	Kind      NodeKind
	Direction Direction
	Children  []PaneNode
	Sizes     []float64
	PaneGroup PaneGroupID
	Tabs      []PaneID
	Active    PaneID
}

// MarshalJSON writes the node as the layout plugin's plain JSON: a group's
// `active` is `null` when none.
func (n PaneNode) MarshalJSON() ([]byte, error) {
	if n.Kind == PaneKindGroup {
		var active *string
		if n.Active != "" {
			a := string(n.Active)
			active = &a
		}
		tabs := n.Tabs
		if tabs == nil {
			tabs = []PaneID{}
		}
		return json.Marshal(struct {
			Kind      NodeKind    `json:"kind"`
			PaneGroup PaneGroupID `json:"paneGroup"`
			Tabs      []PaneID    `json:"tabs"`
			Active    *string     `json:"active"`
		}{PaneKindGroup, n.PaneGroup, tabs, active})
	}
	return json.Marshal(struct {
		Kind      NodeKind   `json:"kind"`
		Direction Direction  `json:"direction"`
		Children  []PaneNode `json:"children"`
		Sizes     []float64  `json:"sizes"`
	}{PaneKindSplit, n.Direction, n.Children, n.Sizes})
}

// UnmarshalJSON reads a node through ParsePaneTree's checks.
func (n *PaneNode) UnmarshalJSON(data []byte) error {
	var raw any
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	parsed, ok := ParsePaneTree(raw)
	if !ok {
		return fmt.Errorf("coding: not a pane tree")
	}
	*n = parsed
	return nil
}

// PaneTree is a tree of one group holding panes, the first active.
func PaneTree(panes ...PaneID) PaneNode {
	g := PaneNode{Kind: PaneKindGroup, PaneGroup: firstGroup, Tabs: slices.Clone(panes)}
	if g.Tabs == nil {
		g.Tabs = []PaneID{}
	}
	if len(panes) > 0 {
		g.Active = panes[0]
	}
	return g
}

// PanesOf is every pane of tree, in the tree's order (groups depth first, tabs in order).
func PanesOf(tree PaneNode) []PaneID {
	if tree.Kind == PaneKindGroup {
		return slices.Clone(tree.Tabs)
	}
	out := []PaneID{}
	for _, c := range tree.Children {
		out = append(out, PanesOf(c)...)
	}
	return out
}

// GroupsOf is every group of tree, in the tree's order.
func GroupsOf(tree PaneNode) []PaneNode {
	if tree.Kind == PaneKindGroup {
		return []PaneNode{tree}
	}
	out := []PaneNode{}
	for _, c := range tree.Children {
		out = append(out, GroupsOf(c)...)
	}
	return out
}

// GroupOf is the group holding pane, if any.
func GroupOf(tree PaneNode, pane PaneID) (PaneNode, bool) {
	for _, g := range GroupsOf(tree) {
		if slices.Contains(g.Tabs, pane) {
			return g, true
		}
	}
	return PaneNode{}, false
}

// ActivatePane is tree with pane active in its group (unchanged when no group holds it).
func ActivatePane(tree PaneNode, pane PaneID) PaneNode {
	return mapGroups(tree, func(g PaneNode) PaneNode {
		if slices.Contains(g.Tabs, pane) {
			g.Active = pane
		}
		return g
	})
}

// OpenPane is tree with pane opened, active: where it is already; else as a tab
// of the first group that does not hold anchor (the group beside it; with no
// anchor, the first group); else in a new group split off to the right of
// anchor's group (or of the whole tree). An empty anchor is none.
func OpenPane(tree PaneNode, pane PaneID, anchor PaneID) PaneNode {
	if _, ok := GroupOf(tree, pane); ok {
		return ActivatePane(tree, pane)
	}
	groups := GroupsOf(tree)
	for _, g := range groups {
		if anchor == "" || !slices.Contains(g.Tabs, anchor) {
			return insertTab(tree, g.PaneGroup, pane, len(g.Tabs))
		}
	}
	var target *PaneNode
	if anchor != "" {
		if g, ok := GroupOf(tree, anchor); ok {
			target = &g
		}
	}
	if target == nil && len(groups) > 0 {
		target = &groups[0]
	}
	if target == nil {
		return PaneTree(pane)
	}
	return splitGroup(tree, target.PaneGroup, pane, EdgeRight)
}

// ClosePane is tree without pane: its group activates the tab after it (else
// before it); a group left empty goes. A tree whose last pane closes is one
// empty group.
func ClosePane(tree PaneNode, pane PaneID) PaneNode {
	if t, ok := tidy(removeTab(tree, pane)); ok {
		return t
	}
	return PaneNode{Kind: PaneKindGroup, PaneGroup: firstGroup, Tabs: []PaneID{}}
}

// MovePane is tree with pane moved into group at tab index (clamped), active there.
func MovePane(tree PaneNode, pane PaneID, group PaneGroupID, index int) PaneNode {
	source, ok := GroupOf(tree, pane)
	if !ok || !hasGroup(tree, group) {
		return tree
	}
	if source.PaneGroup == group {
		tabs := make([]PaneID, 0, len(source.Tabs))
		for _, t := range source.Tabs {
			if t != pane {
				tabs = append(tabs, t)
			}
		}
		i := index
		if index > slices.Index(source.Tabs, pane) {
			i = index - 1
		}
		at := max(0, min(i, len(tabs)))
		tabs = slices.Insert(tabs, at, pane)
		return mapGroups(tree, func(g PaneNode) PaneNode {
			if g.PaneGroup == group {
				g.Tabs = tabs
				g.Active = pane
			}
			return g
		})
	}
	without, ok := tidy(removeTab(tree, pane))
	if !ok {
		return PaneTree(pane)
	}
	return insertTab(without, group, pane, index)
}

// SplitPane is tree with pane moved into a new group on the edge side of
// group, which keeps the other half. Nothing changes when pane is the only tab
// of group (there would be nothing left to split).
func SplitPane(tree PaneNode, pane PaneID, group PaneGroupID, edge PaneEdge) PaneNode {
	source, ok := GroupOf(tree, pane)
	if !ok || (source.PaneGroup == group && len(source.Tabs) == 1) {
		return tree
	}
	if !hasGroup(tree, group) {
		return tree
	}
	without, ok := tidy(removeTab(tree, pane))
	if !ok {
		return PaneTree(pane)
	}
	return splitGroup(without, group, pane, edge)
}

// ResizeSplit is tree with the divider after child index of the split at path
// (child indexes from the root) moved by delta (a share of the split's size): the
// two children beside it change, each keeping at least MinShare, or what it has
// where that is less; a share never reaches 0.
func ResizeSplit(tree PaneNode, path []int, index int, delta float64) PaneNode {
	return atPath(tree, path, func(node PaneNode) PaneNode {
		if node.Kind != PaneKindSplit || index < 0 || index+1 >= len(node.Sizes) {
			return node
		}
		before, after := node.Sizes[index], node.Sizes[index+1]
		least := math.Min(MinShare, math.Min(before, after))
		var m [2]float64
		var moved bool
		if delta >= 0 {
			m, moved = shifted(before, after, delta, least)
		} else {
			var r [2]float64
			r, moved = shifted(after, before, -delta, least)
			m = [2]float64{r[1], r[0]}
		}
		if !moved {
			return node
		}
		sizes := slices.Clone(node.Sizes)
		sizes[index], sizes[index+1] = m[0], m[1]
		node.Sizes = sizes
		return node
	})
}

// shifted is the shares of two neighbours, grow and shrink, once by (at least 0)
// moved from shrink to grow, at most the room shrink has above least, where it
// then keeps exactly least; false when nothing moves.
func shifted(grow, shrink, by, least float64) ([2]float64, bool) {
	room := shrink - least
	if by == 0 || room <= 0 {
		return [2]float64{}, false
	}
	if by >= room {
		return [2]float64{grow + room, least}, true
	}
	return [2]float64{grow + by, shrink - by}, true
}

// KeepPanes is tree with only the panes keep holds, tidied; false when none is left.
func KeepPanes(tree PaneNode, keep func(PaneID) bool) (PaneNode, bool) {
	pruned := mapGroups(tree, func(g PaneNode) PaneNode {
		tabs := make([]PaneID, 0, len(g.Tabs))
		for _, t := range g.Tabs {
			if keep(t) {
				tabs = append(tabs, t)
			}
		}
		if len(tabs) == len(g.Tabs) {
			return g
		}
		active := PaneID("")
		if g.Active != "" && slices.Contains(tabs, g.Active) {
			active = g.Active
		} else if len(tabs) > 0 {
			active = tabs[0]
		}
		g.Tabs, g.Active = tabs, active
		return g
	})
	return tidy(pruned)
}

// ParsePaneTree reads value (decoded JSON: a trust boundary, whatever another
// version of the view or a person wrote) as a pane tree; false when it is not
// one: every group with an id, tabs of strings, an active tab among them; every
// split with a direction and positive shares, one per child. Read trees are tidied.
func ParsePaneTree(value any) (PaneNode, bool) {
	node, ok := parsedNode(value)
	if !ok {
		return PaneNode{}, false
	}
	groups := GroupsOf(node)
	seenG := map[PaneGroupID]bool{}
	for _, g := range groups {
		if seenG[g.PaneGroup] {
			return PaneNode{}, false
		}
		seenG[g.PaneGroup] = true
	}
	seenP := map[PaneID]bool{}
	for _, p := range PanesOf(node) {
		if seenP[p] {
			return PaneNode{}, false
		}
		seenP[p] = true
	}
	if t, ok := tidy(node); ok {
		return t, true
	}
	return PaneNode{Kind: PaneKindGroup, PaneGroup: firstGroup, Tabs: []PaneID{}}, true
}

func parsedNode(value any) (PaneNode, bool) {
	node, ok := value.(map[string]any)
	if !ok {
		return PaneNode{}, false
	}
	switch node["kind"] {
	case "group":
		paneGroup, ok := node["paneGroup"].(string)
		rawTabs, ok2 := node["tabs"].([]any)
		if !ok || !ok2 {
			return PaneNode{}, false
		}
		tabs := make([]PaneID, 0, len(rawTabs))
		for _, t := range rawTabs {
			s, ok := t.(string)
			// The empty id is no pane's (see PaneID).
			if !ok || s == "" {
				return PaneNode{}, false
			}
			tabs = append(tabs, PaneID(s))
		}
		shown := PaneID("")
		if a, ok := node["active"].(string); ok && slices.Contains(tabs, PaneID(a)) {
			shown = PaneID(a)
		} else if len(tabs) > 0 {
			shown = tabs[0]
		}
		return PaneNode{Kind: PaneKindGroup, PaneGroup: PaneGroupID(paneGroup), Tabs: tabs, Active: shown}, true
	case "split":
		direction, _ := node["direction"].(string)
		children, ok1 := node["children"].([]any)
		sizes, ok2 := node["sizes"].([]any)
		if (direction != "row" && direction != "column") || !ok1 || !ok2 {
			return PaneNode{}, false
		}
		if len(children) != len(sizes) {
			return PaneNode{}, false
		}
		fs := make([]float64, len(sizes))
		for i, s := range sizes {
			f, ok := s.(float64)
			if !ok || !(f > 0) || math.IsInf(f, 0) {
				return PaneNode{}, false
			}
			fs[i] = f
		}
		parsed := make([]PaneNode, len(children))
		for i, c := range children {
			p, ok := parsedNode(c)
			if !ok {
				return PaneNode{}, false
			}
			parsed[i] = p
		}
		return PaneNode{Kind: PaneKindSplit, Direction: Direction(direction), Children: parsed, Sizes: normalized(fs)}, true
	}
	return PaneNode{}, false
}

func mapGroups(tree PaneNode, change func(PaneNode) PaneNode) PaneNode {
	if tree.Kind == PaneKindGroup {
		return change(tree)
	}
	children := make([]PaneNode, len(tree.Children))
	for i, c := range tree.Children {
		children[i] = mapGroups(c, change)
	}
	tree.Children = children
	return tree
}

func atPath(tree PaneNode, path []int, change func(PaneNode) PaneNode) PaneNode {
	if len(path) == 0 {
		return change(tree)
	}
	first := path[0]
	if tree.Kind != PaneKindSplit || first < 0 || first >= len(tree.Children) {
		return tree
	}
	children := slices.Clone(tree.Children)
	children[first] = atPath(children[first], path[1:], change)
	tree.Children = children
	return tree
}

func hasGroup(tree PaneNode, group PaneGroupID) bool {
	for _, g := range GroupsOf(tree) {
		if g.PaneGroup == group {
			return true
		}
	}
	return false
}

func insertTab(tree PaneNode, group PaneGroupID, pane PaneID, index int) PaneNode {
	return mapGroups(tree, func(g PaneNode) PaneNode {
		if g.PaneGroup != group {
			return g
		}
		g.Tabs = slices.Insert(slices.Clone(g.Tabs), max(0, min(index, len(g.Tabs))), pane)
		g.Active = pane
		return g
	})
}

func removeTab(tree PaneNode, pane PaneID) PaneNode {
	return mapGroups(tree, func(g PaneNode) PaneNode {
		at := slices.Index(g.Tabs, pane)
		if at == -1 {
			return g
		}
		tabs := slices.Delete(slices.Clone(g.Tabs), at, at+1)
		active := g.Active
		if g.Active == pane {
			switch {
			case at < len(tabs):
				active = tabs[at]
			case at-1 >= 0 && at-1 < len(tabs):
				active = tabs[at-1]
			default:
				active = ""
			}
		}
		g.Tabs, g.Active = tabs, active
		return g
	})
}

func splitGroup(tree PaneNode, group PaneGroupID, pane PaneID, edge PaneEdge) PaneNode {
	added := PaneNode{Kind: PaneKindGroup, PaneGroup: freshGroupID(tree), Tabs: []PaneID{pane}, Active: pane}
	direction := Column
	if edge == EdgeLeft || edge == EdgeRight {
		direction = Row
	}
	before := edge == EdgeLeft || edge == EdgeTop
	t, _ := tidy(mapGroups(tree, func(g PaneNode) PaneNode {
		if g.PaneGroup != group {
			return g
		}
		children := []PaneNode{g, added}
		if before {
			children = []PaneNode{added, g}
		}
		return PaneNode{Kind: PaneKindSplit, Direction: direction, Children: children, Sizes: []float64{0.5, 0.5}}
	}))
	return t
}

var groupNumber = regexp.MustCompile(`^g(\d+)$`)

func freshGroupID(tree PaneNode) PaneGroupID {
	largest := 0
	for _, g := range GroupsOf(tree) {
		if m := groupNumber.FindStringSubmatch(string(g.PaneGroup)); m != nil {
			if n, err := strconv.Atoi(m[1]); err == nil && n > largest {
				largest = n
			}
		}
	}
	return PaneGroupID("g" + strconv.Itoa(largest+1))
}

// tidy is node tidied: empty groups removed, a split of one child replaced by
// it, a child split of the same direction merged into its parent (its children
// taking its share), shares renormalized; false when nothing is left.
func tidy(node PaneNode) (PaneNode, bool) {
	if node.Kind == PaneKindGroup {
		if len(node.Tabs) == 0 {
			return PaneNode{}, false
		}
		return node, true
	}
	children := []PaneNode{}
	sizes := []float64{}
	for i, c := range node.Children {
		kept, ok := tidy(c)
		if !ok {
			continue
		}
		share := 1 / float64(len(node.Children))
		if i < len(node.Sizes) {
			share = node.Sizes[i]
		}
		if kept.Kind == PaneKindSplit && kept.Direction == node.Direction {
			for at, grand := range kept.Children {
				children = append(children, grand)
				sizes = append(sizes, share*kept.Sizes[at])
			}
			continue
		}
		children = append(children, kept)
		sizes = append(sizes, share)
	}
	switch len(children) {
	case 0:
		return PaneNode{}, false
	case 1:
		return children[0], true
	}
	return PaneNode{Kind: PaneKindSplit, Direction: node.Direction, Children: children, Sizes: normalized(sizes)}, true
}

func normalized(sizes []float64) []float64 {
	total := 0.0
	for _, s := range sizes {
		total += s
	}
	out := make([]float64, len(sizes))
	for i, s := range sizes {
		out[i] = s / total
	}
	return out
}

// ClosePanes is tree without the panes closed (one, or several from the close
// menu), and where the focus goes: focused when it stays; else the pane its
// group shows next, else the nearest left in the tree's order after it, else
// before it; the empty id when no pane is left. An empty focused is none.
func ClosePanes(tree PaneNode, closed []PaneID, focused PaneID) (PaneNode, PaneID) {
	gone := map[PaneID]bool{}
	next := tree
	for _, c := range closed {
		gone[c] = true
		next = ClosePane(next, c)
	}
	if focused == "" || !gone[focused] {
		return next, focused
	}
	if group, ok := GroupOf(tree, focused); ok {
		for _, g := range GroupsOf(next) {
			if g.PaneGroup == group.PaneGroup && g.Active != "" {
				return next, g.Active
			}
		}
	}
	order := PanesOf(tree)
	at := slices.Index(order, focused)
	for _, p := range order[at+1:] {
		if !gone[p] {
			return next, p
		}
	}
	for i := at - 1; i >= 0; i-- {
		if !gone[order[i]] {
			return next, order[i]
		}
	}
	return next, ""
}
