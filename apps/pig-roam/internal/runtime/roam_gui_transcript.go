package runtime

import "embed"

//go:embed roamgui/transcript
var p4GUITranscriptFS embed.FS

func init() {
	entryTS, files, css, err := EmbedTSDir(p4GUITranscriptFS, "roamgui/transcript")
	if err != nil {
		panic("roam_gui_transcript: " + err.Error())
	}
	RegisterP4GUIPlugin(P4GUIPluginSpec{
		ID:          "gui-transcript",
		PackageName: "@pig-roam/gui-transcript",
		Description: "Interactive CSP-strict transcript views, rows, steps timeline, figures, composer, and attachment flows",
		EntryTS:     entryTS,
		Files:       files,
		CSS:         css,
	})
}
