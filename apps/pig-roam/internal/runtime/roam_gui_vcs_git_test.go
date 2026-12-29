package runtime

import (
	"strings"
	"testing"
)

func TestVCSGitGUIPluginCSPAndBuild(t *testing.T) {
	VerifyP4GUIPluginCSPAndBuild(t, "gui-vcs-git")

	var found *P4GUIPluginSpec
	for _, s := range P4GUIPlugins() {
		if s.ID == "gui-vcs-git" {
			cp := s
			found = &cp
			break
		}
	}
	if found == nil {
		t.Fatal("gui-vcs-git plugin not registered")
	}
	if found.PackageName != "@pig-roam/gui-vcs-git" {
		t.Fatalf("unexpected package name: %q", found.PackageName)
	}
	if strings.TrimSpace(found.CSS) == "" {
		t.Fatal("expected embedded styles.css for gui-vcs-git")
	}

	requiredFiles := []string{
		"types.ts",
		"messages.ts",
		"api_client.ts",
		"patch.ts",
		"word_diff.ts",
		"diff_viewer.ts",
		"changes_pane.ts",
		"commit_pane.ts",
		"diff_lines.ts",
		"file_section.ts",
		"tree_model.ts",
		"watch_repository.ts",
		"log_pane.ts",
		"worktrees_pane.ts",
	}
	for _, rel := range requiredFiles {
		if _, ok := found.Files[rel]; !ok {
			t.Errorf("missing embedded file %s", rel)
		}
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

	for _, want := range []string{
		`slot: "inspector"`,
		`id: "gui-vcs-changes"`,
		`id: "gui-vcs-log"`,
		`id: "gui-git-worktrees"`,
		`registerCodingInspectorTab`,
	} {
		if !strings.Contains(found.EntryTS, want) {
			t.Errorf("web.ts missing expected registration token %s", want)
		}
	}
}
