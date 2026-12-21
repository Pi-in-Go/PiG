package providers

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ConfigFileName is the filename for legacy /api/providers role-slot configuration.
const ConfigFileName = "providers.json"

// Slot configures the provider, model, and thinking level for a named role.
type Slot struct {
	Role     string `json:"role"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Thinking string `json:"thinking"`
}

// Config is persisted to <dataDir>/providers.json (mode 0600) for /api/providers.
type Config struct {
	DefaultModel    string `json:"defaultModel"`
	DefaultHarness  string `json:"defaultHarness"`
	DefaultThinking string `json:"defaultThinking"`
	Slots           []Slot `json:"slots"`
}

var defaultSlotRoles = []string{"coding", "planning", "review", "fast"}

var validThinkingLevels = map[string]bool{
	"off":     true,
	"minimal": true,
	"low":     true,
	"medium":  true,
	"high":    true,
	"xhigh":   true,
	"max":     true,
}

// DefaultConfig returns the default role-slot configuration.
func DefaultConfig() Config {
	slots := make([]Slot, 0, len(defaultSlotRoles))
	for _, role := range defaultSlotRoles {
		thinking := "medium"
		if role == "fast" {
			thinking = "low"
		}
		slots = append(slots, Slot{
			Role:     role,
			Thinking: thinking,
		})
	}
	return Config{
		DefaultHarness:  "pi",
		DefaultThinking: "medium",
		Slots:           slots,
	}
}

func normalizeThinking(raw, fallback string) (string, error) {
	t := strings.ToLower(strings.TrimSpace(raw))
	if t == "" {
		if fallback != "" {
			return fallback, nil
		}
		return "medium", nil
	}
	if !validThinkingLevels[t] {
		return "", fmt.Errorf("invalid thinking level %q: must be one of off|minimal|low|medium|high|xhigh|max", raw)
	}
	return t, nil
}

// NormalizeConfig validates and normalizes a Config, preserving default roles.
func NormalizeConfig(in Config) (Config, error) {
	def := DefaultConfig()
	out := Config{
		DefaultModel:   strings.TrimSpace(in.DefaultModel),
		DefaultHarness: strings.TrimSpace(in.DefaultHarness),
	}
	if out.DefaultHarness == "" {
		out.DefaultHarness = def.DefaultHarness
	}
	thinking, err := normalizeThinking(in.DefaultThinking, def.DefaultThinking)
	if err != nil {
		return Config{}, err
	}
	out.DefaultThinking = thinking

	byRole := make(map[string]Slot, len(defaultSlotRoles)+len(in.Slots))
	order := make([]string, 0, len(defaultSlotRoles)+len(in.Slots))
	for _, s := range def.Slots {
		byRole[s.Role] = s
		order = append(order, s.Role)
	}

	for _, slot := range in.Slots {
		role := strings.ToLower(strings.TrimSpace(slot.Role))
		if role == "" {
			return Config{}, errors.New("provider slot role is required")
		}
		slotFallback := out.DefaultThinking
		if existing, ok := byRole[role]; ok && existing.Thinking != "" {
			slotFallback = existing.Thinking
		}
		slotThinking, err := normalizeThinking(slot.Thinking, slotFallback)
		if err != nil {
			return Config{}, fmt.Errorf("slot %q: %w", role, err)
		}
		if _, exists := byRole[role]; !exists {
			order = append(order, role)
		}
		byRole[role] = Slot{
			Role:     role,
			Provider: strings.TrimSpace(slot.Provider),
			Model:    strings.TrimSpace(slot.Model),
			Thinking: slotThinking,
		}
	}

	out.Slots = make([]Slot, 0, len(order))
	for _, role := range order {
		out.Slots = append(out.Slots, byRole[role])
	}
	return out, nil
}

// LoadConfig reads and normalizes <dataDir>/providers.json, falling back to DefaultConfig.
func LoadConfig(dataDir string) Config {
	if strings.TrimSpace(dataDir) == "" {
		return DefaultConfig()
	}
	raw, err := os.ReadFile(filepath.Join(dataDir, ConfigFileName))
	if err != nil {
		return DefaultConfig()
	}
	var cfg Config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return DefaultConfig()
	}
	normalized, err := NormalizeConfig(cfg)
	if err != nil {
		return DefaultConfig()
	}
	return normalized
}

// SaveConfig validates and atomically writes <dataDir>/providers.json with mode 0600.
func SaveConfig(dataDir string, cfg Config) (Config, error) {
	if strings.TrimSpace(dataDir) == "" {
		return Config{}, errors.New("runtime data directory is unavailable")
	}
	normalized, err := NormalizeConfig(cfg)
	if err != nil {
		return Config{}, err
	}
	raw, err := json.MarshalIndent(normalized, "", "  ")
	if err != nil {
		return Config{}, fmt.Errorf("encode providers config: %w", err)
	}
	raw = append(raw, '\n')
	if err := writeFileAtomic0600(filepath.Join(dataDir, ConfigFileName), raw); err != nil {
		return Config{}, fmt.Errorf("write providers config: %w", err)
	}
	return normalized, nil
}

func writeFileAtomic0600(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".providers-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}
