package runtime

import (
	"embed"
	"fmt"
)

//go:embed p4gui/onboarding
var p4GUIOnboardingFS embed.FS

func init() {
	entryTS, files, css, err := EmbedTSDir(p4GUIOnboardingFS, "p4gui/onboarding")
	if err != nil {
		panic(fmt.Sprintf("p4_gui_onboarding: %v", err))
	}
	RegisterP4GUIPlugin(P4GUIPluginSpec{
		ID:          "gui-onboarding",
		PackageName: "@pig-roam/gui-onboarding",
		Description: "Build your PiG Roam readiness checklist and Show me around interactive guided tour GUI",
		EntryTS:     entryTS,
		Files:       files,
		CSS:         css,
	})
}
