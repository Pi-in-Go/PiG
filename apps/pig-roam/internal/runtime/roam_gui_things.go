package runtime

import (
	"embed"
	"fmt"
)

//go:embed roamgui/things
var p4GUIThingsFS embed.FS

func init() {
	entryTS, files, css, err := EmbedTSDir(p4GUIThingsFS, "roamgui/things")
	if err != nil {
		panic(fmt.Sprintf("embed roamgui/things: %v", err))
	}
	RegisterP4GUIPlugin(P4GUIPluginSpec{
		ID:          "gui-things",
		PackageName: "@pig-roam/gui-things",
		Description: "CSP-strict DOM views ported from upstream apps/p4/plugins/things",
		EntryTS:     entryTS,
		Files:       files,
		CSS:         css,
	})
}
