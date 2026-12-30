package runtime

import "embed"

//go:embed roamgui/files_prompt
var p4GUIFilesPromptFS embed.FS

func init() {
	entryTS, files, css, err := EmbedTSDir(p4GUIFilesPromptFS, "roamgui/files_prompt")
	if err != nil {
		panic("roam_gui_files_prompt: " + err.Error())
	}
	RegisterP4GUIPlugin(P4GUIPluginSpec{
		ID:          "gui-files-prompt",
		PackageName: "@pig-roam/gui-files-prompt",
		Description: "Files browser, viewers, pickers, uploads, mentions, and prompt settings GUI (upstream v1.10.0 port)",
		EntryTS:     entryTS,
		Files:       files,
		CSS:         css,
	})
}
