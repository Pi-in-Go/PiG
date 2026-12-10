package codemode

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/coding/extension"
)

func overrideLoadout() extension.ToolLoadout {
	echo := extension.AgentTool{Name: "echo", Description: "Echo the input"}
	stats := extension.AgentTool{
		Name:         "stats",
		Description:  "Return stats",
		OutputSchema: json.RawMessage(`{"type":"object","properties":{"files":{"type":"number"}},"required":["files"]}`),
	}
	direct := func(string) extension.ToolExposure { return extension.ToolExposureDirect }
	return extension.ToolLoadout{
		Declared:            []extension.AgentTool{echo, stats},
		Callable:            []extension.AgentTool{echo, stats},
		Registered:          []extension.AgentTool{echo, stats},
		GetExposure:         direct,
		GetNamespace:        func(string) *extension.ToolNamespace { return nil },
		GetPromptGuidelines: func(string) []string { return nil },
	}
}

func settings(codemode map[string]any) func() extension.Settings {
	return func() extension.Settings { return extension.Settings{"codemode": codemode} }
}

// index.ts createCodemodeExtension: `getMode: () => options.mode ?? readMode(pi)` and
// `options.inlineBudget ?? readInlineBudget(pi)`: an option overrides the codemode.mode and
// codemode.inlineBudget settings, and an unset option reads them on every use.
func TestExtensionOptionsOverrideTheCodemodeSettings(t *testing.T) {
	hidden := func(options Options) []string { return prepareLoadout(overrideLoadout(), options).HiddenDeclarations }
	descriptions := func(options Options) map[string]string {
		return prepareLoadout(overrideLoadout(), options).Descriptions
	}

	// Mode "only" hides the declarations of active direct tools and leaves their descriptions alone.
	if got := hidden(Options{Mode: ModeOnly}); len(got) != 2 || got[0] != "echo" || got[1] != "stats" {
		t.Errorf("Mode only: hidden = %v, want [echo stats]", got)
	}
	if len(descriptions(Options{Mode: ModeOnly})) != 0 {
		t.Error("Mode only: should not rewrite declared tools' descriptions")
	}
	// Mode "on" rewrites only structured-output tools, not text-only tools (Pi 3b308631d).
	onDescs := descriptions(Options{Mode: ModeOn, GetSettings: settings(map[string]any{"mode": "only"})})
	if got := hidden(Options{Mode: ModeOn, GetSettings: settings(map[string]any{"mode": "only"})}); len(got) != 0 {
		t.Errorf("Mode on over a setting of only: hidden = %v", got)
	}
	if _, hasEcho := onDescs["echo"]; hasEcho {
		t.Errorf("Mode on should not add script call note to text-only tool echo: %q", onDescs["echo"])
	}
	if !strings.Contains(onDescs["stats"], "Codemode: `tools.stats(args)` resolves to `{ files }`.") {
		t.Errorf("Mode on stats description = %q", onDescs["stats"])
	}
	if got := hidden(Options{GetSettings: settings(map[string]any{"mode": "only"})}); len(got) != 2 {
		t.Errorf("setting only without an option: hidden = %v, want 2", got)
	}

	// GetListedTools restricts mode "only" hiding to the direct tools listed in the last codemode section (Pi 4d1a0f0fa).
	if got := hidden(Options{Mode: ModeOnly, GetListedTools: func() map[string]bool { return map[string]bool{"echo": true} }}); len(got) != 1 || got[0] != "echo" {
		t.Errorf("Mode only with listed=[echo]: hidden = %v, want [echo]", got)
	}

	// InlineBudget override vs setting.
	zero, large := 0, 100000
	if got := (Options{InlineBudget: &zero, GetSettings: settings(map[string]any{"inlineBudget": float64(100000)})}).inlineBudget(); got == nil || *got != 0 {
		t.Errorf("InlineBudget 0 over setting 100000 = %v", got)
	}
	if got := (Options{InlineBudget: &large, GetSettings: settings(map[string]any{"inlineBudget": float64(0)})}).inlineBudget(); got == nil || *got != 100000 {
		t.Errorf("InlineBudget 100000 over setting 0 = %v", got)
	}
	if got := (Options{GetSettings: settings(map[string]any{"inlineBudget": float64(0)})}).inlineBudget(); got == nil || *got != 0 {
		t.Errorf("setting 0 without option = %v", got)
	}
}

// readInlineBudget accepts any finite number >= 0: a budget above the int range stays a large budget.
func TestInlineBudgetSettingAboveTheIntRangeStaysLarge(t *testing.T) {
	got := Options{GetSettings: settings(map[string]any{"inlineBudget": 1e300})}.inlineBudget()
	if got == nil || *got < 1_000_000 {
		t.Fatalf("inlineBudget = %v, want a large budget", got)
	}
}
