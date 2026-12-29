package runtime

import (
	"embed"
	"fmt"
)

//go:embed roamgui/chrome_shell
var p4GUIChromeShellFS embed.FS

func init() {
	entryTS, files, css, err := EmbedTSDir(p4GUIChromeShellFS, "roamgui/chrome_shell")
	if err != nil {
		panic(fmt.Sprintf("roam_gui_chrome_shell: %v", err))
	}
	egg, err := p4GUIChromeShellFS.ReadFile("roamgui/chrome_shell/pig-egg.js")
	if err != nil {
		panic(fmt.Sprintf("roam_gui_chrome_shell: %v", err))
	}
	RegisterP4GUIPlugin(P4GUIPluginSpec{
		ID:          "gui-chrome-shell",
		PackageName: "@pig-roam/gui-chrome-shell",
		Description: "PiG Roam Chrome, Layout & Web Shell CSP-strict GUI plugin",
		EntryTS:     entryTS,
		Files:       files,
		CSS:         css,
		Assets:      map[string][]byte{"pig-egg.js": egg},
	})
}
