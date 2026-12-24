// SPDX-License-Identifier: MIT
package runtime

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/evanw/esbuild/pkg/api"
)

// bundleWebHost bundles the shipped browser host (entry.ts plus the web API module) exactly as embedded, and
// appends one export so a test can create any number of independent shells. No production code is replaced.
func bundleWebHost(t *testing.T) string {
	t.Helper()
	files, err := ensureWebBaseFiles(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile(files.EntryPath)
	if err != nil {
		t.Fatal(err)
	}
	res := api.Build(api.BuildOptions{
		Stdin: &api.StdinOptions{
			Contents:   string(src) + "\nexport { createPiGRoamShell, boot, roamWebAPI };\n",
			ResolveDir: files.Dir,
			Loader:     api.LoaderTS,
		},
		Bundle: true,
		Format: api.FormatESModule,
		Loader: map[string]api.Loader{".css": api.LoaderEmpty},
		Target: api.ES2022,
	})
	if len(res.Errors) > 0 || len(res.OutputFiles) != 1 {
		t.Fatalf("bundle web host: %+v", res.Errors)
	}
	out := filepath.Join(t.TempDir(), "web-host.mjs")
	if err := os.WriteFile(out, res.OutputFiles[0].Contents, 0o600); err != nil {
		t.Fatal(err)
	}
	return out
}

// bundleSkins bundles each shipped skin as the script its plugin serves: a facet factory that requires the web API.
func bundleSkins(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"dsh", "hermes", "opencode"} {
		res := api.Build(api.BuildOptions{
			EntryPoints: []string{filepath.Join("..", "..", "skins", name, "web.ts")},
			Bundle:      true,
			Format:      api.FormatCommonJS,
			External:    []string{"@pig-roam/app/v1/web"},
			Target:      api.ES2022,
			Outfile:     filepath.Join(dir, name+".js"),
			Write:       true,
		})
		if len(res.Errors) > 0 {
			t.Fatalf("bundle skin %s: %+v", name, res.Errors)
		}
	}
	return dir
}

// bundleTranscript bundles the classic transcript plugin the same way.
func bundleTranscript(t *testing.T) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "transcript.js")
	res := api.Build(api.BuildOptions{
		Stdin:    &api.StdinOptions{Contents: p4TranscriptWebTS, Loader: api.LoaderTS},
		Bundle:   true,
		Format:   api.FormatCommonJS,
		External: []string{"@pig-roam/app/v1/web"},
		Target:   api.ES2022,
		Outfile:  out,
		Write:    true,
	})
	if len(res.Errors) > 0 {
		t.Fatalf("bundle transcript: %+v", res.Errors)
	}
	return out
}

// TestWebHost runs testdata/webhost/*.test.mjs against the bundled browser host: regressions for the plugin host and
// the exhaustive bounded model checks of its plugin, skin and script-sync protocols.
func TestWebHost(t *testing.T) {
	node, err := lookPathNode()
	if err != nil {
		t.Skip("node is not on PATH")
	}
	tests, err := filepath.Glob(filepath.Join("testdata", "webhost", "*.test.mjs"))
	if err != nil || len(tests) == 0 {
		t.Fatalf("no web host tests found (%v)", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, append([]string{"--test"}, tests...)...)
	cmd.Env = append(os.Environ(), "WEB_HOST_BUNDLE="+bundleWebHost(t), "WEB_HOST_SKINS="+bundleSkins(t), "WEB_HOST_TRANSCRIPT="+bundleTranscript(t))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("web host tests: %v\n%s", err, out)
	}
	t.Logf("%s", out)
}
