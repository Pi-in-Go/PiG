package runtime

import (
	"embed"
	"fmt"
)

//go:embed p4gui/things
var p4GUIThingsFS embed.FS

func init() {
	entryTS, files, css, err := EmbedTSDir(p4GUIThingsFS, "p4gui/things")
	if err != nil {
		panic(fmt.Sprintf("embed p4gui/things: %v", err))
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
