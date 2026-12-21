package layout

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
)

// Mirrors apps/p4/plugins/layout/test/tree.test.ts.

const (
	paneTranscript PaneID = "transcript"
	paneNotes      PaneID = "notes"
	paneCanvas     PaneID = "canvas"
	paneFiles      PaneID = "files"
	paneP1         PaneID = "p1"

	paneA PaneID = "a"
	paneB PaneID = "b"
	paneC PaneID = "c"
	paneD PaneID = "d"
	paneE PaneID = "e"
	paneF PaneID = "f"
	paneG PaneID = "g"
	paneH PaneID = "h"

	groupG1 PaneGroupID = "g1"
	groupG2 PaneGroupID = "g2"
	groupG3 PaneGroupID = "g3"
)

func twoGroupsTree() PaneNode {
	return NewSplit(
		Row,
		[]PaneNode{
			NewGroup(groupG1, []PaneID{paneTranscript}, ActivePtr(paneTranscript)),
			NewGroup(groupG2, []PaneID{paneNotes, paneCanvas}, ActivePtr(paneCanvas)),
		},
		[]float64{0.5, 0.5},
	)
}

func formatSizes2(sizes []float64) string {
	parts := make([]string, len(sizes))
	for i, s := range sizes {
		parts[i] = fmt.Sprintf("%.2f", s)
	}
	return strings.Join(parts, ",")
}

func roundTripJSON(t *testing.T, v any) any {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return out
}

func TestOpening(t *testing.T) {
	t.Run("splits a new group off to the right of the anchor's when there is no other group", func(t *testing.T) {
		tree := OpenPane(PaneTree([]PaneID{paneTranscript}), paneNotes, paneTranscript)
		want := NewSplit(
			Row,
			[]PaneNode{
				NewGroup(groupG1, []PaneID{paneTranscript}, ActivePtr(paneTranscript)),
				NewGroup(groupG2, []PaneID{paneNotes}, ActivePtr(paneNotes)),
			},
			[]float64{0.5, 0.5},
		)
		if !reflect.DeepEqual(tree, want) {
			t.Fatalf("got %+v, want %+v", tree, want)
		}
	})

	t.Run("adds to the group beside the anchor, active; an open pane is only activated", func(t *testing.T) {
		two := twoGroupsTree()
		tree := OpenPane(two, paneFiles, paneTranscript)
		got, ok := GroupOf(tree, paneFiles)
		if !ok {
			t.Fatalf("expected group for files")
		}
		want := NewGroup(groupG2, []PaneID{paneNotes, paneCanvas, paneFiles}, ActivePtr(paneFiles))
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}

		activated := OpenPane(two, paneNotes, paneTranscript)
		gNotes, ok := GroupOf(activated, paneNotes)
		if !ok || gNotes.Active == nil || *gNotes.Active != paneNotes {
			t.Fatalf("expected notes active, got %+v", gNotes)
		}
		if !reflect.DeepEqual(PanesOf(activated), PanesOf(two)) {
			t.Fatalf("panes changed: got %v, want %v", PanesOf(activated), PanesOf(two))
		}
	})

	t.Run("adds to first group when no anchor is given", func(t *testing.T) {
		tree := OpenPane(PaneTree([]PaneID{paneA}), paneB)
		want := NewGroup(groupG1, []PaneID{paneA, paneB}, ActivePtr(paneB))
		if !reflect.DeepEqual(tree, want) {
			t.Fatalf("got %+v, want %+v", tree, want)
		}
	})
}

func TestMoving(t *testing.T) {
	t.Run("reorders within a group, counting the index in the tabs before the move", func(t *testing.T) {
		two := twoGroupsTree()
		tree := MovePane(two, paneCanvas, groupG2, 0)
		g, _ := GroupOf(tree, paneCanvas)
		if !reflect.DeepEqual(g.Tabs, []PaneID{paneCanvas, paneNotes}) {
			t.Fatalf("tabs = %v, want [canvas notes]", g.Tabs)
		}
		tree2 := MovePane(tree, paneCanvas, groupG2, 2)
		g2, _ := GroupOf(tree2, paneCanvas)
		if !reflect.DeepEqual(g2.Tabs, []PaneID{paneNotes, paneCanvas}) {
			t.Fatalf("tabs = %v, want [notes canvas]", g2.Tabs)
		}
	})

	t.Run("moves into another group at the index, active there; a group left empty collapses", func(t *testing.T) {
		two := twoGroupsTree()
		tree := MovePane(two, paneNotes, groupG1, 1)
		gNotes, _ := GroupOf(tree, paneNotes)
		wantNotes := NewGroup(groupG1, []PaneID{paneTranscript, paneNotes}, ActivePtr(paneNotes))
		if !reflect.DeepEqual(gNotes, wantNotes) {
			t.Fatalf("got %+v, want %+v", gNotes, wantNotes)
		}
		gCanvas, _ := GroupOf(tree, paneCanvas)
		if gCanvas.Active == nil || *gCanvas.Active != paneCanvas {
			t.Fatalf("expected canvas active in g2, got %+v", gCanvas)
		}

		collapsed := MovePane(tree, paneCanvas, groupG1, 0)
		wantCollapsed := NewGroup(groupG1, []PaneID{paneCanvas, paneTranscript, paneNotes}, ActivePtr(paneCanvas))
		if !reflect.DeepEqual(collapsed, wantCollapsed) {
			t.Fatalf("collapsed = %+v, want %+v", collapsed, wantCollapsed)
		}
	})
}

func TestSplitting(t *testing.T) {
	t.Run("splits a group at each edge: left and right in a row, top and bottom in a column", func(t *testing.T) {
		cases := []struct {
			edge      PaneEdge
			direction Direction
			first     PaneID
		}{
			{EdgeLeft, Row, paneNotes},
			{EdgeRight, Row, paneCanvas},
			{EdgeTop, Column, paneNotes},
			{EdgeBottom, Column, paneCanvas},
		}
		for _, tc := range cases {
			tree := SplitPane(PaneTree([]PaneID{paneCanvas, paneNotes}), paneNotes, groupG1, tc.edge)
			if tree.Kind != KindSplit {
				t.Fatalf("%s: expected split, got %s", tc.edge, tree.Kind)
			}
			if tree.Direction != tc.direction {
				t.Fatalf("%s: direction = %s, want %s", tc.edge, tree.Direction, tc.direction)
			}
			if PanesOf(tree)[0] != tc.first {
				t.Fatalf("%s: first pane = %s, want %s", tc.edge, PanesOf(tree)[0], tc.first)
			}
			if !reflect.DeepEqual(tree.Sizes, []float64{0.5, 0.5}) {
				t.Fatalf("%s: sizes = %v, want [0.5 0.5]", tc.edge, tree.Sizes)
			}
		}
	})

	t.Run("merges a split of the row's direction into the row, the split group's share halved", func(t *testing.T) {
		tree := SplitPane(twoGroupsTree(), paneNotes, groupG2, EdgeRight)
		if tree.Kind != KindSplit {
			t.Fatalf("expected split, got %s", tree.Kind)
		}
		groups := GroupsOf(tree)
		var tabs [][]PaneID
		for _, g := range groups {
			tabs = append(tabs, g.Tabs)
		}
		wantTabs := [][]PaneID{{paneTranscript}, {paneCanvas}, {paneNotes}}
		if !reflect.DeepEqual(tabs, wantTabs) {
			t.Fatalf("tabs = %v, want %v", tabs, wantTabs)
		}
		if !reflect.DeepEqual(tree.Sizes, []float64{0.5, 0.25, 0.25}) {
			t.Fatalf("sizes = %v, want [0.5 0.25 0.25]", tree.Sizes)
		}
	})

	t.Run("leaves the tree when the pane is its group's only tab, split onto itself", func(t *testing.T) {
		two := twoGroupsTree()
		got := SplitPane(two, paneTranscript, groupG1, EdgeRight)
		if !reflect.DeepEqual(got, two) {
			t.Fatalf("expected unchanged tree: got %+v, want %+v", got, two)
		}
	})

	t.Run("collapses the pane's old group when it leaves it empty", func(t *testing.T) {
		tree := SplitPane(twoGroupsTree(), paneTranscript, groupG2, EdgeBottom)
		want := NewSplit(
			Column,
			[]PaneNode{
				NewGroup(groupG2, []PaneID{paneNotes, paneCanvas}, ActivePtr(paneCanvas)),
				NewGroup(groupG3, []PaneID{paneTranscript}, ActivePtr(paneTranscript)),
			},
			[]float64{0.5, 0.5},
		)
		if !reflect.DeepEqual(tree, want) {
			t.Fatalf("got %+v, want %+v", tree, want)
		}
	})
}

func TestClosing(t *testing.T) {
	t.Run("activates the tab after the closed one, else the one before", func(t *testing.T) {
		three := PaneTree([]PaneID{paneA, paneB, paneC})
		threeB := three
		threeB.Active = ActivePtr(paneB)
		gAfter, _ := GroupOf(ClosePane(threeB, paneB), paneA)
		if gAfter.Active == nil || *gAfter.Active != paneC {
			t.Fatalf("active after closing B = %v, want C", gAfter.Active)
		}

		threeC := three
		threeC.Active = ActivePtr(paneC)
		gBefore, _ := GroupOf(ClosePane(threeC, paneC), paneA)
		if gBefore.Active == nil || *gBefore.Active != paneB {
			t.Fatalf("active after closing C = %v, want B", gBefore.Active)
		}
	})

	t.Run("collapses an empty group and the split it leaves with one child", func(t *testing.T) {
		tree := ClosePane(ClosePane(twoGroupsTree(), paneNotes), paneCanvas)
		want := NewGroup(groupG1, []PaneID{paneTranscript}, ActivePtr(paneTranscript))
		if !reflect.DeepEqual(tree, want) {
			t.Fatalf("got %+v, want %+v", tree, want)
		}
	})

	t.Run("keeps one empty group when the last pane closes", func(t *testing.T) {
		got := ClosePane(PaneTree([]PaneID{paneA}), paneA)
		want := NewGroup(groupG1, nil, nil)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})
}

func TestResizing(t *testing.T) {
	t.Run("moves the divider by the share, the two beside it changing", func(t *testing.T) {
		tree := ResizeSplit(twoGroupsTree(), nil, 0, 0.2)
		if tree.Kind != KindSplit || formatSizes2(tree.Sizes) != "0.70,0.30" {
			t.Fatalf("sizes = %v, want 0.70,0.30", tree.Sizes)
		}
	})

	t.Run("clamps each side to the smallest share", func(t *testing.T) {
		for _, delta := range []float64{5, -5} {
			tree := ResizeSplit(twoGroupsTree(), nil, 0, delta)
			if tree.Kind != KindSplit {
				t.Fatalf("expected split")
			}
			minSize := math.Min(tree.Sizes[0], tree.Sizes[1])
			if minSize < MinShare-1e-9 {
				t.Fatalf("delta=%v: minSize=%v < MinShare", delta, minSize)
			}
			if math.Abs(tree.Sizes[0]+tree.Sizes[1]-1) >= 1e-9 {
				t.Fatalf("delta=%v: sizes sum = %v", delta, tree.Sizes[0]+tree.Sizes[1])
			}
		}
	})

	// Astra's round-2 probe: a share far smaller than its neighbour's, which subtracting rounded to 0.
	t.Run("keeps a tiny share beside a large one in a split of 56, so the resized tree reads back", func(t *testing.T) {
		panes := make([]PaneID, 56)
		for i := range panes {
			panes[i] = PaneID(fmt.Sprintf("p%d", i))
		}
		tree := SplitPane(PaneTree(panes), paneP1, groupG1, EdgeRight)
		for _, p := range panes[2:] {
			tree = SplitPane(tree, p, groupG2, EdgeRight)
		}
		if tree.Kind != KindSplit {
			t.Fatalf("expected split")
		}
		if !(tree.Sizes[1] < 1e-15) {
			t.Fatalf("expected one side tiny, got %g", tree.Sizes[1])
		}
		if _, ok := ParsePaneTree(tree); !ok {
			t.Fatalf("expected tree to parse")
		}
		for _, delta := range []float64{0.01, -0.01, 5, -5} {
			resized := ResizeSplit(tree, nil, 0, delta)
			if resized.Kind != KindSplit {
				t.Fatalf("still a split")
			}
			if !(resized.Sizes[1] >= tree.Sizes[1]) {
				t.Fatalf("%v: sizes[1]=%g < %g", delta, resized.Sizes[1], tree.Sizes[1])
			}
			if _, ok := ParsePaneTree(roundTripJSON(t, resized)); !ok {
				t.Fatalf("%v: failed to read back", delta)
			}
		}
	})

	// Astra's round-2 control: every divider of eight, both ways, small and large moves.
	t.Run("moves every divider of a split of eight within the floor, keeping the pair's sum and reading back", func(t *testing.T) {
		tree := PaneTree([]PaneID{paneA, paneB, paneC, paneD, paneE, paneF, paneG, paneH})
		for _, p := range []PaneID{paneB, paneC, paneD, paneE, paneF, paneG, paneH} {
			tree = SplitPane(tree, p, groupG1, EdgeRight)
		}
		if tree.Kind != KindSplit {
			t.Fatalf("expected split")
		}
		for index := 0; index+1 < len(tree.Sizes); index++ {
			for _, delta := range []float64{-100, -1, -0.01, 0, 0.01, 1, 100} {
				resized := ResizeSplit(tree, nil, index, delta)
				if resized.Kind != KindSplit {
					t.Fatalf("still a split")
				}
				if _, ok := ParsePaneTree(roundTripJSON(t, resized)); !ok {
					t.Fatalf("index=%d delta=%v: failed to read back", index, delta)
				}
				floor := math.Min(MinShare, math.Min(tree.Sizes[index], tree.Sizes[index+1]))
				before, after := resized.Sizes[index], resized.Sizes[index+1]
				if before < floor-1e-14 || after < floor-1e-14 {
					t.Fatalf("index=%d delta=%v: before=%g after=%g floor=%g", index, delta, before, after, floor)
				}
				sum := tree.Sizes[index] + tree.Sizes[index+1]
				if math.Abs(before+after-sum) >= 1e-14 {
					t.Fatalf("index=%d delta=%v: sum drift %g vs %g", index, delta, before+after, sum)
				}
			}
		}
	})

	// Astra's round-1 probe.
	t.Run("keeps every share above 0 in a split of six, so the resized tree reads back", func(t *testing.T) {
		tree := PaneTree([]PaneID{paneA, paneB, paneC, paneD, paneE, paneF})
		for _, p := range []PaneID{paneB, paneC, paneD, paneE, paneF} {
			tree = SplitPane(tree, p, groupG1, EdgeRight)
		}
		if tree.Kind != KindSplit {
			t.Fatalf("expected split")
		}
		if !(tree.Sizes[0]+tree.Sizes[1] < 2*MinShare) {
			t.Fatalf("expected first two < 2*MinShare, got %g + %g", tree.Sizes[0], tree.Sizes[1])
		}
		for _, delta := range []float64{0.01, -0.01, 5, -5} {
			resized := ResizeSplit(tree, nil, 0, delta)
			if resized.Kind != KindSplit {
				t.Fatalf("still a split")
			}
			least := math.Min(tree.Sizes[0], tree.Sizes[1])
			if math.Min(resized.Sizes[0], resized.Sizes[1]) < least-1e-12 {
				t.Fatalf("%v: sizes=%v", delta, resized.Sizes)
			}
			parsed, ok := ParsePaneTree(roundTripJSON(t, resized))
			if !ok || !reflect.DeepEqual(parsed, resized) {
				t.Fatalf("%v: round-trip mismatch: ok=%v parsed=%+v resized=%+v", delta, ok, parsed, resized)
			}
		}
	})

	t.Run("resizes a nested split by its path", func(t *testing.T) {
		nested := SplitPane(twoGroupsTree(), paneNotes, groupG2, EdgeBottom)
		tree := ResizeSplit(nested, []int{1}, 0, -0.1)
		if tree.Kind != KindSplit {
			t.Fatalf("expected split")
		}
		inner := tree.Children[1]
		if inner.Kind != KindSplit || formatSizes2(inner.Sizes) != "0.40,0.60" {
			t.Fatalf("inner = %+v, want 0.40,0.60", inner)
		}
	})
}

func TestKeepingAndReading(t *testing.T) {
	t.Run("keeps only the panes the app still has, tidied; false when none is left", func(t *testing.T) {
		two := twoGroupsTree()
		kept, ok := KeepPanes(two, func(p PaneID) bool { return p != paneNotes && p != paneCanvas })
		want := NewGroup(groupG1, []PaneID{paneTranscript}, ActivePtr(paneTranscript))
		if !ok || !reflect.DeepEqual(kept, want) {
			t.Fatalf("got (%+v, %v), want (%+v, true)", kept, ok, want)
		}
		if _, ok := KeepPanes(two, func(PaneID) bool { return false }); ok {
			t.Fatalf("expected false when none is left")
		}
		kept2, ok := KeepPanes(two, func(p PaneID) bool { return p != paneCanvas })
		if !ok {
			t.Fatalf("expected tree")
		}
		gNotes, _ := GroupOf(kept2, paneNotes)
		if gNotes.Active == nil || *gNotes.Active != paneNotes {
			t.Fatalf("expected notes active, got %+v", gNotes)
		}
	})

	t.Run("reads a tree from JSON, refusing what is not one", func(t *testing.T) {
		two := twoGroupsTree()
		parsed, ok := ParsePaneTree(roundTripJSON(t, two))
		if !ok || !reflect.DeepEqual(parsed, two) {
			t.Fatalf("round-trip failed: ok=%v parsed=%+v", ok, parsed)
		}

		badInputs := []any{
			map[string]any{"kind": "split", "direction": "diagonal", "children": []any{}, "sizes": []any{}},
			map[string]any{"kind": "group", "paneGroup": "g1", "tabs": []any{1.0}, "active": nil},
			map[string]any{
				"kind":      "split",
				"direction": "row",
				"children":  []any{roundTripJSON(t, two.Children[0]), roundTripJSON(t, two.Children[1])},
				"sizes":     []any{1.0},
			},
			"tree",
			// Duplicate group id and panes.
			map[string]any{
				"kind":      "split",
				"direction": "row",
				"children":  []any{roundTripJSON(t, two.Children[1]), roundTripJSON(t, two.Children[1])},
				"sizes":     []any{0.5, 0.5},
			},
			// Duplicate pane across distinct group ids.
			map[string]any{
				"kind":      "split",
				"direction": "row",
				"children": []any{
					map[string]any{"kind": "group", "paneGroup": "g1", "tabs": []any{"a"}, "active": "a"},
					map[string]any{"kind": "group", "paneGroup": "g2", "tabs": []any{"a"}, "active": "a"},
				},
				"sizes": []any{0.5, 0.5},
			},
		}
		for i, input := range badInputs {
			if _, ok := ParsePaneTree(input); ok {
				t.Fatalf("bad input #%d unexpectedly parsed: %#v", i, input)
			}
		}

		// An active tab that is none of the tabs: the first is active.
		fixed, ok := ParsePaneTree(map[string]any{
			"kind":      "group",
			"paneGroup": "g1",
			"tabs":      []any{"a"},
			"active":    "z",
		})
		if !ok {
			t.Fatalf("expected valid group")
		}
		gA, _ := GroupOf(fixed, paneA)
		if gA.Active == nil || *gA.Active != paneA {
			t.Fatalf("expected active 'a', got %+v", gA)
		}
	})
}

func TestClosePanes(t *testing.T) {
	tree := NewSplit(
		Row,
		[]PaneNode{
			NewGroup(groupG1, []PaneID{paneA, paneB, paneC}, ActivePtr(paneB)),
			NewGroup(groupG2, []PaneID{paneD}, ActivePtr(paneD)),
		},
		[]float64{0.5, 0.5},
	)

	t.Run("keeps the focus when it stays", func(t *testing.T) {
		res := ClosePanes(tree, []PaneID{paneC}, ActivePtr(paneD))
		if res.Focus == nil || *res.Focus != paneD {
			t.Fatalf("focus = %v, want D", res.Focus)
		}
	})

	t.Run("moves the focus to the pane its group shows next, else the nearest left after it, else before", func(t *testing.T) {
		r1 := ClosePanes(tree, []PaneID{paneB}, ActivePtr(paneB))
		if r1.Focus == nil || *r1.Focus != paneC {
			t.Fatalf("closing B: focus = %v, want C", r1.Focus)
		}
		r2 := ClosePanes(tree, []PaneID{paneA, paneB, paneC}, ActivePtr(paneB))
		if r2.Focus == nil || *r2.Focus != paneD {
			t.Fatalf("closing A,B,C: focus = %v, want D", r2.Focus)
		}
		r3 := ClosePanes(tree, []PaneID{paneD}, ActivePtr(paneD))
		if r3.Focus == nil || *r3.Focus != paneC {
			t.Fatalf("closing D: focus = %v, want C", r3.Focus)
		}
		r4 := ClosePanes(tree, []PaneID{paneA, paneB, paneC, paneD}, ActivePtr(paneA))
		if r4.Focus != nil {
			t.Fatalf("closing all: focus = %v, want nil", *r4.Focus)
		}
	})
}
