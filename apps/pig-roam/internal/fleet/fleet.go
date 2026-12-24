package fleet

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"
)

// Harness describes a discovered pig* CLI binary on the local machine.
type Harness struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	BinaryPath     string    `json:"binaryPath"`
	Size           int64     `json:"size"`
	ModTime        time.Time `json:"modTime"`
	Description    string    `json:"description"`
	Capabilities   []string  `json:"capabilities"`
	ThinkingLevels []string  `json:"thinkingLevels,omitempty"`
	Accent         string    `json:"accent"`
	Args           []string  `json:"args,omitempty"`
	Source         string    `json:"source,omitempty"`
}

// HarnessDecl describes a harness declared by a plugin manifest (harness.json).
type HarnessDecl struct {
	ID             string   `json:"id"`
	Label          string   `json:"label"`
	Binary         string   `json:"binary"`
	Args           []string `json:"args,omitempty"`
	Description    string   `json:"description,omitempty"`
	Capabilities   []string `json:"capabilities,omitempty"`
	ThinkingLevels []string `json:"thinkingLevels,omitempty"`
	Accent         string   `json:"accent,omitempty"`
	PluginName     string   `json:"-"`
}

// Validate checks that a plugin-declared harness manifest has a safe ID, label, and binary name.
func (d HarnessDecl) Validate() error {
	id := strings.TrimSpace(d.ID)
	if id == "" {
		return fmt.Errorf("harness manifest missing required field \"id\"")
	}
	if !validHarnessIDRe.MatchString(id) {
		return fmt.Errorf("harness manifest id %q must match ^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$", id)
	}
	if strings.TrimSpace(d.Label) == "" {
		return fmt.Errorf("harness manifest %q missing required field \"label\"", id)
	}
	bin := strings.TrimSpace(d.Binary)
	if bin == "" {
		return fmt.Errorf("harness manifest %q missing required field \"binary\"", id)
	}
	if strings.ContainsAny(bin, `/\`) || bin == "." || bin == ".." {
		return fmt.Errorf("harness manifest %q binary %q must be a bare executable name", id, bin)
	}
	return nil
}

// DefaultPiGThinkingLevels is the ordered set of 7 thinking levels accepted by PiG harnesses
// via `--thinking <level>` (mirrors internal/harness/contract.go THINKING_LEVELS).
var DefaultPiGThinkingLevels = []string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}

type harnessMeta struct {
	name           string
	description    string
	capabilities   []string
	thinkingLevels []string
	accent         string
	order          int
}

var knownHarnesses = map[string]harnessMeta{
	"pig-codex": {
		name:         "Codex",
		description:  "Command center, rollouts, diffs & subagent orchestration",
		capabilities: []string{"command-center", "rollouts", "diffs", "subagents"},
		accent:       "#10b981",
		order:        1,
	},
	"pig-dsh": {
		name:         "DSH",
		description:  "AppFrame workspace with presets, goals & structured workflows",
		capabilities: []string{"presets", "goals", "workflows", "app-frame"},
		accent:       "#6366f1",
		order:        2,
	},
	"pig-codewhale": {
		name:         "CodeWhale",
		description:  "Parallel coding fleets, receipts & verifiable execution",
		capabilities: []string{"fleets", "receipts", "parallel-agents", "audit"},
		accent:       "#0ea5e9",
		order:        3,
	},
	"pig-opencode": {
		name:         "OpenCode",
		description:  "Themeable coding harness with session undo & LSP diagnostics",
		capabilities: []string{"themes", "undo", "sessions", "lsp"},
		accent:       "#f59e0b",
		order:        4,
	},
	"pig-atelier": {
		name:         "Atelier",
		description:  "Design studio & template-driven crafting harness",
		capabilities: []string{"studio", "templates", "design-systems"},
		accent:       "#ec4899",
		order:        5,
	},
	"pig-atelier-batteries": {
		name:         "Atelier Batteries",
		description:  "Full-featured Atelier bundle with batteries-included packs",
		capabilities: []string{"studio", "batteries", "templates"},
		accent:       "#db2777",
		order:        6,
	},
	"pig-hermes": {
		name:         "Hermes",
		description:  "Messaging, routing & multi-channel automation harness",
		capabilities: []string{"messaging", "routing", "automations"},
		accent:       "#8b5cf6",
		order:        7,
	},
	"pig-slate": {
		name:         "Slate",
		description:  "Minimal high-speed coding harness & scratchpad TUI",
		capabilities: []string{"minimal-tui", "fast-edit", "scratchpads"},
		accent:       "#64748b",
		order:        8,
	},
	"pig-lens": {
		name:         "Lens",
		description:  "Deep diagnostics, inspection & telemetry harness",
		capabilities: []string{"diagnostics", "inspection", "telemetry"},
		accent:       "#14b8a6",
		order:        9,
	},
	"pig-community-packs": {
		name:         "Community Packs",
		description:  "Curated community extensions, skills & workflow packs",
		capabilities: []string{"extensions", "community-skills", "packs"},
		accent:       "#f97316",
		order:        10,
	},
	"oh-my-pig": {
		name:         "Oh My PiG",
		description:  "Go port of oh-my-pi (omp) coding harness with powerline TUI",
		capabilities: []string{"omp", "powerline", "skills", "subagents"},
		accent:       "#25c99b",
		order:        11,
	},
	"oh-my-hermes-pig": {
		name:         "Oh My Hermes PiG",
		description:  "Hermes + oh-my-pi fused coding harness",
		capabilities: []string{"hermes", "omp", "automations"},
		accent:       "#8b5cf6",
		order:        12,
	},
	"pig-freehand": {
		name:         "Freehand",
		description:  "Freehand editable-transcript agent harness",
		capabilities: []string{"freehand", "transcript", "minimal"},
		accent:       "#f59e0b",
		order:        13,
	},
	"pig": {
		name:         "PiG Core",
		description:  "Core Pi-in-Go runtime with extensions, MCP & RPC modes",
		capabilities: []string{"core-runtime", "extensions", "mcp", "rpc"},
		accent:       "#e11d48",
		order:        14,
	},
}

var versionedBinaryRe = regexp.MustCompile(`^pig-\d+\.\d+`)
var validHarnessIDRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)

// DefaultBinDirs returns the default binary search directories for pig* harnesses: ~/.local/bin, then, where another
// installer put pig, that folder. An app started from a desktop has not the shell's PATH, so the folders are named.
func DefaultBinDirs() []string {
	var dirs []string
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		dirs = append(dirs, filepath.Join(home, ".local", "bin"))
	}
	pig, more := "pig", []string{"/opt/homebrew/bin", "/home/linuxbrew/.linuxbrew/bin", "/usr/local/bin"}
	if runtime.GOOS == "windows" {
		pig, more = "pig.exe", nil
		if local := os.Getenv("LOCALAPPDATA"); local != "" {
			more = []string{filepath.Join(local, "Programs", "pig")} // install.ps1's
		}
	}
	for _, dir := range more {
		if info, err := os.Stat(filepath.Join(dir, pig)); err == nil && !info.IsDir() && !slices.Contains(dirs, dir) {
			dirs = append(dirs, dir)
		}
	}
	return dirs
}

// DiscoverHarnesses scans binDirs (or DefaultBinDirs when empty) for installed pig* binaries.
// Versioned backups (e.g. pig-0.9.0), .bak/.prev files, and pig-roam/pig-roam-cli itself are excluded.
func DiscoverHarnesses(binDirs ...string) []Harness {
	if len(binDirs) == 0 {
		binDirs = DefaultBinDirs()
	}

	seen := make(map[string]struct{})
	var out []Harness

	for _, dir := range binDirs {
		if dir == "" {
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			id := normalizeHarnessID(name)
			if !isHarnessBinaryName(name, id) {
				continue
			}
			if _, dup := seen[id]; dup {
				continue
			}

			fullPath := filepath.Join(dir, name)
			info, err := os.Stat(fullPath)
			if err != nil || info.IsDir() {
				continue
			}
			if runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
				continue
			}

			seen[id] = struct{}{}
			out = append(out, buildHarness(id, fullPath, info))
		}
	}

	sort.Slice(out, func(i, j int) bool {
		oi, oki := harnessOrder(out[i].ID)
		oj, okj := harnessOrder(out[j].ID)
		if oki && okj {
			return oi < oj
		}
		if oki != okj {
			return oki
		}
		return out[i].ID < out[j].ID
	})

	return out
}

// DiscoverHarnessesWithDecls scans binDirs for installed pig* binaries and also resolves
// any plugin-declared harnesses whose binary is present in binDirs.
func DiscoverHarnessesWithDecls(decls []HarnessDecl, binDirs ...string) []Harness {
	if len(binDirs) == 0 {
		binDirs = DefaultBinDirs()
	}
	base := DiscoverHarnesses(binDirs...)
	if len(decls) == 0 {
		return base
	}
	byID := make(map[string]int, len(base))
	for i, h := range base {
		byID[h.ID] = i
	}
	for _, d := range decls {
		if err := d.Validate(); err != nil {
			continue
		}
		id := strings.TrimSpace(d.ID)
		binPath, info, ok := findBinaryInDirs(strings.TrimSpace(d.Binary), binDirs)
		if !ok {
			continue
		}
		argsCopy := append([]string(nil), d.Args...)
		caps := append([]string(nil), d.Capabilities...)
		if len(caps) == 0 {
			caps = []string{"cli", "json-stream"}
		}
		desc := strings.TrimSpace(d.Description)
		if desc == "" {
			desc = "Plugin-declared harness (" + strings.TrimSpace(d.Binary) + ")"
		}
		accent := strings.TrimSpace(d.Accent)
		if accent == "" {
			accent = "#64748b"
		}
		source := "plugin"
		if strings.TrimSpace(d.PluginName) != "" {
			source = "plugin:" + strings.TrimSpace(d.PluginName)
		}
		var levels []string
		if len(d.ThinkingLevels) > 0 {
			levels = append([]string(nil), d.ThinkingLevels...)
		} else if isPiGBinaryID(id) {
			levels = append([]string(nil), DefaultPiGThinkingLevels...)
		}
		h := Harness{
			ID:             id,
			Name:           strings.TrimSpace(d.Label),
			BinaryPath:     binPath,
			Size:           info.Size(),
			ModTime:        info.ModTime().UTC(),
			Description:    desc,
			Capabilities:   caps,
			ThinkingLevels: levels,
			Accent:         accent,
			Args:           argsCopy,
			Source:         source,
		}
		if idx, exists := byID[id]; exists {
			base[idx] = h
		} else {
			byID[id] = len(base)
			base = append(base, h)
		}
	}
	sort.Slice(base, func(i, j int) bool {
		oi, oki := harnessOrder(base[i].ID)
		oj, okj := harnessOrder(base[j].ID)
		if oki && okj {
			return oi < oj
		}
		if oki != okj {
			return oki
		}
		return base[i].ID < base[j].ID
	})
	return base
}

// ResolveHarnessWithDecls looks up an installed harness by ID, including plugin-declared harnesses.
func ResolveHarnessWithDecls(id string, decls []HarnessDecl, binDirs ...string) (Harness, bool) {
	id = strings.TrimSpace(id)
	if id == "" {
		return Harness{}, false
	}
	for _, h := range DiscoverHarnessesWithDecls(decls, binDirs...) {
		if h.ID == id {
			return h, true
		}
	}
	return Harness{}, false
}

func findBinaryInDirs(binaryName string, binDirs []string) (string, os.FileInfo, bool) {
	candidates := []string{binaryName}
	if runtime.GOOS == "windows" && !strings.HasSuffix(strings.ToLower(binaryName), ".exe") {
		candidates = append(candidates, binaryName+".exe")
	}
	for _, dir := range binDirs {
		if strings.TrimSpace(dir) == "" {
			continue
		}
		for _, cand := range candidates {
			fullPath := filepath.Join(dir, cand)
			info, err := os.Stat(fullPath)
			if err != nil || info.IsDir() {
				continue
			}
			if runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
				continue
			}
			return fullPath, info, true
		}
	}
	return "", nil, false
}

// ResolveHarness looks up an installed harness by ID from the allowed binDirs.
func ResolveHarness(id string, binDirs ...string) (Harness, bool) {
	id = strings.TrimSpace(id)
	if id == "" {
		return Harness{}, false
	}
	for _, h := range DiscoverHarnesses(binDirs...) {
		if h.ID == id {
			return h, true
		}
	}
	return Harness{}, false
}

func normalizeHarnessID(name string) string {
	lower := strings.ToLower(name)
	if strings.HasSuffix(lower, ".exe") {
		return name[:len(name)-4]
	}
	return name
}

func isHarnessBinaryName(rawName, id string) bool {
	lower := strings.ToLower(rawName)
	for _, badSuffix := range []string{".bak", ".prev", ".tmp", ".orig", ".old", ".disabled", "~"} {
		if strings.HasSuffix(lower, badSuffix) {
			return false
		}
	}
	// Exclude PiG Roam's own binaries and daemons like pigstyd-green.
	if id == "pig-roam" || id == "pig-roam-cli" {
		return false
	}
	// Include pig, pig-*, and oh-my-*-pig harnesses.
	isPig := id == "pig" || strings.HasPrefix(id, "pig-")
	isOhMy := strings.HasPrefix(id, "oh-my-") && strings.HasSuffix(id, "-pig")
	if !isPig && !isOhMy {
		return false
	}
	if versionedBinaryRe.MatchString(id) {
		return false
	}
	return true
}

func harnessOrder(id string) (int, bool) {
	meta, ok := knownHarnesses[id]
	return meta.order, ok
}

func isPiGBinaryID(id string) bool {
	return id == "pig" || strings.HasPrefix(id, "pig-") || (strings.HasPrefix(id, "oh-my-") && strings.HasSuffix(id, "-pig"))
}

func buildHarness(id, fullPath string, info os.FileInfo) Harness {
	if meta, ok := knownHarnesses[id]; ok {
		caps := make([]string, len(meta.capabilities))
		copy(caps, meta.capabilities)
		levels := meta.thinkingLevels
		if levels == nil && isPiGBinaryID(id) {
			levels = append([]string(nil), DefaultPiGThinkingLevels...)
		}
		return Harness{
			ID:             id,
			Name:           meta.name,
			BinaryPath:     fullPath,
			Size:           info.Size(),
			ModTime:        info.ModTime().UTC(),
			Description:    meta.description,
			Capabilities:   caps,
			ThinkingLevels: levels,
			Accent:         meta.accent,
		}
	}

	display := strings.TrimPrefix(id, "pig-")
	parts := strings.Split(display, "-")
	for i, p := range parts {
		if len(p) > 0 {
			parts[i] = strings.ToUpper(p[:1]) + p[1:]
		}
	}
	var levels []string
	if isPiGBinaryID(id) {
		levels = append([]string(nil), DefaultPiGThinkingLevels...)
	}
	return Harness{
		ID:             id,
		Name:           strings.Join(parts, " "),
		BinaryPath:     fullPath,
		Size:           info.Size(),
		ModTime:        info.ModTime().UTC(),
		Description:    "Installed PiG harness binary",
		Capabilities:   []string{"cli", "json-stream"},
		ThinkingLevels: levels,
		Accent:         "#64748b",
	}
}
