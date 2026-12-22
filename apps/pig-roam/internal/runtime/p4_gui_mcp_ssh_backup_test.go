package runtime

import (
	"strings"
	"testing"
)

func TestMCPSSHBackupGUICSPAndBuild(t *testing.T) {
	VerifyP4GUIPluginCSPAndBuild(t, "gui-mcp-ssh-backup")
}

func TestMCPSSHBackupGUIRegisteredMetadata(t *testing.T) {
	var found *P4GUIPluginSpec
	for _, s := range P4GUIPlugins() {
		if s.ID == "gui-mcp-ssh-backup" {
			cp := s
			found = &cp
			break
		}
	}
	if found == nil {
		t.Fatal("gui-mcp-ssh-backup not registered")
	}
	if found.PackageName != "@pig-roam/gui-mcp-ssh-backup" {
		t.Fatalf("unexpected PackageName: %q", found.PackageName)
	}
	if strings.TrimSpace(found.CSS) == "" {
		t.Fatal("expected non-empty CSS asset")
	}
	requiredFiles := []string{
		"types.ts",
		"messages.ts",
		"mcp-transport.ts",
		"mcp-transport-fields.ts",
		"mcp-server-make.ts",
		"mcp-server-settings.ts",
		"mcp-files-settings.ts",
		"sign-in-row.ts",
		"sign-in-form.ts",
		"mcp-tool-cards.ts",
		"mcp-panel.ts",
		"ssh-address-fields.ts",
		"ssh-sign-in-fields.ts",
		"ssh-test-panel.ts",
		"ssh-host-make.ts",
		"ssh-host-settings.ts",
		"ssh-panel.ts",
		"backup-restore-card.ts",
		"backup-panel.ts",
		"recovery_key.ts",
		"vault_settings.ts",
	}
	for _, rel := range requiredFiles {
		if _, ok := found.Files[rel]; !ok {
			t.Errorf("missing embedded file %s", rel)
		}
	}

	forbiddenInline := "styl" + "e="
	forbiddenHome := "/Us" + "ers/"
	check := func(name, src string) {
		t.Helper()
		if strings.Contains(src, forbiddenInline) {
			t.Errorf("%s contains forbidden inline attribute substring", name)
		}
		if strings.Contains(src, forbiddenHome) {
			t.Errorf("%s contains hardcoded home directory path", name)
		}
	}
	check("styles.css", found.CSS)
	check("web.ts", found.EntryTS)
	for rel, src := range found.Files {
		check(rel, src)
	}
}
