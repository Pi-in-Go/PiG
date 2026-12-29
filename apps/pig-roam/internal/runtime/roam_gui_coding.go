package runtime

import "embed"

//go:embed roamgui/coding
var p4GUICodingFS embed.FS

func init() {
	entryTS, files, css, err := EmbedTSDir(p4GUICodingFS, "roamgui/coding")
	if err != nil {
		panic("embed roamgui/coding: " + err.Error())
	}
	RegisterP4GUIPlugin(P4GUIPluginSpec{
		ID:          "gui-coding",
		PackageName: "@pig-roam/gui-coding",
		Description: "Ported Coding App GUI views (frame, headers, rail, dialogs, place picker, start composer, session area/strip/things/here, settings route).",
		EntryTS:     entryTS,
		Files:       files,
		CSS:         css,
	})
}
