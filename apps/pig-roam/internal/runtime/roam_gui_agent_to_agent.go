package runtime

import (
	"embed"
	"fmt"
)

//go:embed roamgui/agent_to_agent
var p4GUIAgentToAgentFS embed.FS

func init() {
	entryTS, files, css, err := EmbedTSDir(p4GUIAgentToAgentFS, "roamgui/agent_to_agent")
	if err != nil {
		panic(fmt.Sprintf("roam_gui_agent_to_agent: %v", err))
	}
	RegisterP4GUIPlugin(P4GUIPluginSpec{
		ID:          "gui-agent-to-agent",
		PackageName: "@pig-roam/gui-agent-to-agent",
		Description: "Agent-to-agent session messaging, reply/stop exchange controls, per-session inbox mode, and tool cards GUI",
		EntryTS:     entryTS,
		Files:       files,
		CSS:         css,
	})
}
