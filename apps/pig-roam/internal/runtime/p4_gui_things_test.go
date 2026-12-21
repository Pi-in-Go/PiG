package runtime

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

func TestThingsGUIRegisteredAndEmbedded(t *testing.T) {
	var found *P4GUIPluginSpec
	for _, s := range P4GUIPlugins() {
		if s.ID == "gui-things" {
			cp := s
			found = &cp
			break
		}
	}
	if found == nil {
		t.Fatal("gui-things plugin is not registered")
	}
	if found.PackageName != "@pig-roam/gui-things" {
		t.Fatalf("unexpected PackageName: %q", found.PackageName)
	}
	for _, rel := range []string{
		"types.ts",
		"rows.ts",
		"row-sheet.ts",
		"title-row.ts",
		"picker-shell.ts",
		"privacy-share.ts",
		"sheets-and-links.ts",
		"people.ts",
		"boundaries.ts",
		"confirm-popover.ts",
		"file-policy-lines.ts",
		"qr-code.ts",
		"panel.ts",
	} {
		if _, ok := found.Files[rel]; !ok {
			t.Errorf("missing embedded file %q", rel)
		}
	}
	if strings.TrimSpace(found.CSS) == "" {
		t.Fatal("missing embedded styles.css")
	}
	panelTS := found.Files["panel.ts"]
	if !strings.Contains(panelTS, `pluginAssetUrl("@pig-roam/gui-things", "styles.css")`) && !strings.Contains(panelTS, `pluginAssetUrl("@piggy/gui-things", "styles.css")`) {
		t.Error("panel.ts does not load styles.css via pluginAssetUrl")
	}
	if err := SeedP4GUIPlugins(filepath.Join(t.TempDir(), "builtin")); err != nil {
		t.Fatalf("SeedP4GUIPlugins: %v", err)
	}
}

func TestThingsGUICSPAndBuild(t *testing.T) {
	VerifyP4GUIPluginCSPAndBuild(t, "gui-things")
}

func TestListManagedThingsIncludesParentMetadata(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	rt, err := Start(ctx, Options{DataDir: filepath.Join(t.TempDir(), "inst"), DisableChord: true})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() { _ = rt.Close(context.Background()) }()

	caller := things.ServerCaller()
	rootSnap, err := rt.ListManagedThings(caller, "")
	if err != nil {
		t.Fatalf("ListManagedThings root: %v", err)
	}
	if rootSnap.Parent != "" || rootSnap.ParentName != "" {
		t.Fatalf("expected root workspace to have empty parent metadata, got parent=%q parentName=%q", rootSnap.Parent, rootSnap.ParentName)
	}

	child, err := rt.CreateCodingProject("Child GUI Project", t.TempDir(), "", "")
	if err != nil {
		t.Fatalf("CreateCodingProject: %v", err)
	}
	childSnap, err := rt.ListManagedThings(caller, child.ID)
	if err != nil {
		t.Fatalf("ListManagedThings child: %v", err)
	}
	if childSnap.Parent == "" || childSnap.Parent != child.Parent {
		t.Fatalf("expected child Parent=%q, got %q", child.Parent, childSnap.Parent)
	}
	if childSnap.ParentName == "" {
		t.Fatalf("expected non-empty child ParentName for parent %q", childSnap.Parent)
	}
}
