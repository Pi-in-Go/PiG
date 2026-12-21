package runtime

import "embed"

//go:embed p4gui/subagents_ops
var p4GUISubagentsOpsFS embed.FS

func init() {
	entryTS, files, css, err := EmbedTSDir(p4GUISubagentsOpsFS, "p4gui/subagents_ops")
	if err != nil {
		panic("embed p4gui/subagents_ops: " + err.Error())
	}
	RegisterP4GUIPlugin(P4GUIPluginSpec{
		ID:          "gui-subagents-ops",
		PackageName: "@pig-roam/gui-subagents-ops",
		Description: "CSP-strict subagents bar/list/title/card, control apply/restart cards and status, harness open card, environments/machines selector, and host-bridge conformance/session revoke panels.",
		EntryTS:     entryTS,
		Files:       files,
		CSS:         css,
	})
}
