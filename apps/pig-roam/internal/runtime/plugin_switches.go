// SPDX-License-Identifier: MIT

package runtime

import (
	"context"
	"crypto/sha256"
	"fmt"
	"maps"
	"os"
	"path/filepath"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins/model"
)

// The published Chord host takes roots, not a predicate. Use its own discovery to
// choose by declared name, including individual plugins inside one repository.
// Don't change the person's folders. With no switches, use the original roots.
func (r *Runtime) selectedRoot(src, label string) (string, error) {
	if len(r.disabledPlugins) == 0 {
		return src, nil
	}
	found, err := model.ListPluginRoot(model.PluginRoot{Path: src}, model.DiscoveryOptions{Kinds: []string{"server", "worker", "web"}}, context.Background())
	if err != nil {
		return "", err
	}
	output := filepath.Join(r.chordDir, "selected-"+label)
	if err := os.MkdirAll(output, 0700); err != nil {
		return "", err
	}
	entries, err := os.ReadDir(output)
	if err != nil {
		return "", err
	}
	keep := make(map[string]bool, len(found.Plugins))
	project := func(path, name string) error {
		keep[name] = true
		return projectPlugin(path, filepath.Join(output, name))
	}
	for _, p := range found.Plugins {
		if r.disabledPlugins[p.Name] {
			continue
		}
		if p.Layout == model.LayoutFile {
			for _, path := range p.Facets {
				if err := project(path, filepath.Base(path)); err != nil {
					return "", err
				}
			}
		} else {
			name := fmt.Sprintf("plugin-%x", sha256.Sum256([]byte(p.Name)))
			if err := project(p.Dir, name); err != nil {
				return "", err
			}
		}
	}
	for _, e := range entries {
		if !keep[e.Name()] {
			if err := os.RemoveAll(filepath.Join(output, e.Name())); err != nil {
				return "", err
			}
		}
	}
	return output, nil
}

// Apply holds applyMu. A changed switch also replaces the installed-root
// snapshot and the running plugin hosts, not just the list sent to pages.
func (r *Runtime) readPluginSwitches() (bool, error) {
	cfg, err := base.ReadConfig(r.dataDir)
	if err != nil {
		return false, err
	}
	var off map[string]bool
	if cfg != nil {
		off = cfg.PluginsOff
	}
	if maps.Equal(off, r.disabledPlugins) {
		return false, nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.disabledPlugins = off
	if g := r.goPlugins; g != nil {
		g.mu.Lock()
		g.disabled = off
		g.mu.Unlock()
	}
	return true, nil
}
