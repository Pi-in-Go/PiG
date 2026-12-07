package codingagent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/MichaelKinsy/PiG/coding/extension"
	"github.com/MichaelKinsy/PiG/tui"
)

func TestPigletScopedThemeSettingsAndIsolation(t *testing.T) {
	agentDir := t.TempDir()
	cwd := t.TempDir()
	t.Setenv("PIG_CODING_AGENT_DIR", agentDir)
	t.Setenv("PI_CODING_AGENT_DIR", agentDir)

	// Seed settings.json with plain PiG theme "light".
	settingsPath := filepath.Join(agentDir, "settings.json")
	if err := os.WriteFile(settingsPath, []byte(`{"theme":"light"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// (1) Active piglet N with default theme D resolves to D, ignoring global "theme": "light".
	smN := NewSettingsManager(cwd, agentDir)
	smN.SetBaseDefaults(&Settings{Theme: "dark"})
	smN.SetActivePiglet("piglet-n")

	if got := smN.GetTheme(); got != "dark" {
		t.Fatalf("piglet N initial GetTheme() = %q, want %q", got, "dark")
	}
	if got := smN.GetThemeSetting(); got == nil || *got != "dark" {
		t.Fatalf("piglet N initial GetThemeSetting() = %v, want %q", got, "dark")
	}
	if got := smN.Get().Theme; got != "dark" {
		t.Fatalf("piglet N initial Get().Theme = %q, want %q", got, "dark")
	}

	// (2) After a theme change under piglet N to T ("light/dark"), global "theme" is still "light",
	// pigletThemes["piglet-n"] is "light/dark", and a second piglet M still resolves to its own default.
	if err := smN.SetTheme("light/dark"); err != nil {
		t.Fatalf("piglet N SetTheme: %v", err)
	}
	if got := smN.GetThemeSetting(); got == nil || *got != "light/dark" {
		t.Fatalf("piglet N after SetTheme GetThemeSetting() = %v, want %q", got, "light/dark")
	}

	rawBytes, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	var persisted map[string]any
	if err := json.Unmarshal(rawBytes, &persisted); err != nil {
		t.Fatalf("parse persisted settings.json: %v", err)
	}
	if persisted["theme"] != "light" {
		t.Fatalf("persisted global theme = %v, want %q (must not be overwritten by piglet)", persisted["theme"], "light")
	}
	pigletThemes, ok := persisted["pigletThemes"].(map[string]any)
	if !ok || pigletThemes["piglet-n"] != "light/dark" {
		t.Fatalf("persisted pigletThemes = %#v, want piglet-n=light/dark", persisted["pigletThemes"])
	}

	// Second piglet M with its own default resolves to its default, not N's or plain PiG's.
	smM := NewSettingsManager(cwd, agentDir)
	smM.SetBaseDefaults(&Settings{Theme: "system"})
	smM.SetActivePiglet("piglet-m")
	if got := smM.GetTheme(); got != "system" {
		t.Fatalf("piglet M GetTheme() = %q, want %q", got, "system")
	}

	// Piglet N reloaded from disk sees its persisted pigletThemes entry.
	smNReload := NewSettingsManager(cwd, agentDir)
	smNReload.SetBaseDefaults(&Settings{Theme: "dark"})
	smNReload.SetActivePiglet("piglet-n")
	if got := smNReload.GetThemeSetting(); got == nil || *got != "light/dark" {
		t.Fatalf("piglet N reloaded GetThemeSetting() = %v, want %q", got, "light/dark")
	}

	// (3) Plain PiG still resolves "light" and writes "theme" without disturbing pigletThemes.
	smPlain := NewSettingsManager(cwd, agentDir)
	if got := smPlain.GetTheme(); got != "light" {
		t.Fatalf("plain PiG GetTheme() = %q, want %q", got, "light")
	}
	if err := smPlain.SetTheme("dark"); err != nil {
		t.Fatalf("plain PiG SetTheme: %v", err)
	}
	rawBytes, err = os.ReadFile(settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	persisted = nil
	if err := json.Unmarshal(rawBytes, &persisted); err != nil {
		t.Fatalf("parse persisted settings.json after plain write: %v", err)
	}
	if persisted["theme"] != "dark" {
		t.Fatalf("persisted plain theme = %v, want %q", persisted["theme"], "dark")
	}
	pigletThemes, ok = persisted["pigletThemes"].(map[string]any)
	if !ok || pigletThemes["piglet-n"] != "light/dark" {
		t.Fatalf("persisted pigletThemes lost after plain write: %#v", persisted["pigletThemes"])
	}
}

func TestPigletScopedThemeProjectSettings(t *testing.T) {
	agentDir := t.TempDir()
	cwd := t.TempDir()
	t.Setenv("PIG_CODING_AGENT_DIR", agentDir)
	t.Setenv("PI_CODING_AGENT_DIR", agentDir)

	if err := os.WriteFile(filepath.Join(agentDir, "settings.json"), []byte(`{"theme":"light","pigletThemes":{"piglet-a":"dark"}}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	projectDir := ProjectConfigDir(cwd)
	if err := os.MkdirAll(projectDir, 0o700); err != nil {
		t.Fatal(err)
	}
	// Project sets global "theme": "system" and pigletThemes["piglet-a"]: "light".
	// Piglet B has no pigletThemes entry anywhere, so project's global "theme" must NOT apply to Piglet B.
	if err := os.WriteFile(filepath.Join(projectDir, "settings.json"), []byte(`{"theme":"system","pigletThemes":{"piglet-a":"light"}}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Piglet A gets project override from pigletThemes["piglet-a"].
	smA := NewSettingsManagerWithProjectTrust(cwd, agentDir, true)
	smA.SetBaseDefaults(&Settings{Theme: "system"})
	smA.SetActivePiglet("piglet-a")
	if got := smA.GetTheme(); got != "light" {
		t.Fatalf("piglet A project override GetTheme() = %q, want %q", got, "light")
	}

	// Untrusted project ignores project pigletThemes.
	smAUntrusted := NewSettingsManagerWithProjectTrust(cwd, agentDir, false)
	smAUntrusted.SetBaseDefaults(&Settings{Theme: "system"})
	smAUntrusted.SetActivePiglet("piglet-a")
	if got := smAUntrusted.GetTheme(); got != "dark" {
		t.Fatalf("piglet A untrusted GetTheme() = %q, want %q", got, "dark")
	}

	// Piglet B ignores both global and project "theme" keys and uses its manifest default.
	smB := NewSettingsManagerWithProjectTrust(cwd, agentDir, true)
	smB.SetBaseDefaults(&Settings{Theme: "dark"})
	smB.SetActivePiglet("piglet-b")
	if got := smB.GetTheme(); got != "dark" {
		t.Fatalf("piglet B GetTheme() = %q, want %q (must ignore project theme key)", got, "dark")
	}

	// Plain PiG still gets project's global "theme": "system".
	smPlain := NewSettingsManagerWithProjectTrust(cwd, agentDir, true)
	if got := smPlain.GetTheme(); got != "system" {
		t.Fatalf("plain PiG project override GetTheme() = %q, want %q", got, "system")
	}
}

func TestPigletScopedThemeExtensionSetThemeAndConcurrentWriters(t *testing.T) {
	restoreStartupTheme(t)
	tui.SetThemeRegistry(tui.NewThemeRegistry())
	tui.SetThemeByName("dark", false)

	agentDir := t.TempDir()
	cwd := t.TempDir()
	t.Setenv("PIG_CODING_AGENT_DIR", agentDir)
	t.Setenv("PI_CODING_AGENT_DIR", agentDir)

	settingsPath := filepath.Join(agentDir, "settings.json")
	if err := os.WriteFile(settingsPath, []byte(`{"theme":"dark"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	sm := NewSettingsManager(cwd, agentDir)
	sm.SetBaseDefaults(&Settings{Theme: "dark"})
	sm.SetActivePiglet("piglet-ext")

	m := newThemeTestMode(t)
	m.opts.SettingsManager = sm
	m.tuiInst = &themeRendererSpy{}
	ui := &ExtUIContext{m: m}

	res := ui.SetTheme(extension.ThemeName("light"))
	if !res.Success {
		t.Fatalf("ExtUIContext.SetTheme(light) = %+v", res)
	}
	if got := sm.GetTheme(); got != "light" {
		t.Fatalf("sm.GetTheme() after ExtUIContext.SetTheme = %q, want %q", got, "light")
	}

	// Concurrent writer for a second piglet must preserve both pigletThemes entries and global theme.
	smOther := NewSettingsManager(cwd, agentDir)
	smOther.SetActivePiglet("piglet-other")
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_ = sm.SetTheme("light")
	}()
	go func() {
		defer wg.Done()
		_ = smOther.SetTheme("system")
	}()
	wg.Wait()

	rawBytes, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	var persisted map[string]any
	if err := json.Unmarshal(rawBytes, &persisted); err != nil {
		t.Fatalf("parse persisted settings.json: %v", err)
	}
	if persisted["theme"] != "dark" {
		t.Fatalf("global theme = %v, want %q", persisted["theme"], "dark")
	}
	pigletThemes, ok := persisted["pigletThemes"].(map[string]any)
	if !ok {
		t.Fatalf("pigletThemes missing: %#v", persisted)
	}
	if pigletThemes["piglet-ext"] != "light" || pigletThemes["piglet-other"] != "system" {
		t.Fatalf("pigletThemes = %#v, want piglet-ext=light and piglet-other=system", pigletThemes)
	}
}
