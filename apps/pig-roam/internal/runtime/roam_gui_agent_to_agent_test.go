package runtime

import (
	"strings"
	"testing"
)

func TestAgentToAgentGUIPluginCSPAndBuild(t *testing.T) {
	VerifyP4GUIPluginCSPAndBuild(t, "gui-agent-to-agent")

	var found *P4GUIPluginSpec
	for _, s := range P4GUIPlugins() {
		if s.ID == "gui-agent-to-agent" {
			cp := s
			found = &cp
			break
		}
	}
	if found == nil {
		t.Fatal("gui-agent-to-agent plugin not registered")
	}
	if found.PackageName != "@pig-roam/gui-agent-to-agent" {
		t.Fatalf("unexpected package name: %q", found.PackageName)
	}
	if strings.TrimSpace(found.CSS) == "" {
		t.Fatal("expected embedded styles.css for gui-agent-to-agent")
	}

	requiredFiles := []string{
		"types.ts",
		"messages.ts",
		"api_client.ts",
		"inbox_panel.ts",
		"messages_panel.ts",
		"tool_cards.ts",
	}
	for _, rel := range requiredFiles {
		if _, ok := found.Files[rel]; !ok {
			t.Errorf("missing embedded file %s", rel)
		}
	}

	forbiddenInline := "styl" + "e="
	forbiddenHome := "/Us" + "ers/"
	forbiddenBranding := []string{"pi-roam", "Radius"}
	check := func(name, content string) {
		t.Helper()
		if strings.Contains(content, forbiddenInline) {
			t.Errorf("%s contains forbidden inline attribute", name)
		}
		if strings.Contains(content, forbiddenHome) {
			t.Errorf("%s contains forbidden local absolute path", name)
		}
		for _, brand := range forbiddenBranding {
			if strings.Contains(content, brand) {
				t.Errorf("%s contains forbidden brand string %q", name, brand)
			}
		}
	}
	check("web.ts", found.EntryTS)
	check("styles.css", found.CSS)
	for rel, body := range found.Files {
		check(rel, body)
	}
}
