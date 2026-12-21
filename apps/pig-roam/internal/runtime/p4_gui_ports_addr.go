package runtime

import (
	"embed"
	"fmt"
)

//go:embed p4gui/ports_addr
var p4GUIPortsAddrFS embed.FS

func init() {
	entryTS, files, css, err := EmbedTSDir(p4GUIPortsAddrFS, "p4gui/ports_addr")
	if err != nil {
		panic(fmt.Sprintf("p4_gui_ports_addr: %v", err))
	}
	RegisterP4GUIPlugin(P4GUIPluginSpec{
		ID:          "gui-ports-addr",
		PackageName: "@pig-roam/gui-ports-addr",
		Description: "Port forwards manager, local/public address & bind posture inspector, and port tool cards GUI",
		EntryTS:     entryTS,
		Files:       files,
		CSS:         css,
	})
}
