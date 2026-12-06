package codingagent

import (
	"context"
	"github.com/MichaelKinsy/PiG/coding/extension"
	"github.com/MichaelKinsy/PiG/coding/extension/host/inproc"
	"github.com/MichaelKinsy/PiG/tui"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestSettingsManagerBaseDefaultsPrecedenceAndNonPersistence(t *testing.T) {
	cwd := t.TempDir()
	agentDir := t.TempDir()

	sm := NewSettingsManager(cwd, agentDir)
	empty := ""
	maxVisible := 10
	clearOnStart := true
	sm.SetBaseDefaults(&Settings{
		QuietStartup:           QuietStartupTrue,
		TuiMode:                "regular",
		Theme:                  "titanium",
		AutocompleteStyle:      "modern",
		AutocompleteMaxVisible: &maxVisible,
		ClearOnStart:           &clearOnStart,
		Markdown:               &MarkdownSettings{CodeBlockIndent: &empty},
	})
	got := sm.Get()
	if got.GetQuietStartup() != QuietStartupTrue || got.TuiMode != "regular" || got.Theme != "titanium" ||
		got.AutocompleteStyle != "modern" || got.GetAutocompleteMaxVisible() != 10 ||
		got.ClearOnStart == nil || !*got.ClearOnStart ||
		got.Markdown == nil || got.Markdown.CodeBlockIndent == nil || *got.Markdown.CodeBlockIndent != "" {
		t.Fatalf("base defaults not applied: %+v", got)
	}

	// Global settings.json overrides base defaults.
	if err := os.WriteFile(filepath.Join(agentDir, "settings.json"), []byte(`{"tuiMode":"fullscreen","theme":"dark","autocompleteStyle":"classic","autocompleteMaxVisible":7,"clearOnStart":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	sm.Reload()
	got = sm.Get()
	if got.TuiMode != "fullscreen" || got.Theme != "dark" || got.GetQuietStartup() != QuietStartupTrue ||
		got.AutocompleteStyle != "classic" || got.GetAutocompleteMaxVisible() != 7 ||
		got.ClearOnStart == nil || *got.ClearOnStart {
		t.Fatalf("global override failed: %+v", got)
	}
	// Base defaults must never be written into global settings.json.
	global := sm.GetGlobalSettings()
	if global.GetQuietStartup() != QuietStartupFalse {
		t.Fatalf("base default leaked into global settings: %+v", global)
	}

	// Clearing global settings restores base defaults without leaking into global settings.
	if err := os.WriteFile(filepath.Join(agentDir, "settings.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	sm.Reload()
	global = sm.GetGlobalSettings()
	if global.AutocompleteStyle != "" || global.AutocompleteMaxVisible != nil || global.ClearOnStart != nil {
		t.Fatalf("base defaults leaked into global settings: %+v", global)
	}
	got = sm.Get()
	if got.AutocompleteStyle != "modern" || got.GetAutocompleteMaxVisible() != 10 || got.ClearOnStart == nil || !*got.ClearOnStart {
		t.Fatalf("base defaults not preserved after reload: %+v", got)
	}
}

func TestKeybindingsPigletDefaultsAndExtensionActionRebinding(t *testing.T) {
	agentDir := t.TempDir()
	km := NewKeybindingsManager(agentDir)
	km.SetPigletDefaults(map[string][]KeyID{"todo.toggle": {"alt+t"}})

	called := make(chan struct{}, 1)
	runner := inproc.NewRunner([]extension.Extension{{
		Name: "todo",
		Path: "/ext/todo",
		Shortcuts: map[extension.KeyID]extension.ExtensionShortcut{
			"ctrl+t": {
				Shortcut:      "ctrl+t",
				Description:   "Toggle todos",
				Action:        "todo.toggle",
				Global:        true,
				ExtensionPath: "/ext/todo",
				Handler:       func(context.Context) error { called <- struct{}{}; return nil },
			},
		},
	}}, t.TempDir())

	m := &InteractiveMode{
		keybindings: km,
		newRunner:   runner,
		runCtx:      t.Context(),
	}
	m.setupExtensionShortcutListener(t.Context())
	if m.globalExtensionShortcutListener == nil {
		t.Fatal("globalExtensionShortcutListener not installed for Global shortcut")
	}
	// Default ctrl+t should NOT fire because Piglet rebound todo.toggle to alt+t.
	if m.extensionShortcutListener("\x14") {
		t.Fatal("old default ctrl+t should not match after Piglet action rebind")
	}
	if !m.globalExtensionShortcutListener("\x1bt") {
		t.Fatal("rebound alt+t did not match global shortcut")
	}
	<-called

	// User keybindings.json wins over Piglet defaults.
	km.SetUserBindings(map[string][]KeyID{"todo.toggle": {"alt+x"}})
	keys, ok := km.ResolveExtensionActionKeys("todo.toggle")
	if !ok || !slices.Equal(keys, []KeyID{"alt+x"}) {
		t.Fatalf("user override failed: keys=%v ok=%v", keys, ok)
	}
}

func TestLoadThemeFromBytesRegistersWithoutDisk(t *testing.T) {
	themeJSON := []byte(`{
		"name": "titanium-test",
		"vars": {"fg": "#c0caf5", "accent": "#7aa2f7"},
		"colors": {
			"accent": "accent", "border": "fg", "borderAccent": "accent", "borderMuted": "fg",
			"success": "fg", "error": "fg", "warning": "fg", "muted": "fg", "dim": "fg", "text": "fg",
			"thinkingText": "fg", "selectedBg": "#1a1b26", "userMessageBg": "#1a1b26", "userMessageText": "fg",
			"customMessageBg": "#1a1b26", "customMessageText": "fg", "customMessageLabel": "accent",
			"toolPendingBg": "#1a1b26", "toolSuccessBg": "#1a1b26", "toolErrorBg": "#1a1b26",
			"toolTitle": "accent", "toolOutput": "fg", "mdHeading": "accent", "mdLink": "accent",
			"mdLinkUrl": "fg", "mdCode": "fg", "mdCodeBlock": "fg", "mdCodeBlockBorder": "fg",
			"mdQuote": "fg", "mdQuoteBorder": "fg", "mdHr": "fg", "mdListBullet": "accent",
			"toolDiffAdded": "fg", "toolDiffRemoved": "fg", "toolDiffContext": "fg",
			"syntaxComment": "fg", "syntaxKeyword": "accent", "syntaxFunction": "accent",
			"syntaxVariable": "fg", "syntaxString": "fg", "syntaxNumber": "fg", "syntaxType": "accent",
			"syntaxOperator": "fg", "syntaxPunctuation": "fg", "thinkingOff": "fg", "thinkingMinimal": "fg",
			"thinkingLow": "fg", "thinkingMedium": "fg", "thinkingHigh": "fg", "thinkingXhigh": "fg",
			"bashMode": "accent"
		}
	}`)
	th, err := tui.LoadThemeFromBytes(themeJSON, "titanium-test", tui.TerminalColorModeTrueColor)
	if err != nil {
		t.Fatalf("LoadThemeFromBytes: %v", err)
	}
	if th.Name != "titanium-test" {
		t.Fatalf("theme.Name = %q, want titanium-test", th.Name)
	}
}

func TestShowLoadedResourcesFramedStartupNoticeStyle(t *testing.T) {
	m := &InteractiveMode{
		loadedResourcesContainer: tui.NewContainer(),
		opts: InteractiveModeOptions{
			CWD:      t.TempDir(),
			AgentDir: t.TempDir(),
			Settings: Settings{
				QuietStartup:       QuietStartupHeader,
				StartupNoticeStyle: "framed",
			},
			SkillDiagnostics: []extension.ResourceDiagnostic{
				{Type: extension.DiagnosticWarning, Message: "description is required", Path: "/tmp/demo/SKILL.md"},
			},
		},
	}
	m.showLoadedResources(false, true)
	lines := m.loadedResourcesContainer.Render(60)
	plain := make([]string, len(lines))
	for i, l := range lines {
		plain[i] = stripANSI(l)
	}
	joined := strings.Join(plain, "\n")
	if !strings.Contains(joined, strings.Repeat("─", 60)) {
		t.Fatalf("framed startup notice missing full-width horizontal rule:\n%s", joined)
	}
	if !strings.Contains(joined, " Skill warnings") || strings.Contains(joined, "[Skill warnings]") {
		t.Fatalf("framed startup notice should use 1-col padded unbracketed heading, got:\n%s", joined)
	}
}
