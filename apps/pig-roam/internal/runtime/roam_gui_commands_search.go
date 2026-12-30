package runtime

import (
	"embed"
	"fmt"
)

//go:embed roamgui/commands_search
var p4GUICommandsSearchFS embed.FS

func init() {
	entryTS, files, css, err := EmbedTSDir(p4GUICommandsSearchFS, "roamgui/commands_search")
	if err != nil {
		panic(fmt.Sprintf("roam_gui_commands_search: %v", err))
	}
	RegisterP4GUIPlugin(P4GUIPluginSpec{
		ID:          "gui-commands-search",
		PackageName: "@pig-roam/gui-commands-search",
		Description: "Command menu (Mod+K), keybinding editor, and workspace & session search GUI (upstream commands + search port)",
		EntryTS:     entryTS,
		Files:       files,
		CSS:         css,
	})
}
