package fleet

import (
	"context"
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
}

type modelCacheEntry struct {
	models    []ModelOption
	fetchedAt time.Time
}

var (
	modelCacheMu sync.Mutex
	modelCache   = make(map[string]modelCacheEntry)
	// modelProbes holds the probe under way for each binary, for concurrent callers to share.
	modelProbes = make(map[string]*modelProbe)
	// runModelProbe executes `<pigBin> --list-models`; overridden in tests for fast,
	// cross-platform deterministic verification without spawning external processes.
	runModelProbeMu sync.RWMutex
	runModelProbe   = defaultRunModelProbe
)

func defaultRunModelProbe(ctx context.Context, pigBin string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, pigBin, "--list-models")
	return cmd.Output()
}

// DiscoverModels locates the pig binary via DiscoverHarnesses(binDirs...), invokes
// `pig --list-models` with a 15s timeout, parses the tabular output, and caches
// the result in memory for 60s.
func DiscoverModels(binDirs ...string) []ModelOption {
	pigBin := findPigBinary(binDirs...)
	if pigBin == "" {
		return []ModelOption{}
	}

	modelCacheMu.Lock()
	if entry, ok := modelCache[pigBin]; ok && time.Since(entry.fetchedAt) < modelCacheTTL {
		modelCacheMu.Unlock()
		return slices.Clone(entry.models)
	}
	if running := modelProbes[pigBin]; running != nil {
		modelCacheMu.Unlock()
		<-running.done
		return slices.Clone(running.models)
	}
	mine := &modelProbe{done: make(chan struct{}), models: []ModelOption{}}
	modelProbes[pigBin] = mine
	modelCacheMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), modelProbeTimeout)
	defer cancel()

	runModelProbeMu.RLock()
	probe := runModelProbe
	runModelProbeMu.RUnlock()

	raw, err := probe(ctx, pigBin)
	modelCacheMu.Lock()
	defer modelCacheMu.Unlock()
	if err == nil {
		mine.models = parseModelsTable(string(raw))
		modelCache[pigBin] = modelCacheEntry{models: mine.models, fetchedAt: time.Now()}
	}
	delete(modelProbes, pigBin)
	close(mine.done)
	return slices.Clone(mine.models)
}

// ResetModelCache clears the in-memory model discovery cache (useful for tests).
func ResetModelCache() {
	modelCacheMu.Lock()
	modelCache = make(map[string]modelCacheEntry)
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

	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		// Skip header row ("provider  model  context  max-out  thinking  images")
		if strings.EqualFold(fields[0], "provider") && strings.EqualFold(fields[1], "model") {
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
