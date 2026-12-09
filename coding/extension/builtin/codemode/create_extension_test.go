package codemode

// pi: packages/coding-agent/src/extensions/codemode/tool.ts

// pi: packages/coding-agent/src/extensions/codemode/index.ts

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/coding/extension/factoryload"
)

// index.ts:31-45: createCodemodeExtension(options) returns an ExtensionFactory that registers the `codemode` tool with `defaultActive: false`;
// the factory is reusable, and each call builds the registration from the options given when it was created.
func TestCreateCodemodeExtensionFactoryRegistersTheToolInactive(t *testing.T) {
	factory := CreateCodemodeExtension(Options{})
	for range 2 {
		ext, err := loadFactory(factory)
		if err != nil {
			t.Fatal(err)
		}
		tool, ok := ext.RegisteredTool(ToolName)
		if !ok || len(ext.RegisteredTools()) != 1 {
			t.Fatalf("tools = %v", ext.RegisteredTools())
		}
		if tool.Definition.DefaultActive == nil || *tool.Definition.DefaultActive {
			t.Fatal("codemode must be registered inactive (defaultActive: false)")
		}
	}
}

func TestCreateCodemodeExtensionFactoryTakesItsOptionsFromCreation(t *testing.T) {
	served, err := loadFactory(CreateCodemodeExtension(Options{}))
	if err != nil {
		t.Fatal(err)
	}
	disabled, err := loadFactory(CreateCodemodeExtension(Options{DisableModels: true}))
	if err != nil {
		t.Fatal(err)
	}
	const modelsLine = "`models`: classifiers and image generation"
	if !strings.Contains(registeredDefinition(served).Description, modelsLine) {
		t.Fatal("a factory created without DisableModels must describe the models namespace")
	}
	if strings.Contains(registeredDefinition(disabled).Description, modelsLine) {
		t.Fatal("DisableModels must leave the models namespace out of the tool description")
	}
}

// index.ts createCodemodeExtension: `getMode: () => options.mode ?? readMode(pi)` and `options.inlineBudget ?? readInlineBudget(pi)`
// read codemode.mode and codemode.inlineBudget through the API's getSettings on every use, so a factory loaded by the production loader follows the
// host's current settings, and an option given to the factory overrides them.
func TestCreateCodemodeExtensionFactoryReadsTheHostSettingsOnEveryUse(t *testing.T) {
	load := func(options Options, current *map[string]any) extension.Extension {
		runtime := extension.CreateExtensionRuntime()
		ext, err := factoryload.LoadExtensionFromFactory(CreateCodemodeExtension(options), ".", extension.CreateEventBus(), runtime, "builtin:codemode")
		if err != nil {
			t.Fatal(err)
		}
		runtime.ExtensionActions = extension.ExtensionActions{
			GetSettings:    func() extension.Settings { return extension.Settings{"codemode": *current} },
			GetActiveTools: func() []string { return []string{ToolName} },
			GetAllTools: func() []extension.ToolInfo {
				return []extension.ToolInfo{{
					Name:        "note_add",
					Description: "Add a note.",
					Parameters:  json.RawMessage(`{"type":"object","properties":{}}`),
					Exposure:    extension.ToolExposureCodemode,
				}}
			},
		}
		return ext
	}
	hidden := func(ext extension.Extension) []string {
		return registeredDefinition(ext).PrepareLoadout(overrideLoadout()).HiddenDeclarations
	}
	renderSection := func(ext extension.Extension) string {
		t.Helper()
		handlers := ext.Handlers["before_agent_start"]
		if len(handlers) == 0 {
			t.Fatal("expected before_agent_start handler")
		}
		opts := &extension.BuildSystemPromptOptions{}
		ctx := extension.WithBeforeAgentStartOptions(context.Background(), opts)
		if _, err := handlers[0](extension.BeforeAgentStartEvent{Type: "before_agent_start"}, ctx); err != nil {
			t.Fatal(err)
		}
		if opts.Sections == nil {
			return ""
		}
		for _, s := range *opts.Sections {
			if s.Name == ToolName && s.Value != nil {
				return *s.Value
			}
		}
		return ""
	}

	current := map[string]any{"mode": "only"}
	ext := load(Options{}, &current)
	if got := hidden(ext); len(got) != 2 || got[0] != "echo" || got[1] != "stats" {
		t.Fatalf("settings mode only: hidden = %v, want [echo stats]", got)
	}
	// The setting is read again on the next use, not captured when the factory ran.
	current = map[string]any{"mode": "on"}
	if got := hidden(ext); len(got) != 0 {
		t.Fatalf("settings changed to on: hidden = %v, want none", got)
	}
	// An option given to the factory wins over the setting.
	current = map[string]any{"mode": "on"}
	if got := hidden(load(Options{Mode: ModeOnly}, &current)); len(got) != 2 {
		t.Fatalf("option only over a setting of on: hidden = %v, want [echo stats]", got)
	}
	// The inline budget follows the setting too: a budget of zero names tools without declarations, while a large budget inlines them.
	current = map[string]any{"mode": "on", "inlineBudget": float64(0)}
	if got := renderSection(ext); strings.Contains(got, "### `note_add`") {
		t.Fatalf("settings inlineBudget 0 still inlines note_add:\n%s", got)
	}
	current = map[string]any{"mode": "on", "inlineBudget": float64(100000)}
	if got := renderSection(ext); !strings.Contains(got, "### `note_add`") {
		t.Fatalf("settings inlineBudget 100000 does not inline note_add:\n%s", got)
	}
}
