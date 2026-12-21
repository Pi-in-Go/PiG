package runtime

import (
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/providers"
)

const providersConfigFileName = providers.ConfigFileName

// ProviderSlot configures the provider, model, and thinking level for a named role.
type ProviderSlot = providers.Slot

// ProvidersConfig is persisted to <dataDir>/providers.json (mode 0600).
type ProvidersConfig = providers.Config

// GetProvidersConfig returns the persisted provider & model slot configuration,
// falling back to sensible defaults if providers.json does not exist yet.
func (r *Runtime) GetProvidersConfig() ProvidersConfig {
	if r == nil {
		return providers.DefaultConfig()
	}
	r.mu.Lock()
	dataDir := r.dataDir
	r.mu.Unlock()
	return providers.LoadConfig(dataDir)
}

// UpdateProvidersConfig validates and atomically persists provider configuration to <dataDir>/providers.json (mode 0600).
func (r *Runtime) UpdateProvidersConfig(cfg ProvidersConfig) (ProvidersConfig, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return providers.SaveConfig(r.dataDir, cfg)
}
