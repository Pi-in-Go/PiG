package runtime

import (
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/i18n"
)

// P4GUIPluginSpec defines a self-contained web GUI plugin embedded from internal/runtime/roamgui/<domain>/.
// Workers register their domain spec in init() inside internal/runtime/roam_gui_<domain>.go so parallel
// ports never contend on a shared registry file.
type P4GUIPluginSpec struct {
	ID          string
	PackageName string
	Description string
	EntryTS     string
	Files       map[string]string // relative slash path (e.g. "card.ts") -> contents
	CSS         string            // optional stylesheet written to assets/styles.css
	Assets      map[string][]byte // other files written to assets/, by name
}

var (
	p4GUIRegistryMu sync.Mutex
	p4GUIRegistry   = make(map[string]P4GUIPluginSpec)
)

// RegisterP4GUIPlugin registers a built-in GUI plugin spec. Called from domain init() functions.
func RegisterP4GUIPlugin(spec P4GUIPluginSpec) {
	id := strings.TrimSpace(spec.ID)
	if id == "" {
		panic("RegisterP4GUIPlugin: empty ID")
	}
	if strings.TrimSpace(spec.PackageName) == "" {
		panic("RegisterP4GUIPlugin: empty PackageName for " + id)
	}
	p4GUIRegistryMu.Lock()
	defer p4GUIRegistryMu.Unlock()
	if _, exists := p4GUIRegistry[id]; exists {
		panic("RegisterP4GUIPlugin: duplicate ID " + id)
	}
	p4GUIRegistry[id] = spec
}

// P4GUIPlugins returns all registered GUI plugin specs sorted by ID.
func P4GUIPlugins() []P4GUIPluginSpec {
	p4GUIRegistryMu.Lock()
	defer p4GUIRegistryMu.Unlock()
	ids := make([]string, 0, len(p4GUIRegistry))
	for id := range p4GUIRegistry {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]P4GUIPluginSpec, 0, len(ids))
	for _, id := range ids {
		out = append(out, p4GUIRegistry[id])
	}
	return out
}

// EmbedTSDir reads web.ts, optional styles.css, and companion non-test .ts/.json files from fsys under subdir. The words
// in the code that the catalogs translate go through the page's roamWord.
func EmbedTSDir(fsys embed.FS, subdir string) (entryTS string, files map[string]string, css string, err error) {
	files = make(map[string]string)
	subdir = strings.Trim(filepath.ToSlash(subdir), "/")
	walkErr := fs.WalkDir(fsys, subdir, func(path string, d fs.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		if d.IsDir() {
			return nil
		}
		rel := strings.TrimPrefix(path, subdir+"/")
		base := d.Name()
		if strings.HasSuffix(base, ".test.mjs") || strings.HasSuffix(base, ".test.ts") || strings.HasSuffix(base, "_test.mjs") {
			return nil
		}
		raw, rerr := fs.ReadFile(fsys, path)
		if rerr != nil {
			return rerr
		}
		switch {
		case rel == "web.ts":
			entryTS = i18n.MarkWords(filepath.Base(subdir), string(raw))
		case rel == "styles.css":
			css = string(raw)
		case strings.HasSuffix(base, ".ts"):
			files[rel] = i18n.MarkWords(filepath.Base(subdir), string(raw))
		case strings.HasSuffix(base, ".json"):
			files[rel] = string(raw)
		}
		return nil
	})
	if walkErr != nil {
		return "", nil, "", walkErr
	}
	if strings.TrimSpace(entryTS) == "" {
		return "", nil, "", fmt.Errorf("EmbedTSDir(%s): missing web.ts entrypoint", subdir)
	}
	return entryTS, files, css, nil
}

// SeedP4GUIPlugins writes every registered GUI plugin into root/<spec.ID>/.
func SeedP4GUIPlugins(root string) error {
	specs := P4GUIPlugins()
	if len(specs) == 0 {
		return nil
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return fmt.Errorf("create builtin gui plugins root %s: %w", root, err)
	}
	for _, spec := range specs {
		pluginDir := filepath.Join(root, spec.ID)
		if err := os.MkdirAll(pluginDir, 0o755); err != nil {
			return fmt.Errorf("create gui plugin dir %s: %w", spec.ID, err)
		}
		pkgJSON := fmt.Sprintf("{\n  \"name\": %q,\n  \"version\": \"0.1.0\",\n  \"private\": true,\n  \"type\": \"module\",\n  \"description\": %q\n}\n", spec.PackageName, spec.Description)
		if err := writeFileIfChanged(filepath.Join(pluginDir, "package.json"), []byte(pkgJSON), 0o644); err != nil {
			return fmt.Errorf("write %s/package.json: %w", spec.ID, err)
		}
		if err := writeFileIfChanged(filepath.Join(pluginDir, "web.ts"), []byte(spec.EntryTS), 0o644); err != nil {
			return fmt.Errorf("write %s/web.ts: %w", spec.ID, err)
		}
		for rel, content := range spec.Files {
			dest := filepath.Join(pluginDir, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
				return fmt.Errorf("mkdir %s/%s: %w", spec.ID, filepath.Dir(rel), err)
			}
			if err := writeFileIfChanged(dest, []byte(content), 0o644); err != nil {
				return fmt.Errorf("write %s/%s: %w", spec.ID, rel, err)
			}
		}
		for name, content := range spec.Assets {
			dest := filepath.Join(pluginDir, "assets", name)
			if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
				return fmt.Errorf("mkdir %s/assets: %w", spec.ID, err)
			}
			if err := writeFileIfChanged(dest, content, 0o644); err != nil {
				return fmt.Errorf("write %s/assets/%s: %w", spec.ID, name, err)
			}
		}
		if strings.TrimSpace(spec.CSS) != "" {
			assetDir := filepath.Join(pluginDir, "assets")
			if err := os.MkdirAll(assetDir, 0o755); err != nil {
				return fmt.Errorf("mkdir %s/assets: %w", spec.ID, err)
			}
			if err := writeFileIfChanged(filepath.Join(assetDir, "styles.css"), []byte(spec.CSS), 0o644); err != nil {
				return fmt.Errorf("write %s/assets/styles.css: %w", spec.ID, err)
			}
		}
	}
	return nil
}
