package runtime

import (
	"embed"
	"fmt"
)

//go:embed roamgui/sessions_notes_tools
var p4GUISessionsNotesToolsFS embed.FS

func init() {
	entryTS, files, css, err := EmbedTSDir(p4GUISessionsNotesToolsFS, "roamgui/sessions_notes_tools")
	if err != nil {
		panic(fmt.Sprintf("embed roamgui/sessions_notes_tools: %v", err))
	}
	RegisterP4GUIPlugin(P4GUIPluginSpec{
		ID:          "gui-sessions-notes-tools",
		PackageName: "@pig-roam/gui-sessions-notes-tools",
		Description: "CSP-strict DOM views ported from upstream apps/p4/plugins/{sessions,notes,tools}",
		EntryTS:     entryTS,
		Files:       files,
		CSS:         css,
	})
}
