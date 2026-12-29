package runtime

import (
	"strings"
	"testing"
)

func TestFilesPromptGUICSPAndBuild(t *testing.T) {
	VerifyP4GUIPluginCSPAndBuild(t, "gui-files-prompt")
}

func TestFilesPromptGUIRegisteredMetadata(t *testing.T) {
	var found *P4GUIPluginSpec
	for _, s := range P4GUIPlugins() {
		if s.ID == "gui-files-prompt" {
			cp := s
			found = &cp
			break
		}
	}
	if found == nil {
		t.Fatal("gui-files-prompt not registered")
	}
	if found.PackageName != "@pig-roam/gui-files-prompt" {
		t.Fatalf("unexpected PackageName: %q", found.PackageName)
	}
	if strings.TrimSpace(found.CSS) == "" {
		t.Fatal("expected non-empty CSS asset")
	}
	for _, required := range []string{
		"types.ts",
		"messages.ts",
		"answer.ts",
		"crumbs.ts",
		"upload_card.ts",
		"viewers.ts",
		"file_view.ts",
		"files_browser.ts",
		"attach.ts",
		"mentions.ts",
		"prompt_forms.ts",
		"api_client.ts",
	} {
		if _, ok := found.Files[required]; !ok {
			t.Errorf("missing embedded file %s", required)
		}
	}
	forbiddenInline := "sty" + "le="
	if strings.Contains(found.CSS, forbiddenInline) {
		t.Error("CSS contains forbidden inline attribute substring")
	}
}
