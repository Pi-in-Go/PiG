// Package layout ports upstream apps/p4/plugins/layout (the pane grid's
// non-UI modules): plugin names, the message catalog, the pane tree and its
// pure functions (tree.ts), the per-person grid storage (grid-store.ts), the
// pane drag geometry and pointer-follow state machine (pane-drag.ts) and the
// web contract's data types (contract.web.ts).
//
// Out of scope here, as UI that lives in the web shell: pane-layout.tsx,
// pane-splits.tsx, pane-chips.tsx, tab-bar.tsx, web.tsx and the .module.css
// files. The browser-driven cases of upstream test/pane-layout.test.ts (nested
// layouts, tab bar overflow, close menu, viewport form, container queries) and
// the browser case of test/grid-store.test.ts render those components and
// have no Go counterpart; their rules that are plain data (tree edits, drop
// geometry, the stored-grid hold) are covered by this package's tests.
package layout

// PluginName is the layout plugin's declared name (`pi.layout`).
// Upstream: apps/p4/plugins/layout/plugin.ts:7.
const PluginName = "pi.layout"

// PluginID builds a `pi.layout.<short>` identifier.
// Upstream: apps/p4/plugins/layout/plugin.ts:7.
func PluginID(short string) string {
	return PluginName + "." + short
}
