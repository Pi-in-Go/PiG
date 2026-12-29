package testingkit

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins/build"
	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins/model"
)

// Plugin facet discovery and build helpers
// (apps/p4/src/api/v1/testing/plugin-facet.ts).

// BuiltInPlugin returns the directory path of built-in plugin name inside pluginsRoot.
func BuiltInPlugin(pluginsRoot, name string) string {
	return filepath.Join(pluginsRoot, name)
}

// PluginFacetOptions configures where PluginFacet discovers a plugin.
type PluginFacetOptions struct {
	Root        string
	PluginsRoot string
	API         *model.AppApi
	Kinds       []string
	Platform    model.Platform
}

// BuiltPluginFacet is the result of building a plugin facet via BuildPluginFacet.
type BuiltPluginFacet struct {
	Plugin model.Plugin
	Kind   string
	Built  model.BuiltFacet
}

var (
	builtFacetsMu sync.Mutex
	builtFacets   = make(map[string]BuiltPluginFacet)
)

// BuildPluginFacet discovers the plugin in dir (relative or absolute) within
// opts.Root (or opts.PluginsRoot if dir is a direct child, else a temporary root
// symlink), builds its facet of kind, and caches successful builds per
// (kind, root, realDir).
func BuildPluginFacet(
	dir string,
	kind string,
	ctx context.Context,
	opts PluginFacetOptions,
) (BuiltPluginFacet, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	realDir, err := model.Realpath(dir)
	if err != nil {
		return BuiltPluginFacet{}, fmt.Errorf("pluginFacet: %s: %w", dir, err)
	}
	var rootReal string
	if opts.Root != "" {
		rootReal, err = model.Realpath(opts.Root)
		if err != nil {
			return BuiltPluginFacet{}, fmt.Errorf("pluginFacet: root %s: %w", opts.Root, err)
		}
	}
	key := fmt.Sprintf("%s %s %s", kind, rootReal, realDir)

	builtFacetsMu.Lock()
	if cached, ok := builtFacets[key]; ok {
		builtFacetsMu.Unlock()
		return cached, nil
	}
	builtFacetsMu.Unlock()

	kinds := opts.Kinds
	if len(kinds) == 0 {
		kinds = []string{"server", "worker", "web"}
	}
	platform := opts.Platform
	if platform == "" {
		if kind == "web" {
			platform = model.PlatformBrowser
		} else {
			platform = model.PlatformNode
		}
	}

	built, err := discoverAndBuild(realDir, rootReal, opts.PluginsRoot, kind, platform, kinds, opts.API, ctx)
	if err != nil {
		return BuiltPluginFacet{}, err
	}

	builtFacetsMu.Lock()
	builtFacets[key] = built
	builtFacetsMu.Unlock()
	return built, nil
}

func discoverAndBuild(
	realDir, rootReal, pluginsRoot, kind string,
	platform model.Platform,
	kinds []string,
	api *model.AppApi,
	ctx context.Context,
) (BuiltPluginFacet, error) {
	if rootReal != "" {
		return findAndBuildIn(realDir, rootReal, kind, platform, kinds, api, ctx)
	}
	if pluginsRoot != "" {
		builtInReal, err := model.Realpath(pluginsRoot)
		if err == nil && filepath.Dir(realDir) == builtInReal {
			return findAndBuildIn(realDir, builtInReal, kind, platform, kinds, api, ctx)
		}
	}
	own, err := os.MkdirTemp("", "p4-plugin-facet-*")
	if err != nil {
		return BuiltPluginFacet{}, err
	}
	defer func() {
		_ = os.RemoveAll(own)
	}()
	if err := os.Symlink(realDir, filepath.Join(own, filepath.Base(realDir))); err != nil {
		return BuiltPluginFacet{}, err
	}
	return findAndBuildIn(realDir, own, kind, platform, kinds, api, ctx)
}

func findAndBuildIn(
	realDir, root, kind string,
	platform model.Platform,
	kinds []string,
	api *model.AppApi,
	ctx context.Context,
) (BuiltPluginFacet, error) {
	disc, err := model.DiscoverPlugins(
		[]model.PluginRoot{{Path: root, Required: true}},
		model.DiscoveryOptions{Kinds: kinds},
		ctx,
	)
	if err != nil {
		return BuiltPluginFacet{}, err
	}
	var found *model.Plugin
	for i := range disc.Plugins {
		if disc.Plugins[i].Dir == realDir {
			found = &disc.Plugins[i]
			break
		}
	}
	if found == nil {
		var problemMsg string
		for _, prob := range disc.Problems {
			if prob.Path == realDir {
				problemMsg = prob.Error
				break
			}
		}
		if problemMsg != "" {
			return BuiltPluginFacet{}, fmt.Errorf("pluginFacet: %s is no plugin of %s: %s", realDir, root, problemMsg)
		}
		return BuiltPluginFacet{}, fmt.Errorf("pluginFacet: %s is no plugin of %s", realDir, root)
	}
	built, err := build.BuildFacet(*found, kind, model.BuildOptions{
		Platform: platform,
		Plugins:  disc.Plugins,
		Api:      api,
	}, ctx)
	if err != nil {
		return BuiltPluginFacet{}, err
	}
	if built.Kind == model.BuiltFacetFailed {
		return BuiltPluginFacet{}, fmt.Errorf("pluginFacet: %s failed to build:\n%v", realDir, built.Errors)
	}
	return BuiltPluginFacet{
		Plugin: *found,
		Kind:   kind,
		Built:  built,
	}, nil
}
