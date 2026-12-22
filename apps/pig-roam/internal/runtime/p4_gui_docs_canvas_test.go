package runtime

import (
	"strings"
	"testing"
)

func TestDocsCanvasGUIPluginCSPAndBuild(t *testing.T) {
	VerifyP4GUIPluginCSPAndBuild(t, "gui-docs-canvas")

	var found *P4GUIPluginSpec
	for _, s := range P4GUIPlugins() {
		if s.ID == "gui-docs-canvas" {
			cp := s
			found = &cp
			break
		}
	}
	if found == nil {
		t.Fatal("gui-docs-canvas plugin not registered")
	}
	if found.PackageName != "@pig-roam/gui-docs-canvas" {
		t.Fatalf("unexpected package name: %q", found.PackageName)
	}
	if strings.TrimSpace(found.CSS) == "" {
		t.Fatal("expected embedded styles.css for gui-docs-canvas")
	}

	requiredFiles := []string{
		"types.ts",
		"messages.ts",
		"api_client.ts",
		"markdown.ts",
		"docs_viewer.ts",
		"canvas_widgets.ts",
	}
	for _, rel := range requiredFiles {
		if _, ok := found.Files[rel]; !ok {
			t.Errorf("missing embedded file %s", rel)
		}
	}

	forbiddenInline := "styl" + "e="
	forbiddenHome := "/Us" + "ers/"
	forbiddenSrcdoc := "srcdoc="
	check := func(name, content string) {
		t.Helper()
		if strings.Contains(content, forbiddenInline) {
			t.Errorf("%s contains forbidden inline attribute", name)
		}
		if strings.Contains(content, forbiddenHome) {
			t.Errorf("%s contains forbidden local absolute path", name)
		}
		if strings.Contains(content, forbiddenSrcdoc) {
			t.Errorf("%s contains forbidden srcdoc assignment", name)
		}
	}
	check("web.ts", found.EntryTS)
	check("styles.css", found.CSS)
	for rel, body := range found.Files {
		check(rel, body)
	}

	// Verify inspector-only slot and orders 73-74.
	if !strings.Contains(found.EntryTS, `slot: "inspector"`) {
		t.Error("expected web.ts to register views in slot: \"inspector\"")
	}
	if !strings.Contains(found.EntryTS, `order: 73`) || !strings.Contains(found.EntryTS, `order: 74`) {
		t.Error("expected web.ts views to use orders 73 and 74")
	}
	if !strings.Contains(found.EntryTS, `registerCodingInspectorTab`) {
		t.Error("expected web.ts to register coding inspector tab")
	}
	if !strings.Contains(found.EntryTS, `"Docs & Canvas"`) && !strings.Contains(found.EntryTS, "hubTitle") {
		t.Error("expected web.ts coding inspector tab label Docs & Canvas")
	}
}
