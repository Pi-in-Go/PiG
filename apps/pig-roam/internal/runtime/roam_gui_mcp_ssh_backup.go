package runtime

import "embed"

//go:embed roamgui/mcp_ssh_backup
var p4GUIMCPSSHBackupFS embed.FS

func init() {
	entryTS, files, css, err := EmbedTSDir(p4GUIMCPSSHBackupFS, "roamgui/mcp_ssh_backup")
	if err != nil {
		panic("roam_gui_mcp_ssh_backup: " + err.Error())
	}
	RegisterP4GUIPlugin(P4GUIPluginSpec{
		ID:          "gui-mcp-ssh-backup",
		PackageName: "@pig-roam/gui-mcp-ssh-backup",
		Description: "MCP servers/config, SSH hosts/probe, and Backup/Restore GUI (upstream v1.10.0 port)",
		EntryTS:     entryTS,
		Files:       files,
		CSS:         css,
	})
}
