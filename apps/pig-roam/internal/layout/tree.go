package layout

import (
	"bytes"
	"encoding/json"
	"math"
	"regexp"
	"slices"
	"strconv"
)

// A pane layout's tree (upstream `PaneLayout`; views reach part of it through
// contract.web.ts): plain JSON a view keeps and changes only through these
// functions. A node is a split (a row or a column of nodes, each with its
// share of the size) or a group (tabs of panes by id, one of them active).
// Every change keeps the tree tidy: a group that loses its last pane goes, a
// split left with one node becomes that node, a split inside a split of its
// direction merges into it, and shares always add up to 1.
//
// Upstream: apps/p4/plugins/layout/tree.ts.

// PaneID is a pane's id, as its host names it.
// Upstream: tree.ts:18 (`PaneId`).
type PaneID string

// PaneGroupID is a group's id in its tree: made here (FirstGroup, a split's
// new group) and by a stored tree's parse.
// Upstream: tree.ts:21 (`PaneGroupId`).
type PaneGroupID string

// NodeKind tells a split from a group.
type NodeKind string

const (
	// KindSplit is a split node.
	KindSplit NodeKind = "split"
	// KindGroup is a group node.
	KindGroup NodeKind = "group"
)

// Direction is a split's direction: its children side by side (row) or stacked
// (column).
type Direction string

const (
	// Row places children side by side.
	Row Direction = "row"
	// Column stacks children.
	Column Direction = "column"
)

// PaneEdge is where a pane dropped on a group's body splits it: the new
// group's side.
// Upstream: tree.ts:35.
type PaneEdge string

// The four edges a drop can split at.
const (
	EdgeLeft   PaneEdge = "left"
	EdgeRight  PaneEdge = "right"
	EdgeTop    PaneEdge = "top"
	EdgeBottom PaneEdge = "bottom"
)

// MinShare is the smallest share a node of a split keeps when its divider is
// dragged.
// Upstream: tree.ts:38.
const MinShare = 0.1

// FirstGroup is the id of a tree's first group (`g1`; a split's new group is
// `g<n>`, one past the largest).
// Upstream: tree.ts:41.
const FirstGroup PaneGroupID = "g1"

// PaneNode is a node of a pane layout's tree: a split (Kind == KindSplit:
// Direction, Children, Sizes) or a group (Kind == KindGroup: PaneGroup, Tabs,
// Active). Values are immutable by convention: every function returns a new
// node and never changes its argument.
// Upstream: tree.ts:10-32 (`PaneSplit`, `PaneGroup`, `PaneNode`).
type PaneNode struct {
	Kind NodeKind

	// Split fields.
	Direction Direction
	Children  []PaneNode
	Sizes     []float64

	// Group fields.
	PaneGroup PaneGroupID
	Tabs      []PaneID
	// Active is the active tab; nil: none.
	Active *PaneID
}

// ActivePtr returns a pointer to pane, for a group's Active.
func ActivePtr(pane PaneID) *PaneID { return &pane }

// NewGroup builds a group node.
func NewGroup(id PaneGroupID, tabs []PaneID, active *PaneID) PaneNode {
	return PaneNode{Kind: KindGroup, PaneGroup: id, Tabs: append([]PaneID{}, tabs...), Active: active}
}

// NewSplit builds a split node.
func NewSplit(direction Direction, children []PaneNode, sizes []float64) PaneNode {
	return PaneNode{Kind: KindSplit, Direction: direction, Children: children, Sizes: sizes}
}

// MarshalJSON writes the node in upstream's JSON shape: a group is
// `{kind, paneGroup, tabs, active}` (active null for none), a split
// `{kind, direction, children, sizes}`.
func (n PaneNode) MarshalJSON() ([]byte, error) {
	if n.Kind == KindGroup {
		tabs := n.Tabs
		if tabs == nil {
			tabs = []PaneID{}
		}
		return marshalNoEscape(struct {
			Kind      NodeKind    `json:"kind"`
			PaneGroup PaneGroupID `json:"paneGroup"`
			Tabs      []PaneID    `json:"tabs"`
			Active    *PaneID     `json:"active"`
		}{n.Kind, n.PaneGroup, tabs, n.Active})
	}
	children := n.Children
	if children == nil {
		children = []PaneNode{}
	}
	sizes := n.Sizes
	if sizes == nil {
		sizes = []float64{}
	}
	return marshalNoEscape(struct {
		Kind      NodeKind   `json:"kind"`
		Direction Direction  `json:"direction"`
		Children  []PaneNode `json:"children"`
		Sizes     []float64  `json:"sizes"`
	}{n.Kind, n.Direction, children, sizes})
}

// marshalNoEscape is JSON.stringify's output: no HTML escaping, no newline.
func marshalNoEscape(value any) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buffer.Bytes(), "\n"), nil
}

// PaneTree is a tree of one group holding panes, the first active.
// Upstream: tree.ts:44.
func PaneTree(panes []PaneID) PaneNode {
	var active *PaneID
	if len(panes) > 0 {
		active = ActivePtr(panes[0])
	}
	return NewGroup(FirstGroup, panes, active)
}

// PanesOf is every pane of tree, in the tree's order (groups depth first, tabs
// in order).
// Upstream: tree.ts:49.
func PanesOf(tree PaneNode) []PaneID {
	if tree.Kind == KindGroup {
		return append([]PaneID{}, tree.Tabs...)
	}
	out := []PaneID{}
	for _, child := range tree.Children {
		out = append(out, PanesOf(child)...)
	}
	return out
}

// GroupsOf is every group of tree, in the tree's order.
// Upstream: tree.ts:54.
func GroupsOf(tree PaneNode) []PaneNode {
	if tree.Kind == KindGroup {
		return []PaneNode{tree}
	}
	out := []PaneNode{}
	for _, child := range tree.Children {
		out = append(out, GroupsOf(child)...)
	}
	return out
}

// GroupOf is the group holding pane, if any.
// Upstream: tree.ts:59.
func GroupOf(tree PaneNode, pane PaneID) (PaneNode, bool) {
	for _, group := range GroupsOf(tree) {
		if slices.Contains(group.Tabs, pane) {
			return group, true
		}
	}
	return PaneNode{}, false
}

// ActivatePane is tree with pane active in its group (unchanged when no group
// holds it).
// Upstream: tree.ts:64.
func ActivatePane(tree PaneNode, pane PaneID) PaneNode {
	return mapGroups(tree, func(group PaneNode) PaneNode {
		if slices.Contains(group.Tabs, pane) {
			group.Active = ActivePtr(pane)
		}
		return group
	})
}

// OpenPane is tree with pane opened, active: where it is already; else as a
// tab of the first group that does not hold anchor (the group beside it; with
// no anchor, the first group); else in a new group split off to the right of
// anchor's group (or of the whole tree). At most one anchor is read.
// Upstream: tree.ts:73.
func OpenPane(tree PaneNode, pane PaneID, anchor ...PaneID) PaneNode {
	if _, ok := GroupOf(tree, pane); ok {
		return ActivatePane(tree, pane)
	}
	hasAnchor := len(anchor) > 0
	groups := GroupsOf(tree)
	for _, group := range groups {
		if !hasAnchor || !slices.Contains(group.Tabs, anchor[0]) {
			return insertTab(tree, group.PaneGroup, pane, len(group.Tabs))
		}
	}
	var target PaneNode
	found := false
	if hasAnchor {
		target, found = GroupOf(tree, anchor[0])
	}
	if !found {
		if len(groups) == 0 {
			return PaneTree([]PaneID{pane})
		}
		target = groups[0]
	}
	return splitGroup(tree, target.PaneGroup, pane, EdgeRight)
}

// emptyGroup is the one empty group a tree whose last pane closed is.
func emptyGroup() PaneNode {
	return NewGroup(FirstGroup, nil, nil)
}

// ClosePane is tree without pane: its group activates the tab after it (else
// before it); a group left empty goes. A tree whose last pane closes is one
// empty group.
// Upstream: tree.ts:86.
func ClosePane(tree PaneNode, pane PaneID) PaneNode {
	if tidied, ok := tidy(removeTab(tree, pane)); ok {
		return tidied
	}
	return emptyGroup()
}

// MovePane is tree with pane moved into group group at tab index (clamped),
// active there.
// Upstream: tree.ts:91.
func MovePane(tree PaneNode, pane PaneID, group PaneGroupID, index int) PaneNode {
	source, ok := GroupOf(tree, pane)
	if !ok || !hasGroup(tree, group) {
		return tree
	}
	if source.PaneGroup == group {
		tabs := make([]PaneID, 0, len(source.Tabs))
		for _, tab := range source.Tabs {
			if tab != pane {
				tabs = append(tabs, tab)
			}
		}
		target := index
		if index > slices.Index(source.Tabs, pane) {
			target = index - 1
		}
		at := max(0, min(target, len(tabs)))
		tabs = slices.Insert(tabs, at, pane)
		return mapGroups(tree, func(each PaneNode) PaneNode {
			if each.PaneGroup == group {
				each.Tabs = tabs
				each.Active = ActivePtr(pane)
			}
			return each
		})
	}
	// The target group never empties here, so it survives the source's tidying.
	without, ok := tidy(removeTab(tree, pane))
	if !ok {
		return PaneTree([]PaneID{pane})
	}
	return insertTab(without, group, pane, index)
}

// SplitPane is tree with pane moved into a new group on the edge side of group
// group, which keeps the other half. Nothing changes when pane is the only tab
// of group (there would be nothing left to split).
// Upstream: tree.ts:109.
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
		return PaneTree([]PaneID{pane})
	}
	return splitGroup(without, group, pane, edge)
}

// ResizeSplit is tree with the divider after child index of the split at path
// (child indexes from the root) moved by delta (a share of the split's size):
// the two children beside it change, each keeping at least MinShare, or what it
// has where that is less (a split of many children, whose pair together holds
// less than twice MinShare): a share never reaches 0. The movement is clamped
// to the room the shrinking side has above that floor, and a side the clamp
// stops keeps exactly the floor: no side is derived by subtracting near-equal
// numbers, which rounds a tiny share to 0.
// Upstream: tree.ts:124.
func ResizeSplit(tree PaneNode, path []int, index int, delta float64) PaneNode {
	return atPath(tree, path, func(node PaneNode) PaneNode {
		if node.Kind != KindSplit || index < 0 || index+1 >= len(node.Sizes) {
			return node
		}
		before := node.Sizes[index]
		after := node.Sizes[index+1]
		least := math.Min(MinShare, math.Min(before, after))
		var moved [2]float64
		var ok bool
		if delta >= 0 {
			moved, ok = shifted(before, after, delta, least)
		} else {
			var reversed [2]float64
			reversed, ok = shifted(after, before, -delta, least)
			moved = [2]float64{reversed[1], reversed[0]}
		}
		if !ok {
			return node
		}
		sizes := slices.Clone(node.Sizes)
		sizes[index] = moved[0]
		sizes[index+1] = moved[1]
		node.Sizes = sizes
		return node
	})
}

// shifted is the shares of two neighbours, grow and shrink, once by (at least
// 0) moved from shrink to grow, at most the room shrink has above least, where
// it then keeps exactly least; false when nothing moves.
// Upstream: tree.ts:144.
func shifted(grow, shrink, by, least float64) ([2]float64, bool) {
	room := shrink - least
	if by == 0 || room <= 0 {
		return [2]float64{}, false
	}
	// Below the room, shrink - by is above 0: two different numbers never subtract to 0.
	if by >= room {
		return [2]float64{grow + room, least}, true
	}
	return [2]float64{grow + by, shrink - by}, true
}

// KeepPanes is tree with only the panes keep holds (a pane gone from the view,
// a thing removed from a session), tidied; false when none is left.
// Upstream: tree.ts:155.
func KeepPanes(tree PaneNode, keep func(PaneID) bool) (PaneNode, bool) {
	pruned := mapGroups(tree, func(group PaneNode) PaneNode {
		tabs := make([]PaneID, 0, len(group.Tabs))
		for _, tab := range group.Tabs {
			if keep(tab) {
				tabs = append(tabs, tab)
			}
		}
		if len(tabs) == len(group.Tabs) {
			return group
		}
		var active *PaneID
		switch {
		case group.Active != nil && slices.Contains(tabs, *group.Active):
			active = group.Active
		case len(tabs) > 0:
			active = ActivePtr(tabs[0])
		}
		group.Tabs = tabs
		group.Active = active
		return group
	})
	return tidy(pruned)
}

// ParsePaneTree is value as a pane tree, or false when it is not one (a trust
// boundary: JSON from the browser's storage, which another version of the view
// or a person may have written): every group with an id, tabs of strings, an
// active tab among them; every split with a direction and positive shares, one
// per child. Read trees are tidied. value is anything JSON can carry: decoded
// JSON (map[string]any, []any, float64, string, ...), a PaneNode, or raw
// JSON bytes (json.RawMessage / []byte).
// Upstream: tree.ts:170.
func ParsePaneTree(value any) (PaneNode, bool) {
	generic, ok := toGeneric(value)
	if !ok {
		return PaneNode{}, false
	}
	node, ok := parsedNode(generic)
	if !ok {
		return PaneNode{}, false
	}
	groups := GroupsOf(node)
	seenGroups := map[PaneGroupID]bool{}
	for _, group := range groups {
		if seenGroups[group.PaneGroup] {
			return PaneNode{}, false
		}
		seenGroups[group.PaneGroup] = true
	}
	seenPanes := map[PaneID]bool{}
	for _, pane := range PanesOf(node) {
		if seenPanes[pane] {
			return PaneNode{}, false
		}
		seenPanes[pane] = true
	}
	if tidied, ok := tidy(node); ok {
		return tidied, true
	}
	return emptyGroup(), true
}

// toGeneric reads value as generic decoded JSON (the shapes encoding/json
// decodes into any).
func toGeneric(value any) (any, bool) {
	switch v := value.(type) {
	case nil:
		return nil, true
	case map[string]any, []any, string, float64, bool:
		return v, true
	case json.RawMessage:
		return decodeGeneric(v)
	case []byte:
		return decodeGeneric(v)
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, false
	}
	return decodeGeneric(encoded)
}

func decodeGeneric(data []byte) (any, bool) {
	var out any
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, false
	}
	return out, true
}

// parsedNode is one node of value, checked (see ParsePaneTree).
// Upstream: tree.ts:181.
func parsedNode(value any) (PaneNode, bool) {
	node, ok := value.(map[string]any)
	if !ok {
		return PaneNode{}, false
	}
	switch node["kind"] {
	case "group":
		paneGroup, isText := node["paneGroup"].(string)
		list, isList := node["tabs"].([]any)
		if !isText || !isList {
			return PaneNode{}, false
		}
		tabs := make([]PaneID, 0, len(list))
		for _, entry := range list {
			text, isTab := entry.(string)
			if !isTab {
				return PaneNode{}, false
			}
			tabs = append(tabs, PaneID(text))
		}
		var shown *PaneID
		if active, isActive := node["active"].(string); isActive && slices.Contains(tabs, PaneID(active)) {
			shown = ActivePtr(PaneID(active))
		} else if len(tabs) > 0 {
			shown = ActivePtr(tabs[0])
		}
		return PaneNode{Kind: KindGroup, PaneGroup: PaneGroupID(paneGroup), Tabs: tabs, Active: shown}, true
	case "split":
		direction, _ := node["direction"].(string)
		children, isChildren := node["children"].([]any)
		sizes, isSizes := node["sizes"].([]any)
		if (direction != "row" && direction != "column") || !isChildren || !isSizes {
			return PaneNode{}, false
		}
		if len(children) != len(sizes) {
			return PaneNode{}, false
		}
		shares := make([]float64, 0, len(sizes))
		for _, entry := range sizes {
			size, isNumber := entry.(float64)
			if !isNumber || !(size > 0) {
				return PaneNode{}, false
			}
			shares = append(shares, size)
		}
		parsed := make([]PaneNode, 0, len(children))
		for _, child := range children {
			next, isNode := parsedNode(child)
			if !isNode {
				return PaneNode{}, false
			}
			parsed = append(parsed, next)
		}
		return PaneNode{Kind: KindSplit, Direction: Direction(direction), Children: parsed, Sizes: normalized(shares)}, true
	}
	return PaneNode{}, false
}

// mapGroups is tree with change applied to every group.
// Upstream: tree.ts:211.
func mapGroups(tree PaneNode, change func(PaneNode) PaneNode) PaneNode {
	if tree.Kind == KindGroup {
		return change(tree)
	}
	children := make([]PaneNode, len(tree.Children))
	for index, child := range tree.Children {
		children[index] = mapGroups(child, change)
	}
	tree.Children = children
	return tree
}

// atPath is tree with change applied to the node at path (child indexes from
// the root).
// Upstream: tree.ts:217.
func atPath(tree PaneNode, path []int, change func(PaneNode) PaneNode) PaneNode {
	if len(path) == 0 {
		return change(tree)
	}
	first, rest := path[0], path[1:]
	if tree.Kind != KindSplit || first < 0 || first >= len(tree.Children) {
		return tree
	}
	children := make([]PaneNode, len(tree.Children))
	for index, child := range tree.Children {
		if index == first {
			children[index] = atPath(child, rest, change)
		} else {
			children[index] = child
		}
	}
	tree.Children = children
	return tree
}

// hasGroup reports whether tree holds a group with id group.
func hasGroup(tree PaneNode, group PaneGroupID) bool {
	for _, each := range GroupsOf(tree) {
		if each.PaneGroup == group {
			return true
		}
	}
	return false
}

// insertTab is tree with pane inserted into group group at index (clamped),
// active.
// Upstream: tree.ts:226.
func insertTab(tree PaneNode, group PaneGroupID, pane PaneID, index int) PaneNode {
	return mapGroups(tree, func(each PaneNode) PaneNode {
		if each.PaneGroup != group {
			return each
		}
		each.Tabs = slices.Insert(slices.Clone(each.Tabs), max(0, min(index, len(each.Tabs))), pane)
		each.Active = ActivePtr(pane)
		return each
	})
}

// removeTab is tree with pane taken out of its group (the group may be left
// empty: tidy removes it).
// Upstream: tree.ts:236.
func removeTab(tree PaneNode, pane PaneID) PaneNode {
	return mapGroups(tree, func(group PaneNode) PaneNode {
		at := slices.Index(group.Tabs, pane)
		if at == -1 {
			return group
		}
		tabs := make([]PaneID, 0, len(group.Tabs))
		for _, tab := range group.Tabs {
			if tab != pane {
				tabs = append(tabs, tab)
			}
		}
		active := group.Active
		if active != nil && *active == pane {
			switch {
			case at < len(tabs):
				active = ActivePtr(tabs[at])
			case at-1 >= 0 && at-1 < len(tabs):
				active = ActivePtr(tabs[at-1])
			default:
				active = nil
			}
		}
		group.Tabs = tabs
		group.Active = active
		return group
	})
}

// splitGroup is tree with group group replaced by a split of it and a new
// group of pane on the edge side.
// Upstream: tree.ts:253.
func splitGroup(tree PaneNode, group PaneGroupID, pane PaneID, edge PaneEdge) PaneNode {
	added := NewGroup(freshGroupID(tree), []PaneID{pane}, ActivePtr(pane))
	direction := Column
	if edge == EdgeLeft || edge == EdgeRight {
		direction = Row
	}
	before := edge == EdgeLeft || edge == EdgeTop
	mapped := mapGroups(tree, func(each PaneNode) PaneNode {
		if each.PaneGroup != group {
			return each
		}
		children := []PaneNode{each, added}
		if before {
			children = []PaneNode{added, each}
		}
		return NewSplit(direction, children, []float64{0.5, 0.5})
	})
	tidied, _ := tidy(mapped)
	return tidied
}

var groupNumber = regexp.MustCompile(`^g(\d+)$`)

// freshGroupID is a group id tree does not use: `g<n>`, one more than the
// largest such number in it (made here).
// Upstream: tree.ts:271.
func freshGroupID(tree PaneNode) PaneGroupID {
	largest := 0.0
	for _, group := range GroupsOf(tree) {
		if match := groupNumber.FindStringSubmatch(string(group.PaneGroup)); match != nil {
			if number, err := strconv.ParseFloat(match[1], 64); err == nil && number > largest {
				largest = number
			}
		}
	}
	return PaneGroupID("g" + strconv.FormatFloat(largest+1, 'f', -1, 64))
}

// tidy is node tidied: empty groups removed, each giving its share to its
// neighbour before it (else after it), so the panes beyond keep their size; a
// split of one child replaced by it, a child split of the same direction merged
// into its parent (its children taking its share), shares renormalized; false
// when nothing is left.
// Upstream: tree.ts:285.
func tidy(node PaneNode) (PaneNode, bool) {
	if node.Kind == KindGroup {
		if len(node.Tabs) == 0 {
			return PaneNode{}, false
		}
		return node, true
	}
	type part struct {
		node  PaneNode
		share float64
	}
	parts := []part{}
	orphaned := 0.0
	for index, child := range node.Children {
		share := 1 / float64(len(node.Children))
		if index < len(node.Sizes) {
			share = node.Sizes[index]
		}
		kept, ok := tidy(child)
		switch {
		case ok:
			parts = append(parts, part{kept, share + orphaned})
			orphaned = 0
		case len(parts) > 0:
			parts[len(parts)-1].share += share
		default:
			orphaned += share
		}
	}
	children := []PaneNode{}
	sizes := []float64{}
	for _, each := range parts {
		if each.node.Kind == KindSplit && each.node.Direction == node.Direction {
			for at, grandchild := range each.node.Children {
				children = append(children, grandchild)
				inner := 1 / float64(len(each.node.Children))
				if at < len(each.node.Sizes) {
					inner = each.node.Sizes[at]
				}
				sizes = append(sizes, each.share*inner)
			}
			continue
		}
		children = append(children, each.node)
		sizes = append(sizes, each.share)
	}
	switch len(children) {
	case 0:
		return PaneNode{}, false
	case 1:
		return children[0], true
	}
	return PaneNode{Kind: KindSplit, Direction: node.Direction, Children: children, Sizes: normalized(sizes)}, true
}

// normalized is sizes scaled to add up to 1.
// Upstream: tree.ts:310.
func normalized(sizes []float64) []float64 {
	total := 0.0
	for _, size := range sizes {
		total += size
	}
	out := make([]float64, len(sizes))
	for index, size := range sizes {
		out[index] = size / total
	}
	return out
}

// ClosedPanes is what ClosePanes returns: the tree without the closed panes,
// and where the focus goes (Focus nil: no pane is left, or none was focused).
type ClosedPanes struct {
	Tree  PaneNode
	Focus *PaneID
}

// ClosePanes is tree without the panes closed (one, or several from the close
// menu), and where the focus goes: focused when it stays; else the pane its
// group shows next, else the nearest left in the tree's order after it, else
// before it; nil when no pane is left. A host closes so: the tree, then (when
// the focus moved) a replace of its address.
// Upstream: tree.ts:321.
func ClosePanes(tree PaneNode, closed []PaneID, focused *PaneID) ClosedPanes {
	gone := map[PaneID]bool{}
	for _, pane := range closed {
		gone[pane] = true
	}
	next := tree
	for _, pane := range closed {
		next = ClosePane(next, pane)
	}
	if focused == nil || !gone[*focused] {
		return ClosedPanes{Tree: next, Focus: focused}
	}
	if group, ok := GroupOf(tree, *focused); ok {
		for _, each := range GroupsOf(next) {
			if each.PaneGroup == group.PaneGroup && each.Active != nil {
				return ClosedPanes{Tree: next, Focus: each.Active}
			}
		}
	}
	order := PanesOf(tree)
	at := slices.Index(order, *focused)
	for _, pane := range order[at+1:] {
		if !gone[pane] {
			return ClosedPanes{Tree: next, Focus: ActivePtr(pane)}
		}
	}
	for index := at - 1; index >= 0; index-- {
		if !gone[order[index]] {
			return ClosedPanes{Tree: next, Focus: ActivePtr(order[index])}
		}
	}
	return ClosedPanes{Tree: next}
}
