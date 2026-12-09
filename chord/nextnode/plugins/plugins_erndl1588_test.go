// SPDX-FileCopyrightText: Copyright Hewlett Packard Enterprise Development LP
// SPDX-License-Identifier: MIT

package plugins

import (
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins/model"
)

// Ports packages/chord/test/node/plugins/discover.test.ts (ERNDL-1588):
// chord.plugins lists a folder whose name starts with `..` (`..generated`): it lies inside the package,
// whereas `../a` leaves the package.
func TestDiscoverListsDotDotNamedFolderInsidePackageERNDL1588(t *testing.T) {
	root := tempRoot(t)
	writeFiles(t, filepath.Join(root, "bob"), map[string]string{
		"package.json":             manifestText(t, map[string]any{"name": "@bob/root", "chord": map[string]any{"plugins": []any{"..generated", "../a"}}}),
		"..generated/package.json": manifestText(t, map[string]any{"name": "@bob/generated"}),
		"..generated/worker.ts":    "",
	})
	writePlugin(t, root, "a", "@test/a", map[string]string{"worker.ts": ""}, nil)

	first := discovered(t, plainRoots(root))
	errs := make([]string, 0, len(first.Problems))
	for _, p := range first.Problems {
		errs = append(errs, p.Error)
	}
	if want := []string{`package.json: chord.plugins "../a" leaves the package`}; !reflect.DeepEqual(errs, want) {
		t.Fatalf("first problems = %q, want %q", errs, want)
	}
	if got, want := pluginNames(first.Plugins), []string{"@test/a"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("first plugins = %v, want %v", got, want)
	}

	writeFiles(t, filepath.Join(root, "bob"), map[string]string{
		"package.json": manifestText(t, map[string]any{"name": "@bob/root", "chord": map[string]any{"plugins": []any{"..generated"}}}),
	})
	again := discovered(t, plainRoots(root))
	if len(again.Problems) != 0 {
		t.Fatalf("second problems = %+v, want none", again.Problems)
	}
	if got, want := pluginNames(again.Plugins), []string{"@bob/generated", "@test/a"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("second plugins = %v, want %v", got, want)
	}
}

// Ports packages/chord/test/node/plugins/build.test.ts (ERNDL-1588):
// builds a file in a folder whose name starts with `..` as the plugin's own, not copied.
func TestBuildFacetDotDotNamedFolderIsOwnNotCopiedERNDL1588(t *testing.T) {
	root := tempRoot(t, "contracts")
	writePlugin(t, root, "p", "@test/p", map[string]string{
		"worker.ts":            "import { v } from \"./..generated/value.ts\";\nexport default { setup: () => v };",
		"..generated/value.ts": "export const v = \"dots\";",
	}, nil)
	plugins, plugin := esbuildDiscovered(t, "@test/p", root)
	options := esbuildNode
	options.Plugins = plugins
	built := esbuildScript(t, esbuildBuild(t, plugin, "worker", options))
	if !strings.Contains(built.Source, "dots") {
		t.Errorf("source does not contain \"dots\": %s", built.Source)
	}
	if len(built.Copied) != 0 {
		t.Errorf("copied = %q, want empty", built.Copied)
	}
	wantInput := filepath.Join(plugin.Dir, "..generated", "value.ts")
	inputs := make([]string, 0, len(built.Inputs))
	for _, in := range built.Inputs {
		inputs = append(inputs, in.File)
	}
	if !slices.Contains(inputs, wantInput) {
		t.Errorf("inputs = %q, want %q", inputs, wantInput)
	}
}

// Ports packages/chord/test/node/plugins/watcher.test.ts (ERNDL-1588):
// dirties the plugin of a file in its folder whose name starts with `..`, not the root's set.
func TestWatcherDirtiesPluginForDotDotNamedFolderERNDL1588(t *testing.T) {
	f := watched(t)
	defer f.close()
	f.mark(filepath.Join(f.root, "a", "..generated", "value.ts"))
	expectMarks(t, f.marks(), PluginsState{Dirty: list("@test/a"), Install: list(), Set: false})
}

// Ports packages/chord/test/node/plugins/discover.test.ts (ERNDL-1588):
// model.Inside / model.Within agree on directory-itself with trailing separator and `..` vs `..x` names.
func TestWithinIncludesDirItselfAndDotDotNamesERNDL1588(t *testing.T) {
	for _, each := range []struct {
		dir, path  string
		wantInside bool
		wantWithin bool
	}{
		{"/r", "/r", false, true},
		{"/r", "/r/", false, true},
		{"/r/", "/r", false, true},
		{"/r", "/r/..generated", true, true},
		{"/r", "/r/..generated/a.ts", true, true},
		{"/r", "/r/...", true, true},
		{"/r", "/r/a/../..gen", true, true},
		{"/r", "/r/..", false, false},
		{"/r", "/r/../q", false, false},
		{"/r", "/r2/a.ts", false, false},
	} {
		if got := model.Inside(each.dir, each.path); got != each.wantInside {
			t.Errorf("model.Inside(%q, %q) = %v, want %v", each.dir, each.path, got, each.wantInside)
		}
		if got := model.Within(each.dir, each.path); got != each.wantWithin {
			t.Errorf("model.Within(%q, %q) = %v, want %v", each.dir, each.path, got, each.wantWithin)
		}
	}
}
