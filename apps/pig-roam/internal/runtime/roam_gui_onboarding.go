package runtime

import (
	"embed"
	"fmt"
)

//go:embed roamgui/onboarding
var p4GUIOnboardingFS embed.FS

func init() {
	entryTS, files, css, err := EmbedTSDir(p4GUIOnboardingFS, "roamgui/onboarding")
	if err != nil {
		panic(fmt.Sprintf("roam_gui_onboarding: %v", err))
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
