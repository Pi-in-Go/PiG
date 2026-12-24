// SPDX-License-Identifier: MIT

package runtime

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// pluginManifestLimit bounds plugin.json and package.json as read: they are anyone's files.
const pluginManifestLimit = 256 << 10

// adoptPiRoamPlugins gives each installed Pi Roam plugin that has only a plugin.json the package.json the plugin host
// finds plugins by. It writes that one file into the installed folder, changes none of the plugin's own, and leaves a
// linked folder (someone's checkout) alone. It returns what it could not read, one line each.
func adoptPiRoamPlugins(root string) []string {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var problems []string
	for _, entry := range entries {
		dir := filepath.Join(root, entry.Name())
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		if err := adoptPiRoamPlugin(dir); err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", entry.Name(), err))
		}
	}
	return problems
}

func adoptPiRoamPlugin(dir string) error {
	target := filepath.Join(dir, "package.json")
	if _, err := os.Lstat(target); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	info, err := os.Lstat(filepath.Join(dir, "plugin.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() > pluginManifestLimit {
		return errors.New("plugin.json: not a plain file of a sensible size")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "plugin.json"))
	if err != nil {
		return err
	}
	var manifest struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return fmt.Errorf("plugin.json: %w", err)
	}
	if !isPiRoamPluginName(manifest.Name) {
		return fmt.Errorf("plugin.json: name %.64q is not <author>.<plugin>", manifest.Name)
	}
	out, err := json.MarshalIndent(map[string]any{
		"name": manifest.Name, "version": manifest.Version, "private": true, "type": "module",
		"description": "Written by PiG Roam from plugin.json.",
	}, "", "  ")
	if err != nil {
		return err
	}
	// Exclusive: a file that appeared meanwhile is the plugin's own.
	f, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(append(out, '\n'))
	return errors.Join(err, f.Close())
}

// isPiRoamPluginName is upstream's shape of a plugin's name: two or more parts of small letters, digits and single
// hyphens, joined by dots (src/api/v1/shared/plugin.ts). Shipped names (`pi.`) are not an author's to use.
func isPiRoamPluginName(name string) bool {
	parts := strings.Split(name, ".")
	if len(name) > 128 || len(parts) < 2 || parts[0] == "pi" {
		return false
	}
	for _, part := range parts {
		if part == "" || strings.Trim(part, "abcdefghijklmnopqrstuvwxyz0123456789-") != "" || part[0] == '-' || part[len(part)-1] == '-' || strings.Contains(part, "--") {
			return false
		}
	}
	return true
}
