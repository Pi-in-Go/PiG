package runtime

import (
	"embed"
	"fmt"
)

//go:embed p4gui/debug_context
var p4GUIDebugContextFS embed.FS

func init() {
	entryTS, files, css, err := EmbedTSDir(p4GUIDebugContextFS, "p4gui/debug_context")
	if err != nil {
		panic(fmt.Sprintf("p4_gui_debug_context: %v", err))
	}
	RegisterP4GUIPlugin(P4GUIPluginSpec{
		ID:          "gui-debug-context",
		PackageName: "@pig-roam/gui-debug-context",
		Description: "Session debug info, system resources, logs tail, context prompt-sources/permissions inspector, and model/tools capability matrix GUI",
		EntryTS:     entryTS,
		Files:       files,
		CSS:         css,
	})
}
