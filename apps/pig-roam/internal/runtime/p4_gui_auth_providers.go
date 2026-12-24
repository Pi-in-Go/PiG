package runtime

import (
	"embed"
	"fmt"
)

//go:embed p4gui/auth_providers
var p4GUIAuthProvidersFS embed.FS

func init() {
	entryTS, files, css, err := EmbedTSDir(p4GUIAuthProvidersFS, "p4gui/auth_providers")
	if err != nil {
		panic(fmt.Sprintf("p4_gui_auth_providers: %v", err))
	}
	logos, err := p4GUIAuthProvidersFS.ReadFile("p4gui/auth_providers/provider-logos.svg")
	if err != nil {
		panic(fmt.Sprintf("p4_gui_auth_providers: %v", err))
	}
	RegisterP4GUIPlugin(P4GUIPluginSpec{
		ID:          "gui-auth-providers",
		PackageName: "@pig-roam/gui-auth-providers",
		Description: "Auth sign-in form, login import, model picker, provider settings, and personal preferences GUI (upstream v1.10.0 port)",
		EntryTS:     entryTS,
		Files:       files,
		CSS:         css,
		Assets:      map[string][]byte{"provider-logos.svg": logos},
	})
}
