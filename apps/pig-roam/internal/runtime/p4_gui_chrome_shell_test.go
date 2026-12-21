package runtime

import (
	"strings"
	"testing"
)

func TestChromeShellGUIPluginCSPAndBuild(t *testing.T) {
	VerifyP4GUIPluginCSPAndBuild(t, "gui-chrome-shell")

	var found *P4GUIPluginSpec
	for _, s := range P4GUIPlugins() {
		if s.ID == "gui-chrome-shell" {
			cp := s
			found = &cp
			break
		}
	}
	if found == nil {
		t.Fatal("gui-chrome-shell plugin not registered")
	}
	if found.PackageName != "@pig-roam/gui-chrome-shell" {
		t.Fatalf("unexpected package name: %q", found.PackageName)
	}
	if strings.TrimSpace(found.CSS) == "" {
		t.Fatal("expected embedded styles.css for gui-chrome-shell")
	}
	forbidden := "styl" + "e="
	if strings.Contains(found.EntryTS, forbidden) {
		t.Fatal("web.ts contains forbidden inline attribute")
	}
	for rel, content := range found.Files {
		if strings.Contains(content, forbidden) {
			t.Fatalf("%s contains forbidden inline attribute", rel)
		}
	}
}
