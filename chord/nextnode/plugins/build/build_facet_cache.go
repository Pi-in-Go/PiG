package build

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins/model"
)

// Ports packages/chord/src/node/plugins/facet-cache.ts. A facet build cache for test harnesses (decision "A facet build
// cache for test harnesses"): the facets a test run's processes build for plugins of the run's own checkout, kept in
// the run's own directory, so every test server and test process of the run takes a facet another one built.

// FacetCacheOptions is what NewFacetCache takes.
type FacetCacheOptions struct {
	// Dir is the run's own directory (made for the run, removed after it).
	Dir string
	// Under are the directories the run never changes (a checkout): only their plugins' facets are kept and taken.
	Under []string
}

type keptAsset struct {
	Name  string `json:"name"`
	Bytes string `json:"bytes"`
}

type keptFacet struct {
	Plugin string             `json:"plugin"`
	Facet  string             `json:"facet"`
	Source string             `json:"source"`
	Digest string             `json:"digest"`
	Inputs []model.BuildInput `json:"inputs"`
	Copied []string           `json:"copied"`
	CSS    *model.CSS         `json:"css,omitempty"`
	Assets []keptAsset        `json:"assets"`
	Api    *model.BuiltApi    `json:"api,omitempty"`
}

const keptExt = ".json"

// FacetCache keeps built facets on disk for plugins under unchanging directories.
type FacetCache struct {
	dir   string
	under []string

	mu       sync.Mutex
	kept     map[string]map[string]keptFacet
	building map[string]chan struct{}
}

// NewFacetCache creates a FacetCache backed by options.Dir for plugins under options.Under.
func NewFacetCache(options FacetCacheOptions) *FacetCache {
	return &FacetCache{
		dir:      options.Dir,
		under:    slices.Clone(options.Under),
		kept:     map[string]map[string]keptFacet{},
		building: map[string]chan struct{}{},
	}
}

// Facet returns plugin's facet of kind as BuildFacet makes it with options: a kept one when one fits, else a new build,
// kept when it may be. A plugin outside the run's unchanging directories is built every time.
func (c *FacetCache) Facet(plugin model.Plugin, kind string, options model.BuildOptions, ctx context.Context) (model.BuiltFacet, error) {
	if !c.unchanging(plugin, options) {
		return BuildFacet(plugin, kind, options, ctx)
	}
	key := facetCacheKey(plugin, kind, options)
	for {
		if built, ok := c.take(key); ok {
			return built, nil
		}
		c.mu.Lock()
		wait := c.building[key]
		if wait == nil {
			done := make(chan struct{})
			c.building[key] = done
			c.mu.Unlock()
			built, err := c.build(key, plugin, kind, options, ctx)
			c.mu.Lock()
			delete(c.building, key)
			close(done)
			c.mu.Unlock()
			return built, err
		}
		c.mu.Unlock()
		select {
		case <-wait:
		case <-ctx.Done():
			return model.BuiltFacet{}, context.Cause(ctx)
		}
	}
}

func (c *FacetCache) unchanging(plugin model.Plugin, options model.BuildOptions) bool {
	places := []string{plugin.Root, plugin.Dir}
	if options.Api != nil && options.Api.Files != nil {
		places = append(places, options.Api.Files.Dir)
	}
	if options.HostExports != nil {
		places = append(places, options.HostExports.Resolution().Dir)
	}
	for _, place := range places {
		if place == "" {
			continue
		}
		matched := false
		for _, dir := range c.under {
			if model.Within(dir, place) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

func (c *FacetCache) take(key string) (model.BuiltFacet, bool) {
	c.mu.Lock()
	perKey := c.kept[key]
	if perKey == nil {
		perKey = map[string]keptFacet{}
		c.kept[key] = perKey
	}
	c.mu.Unlock()

	entries, err := os.ReadDir(filepath.Join(c.dir, key))
	if err != nil {
		return model.BuiltFacet{}, false
	}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, keptExt) {
			continue
		}
		c.mu.Lock()
		each, ok := perKey[name]
		c.mu.Unlock()
		if !ok {
			raw, readErr := os.ReadFile(filepath.Join(c.dir, key, name))
			if readErr != nil {
				continue
			}
			if jsonErr := json.Unmarshal(raw, &each); jsonErr != nil {
				continue
			}
			c.mu.Lock()
			perKey[name] = each
			c.mu.Unlock()
		}
		if facetFits(each) {
			return builtOfKept(each), true
		}
	}
	return model.BuiltFacet{}, false
}

func (c *FacetCache) build(key string, plugin model.Plugin, kind string, options model.BuildOptions, ctx context.Context) (model.BuiltFacet, error) {
	built, err := BuildFacet(plugin, kind, options, ctx)
	if err != nil {
		return model.BuiltFacet{}, err
	}
	if built.Kind == model.BuiltFacetScript {
		c.write(key, built)
	}
	return built, nil
}

func (c *FacetCache) write(key string, built model.BuiltFacet) {
	assets := make([]keptAsset, len(built.Assets))
	for i, a := range built.Assets {
		assets[i] = keptAsset{Name: a.Name, Bytes: base64.StdEncoding.EncodeToString(a.Bytes)}
	}
	kept := keptFacet{
		Plugin: built.Plugin,
		Facet:  built.Facet,
		Source: built.Source,
		Digest: built.Digest,
		Inputs: slices.Clone(built.Inputs),
		Copied: slices.Clone(built.Copied),
		CSS:    built.CSS,
		Assets: assets,
		Api:    built.Api,
	}
	text, err := json.Marshal(kept)
	if err != nil {
		return
	}
	name := model.ContentHash(text) + keptExt
	dir := filepath.Join(c.dir, key)
	// Not recursive: a run's directory removed (the run ended or was stopped) is never made again.
	if err := os.Mkdir(dir, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
		return
	}
	aside := filepath.Join(dir, name+"."+strconv.Itoa(os.Getpid())+".tmp")
	if err := os.WriteFile(aside, text, 0o644); err != nil {
		return
	}
	if err := os.Rename(aside, filepath.Join(dir, name)); err != nil {
		_ = os.Remove(aside)
		return
	}
	c.mu.Lock()
	if perKey := c.kept[key]; perKey != nil {
		perKey[name] = kept
	}
	c.mu.Unlock()
}

func facetCacheKey(plugin model.Plugin, kind string, options model.BuildOptions) string {
	publicPath := "/"
	if options.PublicPath != nil {
		publicPath = *options.PublicPath
	}
	var hostRes *model.HostResolution
	if options.HostExports != nil {
		res := options.HostExports.Resolution()
		hostRes = &res
	}
	parts := []any{
		runtime.Version(),
		kind,
		options.Platform,
		options.HostPackages,
		publicPath,
		options.Api,
		hostRes,
		plugin.Name,
		plugin.Layout,
		plugin.Root,
		plugin.Dir,
		plugin.Facets[kind],
		plugin.Manifest,
	}
	raw, _ := json.Marshal(parts)
	return model.ContentHash(raw)
}

func facetFits(kept keptFacet) bool {
	for _, in := range kept.Inputs {
		real, err := model.Realpath(in.File)
		if err != nil || real != in.File {
			return false
		}
		info, err := os.Lstat(in.File)
		if err != nil || !info.Mode().IsRegular() {
			return false
		}
		raw, err := os.ReadFile(in.File)
		if err != nil || model.ContentHash(raw) != in.Hash {
			return false
		}
	}
	return true
}

func builtOfKept(kept keptFacet) model.BuiltFacet {
	assets := make([]model.Asset, len(kept.Assets))
	for i, a := range kept.Assets {
		decoded, _ := base64.StdEncoding.DecodeString(a.Bytes)
		assets[i] = model.Asset{Name: a.Name, Bytes: decoded}
	}
	var css *model.CSS
	if kept.CSS != nil {
		copyCSS := *kept.CSS
		css = &copyCSS
	}
	var apiCopy *model.BuiltApi
	if kept.Api != nil {
		c := *kept.Api
		apiCopy = &c
	}
	return model.BuiltFacet{
		Kind:   model.BuiltFacetScript,
		Plugin: kept.Plugin,
		Facet:  kept.Facet,
		Source: kept.Source,
		Digest: kept.Digest,
		Inputs: slices.Clone(kept.Inputs),
		Copied: slices.Clone(kept.Copied),
		CSS:    css,
		Assets: assets,
		Api:    apiCopy,
	}
}
