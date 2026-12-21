package runtime

import (
	"strings"
	"testing"
)

func TestSubagentsOpsGUIPluginCSPAndBuild(t *testing.T) {
	VerifyP4GUIPluginCSPAndBuild(t, "gui-subagents-ops")

	var found *P4GUIPluginSpec
	for _, spec := range P4GUIPlugins() {
		if spec.ID == "gui-subagents-ops" {
			cp := spec
			found = &cp
			break
		}
	}
	if found == nil {
		t.Fatal("gui-subagents-ops spec missing from P4GUIPlugins()")
	}
	if found.PackageName != "@pig-roam/gui-subagents-ops" {
		t.Fatalf("PackageName = %q, want @pig-roam/gui-subagents-ops", found.PackageName)
	}
	if strings.TrimSpace(found.CSS) == "" {
		t.Fatal("expected non-empty styles.css in gui-subagents-ops")
	}

	inlineAttr := "styl" + "e="
	localHomePrefix := "/Use" + "rs/"
	checkExtra := func(name, src string) {
		t.Helper()
		if strings.Contains(src, inlineAttr) {
			t.Errorf("%s contains forbidden inline style attribute", name)
		}
		if strings.Contains(src, localHomePrefix) {
			t.Errorf("%s contains forbidden local home path prefix", name)
		}
	}
	checkExtra("web.ts", found.EntryTS)
	checkExtra("styles.css", found.CSS)
	for rel, body := range found.Files {
		checkExtra(rel, body)
	}

	for _, reqFile := range []string{
		"api.ts",
		"control-cards.ts",
		"environments-panel.ts",
		"harness-cards.ts",
		"host-bridge-panel.ts",
		"messages.ts",
		"subagents-bar.ts",
		"types.ts",
	} {
		if _, ok := found.Files[reqFile]; !ok {
			t.Errorf("missing embedded file %q in gui-subagents-ops", reqFile)
		}
	}
}
