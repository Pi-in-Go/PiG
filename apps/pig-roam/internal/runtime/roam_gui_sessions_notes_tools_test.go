package runtime

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestSessionsNotesToolsGUIRegisteredAndEmbedded(t *testing.T) {
	var found *P4GUIPluginSpec
	for _, s := range P4GUIPlugins() {
		if s.ID == "gui-sessions-notes-tools" {
			cp := s
			found = &cp
			break
		}
	}
	if found == nil {
		t.Fatal("gui-sessions-notes-tools plugin is not registered")
	}
	if found.PackageName != "@pig-roam/gui-sessions-notes-tools" {
		t.Fatalf("unexpected PackageName: %q", found.PackageName)
	}
	for _, rel := range []string{
		"types.ts",
		"location-words.ts",
		"location-sheet.ts",
		"location-picker.ts",
		"session-location.ts",
		"first-login.ts",
		"notes-view.ts",
		"tools-switches.ts",
		"panel.ts",
	} {
		if _, ok := found.Files[rel]; !ok {
			t.Errorf("missing embedded file %q", rel)
		}
	}
	if strings.TrimSpace(found.CSS) == "" {
		t.Fatal("missing embedded styles.css")
	}
	inlineAttr := "styl" + "e="
	checkNoInlineStyle := func(name, src string) {
		if strings.Contains(src, inlineAttr) {
			t.Errorf("%s contains forbidden inline style attribute", name)
		}
		if strings.Contains(src, "/Users"+"/") {
			t.Errorf("%s contains forbidden absolute home path", name)
		}
	}
	checkNoInlineStyle("web.ts", found.EntryTS)
	checkNoInlineStyle("styles.css", found.CSS)
	for rel, body := range found.Files {
		checkNoInlineStyle(rel, body)
	}
	if !strings.Contains(found.Files["types.ts"], `pluginAssetUrl(PLUGIN_PKG, "styles.css")`) {
		t.Error("types.ts does not load styles.css via pluginAssetUrl")
	}
	if !strings.Contains(found.EntryTS, `id: "gui-sessions-notes"`) {
		t.Error("web.ts missing registerCodingInspectorTab id gui-sessions-notes")
	}
	if err := SeedP4GUIPlugins(filepath.Join(t.TempDir(), "builtin")); err != nil {
		t.Fatalf("SeedP4GUIPlugins: %v", err)
	}
}

func TestSessionsNotesToolsGUICSPAndBuild(t *testing.T) {
	VerifyP4GUIPluginCSPAndBuild(t, "gui-sessions-notes-tools")
}
