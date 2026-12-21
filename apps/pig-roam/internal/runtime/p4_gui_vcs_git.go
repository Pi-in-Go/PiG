package runtime

import (
	"embed"
	"fmt"
)

//go:embed p4gui/vcs_git
var p4GUIVCSGitFS embed.FS

func init() {
	entryTS, files, css, err := EmbedTSDir(p4GUIVCSGitFS, "p4gui/vcs_git")
	if err != nil {
		panic(fmt.Sprintf("p4_gui_vcs_git: %v", err))
	}
	RegisterP4GUIPlugin(P4GUIPluginSpec{
		ID:          "gui-vcs-git",
		PackageName: "@pig-roam/gui-vcs-git",
		Description: "Git & VCS changes pane, pure-DOM diff viewer with word-level highlights, commit history log, and worktrees GUI (upstream v1.10.0 port)",
		EntryTS:     entryTS,
		Files:       files,
		CSS:         css,
	})
}
