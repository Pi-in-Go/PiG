package codemode

// pi: packages/coding-agent/src/core/settings-defaults.ts

import "testing"

// SETTINGS_DEFAULTS.codemode is what the codemode extension uses when no setting is given: mode `on` and
// inlineBudget 0 (Pi 4d1a0f0fa).
func TestCodemodeDefaultsAreTheUpstreamSettingsDefaults(t *testing.T) {
	if got := (Options{}).mode(); got != ModeOn {
		t.Errorf("default mode %q, want %q", got, ModeOn)
	}
	if ModeOn != "on" {
		t.Errorf("ModeOn = %q, want on", ModeOn)
	}
	if DefaultInlineBudget != 0 {
		t.Errorf("DefaultInlineBudget = %d, want 0", DefaultInlineBudget)
	}
	if (Options{}).inlineBudget() != nil {
		t.Error("an Options without a budget or settings must leave the budget to DefaultInlineBudget")
	}
}
