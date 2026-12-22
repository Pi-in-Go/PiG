package runtime

import (
	"strings"
	"testing"
)

func TestOnboardingGUIPluginCSPAndBuild(t *testing.T) {
	VerifyP4GUIPluginCSPAndBuild(t, "gui-onboarding")

	var found *P4GUIPluginSpec
	for _, s := range P4GUIPlugins() {
		if s.ID == "gui-onboarding" {
			cp := s
			found = &cp
			break
		}
	}
	if found == nil {
		t.Fatal("gui-onboarding plugin not registered")
	}
	if found.PackageName != "@pig-roam/gui-onboarding" {
		t.Fatalf("unexpected package name: %q", found.PackageName)
	}
	if strings.TrimSpace(found.CSS) == "" {
		t.Fatal("expected embedded styles.css for gui-onboarding")
	}

	requiredFiles := []string{
		"types.ts",
		"messages.ts",
		"api_client.ts",
		"readiness.ts",
		"tour_steps.ts",
		"tour_stage.ts",
	}
	for _, rel := range requiredFiles {
		if _, ok := found.Files[rel]; !ok {
			t.Errorf("missing embedded file %s", rel)
		}
	}

	forbiddenInline := "styl" + "e="
	forbiddenHome := "/Us" + "ers/"
	forbiddenTerms := []string{
		"Build your Pi\"",
		"pi-roam",
		"~/.pi/p4",
		"Radius",
		"node-bundle",
	}

	check := func(name, content string) {
		t.Helper()
		if strings.Contains(content, forbiddenInline) {
			t.Errorf("%s contains forbidden inline attribute", name)
		}
		if strings.Contains(content, forbiddenHome) {
			t.Errorf("%s contains forbidden local absolute path", name)
		}
		for _, term := range forbiddenTerms {
			if strings.Contains(content, term) {
				t.Errorf("%s contains forbidden upstream/rebrand term %q", name, term)
			}
		}
	}
	check("web.ts", found.EntryTS)
	check("styles.css", found.CSS)
	for rel, body := range found.Files {
		check(rel, body)
	}
}
