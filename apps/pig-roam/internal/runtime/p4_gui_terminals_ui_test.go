package runtime

import (
	"strings"
	"testing"
)

func TestTerminalsGUIPluginCSPAndBuild(t *testing.T) {
	VerifyP4GUIPluginCSPAndBuild(t, "gui-terminals-ui")

	var found *P4GUIPluginSpec
	for _, spec := range P4GUIPlugins() {
		if spec.ID == "gui-terminals-ui" {
			cp := spec
			found = &cp
			break
		}
	}
	if found == nil {
		t.Fatal("gui-terminals-ui spec missing from P4GUIPlugins()")
	}
	if found.PackageName != "@pig-roam/gui-terminals-ui" {
		t.Fatalf("PackageName = %q, want @pig-roam/gui-terminals-ui", found.PackageName)
	}
	if strings.TrimSpace(found.CSS) == "" {
		t.Fatal("expected non-empty styles.css in gui-terminals-ui")
	}
	for _, reqFile := range []string{
		"empty-pane.ts",
		"key-row.ts",
		"machine-terminals-part.ts",
		"new-terminal.ts",
		"pane-button.ts",
		"terminal-footer.ts",
		"terminal-list.ts",
		"terminal-mark.ts",
		"terminal-switcher.ts",
		"terminal-view.ts",
		"terminals-pane.ts",
		"tool-cards.ts",
	} {
		if _, ok := found.Files[reqFile]; !ok {
			t.Errorf("missing embedded file %q in gui-terminals-ui", reqFile)
		}
	}
}
