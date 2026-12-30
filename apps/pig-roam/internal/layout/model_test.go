// SPDX-License-Identifier: MIT

package layout

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// paneTreeModel is testdata/pane_tree_model.json: the size of the state space
// and a digest of every transition. The browser's pane tree
// (roamgui/chrome_shell/pane-splits.model.test.mjs) explores the same space in
// the same order and must reach the same digest, so the two cannot drift.
type paneTreeModel struct {
	Depth       int    `json:"depth"`
	States      int    `json:"states"`
	Transitions int    `json:"transitions"`
	SHA256      string `json:"sha256"`
}

// canonTree is a tree as text; shares are written bit for bit.
func canonTree(node PaneNode) string {
	if node.Kind == KindGroup {
		active := "-"
		if node.Active != nil {
			active = string(*node.Active)
		}
		tabs := make([]string, len(node.Tabs))
		for i, tab := range node.Tabs {
			tabs[i] = string(tab)
		}
		return "[" + string(node.PaneGroup) + ":" + strings.Join(tabs, ",") + "|" + active + "]"
	}
	parts := make([]string, len(node.Children))
	for i, child := range node.Children {
		parts[i] = fmt.Sprintf("%016x%s", math.Float64bits(node.Sizes[i]), canonTree(child))
	}
	return string(node.Direction) + "(" + strings.Join(parts, " ") + ")"
}

type splitAt struct {
	path []int
	node PaneNode
}

func splitsAt(node PaneNode, path []int) []splitAt {
	if node.Kind == KindGroup {
		return nil
	}
	out := []splitAt{{path, node}}
	for i, child := range node.Children {
		out = append(out, splitsAt(child, append(slices.Clone(path), i))...)
	}
	return out
}

// malformed says which invariant of a tidy tree does not hold, or "".
func malformed(tree PaneNode) string {
	seen := map[string]bool{}
	for _, group := range GroupsOf(tree) {
		if seen["g "+string(group.PaneGroup)] {
			return "duplicate group"
		}
		seen["g "+string(group.PaneGroup)] = true
		switch {
		case len(group.Tabs) == 0 && (group.Active != nil || tree.Kind != KindGroup):
			return "empty group"
		case len(group.Tabs) > 0 && (group.Active == nil || !slices.Contains(group.Tabs, *group.Active)):
			return "active tab is not in its group"
		}
		for _, tab := range group.Tabs {
			if seen["p "+string(tab)] {
				return "duplicate pane"
			}
			seen["p "+string(tab)] = true
		}
	}
	for _, split := range splitsAt(tree, nil) {
		if len(split.node.Children) < 2 || len(split.node.Children) != len(split.node.Sizes) {
			return "degenerate split"
		}
		sum := 0.0
		for i, size := range split.node.Sizes {
			if !(size > 0) {
				return "share is not positive"
			}
			sum += size
			if child := split.node.Children[i]; child.Kind == KindSplit && child.Direction == split.node.Direction {
				return "unmerged split"
			}
		}
		if math.Abs(sum-1) > 1e-9 {
			return "shares do not sum to 1"
		}
	}
	raw, err := json.Marshal(tree)
	if err != nil {
		return err.Error()
	}
	back, ok := ParsePaneTree(json.RawMessage(raw))
	if !ok || !sameTree(back, tree) {
		return "restore changed the tree"
	}
	return ""
}

func sameTree(a, b PaneNode) bool {
	if a.Kind != b.Kind || a.Direction != b.Direction || a.PaneGroup != b.PaneGroup || len(a.Children) != len(b.Children) || !slices.Equal(a.Tabs, b.Tabs) {
		return false
	}
	if (a.Active == nil) != (b.Active == nil) || a.Active != nil && *a.Active != *b.Active {
		return false
	}
	for i := range a.Children {
		if math.Abs(a.Sizes[i]-b.Sizes[i]) > 1e-9 || !sameTree(a.Children[i], b.Children[i]) {
			return false
		}
	}
	return true
}

type treeStep struct {
	op    string
	tree  PaneNode
	panes []PaneID
}

func treeSteps(tree PaneNode, universe []PaneID) []treeStep {
	var out []treeStep
	open := PanesOf(tree)
	without := func(pane PaneID) []PaneID {
		return slices.DeleteFunc(slices.Clone(open), func(each PaneID) bool { return each == pane })
	}
	for _, p := range universe {
		if !slices.Contains(open, p) {
			more := append(slices.Clone(open), p)
			out = append(out, treeStep{"open " + string(p), OpenPane(tree, p), more})
			for _, a := range open {
				out = append(out, treeStep{fmt.Sprintf("open %s beside %s", p, a), OpenPane(tree, p, a), more})
			}
			continue
		}
		out = append(out,
			treeStep{"activate " + string(p), ActivatePane(tree, p), open},
			treeStep{"close " + string(p), ClosePane(tree, p), without(p)})
		for _, g := range GroupsOf(tree) {
			for i := 0; i <= len(g.Tabs); i++ {
				out = append(out, treeStep{fmt.Sprintf("move %s %s %d", p, g.PaneGroup, i), MovePane(tree, p, g.PaneGroup, i), open})
			}
			for _, e := range []PaneEdge{EdgeLeft, EdgeRight, EdgeTop, EdgeBottom} {
				out = append(out, treeStep{fmt.Sprintf("split %s %s %s", p, g.PaneGroup, e), SplitPane(tree, p, g.PaneGroup, e), open})
			}
		}
	}
	for _, split := range splitsAt(tree, nil) {
		names := make([]string, len(split.path))
		for i, at := range split.path {
			names[i] = strconv.Itoa(at)
		}
		for i := 0; i+1 < len(split.node.Sizes); i++ {
			for _, d := range []float64{-0.5, -0.05, 0.05, 0.5} {
				op := fmt.Sprintf("resize %s/%d %s", strings.Join(names, "."), i, strconv.FormatFloat(d, 'g', -1, 64))
				out = append(out, treeStep{op, ResizeSplit(tree, split.path, i, d), open})
			}
		}
	}
	return out
}

// TestPaneTreeModel drives the shipped tree functions through every sequence
// of open, close, activate, move, split and resize up to the recorded depth.
func TestPaneTreeModel(t *testing.T) {
	raw, err := os.ReadFile("testdata/pane_tree_model.json")
	if err != nil {
		t.Fatal(err)
	}
	var want paneTreeModel
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	universe := []PaneID{paneA, paneB, paneC}
	name := func(pane *PaneID) string {
		if pane == nil {
			return "-"
		}
		return string(*pane)
	}
	start := PaneTree(universe)
	seen := map[string]bool{canonTree(start): true}
	frontier := []PaneNode{start}
	digest := sha256.New()
	transitions := 0
	for range want.Depth {
		var next []PaneNode
		for _, tree := range frontier {
			before := canonTree(tree)
			open := PanesOf(tree)
			focuses := []*PaneID{nil}
			for _, p := range open {
				focuses = append(focuses, ActivePtr(p))
			}
			for _, focused := range focuses {
				for _, p := range open {
					closed := ClosePanes(tree, []PaneID{p}, focused)
					left := PanesOf(closed.Tree)
					ok := closed.Focus == focused
					if focused != nil && *focused == p {
						ok = closed.Focus == nil && len(left) == 0 || closed.Focus != nil && slices.Contains(left, *closed.Focus)
					}
					if !ok {
						t.Fatalf("focus %s -> %s after close %s: %s", name(focused), name(closed.Focus), p, before)
					}
					fmt.Fprintf(digest, "focus %s %s %s\n", name(focused), p, name(closed.Focus))
				}
			}
			for _, step := range treeSteps(tree, universe) {
				transitions++
				key := canonTree(step.tree)
				fmt.Fprintf(digest, "%s %s\n", step.op, key)
				if canonTree(tree) != before {
					t.Fatalf("%s changed its argument %s", step.op, before)
				}
				got, panes := PanesOf(step.tree), slices.Clone(step.panes)
				slices.Sort(got)
				slices.Sort(panes)
				if !slices.Equal(got, panes) {
					t.Fatalf("%s lost a pane: %s -> %s", step.op, before, key)
				}
				if seen[key] {
					continue
				}
				if why := malformed(step.tree); why != "" {
					t.Fatalf("%s after %s: %s -> %s", why, step.op, before, key)
				}
				seen[key] = true
				next = append(next, step.tree)
			}
		}
		frontier = next
	}
	got := paneTreeModel{want.Depth, len(seen), transitions, hex.EncodeToString(digest.Sum(nil))}
	t.Logf("pane tree: %d states, %d transitions, depth %d", got.States, got.Transitions, got.Depth)
	if got != want {
		t.Fatalf("pane tree model = %+v, want %+v", got, want)
	}
}
