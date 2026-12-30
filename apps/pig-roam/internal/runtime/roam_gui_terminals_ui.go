package runtime

import "embed"

//go:embed roamgui/terminals_ui
var p4GUITerminalsUIFS embed.FS

func init() {
	entryTS, files, css, err := EmbedTSDir(p4GUITerminalsUIFS, "roamgui/terminals_ui")
	if err != nil {
		panic("embed roamgui/terminals_ui: " + err.Error())
	}
	RegisterP4GUIPlugin(P4GUIPluginSpec{
		ID:          "gui-terminals-ui",
		PackageName: "@pig-roam/gui-terminals-ui",
		Description: "Interactive CSP-strict terminal pane, switcher, touch key-row, machine terminals overview, and terminal tool cards backed by server-side libghostty-vt JSON cell stream.",
		EntryTS:     entryTS,
		Files:       files,
		CSS:         css,
	})
}
