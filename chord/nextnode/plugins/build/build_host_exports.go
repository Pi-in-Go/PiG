package build

import (
	"encoding/json"
	"slices"
	"strings"
	"sync"

	"github.com/evanw/esbuild/pkg/api"

	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins/model"
)

// Ports packages/chord/src/node/plugins/host-exports.ts. The names a host package exports (decision "A plugin's import
// of a name its host package lacks fails the build"): a plugin build resolves each host package an ES import names to a
// module proxy re-exporting these names, the package itself still external at runtime, so esbuild refuses an import of a name
// the package lacks ("No matching export"), naming the importing file, its line and the name.

// HostExports reads and caches the exported names of host packages for plugin builds.
type HostExports struct {
	resolution model.HostResolution
	loaded     map[string][]string

	mu   sync.Mutex
	read map[model.Platform]map[string]*hostExportEntry
}

type hostExportEntry struct {
	done  chan struct{}
	names []string
	ok    bool
}

// NewHostExports creates a HostExports over the host packages as resolution says the app's hosts load them. Any Node
// host package in loaded (specifier -> exported names) answers its names directly without bundling.
func NewHostExports(resolution model.HostResolution, loaded map[string][]string) *HostExports {
	copiedLoaded := make(map[string][]string, len(loaded))
	for k, v := range loaded {
		copiedLoaded[k] = slices.Clone(v)
	}
	return &HostExports{
		resolution: model.HostResolution{
			Dir:        resolution.Dir,
			Conditions: slices.Clone(resolution.Conditions),
		},
		loaded: copiedLoaded,
		read: map[model.Platform]map[string]*hostExportEntry{
			model.PlatformNode:    {},
			model.PlatformBrowser: {},
		},
	}
}

// Resolution returns where the names are read: what a build's outcome depends on besides its files.
func (h *HostExports) Resolution() model.HostResolution {
	return model.HostResolution{
		Dir:        h.resolution.Dir,
		Conditions: slices.Clone(h.resolution.Conditions),
	}
}

// Names returns the names specifier exports on platform, or (nil, false) when they can't all be known statically.
func (h *HostExports) Names(specifier string, platform model.Platform) ([]string, bool) {
	h.mu.Lock()
	reads := h.read[platform]
	if reads == nil {
		reads = map[string]*hostExportEntry{}
		h.read[platform] = reads
	}
	if entry, exists := reads[specifier]; exists {
		h.mu.Unlock()
		<-entry.done
		return entry.names, entry.ok
	}
	if platform == model.PlatformNode {
		if names, ok := h.loaded[specifier]; ok {
			entry := &hostExportEntry{done: make(chan struct{}), names: names, ok: true}
			close(entry.done)
			reads[specifier] = entry
			h.mu.Unlock()
			return entry.names, entry.ok
		}
	}
	entry := &hostExportEntry{done: make(chan struct{})}
	reads[specifier] = entry
	h.mu.Unlock()

	names, ok := readHostExportNames(specifier, platform, h.resolution)
	entry.names = names
	entry.ok = ok
	close(entry.done)
	return names, ok
}

var notCodeLoaders = map[string]api.Loader{
	".css": api.LoaderEmpty, ".scss": api.LoaderEmpty, ".sass": api.LoaderEmpty, ".less": api.LoaderEmpty,
	".svg": api.LoaderEmpty, ".png": api.LoaderEmpty, ".jpg": api.LoaderEmpty, ".jpeg": api.LoaderEmpty,
	".gif": api.LoaderEmpty, ".webp": api.LoaderEmpty, ".avif": api.LoaderEmpty, ".ico": api.LoaderEmpty,
	".bmp": api.LoaderEmpty, ".woff": api.LoaderEmpty, ".woff2": api.LoaderEmpty, ".ttf": api.LoaderEmpty,
	".otf": api.LoaderEmpty, ".eot": api.LoaderEmpty, ".wasm": api.LoaderEmpty, ".mp3": api.LoaderEmpty,
	".mp4": api.LoaderEmpty, ".webm": api.LoaderEmpty, ".wav": api.LoaderEmpty, ".txt": api.LoaderEmpty,
	".md": api.LoaderEmpty, ".html": api.LoaderEmpty,
}

type hostExportMetafile struct {
	Inputs  map[string]struct{ Format string } `json:"inputs"`
	Outputs map[string]struct {
		EntryPoint string   `json:"entryPoint"`
		Exports    []string `json:"exports"`
	} `json:"outputs"`
}

func readHostExportNames(specifier string, platform model.Platform, resolution model.HostResolution) ([]string, bool) {
	esbuildPlatform := api.PlatformNode
	conditions := slices.Clone(resolution.Conditions)
	if platform == model.PlatformBrowser {
		esbuildPlatform = api.PlatformBrowser
		conditions = append(conditions, "module")
	}
	result := api.Build(api.BuildOptions{
		EntryPoints:   []string{specifier},
		AbsWorkingDir: resolution.Dir,
		Outdir:        resolution.Dir,
		Bundle:        true,
		Format:        api.FormatESModule,
		Platform:      esbuildPlatform,
		Conditions:    conditions,
		TsconfigRaw:   "{}",
		Loader:        notCodeLoaders,
		Write:         false,
		Metafile:      true,
		LogLevel:      api.LogLevelSilent,
	})
	if len(result.Errors) > 0 || result.Metafile == "" {
		return nil, false
	}
	var meta hostExportMetafile
	if err := json.Unmarshal([]byte(result.Metafile), &meta); err != nil {
		return nil, false
	}
	var entryPoint string
	var exports []string
	for _, out := range meta.Outputs {
		if out.EntryPoint != "" {
			entryPoint = out.EntryPoint
			exports = out.Exports
			break
		}
	}
	if entryPoint == "" || meta.Inputs[entryPoint].Format != "esm" {
		return nil, false
	}
	for i := range result.OutputFiles {
		if strings.HasSuffix(result.OutputFiles[i].Path, ".js") {
			if strings.Contains(string(result.OutputFiles[i].Contents), "__reExport(") {
				return nil, false
			}
			return exports, true
		}
	}
	return nil, false
}
