package fleet

import (
	"context"
	"crypto/sha256"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ModelOption describes an available LLM model discovered from the pig CLI.
type ModelOption struct {
	ID            string `json:"id"`
	Provider      string `json:"provider"`
	Model         string `json:"model"`
	Context       string `json:"context"`
	ContextWindow int    `json:"contextWindow,omitempty"`
	MaxOut        string `json:"maxOut"`
	Thinking      bool   `json:"thinking"`
	Images        bool   `json:"images"`
}

const (
	modelCacheTTL     = 60 * time.Second
	modelProbeTimeout = 15 * time.Second
)

type modelProbe struct {
	done   chan struct{}
	models []ModelOption // set before done closes; empty when the probe failed
	ok     bool          // true when the pig CLI probe succeeded
}

type modelCacheEntry struct {
	models    []ModelOption
	fetchedAt time.Time
}

// modelCacheKey is a CLI and the keys it was given, as a digest.
type modelCacheKey struct {
	pigBin string
	env    [sha256.Size]byte
}

var (
	modelCacheMu sync.Mutex
	modelCache   = make(map[modelCacheKey]modelCacheEntry)
	// modelProbes holds the probe under way for each binary, for concurrent callers to share.
	modelProbes = make(map[modelCacheKey]*modelProbe)
	// runModelProbe executes `<pigBin> --list-models`; overridden in tests for fast,
	// cross-platform deterministic verification without spawning external processes.
	runModelProbeMu sync.RWMutex
	runModelProbe   = defaultRunModelProbe
)

func defaultRunModelProbe(ctx context.Context, pigBin string, env []string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, pigBin, "--list-models")
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	cleanup := configureFleetProcessGroup(cmd, defaultFleetKillGrace)
	defer cleanup()
	return cmd.Output()
}

// DiscoverModels locates the pig binary via DiscoverHarnesses(binDirs...), invokes
// `pig --list-models` with a 15s timeout, parses the tabular output, and caches
// the result in memory for 60s.
func DiscoverModels(binDirs ...string) []ModelOption {
	return DiscoverModelsWith(nil, binDirs...)
}

// DiscoverModelsWith is DiscoverModels with env added to the CLI's environment: the keys the server holds, which
// decide the models listed.
func DiscoverModelsWith(env []string, binDirs ...string) []ModelOption {
	models, _ := DiscoverModelsWithStatus(env, binDirs...)
	return models
}

// DiscoverModelsWithStatus behaves like DiscoverModelsWith and also reports whether a pig CLI
// binary was found and probed successfully. Callers can fall back to in-process model discovery
// when ok is false (for example on fresh installs where pig is not bundled or on PATH).
func DiscoverModelsWithStatus(env []string, binDirs ...string) ([]ModelOption, bool) {
	pigBin := findPigBinary(binDirs...)
	if pigBin == "" {
		return []ModelOption{}, false
	}
	at := modelCacheKey{pigBin: pigBin, env: sha256.Sum256([]byte(strings.Join(env, "\x00")))}

	modelCacheMu.Lock()
	if entry, ok := modelCache[at]; ok && time.Since(entry.fetchedAt) < modelCacheTTL {
		modelCacheMu.Unlock()
		return slices.Clone(entry.models), true
	}
	if running := modelProbes[at]; running != nil {
		modelCacheMu.Unlock()
		<-running.done
		return slices.Clone(running.models), running.ok
	}
	mine := &modelProbe{done: make(chan struct{}), models: []ModelOption{}}
	modelProbes[at] = mine
	modelCacheMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), modelProbeTimeout)
	defer cancel()

	runModelProbeMu.RLock()
	probe := runModelProbe
	runModelProbeMu.RUnlock()

	raw, err := probe(ctx, pigBin, env)
	modelCacheMu.Lock()
	defer modelCacheMu.Unlock()
	if err == nil {
		mine.models = parseModelsTable(string(raw))
		mine.ok = true
	}
	// A probe that began before a reset may have read what the reset was for: its own callers get it, nobody later.
	if modelProbes[at] == mine {
		delete(modelProbes, at)
		if err == nil {
			modelCache[at] = modelCacheEntry{models: mine.models, fetchedAt: time.Now()}
		}
	}
	close(mine.done)
	return slices.Clone(mine.models), mine.ok
}

// ResetModelCache forgets the models found: the providers or their keys changed.
func ResetModelCache() {
	modelCacheMu.Lock()
	modelCache = make(map[modelCacheKey]modelCacheEntry)
	modelProbes = make(map[modelCacheKey]*modelProbe)
	modelCacheMu.Unlock()
}

func findPigBinary(binDirs ...string) string {
	harnesses := DiscoverHarnesses(binDirs...)
	// Prefer exact "pig" binary first.
	for _, h := range harnesses {
		if h.ID == "pig" && h.BinaryPath != "" {
			return h.BinaryPath
		}
	}
	// Fallback to any pig-* harness binary if exact "pig" is not present.
	if len(harnesses) > 0 && harnesses[0].BinaryPath != "" {
		return harnesses[0].BinaryPath
	}
	// Only fall back to PATH lookup when caller didn't constrain binDirs.
	if len(binDirs) == 0 {
		if p, err := exec.LookPath("pig"); err == nil {
			return p
		}
	}
	return ""
}

func parseModelsTable(raw string) []ModelOption {
	lines := strings.Split(raw, "\n")
	models := make([]ModelOption, 0, len(lines))
	seen := make(map[string]bool)
	inTable := false // with no models, pig prints a sentence in place of the table

	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		// The rows follow the header ("provider  model  context  max-out  thinking  images").
		if strings.EqualFold(fields[0], "provider") && strings.EqualFold(fields[1], "model") {
			inTable = true
			continue
		}
		if !inTable {
			continue
		}
		// Skip decorative separator lines (e.g. "----")
		if strings.Trim(fields[0], "-=_") == "" {
			continue
		}

		provider := fields[0]
		model := fields[1]
		id := provider + "/" + model
		if seen[id] {
			continue
		}
		seen[id] = true

		opt := ModelOption{
			ID:       id,
			Provider: provider,
			Model:    model,
		}
		if len(fields) >= 3 {
			opt.Context = fields[2]
			if cw := parseContextWindow(fields[2]); cw > 0 {
				opt.ContextWindow = cw
			}
		}
		if len(fields) >= 4 {
			opt.MaxOut = fields[3]
		}
		if len(fields) >= 5 {
			opt.Thinking = parseBoolField(fields[4])
		}
		if len(fields) >= 6 {
			opt.Images = parseBoolField(fields[5])
		}
		models = append(models, opt)
	}
	return models
}

func parseBoolField(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "yes", "true", "1", "y":
		return true
	default:
		return false
	}
}

// parseContextWindow parses context window sizes such as "200k", "1M", "128000", "200,000".
// Returns 0 when the field is absent, "-", or not a positive integer/scaled number.
func parseContextWindow(raw string) int {
	s := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(raw, ",", "")))
	if s == "" || s == "-" || s == "n/a" || s == "unknown" {
		return 0
	}
	mult := 1.0
	switch {
	case strings.HasSuffix(s, "k"):
		mult = 1000
		s = strings.TrimSuffix(s, "k")
	case strings.HasSuffix(s, "m"):
		mult = 1000000
		s = strings.TrimSuffix(s, "m")
	}
	val, err := strconv.ParseFloat(s, 64)
	if err != nil || val <= 0 {
		return 0
	}
	return int(val * mult)
}
