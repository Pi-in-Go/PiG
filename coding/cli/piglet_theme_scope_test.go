package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/MichaelKinsy/PiG/coding/piglet"
	"github.com/MichaelKinsy/PiG/internal/codingagent"
	"github.com/MichaelKinsy/PiG/tui"
)

// TestPigletThemeStartupResolutionAndIsolation exercises the real CLI runtime build
// and startup theme resolution for plain PiG and two distinct Piglets sharing one settings.json.
func TestPigletThemeStartupResolutionAndIsolation(t *testing.T) {
	home := t.TempDir()
	agentDir := filepath.Join(home, "agent")
	cwd := t.TempDir()
	t.Setenv("PIG_HOME", home)
	t.Setenv("PIG_CODING_AGENT_DIR", agentDir)
	t.Setenv("PI_CODING_AGENT_DIR", agentDir)
	t.Setenv("PIG_TEST_FAUX", "1")
	t.Cleanup(func() {
		tui.SetThemeRegistry(nil)
		tui.SetTheme("dark")
	})

	if err := os.MkdirAll(agentDir, 0o700); err != nil {
		t.Fatal(err)
	}
	settingsPath := filepath.Join(agentDir, "settings.json")
	if err := os.WriteFile(settingsPath, []byte(`{"theme":"light"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	buildFor := func(p *piglet.Piglet) *cliBuild {
		t.Helper()
		flags := parseArgs([]string{"--model", "test-faux/faux-1", "--print"})
		startupSM := codingagent.NewSettingsManager(cwd, agentDir)
		if baseDefaults := pigletBaseSettingsDefaults(p); baseDefaults != nil {
			startupSM.SetBaseDefaults(baseDefaults)
		}
		if name := activePigletName(p); name != "" {
			startupSM.SetActivePiglet(name)
		}
		builder := &cliRuntimeBuilder{
			mode: processAppMode(flags), flags: flags, agentDir: agentDir, launchCWD: cwd,
			activePiglet:     p,
			settingsManager:  startupSM,
			startupUIOptions: startupUIOptions(flags, false, cwd, agentDir, startupSM, p),
			trustStore:       codingagent.NewProjectTrustStore(agentDir), trustByCWD: map[string]bool{},
			stageExtensionSDKs: func() error { return nil },
		}
		build, err := builder.buildResources(t.Context(), cliBuildInput{CWD: cwd})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if build.Host != nil {
				build.Host.Shutdown("test")
			}
			build.Services.Close()
		})
		return build
	}

	pigletN := &piglet.Piglet{
		Name:     "piglet-n",
		Settings: &piglet.SettingsDefaults{Theme: "dark"},
	}
	pigletM := &piglet.Piglet{
		Name:     "piglet-m",
		Settings: &piglet.SettingsDefaults{Theme: "system"},
	}

	// (1) Settings have theme: "light", active piglet N has default theme "dark" -> resolves to "dark".
	buildN := buildFor(pigletN)
	tui.SetThemeRegistry(nil)
	initTheme(configuredThemeName(buildN.Services.SettingsManager()), false)
	if got := tui.ActiveTheme().Name; got != "dark" {
		t.Fatalf("piglet N startup theme = %q, want %q", got, "dark")
	}

	// (2) Change theme under piglet N to "system": global "theme" stays "light",
	// pigletThemes["piglet-n"] becomes "system", and piglet M still resolves to its default.
	if err := buildN.Services.SettingsManager().SetTheme("system"); err != nil {
		t.Fatalf("piglet N SetTheme: %v", err)
	}
	raw, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	var persisted map[string]any
	if err := json.Unmarshal(raw, &persisted); err != nil {
		t.Fatal(err)
	}
	if persisted["theme"] != "light" {
		t.Fatalf("persisted global theme = %v, want %q", persisted["theme"], "light")
	}
	pigletThemes, ok := persisted["pigletThemes"].(map[string]any)
	if !ok || pigletThemes["piglet-n"] != "system" {
		t.Fatalf("persisted pigletThemes = %#v, want piglet-n=system", persisted["pigletThemes"])
	}

	buildM := buildFor(pigletM)
	tui.SetThemeRegistry(nil)
	initTheme(configuredThemeName(buildM.Services.SettingsManager()), false)
	if got := tui.ActiveTheme().Name; got != "system" {
		t.Fatalf("piglet M startup theme = %q, want %q", got, "system")
	}
	// Verify piglet N reloaded picks up its saved theme "system" instead of its default "dark".
	buildN2 := buildFor(pigletN)
	tui.SetThemeRegistry(nil)
	initTheme(configuredThemeName(buildN2.Services.SettingsManager()), false)
	if got := tui.ActiveTheme().Name; got != "system" {
		t.Fatalf("piglet N second startup theme = %q, want %q", got, "system")
	}

	// (3) Plain PiG still resolves "light" and writes "theme".
	buildPlain := buildFor(nil)
	tui.SetThemeRegistry(nil)
	initTheme(configuredThemeName(buildPlain.Services.SettingsManager()), false)
	if got := tui.ActiveTheme().Name; got != "light" {
		t.Fatalf("plain PiG startup theme = %q, want %q", got, "light")
	}
	if err := buildPlain.Services.SettingsManager().SetTheme("dark"); err != nil {
		t.Fatalf("plain PiG SetTheme: %v", err)
	}
	raw, err = os.ReadFile(settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	persisted = nil
	if err := json.Unmarshal(raw, &persisted); err != nil {
		t.Fatal(err)
	}
	if persisted["theme"] != "dark" {
		t.Fatalf("persisted global theme after plain write = %v, want %q", persisted["theme"], "dark")
	}
	pigletThemes, ok = persisted["pigletThemes"].(map[string]any)
	if !ok || pigletThemes["piglet-n"] != "system" {
		t.Fatalf("persisted pigletThemes after plain write = %#v, want piglet-n=system", persisted["pigletThemes"])
	}
}
