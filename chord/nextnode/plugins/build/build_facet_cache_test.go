package build

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins/model"
)

func TestFacetCacheReusesKeptFacetAndMissesOnEditOrOutsideUnder(t *testing.T) {
	t.Parallel()
	underDir := t.TempDir()
	realUnder, err := filepath.EvalSymlinks(underDir)
	if err != nil {
		t.Fatal(err)
	}
	pluginDir := filepath.Join(realUnder, "p")
	if err := os.MkdirAll(pluginDir, 0o755); err != nil {
		t.Fatal(err)
	}
	facetFile := filepath.Join(pluginDir, "server.ts")
	if err := os.WriteFile(facetFile, []byte(`export default { v: 1 };`), 0o644); err != nil {
		t.Fatal(err)
	}
	cacheDir := t.TempDir()
	cache := NewFacetCache(FacetCacheOptions{Dir: cacheDir, Under: []string{realUnder}})

	plugin := model.Plugin{
		Name:   "@test/p",
		Dir:    pluginDir,
		Root:   realUnder,
		Layout: model.LayoutDirectory,
		Facets: map[string]string{"server": facetFile},
	}
	opts := model.BuildOptions{Platform: model.PlatformNode}

	first, err := cache.Facet(plugin, "server", opts, context.Background())
	if err != nil || first.Kind != model.BuiltFacetScript {
		t.Fatalf("first = %+v, %v", first, err)
	}
	// A second FacetCache over the same dir reads the kept facet from disk.
	cache2 := NewFacetCache(FacetCacheOptions{Dir: cacheDir, Under: []string{realUnder}})
	second, err := cache2.Facet(plugin, "server", opts, context.Background())
	if err != nil || second.Digest != first.Digest {
		t.Fatalf("second = %+v, %v; want digest %s", second, err, first.Digest)
	}

	// Editing the file causes a miss and produces the new digest.
	if err := os.WriteFile(facetFile, []byte(`export default { v: 2 };`), 0o644); err != nil {
		t.Fatal(err)
	}
	third, err := cache2.Facet(plugin, "server", opts, context.Background())
	if err != nil || third.Digest == first.Digest {
		t.Fatalf("third = %+v, %v; want new digest", third, err)
	}

	// Removing the cache dir never recreates it and still answers the build.
	if err := os.RemoveAll(cacheDir); err != nil {
		t.Fatal(err)
	}
	fourth, err := cache.Facet(plugin, "server", opts, context.Background())
	if err != nil || fourth.Digest != third.Digest {
		t.Fatalf("fourth = %+v, %v", fourth, err)
	}
	if _, statErr := os.Stat(cacheDir); !os.IsNotExist(statErr) {
		t.Fatalf("removed cacheDir was recreated: %v", statErr)
	}
}
