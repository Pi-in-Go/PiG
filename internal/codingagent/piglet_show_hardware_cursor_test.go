package codingagent

import (
	"os"
	"path/filepath"
	"testing"
)

func TestShowHardwareCursorBaseDefaultPrecedenceAndNonPersistence(t *testing.T) {
	cwd := t.TempDir()
	agentDir := t.TempDir()

	sm := NewSettingsManager(cwd, agentDir)
	hwCursor := true
	sm.SetBaseDefaults(&Settings{
		ShowHardwareCursor: &hwCursor,
	})
	if !sm.GetShowHardwareCursor() {
		t.Fatal("base default showHardwareCursor=true not applied")
	}
	if global := sm.GetGlobalSettings(); global.ShowHardwareCursor != nil {
		t.Fatalf("base default leaked into global settings: %+v", global.ShowHardwareCursor)
	}

	// Global settings.json overrides base default.
	if err := os.WriteFile(filepath.Join(agentDir, "settings.json"), []byte(`{"showHardwareCursor":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	sm.Reload()
	if sm.GetShowHardwareCursor() {
		t.Fatal("global showHardwareCursor=false did not override base default")
	}

	// Clearing global setting restores base default without persisting it.
	if err := os.WriteFile(filepath.Join(agentDir, "settings.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	sm.Reload()
	if !sm.GetShowHardwareCursor() {
		t.Fatal("base default showHardwareCursor=true not restored after clearing global override")
	}
	if global := sm.GetGlobalSettings(); global.ShowHardwareCursor != nil {
		t.Fatalf("base default persisted into global settings: %+v", global.ShowHardwareCursor)
	}
}
