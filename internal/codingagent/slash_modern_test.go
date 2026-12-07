package codingagent

import (
	"context"
	"strings"
	"testing"

	"github.com/MichaelKinsy/PiG/ai"
	"github.com/MichaelKinsy/PiG/coding/extension"
	"github.com/MichaelKinsy/PiG/coding/extension/host/inproc"
	"github.com/MichaelKinsy/PiG/tui"
)

func TestBuiltinSlashCommandsCarryModernIcons(t *testing.T) {
	for _, cmd := range BuiltinSlashCommands() {
		if cmd.Hidden || strings.HasPrefix(cmd.Name, "probe-") {
			continue
		}
		if cmd.Icon == "" {
			t.Errorf("built-in command /%s has no modern Icon", cmd.Name)
		}
	}
}

func TestModernAutocompleteMetadataTagsRankingAndPrecedence(t *testing.T) {
	mode, _ := newCustomEditorDispatchMode(t)
	mode.opts.AgentDir = t.TempDir()
	mode.opts.Settings.AutocompleteStyle = "modern"
	mode.editor.SetAutocompleteStyle("modern")
	mode.opts.Model = &ai.Model{
		ID:           "gpt-6.1-sol",
		ProviderMeta: ai.ProviderMetadata{ProviderID: "github-copilot"},
	}
	mode.thinkingLevel = "medium"
	tokens := 12500
	mode.opts.ContextUsage = func() (*int, int) {
		return &tokens, 200000
	}
	mode.promptTemplates = []PromptTemplate{
		{Name: "review", Description: "Review a diff", SourceInfo: PiSourceInfo{Source: "local", Scope: "user"}},
	}
	mode.opts.Skills = []*SkillDef{
		{Name: "tdd", Description: "Test-driven workflow", SourceInfo: PiSourceInfo{Source: "local", Scope: "user"}},
		{Name: "debug", Description: "Debug failure", SourceInfo: PiSourceInfo{Source: "local", Scope: "project"}},
	}
	mode.newRunner = inproc.NewRunner([]extension.Extension{{
		Name:         "demo-ext",
		CommandOrder: []string{"deploy", "bundled-cmd"},
		Commands: map[string]extension.RegisteredCommand{
			"deploy": {
				Name:        "deploy",
				Description: "Deploy service",
				SourceInfo:  PiSourceInfo{Path: "/ext/deploy.ts", Source: "local", Scope: "project", Origin: "top-level"},
			},
			"bundled-cmd": {
				Name:        "bundled-cmd",
				Description: "Bundled command",
				SourceInfo:  PiSourceInfo{Path: "builtin:demo", Source: "builtin", Scope: "temporary", Origin: "top-level"},
			},
		},
	}}, mode.opts.AgentDir)

	provider := mode.buildAutocompleteProvider()

	t.Run("bare slash has icons, live descriptions, collapsed skills, and no [t]/[u]/[p] tags", func(t *testing.T) {
		sugg := provider.GetSuggestions(context.Background(), []string{"/"}, 0, 1, tui.AutocompleteSuggestionOptions{})
		if sugg == nil || len(sugg.Items) == 0 {
			t.Fatal("expected suggestions for /")
		}
		byName := make(map[string]tui.AutocompleteItem, len(sugg.Items))
		for _, it := range sugg.Items {
			byName[it.Value] = it
			for _, tag := range []string{"[t]", "[u]", "[p]"} {
				if strings.HasPrefix(it.Description, tag) {
					t.Errorf("item %q leaked provenance tag %s in description %q", it.Value, tag, it.Description)
				}
			}
		}
		if sk, ok := byName["skill:"]; !ok || sk.Icon != "✦" || sk.Description != "2 skills" {
			t.Errorf("skill: row = %+v (ok=%t), want icon ✦ and \"2 skills\"", sk, ok)
		}
		if model, ok := byName["model"]; !ok || model.Icon != "⬢" || model.Description != "Model: github-copilot/gpt-6.1-sol" {
			t.Errorf("model row = %+v (ok=%t), want icon ⬢ and live model description", model, ok)
		}
		if sess, ok := byName["session"]; !ok || sess.Icon != "🆔" || sess.Description != "Context: 6% (12,500/200,000)" {
			t.Errorf("session row = %+v (ok=%t), want icon 🆔 and live context description", sess, ok)
		}
		if compact, ok := byName["compact"]; !ok || compact.Icon != "🗜" || compact.Description != "Compact: context 6% used (auto on)" {
			t.Errorf("compact row = %+v (ok=%t), want icon 🗜 and live compact description", compact, ok)
		}
		if thinking, ok := byName["thinking"]; !ok || thinking.Icon != "⚡" || thinking.Description != "Thinking: medium" {
			t.Errorf("thinking row = %+v (ok=%t), want icon ⚡ and live thinking description", thinking, ok)
		}
		if deploy, ok := byName["deploy"]; !ok || deploy.Icon != "🧩" || deploy.Description != "Deploy service" {
			t.Errorf("deploy row = %+v (ok=%t), want icon 🧩 and untagged description", deploy, ok)
		}
		if bundled, ok := byName["bundled-cmd"]; !ok || bundled.Icon != "🧩" || bundled.Description != "Bundled command" {
			t.Errorf("bundled-cmd row = %+v (ok=%t), want icon 🧩 and untagged description", bundled, ok)
		}
		if rev, ok := byName["review"]; !ok || rev.Icon != "✎" || rev.Description != "Review a diff" {
			t.Errorf("review prompt row = %+v (ok=%t), want icon ✎ and untagged description", rev, ok)
		}
	})

	t.Run("/mo ranks model first and excludes unrelated commands", func(t *testing.T) {
		sugg := provider.GetSuggestions(context.Background(), []string{"/mo"}, 0, 3, tui.AutocompleteSuggestionOptions{})
		if sugg == nil || len(sugg.Items) == 0 {
			t.Fatal("expected suggestions for /mo")
		}
		if sugg.Items[0].Value != "model" {
			t.Fatalf("/mo first item = %q, want model", sugg.Items[0].Value)
		}
		for _, it := range sugg.Items {
			if it.Value == "settings" || it.Value == "tree" || it.Value == "quit" {
				t.Errorf("unrelated command %q appeared for /mo", it.Value)
			}
		}
	})

	t.Run("extension wrapper Icon and Description override core defaults", func(t *testing.T) {
		base := mode.baseAutocompleteProvider(provider)
		wrapped := &extension.AutocompleteProvider{
			GetSuggestions: func(ctx context.Context, lines []string, cursorLine, cursorCol int, force bool) (*extension.AutocompleteSuggestions, error) {
				s, err := base.GetSuggestions(ctx, lines, cursorLine, cursorCol, force)
				if err != nil || s == nil {
					return s, err
				}
				for i := range s.Items {
					if s.Items[i].Value == "model" {
						s.Items[i].Icon = "★"
						s.Items[i].Description = "Custom piglet model row"
					}
				}
				return s, nil
			},
			ApplyCompletion: base.ApplyCompletion,
		}
		got, err := wrapped.GetSuggestions(context.Background(), []string{"/mo"}, 0, 3, false)
		if err != nil || got == nil || len(got.Items) == 0 {
			t.Fatalf("wrapped GetSuggestions = (%+v, %v)", got, err)
		}
		if got.Items[0].Icon != "★" || got.Items[0].Description != "Custom piglet model row" {
			t.Fatalf("wrapper override lost: got %+v", got.Items[0])
		}
	})
}

func TestBundledExtensionSourceIsUntaggedEvenInClassicStyle(t *testing.T) {
	for _, tc := range []struct {
		name string
		info *PiSourceInfo
		want string
	}{
		{"builtin path", &PiSourceInfo{Path: "builtin:core", Source: "local", Scope: "temporary"}, ""},
		{"bundled source", &PiSourceInfo{Path: "/bin/pig", Source: "bundled", Scope: "temporary"}, ""},
		{"piglet source", &PiSourceInfo{Path: "/bin/pig", Source: "piglet:core", Scope: "temporary"}, ""},
		{"user local", &PiSourceInfo{Path: "/u/ext.ts", Source: "local", Scope: "user"}, "u"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := autocompleteSourceTag(tc.info); got != tc.want {
				t.Fatalf("autocompleteSourceTag(%+v) = %q, want %q", tc.info, got, tc.want)
			}
		})
	}
}

func TestInteractiveEditorModernDefaultsToTenRowsWithoutExplicitMax(t *testing.T) {
	newMode := func(settings Settings) *InteractiveMode {
		m := &InteractiveMode{opts: InteractiveModeOptions{Settings: settings}}
		m.keybindings = NewKeybindingsManager(t.TempDir())
		m.newCustomEditor()
		return m
	}

	t.Run("classic unset defaults to 5", func(t *testing.T) {
		m := newMode(Settings{})
		if got := m.editor.AutocompleteMaxVisible(); got != 5 {
			t.Fatalf("classic AutocompleteMaxVisible() = %d, want 5", got)
		}
	})

	t.Run("modern only defaults to 10", func(t *testing.T) {
		m := newMode(Settings{AutocompleteStyle: "modern"})
		if got := m.editor.AutocompleteMaxVisible(); got != 10 {
			t.Fatalf("modern AutocompleteMaxVisible() = %d, want 10", got)
		}
		// Re-wrapping via defaultCustomEditor must not clobber the unset modern default.
		m.customEditor = nil
		m.defaultCustomEditor()
		if got := m.editor.AutocompleteMaxVisible(); got != 10 {
			t.Fatalf("modern AutocompleteMaxVisible() after defaultCustomEditor = %d, want 10", got)
		}
	})

	t.Run("modern with explicit max honors setting", func(t *testing.T) {
		maxVisible := 7
		m := newMode(Settings{AutocompleteStyle: "modern", AutocompleteMaxVisible: &maxVisible})
		if got := m.editor.AutocompleteMaxVisible(); got != 7 {
			t.Fatalf("modern explicit AutocompleteMaxVisible() = %d, want 7", got)
		}
	})
}
