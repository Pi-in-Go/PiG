package runtime

import (
	"embed"
	"fmt"
)

//go:embed roamgui/docs_canvas
var p4GUIDocsCanvasFS embed.FS

func init() {
	entryTS, files, css, err := EmbedTSDir(p4GUIDocsCanvasFS, "roamgui/docs_canvas")
	if err != nil {
		panic(fmt.Sprintf("roam_gui_docs_canvas: %v", err))
	}
	RegisterP4GUIPlugin(P4GUIPluginSpec{
		ID:          "gui-docs-canvas",
		PackageName: "@pig-roam/gui-docs-canvas",
		Description: "Docs & Markdown document viewer, declarative canvas widgets, and sandboxed HTML widget frame GUI",
		EntryTS:     entryTS,
		Files:       files,
		CSS:         css,
	})
}
