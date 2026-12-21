package runtime

import (
	"strings"
	"testing"
)

func TestCommandsSearchGUIPluginCSPAndBuild(t *testing.T) {
	VerifyP4GUIPluginCSPAndBuild(t, "gui-commands-search")

	var found *P4GUIPluginSpec
	for _, s := range P4GUIPlugins() {
		if s.ID == "gui-commands-search" {
			cp := s
			found = &cp
			break
		}
	}
	if found == nil {
		t.Fatal("gui-commands-search plugin not registered")
	}
	if found.PackageName != "@pig-roam/gui-commands-search" {
		t.Fatalf("unexpected package name: %q", found.PackageName)
	}
	if strings.TrimSpace(found.CSS) == "" {
		t.Fatal("expected embedded styles.css for gui-commands-search")
	}

	requiredFiles := []string{
		"types.ts",
		"messages.ts",
		"api_client.ts",
		"fuzzy.ts",
		"keybindings.ts",
		"command_palette.ts",
		"keys_editor.ts",
		"search_panel.ts",
	}
	for _, rel := range requiredFiles {
		if _, ok := found.Files[rel]; !ok {
			t.Errorf("missing embedded file %s", rel)
		}
	}

	if !strings.Contains(found.EntryTS, `registerCodingInspectorTab`) || !strings.Contains(found.EntryTS, `id: PLUGIN_ID`) || !strings.Contains(found.Files["types.ts"], `"gui-commands-search"`) {
		t.Error("web.ts missing registerCodingInspectorTab id gui-commands-search")
	}
	if !strings.Contains(found.EntryTS, `host.registerShortcutHelp("Commands", "Mod+K", "Open command menu")`) {
		t.Error("web.ts missing 3-arg registerShortcutHelp for Commands Mod+K")
	}

	forbiddenInline := "styl" + "e="
	forbiddenHome := "/Us" + "ers/"
	check := func(name, content string) {
		t.Helper()
		if strings.Contains(content, forbiddenInline) {
			t.Errorf("%s contains forbidden inline attribute", name)
		}
		if strings.Contains(content, forbiddenHome) {
			t.Errorf("%s contains forbidden local absolute path", name)
		}
	}
	check("web.ts", found.EntryTS)
	check("styles.css", found.CSS)
	for rel, body := range found.Files {
		check(rel, body)
	}
}
