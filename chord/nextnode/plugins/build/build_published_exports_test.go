// pi: packages/chord/src/node/plugins/published-exports.ts
package build

import (
	"encoding/json"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Ports packages/chord/test/node/plugins/published-exports.test.ts: tests of where an import of an API's published file
// resolves (`build_published_exports.go`), as Node resolves the package's own import of it: an exact key before a pattern,
// the most specific pattern (Node's key order: the longest part up to the `*`, then the longest key), every `*` of the
// target replaced; the target picked under the files' conditions then `import` and `default`, the first active key of a
// conditions object in its order, nested ones followed; none for a subpath no entry matches or a target no active
// condition reaches.

// publishedAPIPackage writes an API package in a directory of its own with exportsJSON (verbatim JSON so key order is
// preserved) and files (relative path to text), returning its real path.
func publishedAPIPackage(t *testing.T, exportsJSON string, files map[string]string) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	manifest := `{"name":"@acme/app","type":"module","exports":` + exportsJSON + `}`
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	for path, text := range files {
		full := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// nodeResolves is the file Node resolves the package's own import of `@acme/app` + subpath (`./v3/notes`) to, in dir.
func nodeResolves(t *testing.T, dir, subpath string) string {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not in PATH")
	}
	specifier, err := json.Marshal("@acme/app" + subpath[1:])
	if err != nil {
		t.Fatal(err)
	}
	script := `console.log(import.meta.resolve(` + string(specifier) + `))`
	cmd := exec.Command(node, "--input-type=module", "-e", script)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node resolve %s: %v\n%s", subpath, err, out)
	}
	parsed, err := url.Parse(strings.TrimSpace(string(out)))
	if err != nil {
		t.Fatal(err)
	}
	return filepath.FromSlash(parsed.Path)
}

func TestPublishedExportsTakesAnExactKeyBeforeAPatternAndTheLongestPrefixAmongPatterns(t *testing.T) {
	t.Parallel()
	dir := publishedAPIPackage(t, `{
		"./v1/*": "./plugins/*/contract.ts",
		"./v1/web/*": "./plugins/*/contract.web.ts",
		"./v1/web/notes": "./notes-web.ts"
	}`, nil)
	resolve, err := publishedExports(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := resolve("./v1/web/notes"), filepath.Join(dir, "notes-web.ts"); got != want {
		t.Errorf("exact = %q, want %q", got, want)
	}
	if got, want := resolve("./v1/web/polls"), filepath.Join(dir, "plugins/polls/contract.web.ts"); got != want {
		t.Errorf("longest prefix = %q, want %q", got, want)
	}
	if got, want := resolve("./v1/polls"), filepath.Join(dir, "plugins/polls/contract.ts"); got != want {
		t.Errorf("shorter prefix = %q, want %q", got, want)
	}
}

func TestPublishedExportsTakesTheMostSpecificPatternAsNodeDoesAlsoWhenABroaderOneComesFirst(t *testing.T) {
	t.Parallel()
	dir := publishedAPIPackage(t, `{"./v3/*":"./generic.js","./v3/*.web":"./web.js"}`, map[string]string{
		"generic.js": "export const label = 0;",
		"web.js":     "export const label = 1;",
	})
	resolve, err := publishedExports(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := resolve("./v3/notes.web")
	if want := nodeResolves(t, dir, "./v3/notes.web"); got != want {
		t.Errorf("got %q, node resolved %q", got, want)
	}
	if want := filepath.Join(dir, "web.js"); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestPublishedExportsReplacesEveryStarOfTheTargetWithWhatThePatternsStarMatchedAsNodeDoes(t *testing.T) {
	t.Parallel()
	dir := publishedAPIPackage(t, `{"./v3/*":"./contracts/*/*.js"}`, map[string]string{
		"contracts/notes/notes.js": "export const label = 0;",
	})
	resolve, err := publishedExports(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := resolve("./v3/notes")
	if want := nodeResolves(t, dir, "./v3/notes"); got != want {
		t.Errorf("got %q, node resolved %q", got, want)
	}
	if want := filepath.Join(dir, "contracts/notes/notes.js"); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestPublishedExportsPicksAConditionsObjectsFirstActiveKeyInItsOrderNestedOnesFollowed(t *testing.T) {
	t.Parallel()
	dir := publishedAPIPackage(t, `{
		"./v1/*": {
			"types": "./dist/*.d.ts",
			"node": { "source": "./plugins/*/node.ts", "default": "./dist/*-node.js" },
			"source": "./plugins/*/contract.ts",
			"import": "./dist/*.js"
		}
	}`, nil)
	// `source` active: the nested `node` object isn't (no `node` condition), so the next key decides.
	resolveSource, err := publishedExports(dir, []string{"source"})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := resolveSource("./v1/notes"), filepath.Join(dir, "plugins/notes/contract.ts"); got != want {
		t.Errorf("source = %q, want %q", got, want)
	}
	// `node` active: its nested object is followed, `source` first.
	resolveNodeSource, err := publishedExports(dir, []string{"node", "source"})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := resolveNodeSource("./v1/notes"), filepath.Join(dir, "plugins/notes/node.ts"); got != want {
		t.Errorf("node+source = %q, want %q", got, want)
	}
	// None of the files' conditions: `import`, as Node picks it.
	resolveDefault, err := publishedExports(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := resolveDefault("./v1/notes"), filepath.Join(dir, "dist/notes.js"); got != want {
		t.Errorf("default = %q, want %q", got, want)
	}
}

func TestPublishedExportsAnswersEmptyForASubpathNoEntryMatchesOrATargetWithNoActiveCondition(t *testing.T) {
	t.Parallel()
	dir := publishedAPIPackage(t, `{"./v1/*":{"types":"./dist/*.d.ts"},"./v2/web":"./web.ts"}`, nil)
	resolve, err := publishedExports(dir, []string{"source"})
	if err != nil {
		t.Fatal(err)
	}
	for _, subpath := range []string{"./v1/notes", "./v2/server", "./v3/notes"} {
		if got := resolve(subpath); got != "" {
			t.Errorf("resolve(%q) = %q, want empty", subpath, got)
		}
	}
}
