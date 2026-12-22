//go:build !pig_strip_node_extensions

package subprocess

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// TestBuildNodePackedCellConcurrentColdBuildsDoNotCorrupt is a deterministic
// regression for CNCACHE-001: buildNodePackedCell used to check-then-build
// with no lock and fixed "manifest.json.tmp"/"runner.tmp" names, so
// concurrent cold builds of the same cell (two Pig instances sharing a cache
// root, or two goroutines racing a reload) corrupted each other -
// os.Rename(tmp, path) from one builder could remove the file another
// builder's copyEmbeddedTree was still writing, or one winner's rename could
// race a second winner's rename onto the same fixed name, leaving ENOENT
// failures behind. buildNodePackedCell now shares runtimecell.PublishArtifact
// (the same per-digest-locked, atomic-rename primitive every packed
// Go/Rust/Python cell and every source-mode extension build already uses),
// so this asserts the same guarantee here: every concurrent builder for one
// cell key succeeds, agrees on one BinaryPath, and the published cache entry
// is valid.
func TestBuildNodePackedCellConcurrentColdBuildsDoNotCorrupt(t *testing.T) {
	root := t.TempDir()
	entry := filepath.Join(root, "concurrent.mjs")
	src := "export default function (pi) { pi.registerTool({name:'concurrent', label:'concurrent', description:'x', parameters:{type:'object',properties:{}}, async execute(){return {content:[{type:'text',text:'ok'}]};}}); }\n"
	if err := os.WriteFile(entry, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	exts := []nodeExtension{{Name: "concurrent", Entry: entry, Hash: entry}}
	cacheRoot := t.TempDir()

	const builders = 32
	var (
		start sync.WaitGroup
		done  sync.WaitGroup
		mu    sync.Mutex
	)
	start.Add(1)
	done.Add(builders)
	results := make([]*nodePackedCell, builders)
	errs := make([]error, builders)
	for i := range builders {
		go func(i int) {
			defer done.Done()
			start.Wait()
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			cell, err := buildNodePackedCell(ctx, cacheRoot, "concurrent-cell", exts)
			mu.Lock()
			results[i] = cell
			errs[i] = err
			mu.Unlock()
		}(i)
	}
	start.Done() // release the barrier: every goroutine starts as close together as possible
	done.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("builder %d: %v", i, err)
		}
	}
	want := results[0].BinaryPath
	for i, cell := range results {
		if cell.BinaryPath != want {
			t.Fatalf("builder %d BinaryPath = %q, want %q (every concurrent builder must agree on one published entry)", i, cell.BinaryPath, want)
		}
	}
	if _, err := os.Stat(want); err != nil {
		t.Fatalf("published launcher missing: %v", err)
	}
	manifestPath := filepath.Join(filepath.Dir(want), "manifest.json")
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("published manifest missing: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("published manifest is empty")
	}
	runtimeDir := filepath.Join(filepath.Dir(want), "runtime")
	if info, err := os.Stat(filepath.Join(runtimeDir, "cell.mjs")); err != nil || info.IsDir() {
		t.Fatalf("published runtime tree missing cell.mjs: %v", err)
	}

	// A cache hit after the concurrent cold builds (as a later reload would
	// see) must also succeed and reuse the same entry.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	reused, err := buildNodePackedCell(ctx, cacheRoot, "concurrent-cell", exts)
	if err != nil {
		t.Fatalf("reuse after concurrent builds: %v", err)
	}
	if reused.BinaryPath != want || !reused.Cached {
		t.Fatalf("reuse = %+v, want Cached=true BinaryPath=%q", reused, want)
	}
}

func TestNodePackedCellsShareRuntimeMaterialization(t *testing.T) {
	root := t.TempDir()
	var files []os.FileInfo
	for _, name := range []string{"first", "second"} {
		cell, err := buildNodePackedCell(t.Context(), root, name, []nodeExtension{{Name: name, Entry: "/source/" + name + ".mjs"}})
		if err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(filepath.Join(filepath.Dir(cell.BinaryPath), "runtime", "runtime.mjs"))
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, info)
	}
	if !os.SameFile(files[0], files[1]) {
		t.Fatal("different cells materialized separate copies of the same runtime")
	}
}

func TestNodePackedCellReusesLauncherAcrossSourceEdits(t *testing.T) {
	root := t.TempDir()
	a := nodeExtension{Name: "one", Entry: filepath.Join(root, "one.ts"), Hash: "before"}
	b := nodeExtension{Name: "two", Entry: filepath.Join(root, "two.ts")}
	first, err := buildNodePackedCell(t.Context(), root, "first", []nodeExtension{a, b})
	if err != nil {
		t.Fatal(err)
	}
	a.Hash = "after"
	edited := []nodeExtension{a, b}
	dir, valid, err := CurrentNodePackedCellEntry(root, "second", edited)
	if err != nil || !valid || dir != filepath.Dir(first.BinaryPath) {
		t.Fatalf("cache GC did not recognize the current launcher: %q, %t, %v", dir, valid, err)
	}
	next, err := buildNodePackedCell(t.Context(), root, "second", edited)
	if err != nil {
		t.Fatal(err)
	}
	if !next.Cached || next.BinaryPath != first.BinaryPath || next.Key != "second" || next.Extensions[0] != a {
		t.Fatalf("expected a reused launcher with the new generation, got %+v", next)
	}
	for _, changed := range [][]nodeExtension{
		{b, a},
		{a},
		{{Name: "renamed", Entry: a.Entry}, b},
		{{Name: a.Name, Entry: filepath.Join(root, "moved.ts")}, b},
	} {
		if _, valid, err := CurrentNodePackedCellEntry(root, "second", changed); err != nil || valid {
			t.Fatalf("changed manifest %+v: cache hit = %t, err = %v", changed, valid, err)
		}
	}

	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte("[]"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, valid, err := CurrentNodePackedCellEntry(root, "second", edited); err != nil || valid {
		t.Fatalf("damaged manifest: cache hit = %t, err = %v", valid, err)
	}
	repaired, err := buildNodePackedCell(t.Context(), root, "second", edited)
	if err != nil {
		t.Fatal(err)
	}
	members, ok := nodePackedLauncherManifest(repaired.BinaryPath)
	if !ok || len(members) != 2 || members[0].Entry != a.Entry || members[1].Entry != b.Entry {
		t.Fatalf("launcher retained a damaged manifest: %+v", members)
	}
}

func TestNodePackedCellIdentityIncludesRuntimeVersion(t *testing.T) {
	current, manifest, err := nodePackedCellInputs([]nodeExtension{{Name: "probe", Entry: "/x/probe.ts"}})
	if err != nil {
		t.Fatal(err)
	}
	if current == manifest.hash(nodeRuntimeVersion+"-other", nodeLauncherFormat) ||
		current == manifest.hash(nodeRuntimeVersion, nodeLauncherFormat+"-other") {
		t.Fatal("a different runtime version or launcher format would reuse the same launcher")
	}
}

// A cell cached by a PiG with different runtime contents must not be reused.
func TestNodePackedCellKeyCoversTheEmbeddedRuntime(t *testing.T) {
	exts := []nodeExtension{{Name: "probe", Entry: "/x/probe.ts", Hash: "/x/probe.ts"}}
	current, _, err := nodePackedCellInputs(exts)
	if err != nil {
		t.Fatal(err)
	}
	saved := nodeRuntimeDigest
	t.Cleanup(func() { nodeRuntimeDigest = saved })
	nodeRuntimeDigest = func() []byte { return []byte("another runtime") }
	other, _, err := nodePackedCellInputs(exts)
	if err != nil {
		t.Fatal(err)
	}
	if other == current {
		t.Fatal("the Node cell key does not change with the embedded runtime")
	}
}
