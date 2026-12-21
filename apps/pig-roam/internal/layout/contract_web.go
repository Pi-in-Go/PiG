package layout

// The layout plugin's contract for web facets (`@earendil-works/p4/v1/web/layout`):
// the PaneLayout component token and its non-UI data types. UI rendering lives
// in the web shell; Go holds the token name and structured contract types.
//
// Upstream: apps/p4/plugins/layout/contract.web.ts.

// PaneLayoutComponentID is the web component token offered by the layout plugin
// (`pi.layout.panes`).
// Upstream: apps/p4/plugins/layout/contract.web.ts:81.
const PaneLayoutComponentID = PluginName + ".panes"

// PaneDropEdge is where on a group something from outside the layout is
// dropped: one of the four PaneEdge sides, or its center.
// Upstream: apps/p4/plugins/layout/contract.web.ts:56 (`PaneEdge | "center"`).
type PaneDropEdge string

const (
	DropEdgeLeft   PaneDropEdge = PaneDropEdge(EdgeLeft)
	DropEdgeRight  PaneDropEdge = PaneDropEdge(EdgeRight)
	DropEdgeTop    PaneDropEdge = PaneDropEdge(EdgeTop)
	DropEdgeBottom PaneDropEdge = PaneDropEdge(EdgeBottom)
	DropEdgeCenter PaneDropEdge = "center"
)

// Pane describes a pane's non-UI metadata as passed to PaneLayout: its id (as
// the tree names it), its tab's title and optional icon name, whether the
// person may close it, whether it is unseen, and whether it carries a header.
// Upstream: apps/p4/plugins/layout/contract.web.ts:44-52.
type Pane struct {
	Pane      PaneID `json:"pane"`
	Title     string `json:"title"`
	Icon      string `json:"icon,omitempty"`
	Closable  bool   `json:"closable"`
	Unseen    bool   `json:"unseen,omitempty"`
	HasHeader bool   `json:"hasHeader,omitempty"`
}

// PaneDropAt is where on a group something from outside the layout is dropped:
// the group's body at an edge, or its middle.
// Upstream: apps/p4/plugins/layout/contract.web.ts:56.
type PaneDropAt struct {
	PaneGroup PaneGroupID  `json:"paneGroup"`
	Edge      PaneDropEdge `json:"edge"`
}

// PaneLayoutProps is the non-UI contract surface of PaneLayout: the host's
// panes, the tree, focus/change/close callbacks, and optional outside-drop
// callback.
// Upstream: apps/p4/plugins/layout/contract.web.ts:66-74.
type PaneLayoutProps struct {
	Panes          []Pane
	Tree           PaneNode
	OnChange       func(tree PaneNode)
	Focused        *PaneID
	OnFocus        func(pane PaneID)
	OnClose        func(panes []PaneID)
	OnExternalDrop func(at PaneDropAt, drop PaneDrop)
}
