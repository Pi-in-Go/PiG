package runtime

import (
	"embed"
	"fmt"
)

//go:embed p4gui/chrome_shell
var p4GUIChromeShellFS embed.FS

func init() {
	entryTS, files, css, err := EmbedTSDir(p4GUIChromeShellFS, "p4gui/chrome_shell")
	if err != nil {
		panic(fmt.Sprintf("p4_gui_chrome_shell: %v", err))
	}
	egg, err := p4GUIChromeShellFS.ReadFile("p4gui/chrome_shell/pig-egg.js")
	if err != nil {
		panic(fmt.Sprintf("p4_gui_chrome_shell: %v", err))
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
