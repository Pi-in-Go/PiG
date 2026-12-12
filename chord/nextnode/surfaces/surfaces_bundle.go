package surfaces

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/evanw/esbuild/pkg/api"

	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins/build"
	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins/model"
)

// Ports packages/chord/src/node/surfaces/bundle.ts. Base bundles (slice 11 §1, decision "Slice 11, P3"): a client kind's base
// code built on the server at start by esbuild from the app's entry (its start code, its API with the kind's module, Chord,
// React: inlined once), named by the hash of everything it is made of, served forever. A page's is an ES module script with its
// stylesheet and assets, and a lazy chunk for each literal `import("…")` in it (decision "Lazy page modules"): fetched at the
// first call, sharing the main script's modules through shared chunks (React once); a fully dynamic `import(x)` is refused, in
// a package it imports too. A terminal's is one CommonJS script the sandbox evaluates with its own `require` (its allowed
// builtins only). Packages resolve as the server process resolves them, so a base reads the same package files as the server
// runs: with its conditions (`--conditions`), and through a tsconfig's `paths` for a server that resolves through them; every
// file it read is recorded with its bytes' hash (BaseInputs).
//
// Forced Go differences. esbuild's Go API (pin 0.28.2, as the plugins component's builds) replaces its JavaScript API; a
// failing build is an error naming its messages. A Go process has no `execArgv`: the server process's conditions are
// those of NODE_OPTIONS (see D601).

// BaseBundle is a built base bundle: its hash, its script's and stylesheet's paths (under the surface's prefix), the chunks
// the script imports statically (a page preloads them; none for a terminal), every file by path, and the files esbuild read for
// it with their bytes' hashes (the app's base code, its lazy chunks' too: a file that differs from them outdates the bundle).
type BaseBundle struct {
	Hash   string
	Script string
	// Style is the stylesheet's path; empty when the bundle imports no CSS.
	Style   string
	Preload []string
	Files   map[string]ServedFile
	Inputs  model.BaseInputs
}

// BasePlatform is where a base bundle runs.
type BasePlatform string

const (
	// PlatformBrowser is a page (a script, its CSS and assets).
	PlatformBrowser BasePlatform = "browser"
	// PlatformSandbox is a terminal's sandbox (one CommonJS script).
	PlatformSandbox BasePlatform = "sandbox"
)

// BaseResolution is how a base bundle's packages resolve, as the server process resolves them: Conditions (by default, nil, the
// server process's, ProcessConditions; an empty non-nil slice resolves with none), and Tsconfig, a tsconfig.json whose `paths`
// map packages to files, for a server whose loader resolves through them (a source checkout without `dist/`). Without Tsconfig
// every tsconfig.json is ignored.
type BaseResolution struct {
	Conditions []string
	Tsconfig   string
}

// baseEntrySpecifier is the specifier the script imports the app's entry by (baseEntryPlugin).
const baseEntrySpecifier = "chord:base-entry"

// lazyFolder is the folder of a page's chunks, under the surface's prefix.
const lazyFolder = "lazy/"

// BuildBase builds the base bundle of entry for platform, its files under prefix (`/_chord/web/`): the script
// `base.<hash>.js`, the stylesheet `base.<hash>.css` when it imports CSS (a lazy chunk's CSS included), a page's chunks
// under `lazy/` and assets under `assets/`, each by its own hash. Packages resolve by resolution. It fails with esbuild's
// messages.
func BuildBase(entry string, platform BasePlatform, prefix string, resolution BaseResolution, ctxs ...context.Context) (*BaseBundle, error) {
	return buildBaseWith(entry, platform, prefix, resolution, api.Build, ctxs...)
}

func buildBaseWith(entry string, platform BasePlatform, prefix string, resolution BaseResolution, runBuild func(api.BuildOptions) api.BuildResult, ctxs ...context.Context) (*BaseBundle, error) {
	if len(ctxs) > 0 && ctxs[0] != nil && ctxs[0].Err() != nil {
		return nil, context.Cause(ctxs[0])
	}
	absEntry, err := filepath.Abs(entry)
	if err != nil {
		return nil, err
	}
	browser := platform == PlatformBrowser
	recorder := build.NewRecorder()
	resolving := resolution.Conditions
	if resolving == nil {
		resolving = ProcessConditions(nil, os.Getenv("NODE_OPTIONS"))
	}
	// Outputs are never written: an absolute root of the entry's own drive, which keys them (outputKeys).
	outdir := filepath.VolumeName(absEntry) + string(os.PathSeparator)
	options := api.BuildOptions{
		// The script is a module of its own importing the entry (baseEntryPlugin).
		Stdin:      &api.StdinOptions{Contents: `import "` + baseEntrySpecifier + `";`, ResolveDir: filepath.Dir(absEntry), Loader: api.LoaderJS},
		Outdir:     outdir,
		EntryNames: "base", AssetNames: "assets/[name]-[hash]", PublicPath: prefix,
		Write: false, Bundle: true,
		// What the script imports statically: the chunks a page preloads (a terminal's script imports none).
		Metafile:         true,
		MinifyWhitespace: true, MinifyIdentifiers: true, MinifySyntax: true, LegalComments: api.LegalCommentsNone,
		// The given tsconfig for every file (its `paths` are how the server resolves); else none: TypeScript is stripped, JSX
		// compiled with the automatic React runtime.
		JSX:    api.JSXAutomatic,
		Define: map[string]string{"process.env.NODE_ENV": `"production"`},
		// Fonts and images a stylesheet's `url()` (or a script) names: files under `assets/`, named by their content.
		Loader: assetLoaders(),
		// Every file read, a lazy chunk's too: an edit of any outdates the bundle.
		Plugins:  []api.Plugin{baseEntryPlugin(absEntry), recorder.Plugin()},
		LogLevel: api.LogLevelSilent,
	}
	if resolution.Tsconfig == "" {
		options.TsconfigRaw = "{}"
	} else {
		options.Tsconfig = resolution.Tsconfig
	}
	if browser {
		// How a page's base is built: an ES module, each literal `import("…")` a chunk of its own under lazyFolder, the
		// modules a chunk shares with the script (or another chunk) in shared chunks under lazyFolder that both import, so each
		// module runs once (one React). A fully dynamic `import(x)` is refused in everything the base bundles, the packages it
		// imports included, and so is a literal one whose file does not resolve: the error names its file and line.
		options.Format, options.Platform, options.Target = api.FormatESModule, api.PlatformBrowser, api.ES2022
		options.Splitting = true
		options.ChunkNames = lazyFolder + "[name].[hash]"
		options.LogOverride = map[string]api.LogLevel{
			"unsupported-dynamic-import": api.LogLevelError,
			"ignored-dynamic-import":     api.LogLevelError,
		}
		// Custom conditions drop esbuild's default `module`, which a browser build keeps; the platform stays its own.
		options.Conditions = append(slices.Clone(resolving), "module")
	} else {
		options.Format, options.Platform = api.FormatCommonJS, api.PlatformNode
		options.Engines = []api.Engine{{Name: api.EngineNode, Version: "22"}}
		options.Conditions = slices.Clone(resolving)
	}
	result := runBuild(options)
	if len(result.Errors) > 0 {
		return nil, errors.New(strings.Join(api.FormatMessages(result.Errors, api.FormatMessagesOptions{Kind: api.ErrorMessage}), "\n"))
	}
	outputs, err := outputKeys(result, outdir)
	if err != nil {
		return nil, err
	}
	bundle := servedOutputs(outputs, prefix)
	bundle.Inputs = recorder.Inputs()
	return bundle, nil
}

// baseEntryPlugin resolves the script's import of entry (baseEntrySpecifier) as esbuild resolves an entry point (a directory
// to its index), its side effects kept as an entry point's are, also in a package whose package.json says `"sideEffects":
// false`. The script is a module of its own so that nothing imports it: a chunk importing the entry back gets a chunk of the
// entry's code, while the script keeps the name Chord gives it.
func baseEntryPlugin(entry string) api.Plugin {
	return api.Plugin{
		Name: "chord-base-entry",
		Setup: func(build api.PluginBuild) {
			build.OnResolve(api.OnResolveOptions{Filter: `^chord:base-entry$`}, func(args api.OnResolveArgs) (api.OnResolveResult, error) {
				resolved := build.Resolve(entry, api.ResolveOptions{Kind: args.Kind, ResolveDir: args.ResolveDir})
				if len(resolved.Errors) > 0 {
					return api.OnResolveResult{Errors: resolved.Errors}, nil
				}
				return api.OnResolveResult{Path: resolved.Path, Namespace: resolved.Namespace, SideEffects: api.SideEffectsTrue}, nil
			})
		},
	}
}

type outputFile struct {
	key      string
	contents []byte
}

// bundleOutputs are a build's outputs and static imports keyed by their path under outdir (`base.js`, `lazy/…`, `assets/…`).
type bundleOutputs struct {
	files   []outputFile
	imports map[string][]string
}

type metafileJSON struct {
	Outputs map[string]struct {
		Imports []struct {
			Path string `json:"path"`
			Kind string `json:"kind"`
		} `json:"imports"`
	} `json:"outputs"`
}

// outputKeys keys result's outputs under outdir, normalizing the native paths of the outputs and of the metafile's edges
// (relative to esbuild's working directory, this process's) once.
func outputKeys(result api.BuildResult, outdir string) (bundleOutputs, error) {
	return outputKeysWith(result, func(p string) string {
		abs, err := filepath.Abs(p)
		if err != nil {
			abs = p
		}
		rel, err := filepath.Rel(outdir, abs)
		if err != nil {
			rel = abs
		}
		return filepath.ToSlash(rel)
	})
}

func outputKeysWith(result api.BuildResult, keyOf func(string) string) (bundleOutputs, error) {
	var meta metafileJSON
	if result.Metafile != "" {
		if err := json.Unmarshal([]byte(result.Metafile), &meta); err != nil {
			return bundleOutputs{}, err
		}
	}
	imports := make(map[string][]string, len(meta.Outputs))
	for outPath, output := range meta.Outputs {
		var static []string
		for _, imp := range output.Imports {
			if imp.Kind == "import-statement" {
				static = append(static, keyOf(imp.Path))
			}
		}
		imports[keyOf(outPath)] = static
	}
	files := make([]outputFile, len(result.OutputFiles))
	for i, output := range result.OutputFiles {
		files[i] = outputFile{key: keyOf(output.Path), contents: output.Contents}
	}
	return bundleOutputs{files: files, imports: imports}, nil
}

// servedOutputs turns outputs into served files under prefix: the script and stylesheet renamed `base.<hash>` (the hash of
// every output: a changed chunk changes the base too), chunks and assets at their own content-named paths. A chunk's own
// stylesheet is dropped: esbuild puts it into the base's too, which the page loads.
func servedOutputs(outputs bundleOutputs, prefix string) *BaseBundle {
	kept := make([]outputFile, 0, len(outputs.files))
	for _, file := range outputs.files {
		if strings.HasPrefix(file.key, lazyFolder) && strings.HasSuffix(file.key, ".css") {
			continue
		}
		kept = append(kept, file)
	}
	slices.SortFunc(kept, func(a, b outputFile) int { return strings.Compare(a.key, b.key) })
	sum := sha256.New()
	for _, file := range kept {
		sum.Write([]byte(file.key))
		sum.Write(file.contents)
	}
	//portlint:allow utf16units hex text is ASCII: bytes equal UTF-16 units, sliced at the same offset as Pi's .slice(0, 16)
	digest := hex.EncodeToString(sum.Sum(nil))[:16]
	servedPath := func(key string) string {
		if key == "base.js" || key == "base.css" {
			return prefix + "base." + digest + strings.TrimPrefix(key, "base")
		}
		return prefix + key
	}
	files := make(map[string]ServedFile, len(kept))
	hasStyle := false
	for _, file := range kept {
		if file.key == "base.css" {
			hasStyle = true
		}
		files[servedPath(file.key)] = ServedFile{Mime: MimeOf(file.key), Bytes: file.contents}
	}
	chunks := staticChunks(outputs.imports, "base.js")
	preload := make([]string, len(chunks))
	for i, chunk := range chunks {
		preload[i] = servedPath(chunk)
	}
	style := ""
	if hasStyle {
		style = servedPath("base.css")
	}
	return &BaseBundle{Hash: digest, Script: servedPath("base.js"), Style: style, Preload: preload, Files: files}
}

// staticChunks are the chunks from imports statically, and theirs, by key: what a page preloads beside its script.
func staticChunks(imports map[string][]string, from string) []string {
	found := map[string]bool{}
	order := []string{}
	var visit func(key string)
	visit = func(key string) {
		for _, chunk := range imports[key] {
			if found[chunk] {
				continue
			}
			found[chunk] = true
			order = append(order, chunk)
			visit(chunk)
		}
	}
	visit(from)
	return order
}

// assetLoaders is the file loader of every extension of AssetExtensions.
func assetLoaders() map[string]api.Loader {
	loaders := make(map[string]api.Loader, len(AssetExtensions))
	for _, extension := range AssetExtensions {
		loaders["."+extension] = api.LoaderFile
	}
	return loaders
}

// ProcessConditions is the resolution conditions of a Node process started with execArgv and the environment's nodeOptions
// (`NODE_OPTIONS`): the `--conditions` and `-C` flags of both.
func ProcessConditions(execArgv []string, nodeOptions string) []string {
	return conditionsOf(append(splitNodeOptions(nodeOptions), execArgv...))
}

// inlineCondition is `--conditions=<name>` and `-C=<name>`.
var inlineCondition = regexp.MustCompile(`^(?:--conditions|-C)=(.*)$`)

// conditionsOf is the conditions of `--conditions=<name>`, `--conditions <name>`, `-C <name>` and `-C=<name>` in args.
func conditionsOf(args []string) []string {
	conditions := []string{}
	for i := 0; i < len(args); i++ {
		flag := args[i]
		if inline := inlineCondition.FindStringSubmatch(flag); inline != nil {
			conditions = append(conditions, inline[1])
		} else if (flag == "--conditions" || flag == "-C") && i+1 < len(args) {
			i++
			conditions = append(conditions, args[i])
		}
	}
	return conditions
}

// splitNodeOptions is `NODE_OPTIONS` split as Node splits it: at spaces outside double quotes; inside them a backslash takes the
// next character as it is.
func splitNodeOptions(text string) []string {
	var args []string
	var current strings.Builder
	quoted, started := false, false
	runes := []rune(text)
	for i := 0; i < len(runes); i++ {
		char := runes[i]
		switch {
		case quoted && char == '\\' && i+1 < len(runes):
			i++
			current.WriteRune(runes[i])
		case char == '"':
			quoted = !quoted
		case char == ' ' && !quoted:
			if started {
				args = append(args, current.String())
			}
			current.Reset()
			started = false
			continue
		default:
			current.WriteRune(char)
		}
		started = true
	}
	if started {
		args = append(args, current.String())
	}
	return args
}
