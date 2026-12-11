package surfaces

// pi: packages/chord/src/node/surfaces/bundle.ts

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/evanw/esbuild/pkg/api"

	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins/model"
	"github.com/Pi-in-Go/PiG/internal/testenv"
)

// Tests of base bundles' resolution (p3 step 0a): packages resolve with the given conditions (a source checkout's source,
// not its `dist/`), by default the server process's (`--conditions`/`-C` of its flags and of a quoted `NODE_OPTIONS`), a
// browser build keeping its `module` condition and `browser` field, every file read recorded with its bytes' hash, and the fonts and
// images its stylesheet names collected as assets. Ports packages/chord/test/node/surfaces/bundle.test.ts.

// project is a directory with files and the workspace packages under `workspace/` linked into its `node_modules`: its real path.
func project(t *testing.T, files map[string]string, linked ...string) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, "node_modules"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range linked {
		testenv.RequireDirectoryLink(t, filepath.Join(dir, "workspace", name), filepath.Join(dir, "node_modules", name))
	}
	return dir
}

// chordish is a workspace package `chordish` exporting its source under the `source` condition and its build otherwise.
func chordish() map[string]string {
	return map[string]string{
		// Written as text: the order of an `exports` object's conditions matters.
		"workspace/chordish/package.json":  `{"name":"chordish","type":"module","exports":{".":{"source":"./src/index.ts","default":"./dist/index.js"}}}`,
		"workspace/chordish/src/index.ts":  "export const from: string = \"source\";\n",
		"workspace/chordish/dist/index.js": "export const from = \"dist\";\n",
		"main.ts":                          "import { from } from \"chordish\";\nconsole.log(from);\n",
	}
}

// scriptOf is the bundle's script text.
func scriptOf(bundle *BaseBundle) string { return string(bundle.Files[bundle.Script].Bytes) }

func sortedKeys(inputs model.BaseInputs) []string {
	keys := make([]string, 0, len(inputs))
	for key := range inputs {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

func TestConditionsResolvesWithTheGivenConditionsTheSourceAsInputNotDistEachWithItsBytesHash(t *testing.T) {
	dir := project(t, chordish(), "chordish")
	for _, platform := range []BasePlatform{PlatformBrowser, PlatformSandbox} {
		bundle, err := BuildBase(filepath.Join(dir, "main.ts"), platform, "/p/", BaseResolution{Conditions: []string{"source"}})
		if err != nil {
			t.Fatal(err)
		}
		source := filepath.Join(dir, "workspace", "chordish", "src", "index.ts")
		want := []string{filepath.Join(dir, "main.ts"), source}
		slices.Sort(want)
		if got := sortedKeys(bundle.Inputs); !slices.Equal(got, want) {
			t.Fatalf("%s: inputs = %v, want %v", platform, got, want)
		}
		bytes, err := os.ReadFile(source)
		if err != nil {
			t.Fatal(err)
		}
		if got := bundle.Inputs[source]; got != model.ContentHash(bytes) {
			t.Fatalf("%s: hash = %s, want %s", platform, got, model.ContentHash(bytes))
		}
		if !strings.Contains(scriptOf(bundle), `"source"`) {
			t.Fatalf("%s: the script does not contain the source: %s", platform, scriptOf(bundle))
		}
	}
	plain, err := BuildBase(filepath.Join(dir, "main.ts"), PlatformBrowser, "/p/", BaseResolution{Conditions: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := plain.Inputs[filepath.Join(dir, "workspace", "chordish", "dist", "index.js")]; !ok {
		t.Fatalf("without conditions the build did not read dist: %v", sortedKeys(plain.Inputs))
	}
}

// Pi 53af02378 (test "resolves through a given tsconfig's paths, a package exporting only an unbuilt dist/; else ignores tsconfigs"):
// the same project and expectations. aiish exports only ./dist/utils/*, so conditions alone cannot resolve it in a checkout that never
// built dist/; the given tsconfig's `paths` map it to the source, which is the one input besides main.ts, and without Tsconfig no
// tsconfig.json is read, so the import does not resolve.
func aiishProject(t *testing.T) string {
	return project(t, map[string]string{
		"workspace/aiish/package.json":          `{"name":"aiish","type":"module","exports":{"./utils/*":{"import":"./dist/utils/*.js"}}}`,
		"workspace/aiish/src/utils/estimate.ts": "export const from: string = \"paths\";\n",
		"tsconfig.json":                         `{"compilerOptions":{"paths":{"aiish/*":["./workspace/aiish/src/*.ts"]}}}`,
		"main.ts":                               "import { from } from \"aiish/utils/estimate\";\nconsole.log(from);\n",
	}, "aiish")
}

func TestConditionsResolvesThroughAGivenTsconfigsPathsAPackageExportingOnlyAnUnbuiltDistElseIgnoresTsconfigsPi53af02378(t *testing.T) {
	dir := aiishProject(t)
	source := filepath.Join(dir, "workspace", "aiish", "src", "utils", "estimate.ts")
	bundle, err := BuildBase(filepath.Join(dir, "main.ts"), PlatformBrowser, "/p/", BaseResolution{Tsconfig: filepath.Join(dir, "tsconfig.json")})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{filepath.Join(dir, "main.ts"), source}
	slices.Sort(want)
	if got := sortedKeys(bundle.Inputs); !slices.Equal(got, want) {
		t.Fatalf("inputs = %v, want %v", got, want)
	}
	if !strings.Contains(scriptOf(bundle), `"paths"`) {
		t.Fatalf("the script does not contain the paths source: %s", scriptOf(bundle))
	}
	_, err = BuildBase(filepath.Join(dir, "main.ts"), PlatformBrowser, "/p/", BaseResolution{Conditions: []string{}})
	if err == nil || !strings.Contains(err.Error(), `Could not resolve "aiish/utils/estimate"`) {
		t.Fatalf("without a tsconfig err = %v, want Could not resolve \"aiish/utils/estimate\"", err)
	}
}

func TestConditionsTakesTheServerProcessesConditionsByDefaultItsFlagsAndAQuotedNODEOPTIONS(t *testing.T) {
	got := ProcessConditions(
		[]string{"--no-warnings", "--conditions=source", "-C", "edge"},
		`--max-old-space-size=100 --conditions="dev ish" -C "a\"b" -C=c`,
	)
	if want := []string{"dev ish", `a"b`, "c", "source", "edge"}; !slices.Equal(got, want) {
		t.Fatalf("conditions = %q, want %q", got, want)
	}
	if got := ProcessConditions(nil, ""); len(got) != 0 {
		t.Fatalf("conditions = %q, want none", got)
	}
	dir := project(t, chordish(), "chordish")
	t.Setenv("NODE_OPTIONS", `--conditions "source"`)
	bundle, err := BuildBase(filepath.Join(dir, "main.ts"), PlatformBrowser, "/p/", BaseResolution{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(scriptOf(bundle), `"source"`) {
		t.Fatalf("the script does not contain the source: %s", scriptOf(bundle))
	}
}

// Intention of workers/base.test.ts "what stays external › resolves with the child's --conditions (both spellings)" (a Go
// worker has no esbuild base, language mechanics; the bundles a PiG server builds from Node code are the surfaces' bases, whose conditions are
// the server process's, read by ProcessConditions): a package's `exports` resolve with the process's `--conditions`, in each
// spelling Node takes (`--conditions=x`, `--conditions x`, `-C x`, `-C=x`, and the same in NODE_OPTIONS), to its source, and
// with none to its default.
func TestConditionsResolvePackageExportsWithEachSpellingOfTheFlagTheDefaultWithNone(t *testing.T) {
	dir := project(t, chordish(), "chordish")
	entry := filepath.Join(dir, "main.ts")
	built := func(execArgv []string, nodeOptions string) string {
		t.Helper()
		bundle, err := BuildBase(entry, PlatformSandbox, "/p/", BaseResolution{Conditions: ProcessConditions(execArgv, nodeOptions)})
		if err != nil {
			t.Fatal(err)
		}
		return scriptOf(bundle)
	}
	if script := built([]string{"--no-warnings"}, ""); !strings.Contains(script, `"dist"`) || strings.Contains(script, `"source"`) {
		t.Fatalf("with no condition the bundle is not the default's: %s", script)
	}
	for _, spelling := range [][]string{{"--conditions=source"}, {"--conditions", "source"}, {"-C", "source"}, {"-C=source"}} {
		for name, bundle := range map[string]string{
			"execArgv":     built(spelling, ""),
			"NODE_OPTIONS": built(nil, strings.Join(spelling, " ")),
		} {
			if !strings.Contains(bundle, `"source"`) || strings.Contains(bundle, `"dist"`) {
				t.Errorf("%s %q: the bundle is not the source's: %s", name, spelling, bundle)
			}
		}
	}
}

func TestConditionsKeepsABrowserBuildsModuleConditionAndBrowserFieldWithCustomConditions(t *testing.T) {
	dir := project(t, map[string]string{
		"workspace/dual/package.json":    `{"name":"dual","exports":{".":{"module":"./esm.js","default":"./cjs.js"}}}`,
		"workspace/dual/esm.js":          "export const dual = \"module\";\n",
		"workspace/dual/cjs.js":          "exports.dual = \"default\";\n",
		"workspace/fielded/package.json": `{"name":"fielded","main":"./node.js","browser":{"./node.js":"./browser.js"}}`,
		"workspace/fielded/node.js":      "exports.fielded = \"node\";\n",
		"workspace/fielded/browser.js":   "exports.fielded = \"browser\";\n",
		"main.ts":                        "import { dual } from \"dual\";\nimport { fielded } from \"fielded\";\nconsole.log(dual, fielded);\n",
	}, "dual", "fielded")
	bundle, err := BuildBase(filepath.Join(dir, "main.ts"), PlatformBrowser, "/p/", BaseResolution{Conditions: []string{"source"}})
	if err != nil {
		t.Fatal(err)
	}
	script := scriptOf(bundle)
	if !strings.Contains(script, `"module"`) || !strings.Contains(script, `"browser"`) || strings.Contains(script, `"node"`) {
		t.Fatalf("script = %s", script)
	}
}

func TestAssetsCollectsTheFontsAndImagesTheBasesStylesheetNamesAsFilesUnderAssetsNamedByTheirContent(t *testing.T) {
	dir := project(t, map[string]string{
		"main.ts":    "import \"./style.css\";\nglobalThis.started = true;\n",
		"style.css":  "@font-face { font-family: Body; src: url(\"./body.woff2\"); }\n.logo { background: url(\"./logo.png\"); }\n",
		"body.woff2": "font bytes",
		"logo.png":   "png bytes",
	})
	base, err := BuildBase(filepath.Join(dir, "main.ts"), PlatformBrowser, "/_chord/web/", BaseResolution{Conditions: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	var assets []string
	for path := range base.Files {
		if strings.HasPrefix(path, "/_chord/web/assets/") {
			assets = append(assets, path)
		}
	}
	slices.Sort(assets)
	wants := []string{`^/_chord/web/assets/body-[A-Z0-9]+\.woff2$`, `^/_chord/web/assets/logo-[A-Z0-9]+\.png$`}
	if len(assets) != len(wants) {
		t.Fatalf("assets = %v, want one for each of the font and the image", assets)
	}
	for i, want := range wants {
		if !regexp.MustCompile(want).MatchString(assets[i]) {
			t.Fatalf("asset %d = %q, want %s", i, assets[i], want)
		}
	}
	css := string(base.Files[base.Style].Bytes)
	for _, path := range assets {
		if !strings.Contains(css, path) {
			t.Fatalf("the stylesheet does not name %s: %s", path, css)
		}
	}
	if got := base.Files[assets[0]].Mime; got != "font/woff2" {
		t.Fatalf("mime = %q, want font/woff2", got)
	}
}

// lazyProject is a page entry loading `lazy.ts` at the first call, both importing `shared.ts`; `lazy.ts` imports a stylesheet.
func lazyProject() map[string]string {
	return map[string]string{
		"main.ts":   "import { shared } from \"./shared.ts\";\nglobalThis.shared = shared;\nglobalThis.load = () => import(\"./lazy.ts\");\n",
		"lazy.ts":   "import \"./lazy.css\";\nimport { shared } from \"./shared.ts\";\nexport const lazy = shared;\n",
		"shared.ts": "export const shared = { made: Math.random() };\n",
		"lazy.css":  ".lazy { color: red; }\n",
	}
}

// Ports packages/chord/test/node/surfaces/bundle.test.ts "builds a literal import() as a chunk under lazy/, its shared modules in a chunk the script preloads" (Pi 7aa7326ce).
func TestLazyChunksBuildsALiteralImportAsAChunkUnderLazyItsSharedModulesInAChunkTheScriptPreloads(t *testing.T) {
	dir := project(t, lazyProject())
	base, err := BuildBase(filepath.Join(dir, "main.ts"), PlatformBrowser, "/_chord/web/", BaseResolution{Conditions: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	var chunks []string
	for p := range base.Files {
		if strings.HasPrefix(p, "/_chord/web/lazy/") {
			chunks = append(chunks, p)
		}
	}
	slices.Sort(chunks)
	if len(chunks) != 2 ||
		!regexp.MustCompile(`^/_chord/web/lazy/chunk\.[A-Z0-9]+\.js$`).MatchString(chunks[0]) ||
		!regexp.MustCompile(`^/_chord/web/lazy/lazy\.[A-Z0-9]+\.js$`).MatchString(chunks[1]) {
		t.Fatalf("chunks = %v, want [chunk.<hash>.js, lazy.<hash>.js]", chunks)
	}
	shared, lazy := chunks[0], chunks[1]
	if !slices.Equal(base.Preload, []string{shared}) {
		t.Fatalf("preload = %v, want [%s]", base.Preload, shared)
	}
	script := scriptOf(base)
	if !strings.Contains(script, `import("`+lazy+`")`) {
		t.Fatalf("script does not import %s: %s", lazy, script)
	}
	if !strings.Contains(script, `from"`+shared+`"`) {
		t.Fatalf("script does not import shared %s: %s", shared, script)
	}
	if !strings.Contains(string(base.Files[lazy].Bytes), `from"`+shared+`"`) {
		t.Fatalf("lazy chunk does not import shared %s: %s", shared, string(base.Files[lazy].Bytes))
	}
	if strings.Contains(script, "Math.random") {
		t.Fatalf("shared module should be in shared chunk only: %s", script)
	}
	if got := base.Files[lazy].Mime; got != JavaScript {
		t.Fatalf("lazy mime = %q, want %q", got, JavaScript)
	}
	if !strings.Contains(string(base.Files[base.Style].Bytes), ".lazy") {
		t.Fatalf("base style lacks .lazy: %s", string(base.Files[base.Style].Bytes))
	}
	for _, file := range []string{"main.ts", "lazy.ts", "shared.ts", "lazy.css"} {
		full := filepath.Join(dir, file)
		raw, err := os.ReadFile(full)
		if err != nil {
			t.Fatal(err)
		}
		if got := base.Inputs[full]; got != model.ContentHash(raw) {
			t.Fatalf("input %s hash = %q, want %q", file, got, model.ContentHash(raw))
		}
	}
}

// Ports packages/chord/test/node/surfaces/bundle.test.ts "refuses a fully dynamic import() in the app's code and in a package it imports, naming its file and line" (Pi 2f5ff45cc).
func TestLazyChunksRefusesAFullyDynamicImportInTheAppsCodeAndInAPackageItImportsNamingItsFileAndLine(t *testing.T) {
	dir := project(t, map[string]string{
		"main.ts":                    "const name = \"./x.ts\";\nglobalThis.load = () => import(name);\n",
		"uses-dep.ts":                "import { load } from \"dep\";\nglobalThis.load = load;\n",
		"workspace/dep/package.json": `{"name":"dep","type":"module","exports":"./index.js"}`,
		"workspace/dep/index.js":     "export const load = (url) => import(url);\n",
	}, "dep")
	cases := []struct {
		entry string
		file  string
		line  string
	}{
		{"main.ts", "main.ts", "2"},
		{"uses-dep.ts", "workspace/dep/index.js", "1"},
	}
	for _, tc := range cases {
		_, err := BuildBase(filepath.Join(dir, tc.entry), PlatformBrowser, "/_chord/web/", BaseResolution{Conditions: []string{}})
		if err == nil {
			t.Fatalf("%s: expected error for fully dynamic import()", tc.entry)
		}
		msg := filepath.ToSlash(err.Error())
		if !strings.Contains(msg, tc.file+":"+tc.line+":") || !strings.Contains(msg, `This "import" expression will not be bundled`) {
			t.Fatalf("%s: err = %s, want file %s line %s and unsupported-dynamic-import message", tc.entry, msg, tc.file, tc.line)
		}
	}
}

// Ports packages/chord/test/node/surfaces/bundle.test.ts "refuses a literal import() whose file does not resolve, also when the call handles its failure" (Pi 2f5ff45cc).
func TestLazyChunksRefusesALiteralImportWhoseFileDoesNotResolveAlsoWhenTheCallHandlesItsFailure(t *testing.T) {
	dir := project(t, map[string]string{
		"main.ts": "globalThis.load = () => import(\"./not-here.ts\").catch(() => undefined);\n",
	})
	_, err := BuildBase(filepath.Join(dir, "main.ts"), PlatformBrowser, "/_chord/web/", BaseResolution{Conditions: []string{}})
	if err == nil {
		t.Fatal("expected error for unresolved literal import()")
	}
	if !strings.Contains(err.Error(), `Importing "./not-here.ts" was allowed even though it could not be resolved`) || !strings.Contains(err.Error(), "main.ts:1:") {
		t.Fatalf("err = %s", err)
	}
}

// Ports packages/chord/test/node/surfaces/bundle.test.ts "bundles every file a template target matches, each a chunk and an input (a file added later needs a restart)" (Pi 2f5ff45cc).
func TestLazyChunksBundlesEveryFileATemplateTargetMatchesEachAChunkAndAnInput(t *testing.T) {
	dir := project(t, map[string]string{
		"main.ts":         "globalThis.load = (lang: string) => import(`./langs/${lang}.ts`);\n",
		"langs/python.ts": "export const name = \"Python\";\n",
		"langs/rust.ts":   "export const name = \"Rust\";\n",
	})
	base, err := BuildBase(filepath.Join(dir, "main.ts"), PlatformBrowser, "/_chord/web/", BaseResolution{Conditions: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	var chunks []string
	for p := range base.Files {
		if strings.HasPrefix(p, "/_chord/web/lazy/") && !strings.HasPrefix(p, "/_chord/web/lazy/chunk.") {
			chunks = append(chunks, p)
		}
	}
	slices.Sort(chunks)
	if len(chunks) != 2 ||
		!regexp.MustCompile(`^/_chord/web/lazy/python\.[A-Z0-9]+\.js$`).MatchString(chunks[0]) ||
		!regexp.MustCompile(`^/_chord/web/lazy/rust\.[A-Z0-9]+\.js$`).MatchString(chunks[1]) {
		t.Fatalf("chunks = %v, want [python.<hash>.js, rust.<hash>.js]", chunks)
	}
	for _, file := range []string{"langs/python.ts", "langs/rust.ts"} {
		if _, ok := base.Inputs[filepath.Join(dir, filepath.FromSlash(file))]; !ok {
			t.Fatalf("inputs missing %s", file)
		}
	}
}

// Ports packages/chord/test/node/surfaces/bundle.test.ts "bundles both files of a conditional target, each a chunk and an input" (Pi 2f5ff45cc).
func TestLazyChunksBundlesBothFilesOfAConditionalTargetEachAChunkAndAnInput(t *testing.T) {
	dir := project(t, map[string]string{
		"main.ts": "globalThis.load = (lang: string) => import(lang === \"ts\" ? \"./ts.ts\" : \"./js.ts\");\n",
		"ts.ts":   "export const name = \"TypeScript\";\n",
		"js.ts":   "export const name = \"JavaScript\";\n",
	})
	base, err := BuildBase(filepath.Join(dir, "main.ts"), PlatformBrowser, "/_chord/web/", BaseResolution{Conditions: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	var chunks []string
	for p := range base.Files {
		if strings.HasPrefix(p, "/_chord/web/lazy/") {
			chunks = append(chunks, p)
		}
	}
	slices.Sort(chunks)
	if len(chunks) != 2 ||
		!regexp.MustCompile(`^/_chord/web/lazy/js\.[A-Z0-9]+\.js$`).MatchString(chunks[0]) ||
		!regexp.MustCompile(`^/_chord/web/lazy/ts\.[A-Z0-9]+\.js$`).MatchString(chunks[1]) {
		t.Fatalf("chunks = %v, want [js.<hash>.js, ts.<hash>.js]", chunks)
	}
	for _, file := range []string{"ts.ts", "js.ts"} {
		if _, ok := base.Inputs[filepath.Join(dir, file)]; !ok {
			t.Fatalf("inputs missing %s", file)
		}
	}
}

// Ports packages/chord/test/node/surfaces/bundle.test.ts "serves every file an output imports, a lazy import back to the entry included" (Pi 2f5ff45cc).
func TestLazyChunksServesEveryFileAnOutputImportsALazyImportBackToTheEntryIncluded(t *testing.T) {
	dir := project(t, map[string]string{
		"main.ts":    "export const main = 42;\nglobalThis.load = () => import(\"./drawing.ts\");\n",
		"drawing.ts": "export const back = () => import(\"./main.ts\");\n",
	})
	base, err := BuildBase(filepath.Join(dir, "main.ts"), PlatformBrowser, "/_chord/web/", BaseResolution{Conditions: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	if base.Script != "/_chord/web/base."+base.Hash+".js" {
		t.Fatalf("script = %q, want /_chord/web/base.%s.js", base.Script, base.Hash)
	}
	urlPattern := regexp.MustCompile(`"(/_chord/web/[^"]+)"`)
	for p, file := range base.Files {
		for _, m := range urlPattern.FindAllStringSubmatch(string(file.Bytes), -1) {
			if _, ok := base.Files[m[1]]; !ok {
				t.Fatalf("%s imports %s, which is not served", p, m[1])
			}
		}
	}
	if len(base.Preload) != 1 || !strings.Contains(string(base.Files[base.Preload[0]].Bytes), "42") {
		t.Fatalf("preload = %v, want 1 chunk containing 42", base.Preload)
	}
}

// Ports packages/chord/test/node/surfaces/bundle.test.ts "runs the entry's code also in a package whose package.json says sideEffects: false" (Pi 2f5ff45cc).
func TestLazyChunksRunsTheEntrysCodeAlsoInAPackageWhosePackageJSONSaysSideEffectsFalse(t *testing.T) {
	dir := project(t, map[string]string{
		"package.json": `{"name":"app","sideEffects":false}`,
		"main.ts":      "globalThis.started = true;\n",
	})
	base, err := BuildBase(filepath.Join(dir, "main.ts"), PlatformBrowser, "/_chord/web/", BaseResolution{Conditions: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(scriptOf(base), "globalThis.started=!0") {
		t.Fatalf("script = %s, want globalThis.started=!0", scriptOf(base))
	}
}

// Ports packages/chord/test/node/surfaces/bundle.test.ts "keeps a terminal's base one CommonJS script, its lazy import inlined" (Pi 7aa7326ce).
func TestLazyChunksKeepsATerminalsBaseOneCommonJSScriptItsLazyImportInlined(t *testing.T) {
	dir := project(t, lazyProject())
	base, err := BuildBase(filepath.Join(dir, "main.ts"), PlatformSandbox, "/_chord/tui/", BaseResolution{Conditions: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	for p := range base.Files {
		if strings.Contains(p, "/lazy/") {
			t.Fatalf("terminal bundle has lazy chunk %s", p)
		}
	}
	if len(base.Preload) != 0 {
		t.Fatalf("terminal preload = %v, want empty", base.Preload)
	}
	if strings.Contains(scriptOf(base), "import(") {
		t.Fatalf("terminal script still has import(): %s", scriptOf(base))
	}
}

// Ports packages/chord/test/node/surfaces/bundle-win32.test.ts "serves the script, stylesheet and chunks it names for native Windows output paths" (Pi 2f5ff45cc).
func TestWindowsOutputPathsServesTheScriptStylesheetAndChunksItNames(t *testing.T) {
	result := api.BuildResult{
		OutputFiles: []api.OutputFile{
			{Path: `C:\base.js`, Contents: []byte{0}},
			{Path: `C:\base.css`, Contents: []byte{0}},
			{Path: `C:\lazy\chunk.SHARED.js`, Contents: []byte{0}},
			{Path: `C:\lazy\draw.ABC.js`, Contents: []byte{0}},
		},
		Metafile: `{"inputs":{},"outputs":{` +
			`"C:/base.js":{"imports":[{"path":"C:/lazy/chunk.SHARED.js","kind":"import-statement"},{"path":"C:/lazy/draw.ABC.js","kind":"dynamic-import"}]},` +
			`"C:/base.css":{"imports":[]},` +
			`"C:/lazy/chunk.SHARED.js":{"imports":[]},` +
			`"C:/lazy/draw.ABC.js":{"imports":[{"path":"C:/lazy/chunk.SHARED.js","kind":"import-statement"}]}}}`,
	}
	win32Key := func(p string) string {
		s := strings.ReplaceAll(p, `\`, "/")
		return strings.TrimPrefix(s, "C:/")
	}
	outputs, err := outputKeysWith(result, win32Key)
	if err != nil {
		t.Fatal(err)
	}
	bundle := servedOutputs(outputs, "/p/")
	if bundle.Script != "/p/base."+bundle.Hash+".js" {
		t.Fatalf("script = %q", bundle.Script)
	}
	if bundle.Style != "/p/base."+bundle.Hash+".css" {
		t.Fatalf("style = %q", bundle.Style)
	}
	if !slices.Equal(bundle.Preload, []string{"/p/lazy/chunk.SHARED.js"}) {
		t.Fatalf("preload = %v", bundle.Preload)
	}
	var gotKeys []string
	for k := range bundle.Files {
		gotKeys = append(gotKeys, k)
	}
	slices.Sort(gotKeys)
	wantKeys := []string{bundle.Script, bundle.Style, "/p/lazy/chunk.SHARED.js", "/p/lazy/draw.ABC.js"}
	slices.Sort(wantKeys)
	if !slices.Equal(gotKeys, wantKeys) {
		t.Fatalf("files = %v, want %v", gotKeys, wantKeys)
	}
}

// Ports packages/chord/test/node/surfaces/bundle-entry.test.ts "calls the entry resolver once per build, for the script's import of the entry only" (Pi 602763087).
func TestBaseEntryResolverCallsTheEntryResolverOncePerBuildForTheScriptsImportOfTheEntryOnly(t *testing.T) {
	files := map[string]string{
		"main.ts": "import { a } from \"./a.ts\";\nimport { b } from \"./b.ts\";\nglobalThis.out = a + b;\n",
		"a.ts":    "import { c } from \"./c.ts\";\nexport const a = c + 1;\n",
		"b.ts":    "import { c } from \"./c.ts\";\nexport const b = c + 2;\n",
		"c.ts":    "export const c = 3;\n",
	}
	dir := project(t, files)
	var entryCalls, otherCalls int
	counted := func(plugin api.Plugin) api.Plugin {
		return api.Plugin{
			Name: plugin.Name,
			Setup: func(build api.PluginBuild) {
				wrapped := build
				wrapped.OnResolve = func(opts api.OnResolveOptions, cb func(api.OnResolveArgs) (api.OnResolveResult, error)) {
					build.OnResolve(opts, func(args api.OnResolveArgs) (api.OnResolveResult, error) {
						if args.Importer == "<stdin>" {
							entryCalls++
						} else {
							otherCalls++
						}
						return cb(args)
					})
				}
				plugin.Setup(wrapped)
			},
		}
	}
	runBuild := func(opts api.BuildOptions) api.BuildResult {
		plugins := slices.Clone(opts.Plugins)
		for i, pl := range plugins {
			if pl.Name == "chord-base-entry" {
				plugins[i] = counted(pl)
			}
		}
		opts.Plugins = plugins
		return api.Build(opts)
	}
	base, err := buildBaseWith(filepath.Join(dir, "main.ts"), PlatformBrowser, "/_chord/web/", BaseResolution{Conditions: []string{}}, runBuild)
	if err != nil {
		t.Fatal(err)
	}
	if len(base.Inputs) != 4 {
		t.Fatalf("inputs = %d, want 4", len(base.Inputs))
	}
	if entryCalls != 1 || otherCalls != 0 {
		t.Fatalf("calls = {entry: %d, other: %d}, want {entry: 1, other: 0}", entryCalls, otherCalls)
	}
}
