package tui

import (
	"context"
	"slices"
	"testing"
)

func TestModernSlashRankingAndSkillCollapsing(t *testing.T) {
	cmds := []SlashCommand{
		{Name: "settings", Description: "Open settings menu", Icon: "🎛"},
		{Name: "model", Description: "Select model", Icon: "⬢", Aliases: []string{"models"}, LiveDescription: func() string { return "Model: openai/gpt-5" }},
		{Name: "tree", Description: "Navigate session tree", Icon: "🌳"},
		{Name: "thinking", Description: "Set thinking level", Icon: "⚡"},
		{Name: "scoped-models", Description: "Enable/disable models", Icon: "⬢"},
		{Name: "compact", Description: "Manually compact context", Icon: "🗜"},
		{Name: "skill:review", Description: "Review code", Icon: "✦"},
		{Name: "skill:model-tuner", Description: "Tune model", Icon: "✦"},
		{Name: "skill:brainstorm", Description: "Brainstorm ideas", Icon: "✦"},
	}

	p := NewSlashOnlyProvider(cmds)
	p.SetModernStyle(true)

	t.Run("bare slash collapses skills and uses icons and live descriptions", func(t *testing.T) {
		got := p.GetSuggestions(context.Background(), []string{"/"}, 0, 1, AutocompleteSuggestionOptions{})
		if got == nil || len(got.Items) == 0 {
			t.Fatal("expected suggestions for /")
		}
		if got.Items[0].Value != "skill:" || got.Items[0].Description != "3 skills" || got.Items[0].Icon != "✦" {
			t.Fatalf("first item = %+v, want collapsed skill: (3 skills, ✦)", got.Items[0])
		}
		var modelItem *AutocompleteItem
		for i := range got.Items {
			if got.Items[i].Value == "skill:review" || got.Items[i].Value == "skill:brainstorm" {
				t.Fatalf("individual skill %q leaked under bare /", got.Items[i].Value)
			}
			if got.Items[i].Value == "model" {
				modelItem = &got.Items[i]
			}
		}
		if modelItem == nil {
			t.Fatal("missing model item")
		}
		if modelItem.Icon != "⬢" || modelItem.Description != "Model: openai/gpt-5" {
			t.Fatalf("model item = %+v, want icon ⬢ and live description", *modelItem)
		}
	})

	t.Run("/mo ranks model first and excludes unrelated commands", func(t *testing.T) {
		got := p.GetSuggestions(context.Background(), []string{"/mo"}, 0, 3, AutocompleteSuggestionOptions{})
		if got == nil || len(got.Items) == 0 {
			t.Fatal("expected suggestions for /mo")
		}
		if got.Items[0].Value != "model" {
			t.Fatalf("first item for /mo = %q, want model (all: %+v)", got.Items[0].Value, got.Items)
		}
		for _, it := range got.Items {
			if it.Value == "settings" || it.Value == "tree" || it.Value == "thinking" || it.Value == "compact" {
				t.Fatalf("unrelated command %q appeared for /mo", it.Value)
			}
		}
	})

	t.Run("/skill: expands individual skills", func(t *testing.T) {
		got := p.GetSuggestions(context.Background(), []string{"/skill:"}, 0, len("/skill:"), AutocompleteSuggestionOptions{})
		if got == nil || len(got.Items) != 3 {
			t.Fatalf("expected 3 expanded skills for /skill:, got %+v", got)
		}
		values := []string{got.Items[0].Value, got.Items[1].Value, got.Items[2].Value}
		want := []string{"skill:review", "skill:model-tuner", "skill:brainstorm"}
		if !slices.Equal(values, want) {
			t.Fatalf("expanded skills = %v, want %v", values, want)
		}
	})

	t.Run("accepting collapsed skill: omits trailing space", func(t *testing.T) {
		lines, line, col := p.ApplyCompletion([]string{"/"}, 0, 1, AutocompleteItem{Value: "skill:", Label: "skill:"}, "/")
		if line != 0 || lines[0] != "/skill:" || col != len("/skill:") {
			t.Fatalf("ApplyCompletion(skill:) = (%q, %d, %d), want (\"/skill:\", 0, 7)", lines[0], line, col)
		}
	})

	t.Run("classic style remains unchanged with same SlashCommand metadata", func(t *testing.T) {
		classic := NewSlashOnlyProvider(cmds)
		got := classic.GetSuggestions(context.Background(), []string{"/"}, 0, 1, AutocompleteSuggestionOptions{})
		if got == nil || len(got.Items) != len(cmds) {
			t.Fatalf("classic / returned %d items, want %d", len(got.Items), len(cmds))
		}
		for _, it := range got.Items {
			if it.Icon != "" {
				t.Fatalf("classic item %q unexpectedly carried icon %q", it.Value, it.Icon)
			}
			if it.Value == "model" && it.Description != "Select model" {
				t.Fatalf("classic model description = %q, want static \"Select model\"", it.Description)
			}
		}
	})
}

func TestCombinedProviderModernSkillCompletion(t *testing.T) {
	cmds := []SlashCommand{
		{Name: "model", Description: "Select model", Icon: "⬢"},
		{Name: "skill:review", Description: "Review code", Icon: "✦"},
	}
	p := NewCombinedProvider(cmds, t.TempDir(), "")
	p.SetModernStyle(true)

	got := p.GetSuggestions(context.Background(), []string{"/"}, 0, 1, AutocompleteSuggestionOptions{})
	if got == nil || len(got.Items) != 2 || got.Items[0].Value != "skill:" || got.Items[0].Description != "1 skill" {
		t.Fatalf("CombinedProvider modern / = %+v, want [skill: (1 skill), model]", got)
	}
	lines, line, col := p.ApplyCompletion([]string{"/"}, 0, 1, got.Items[0], got.Prefix)
	if line != 0 || lines[0] != "/skill:" || col != len("/skill:") {
		t.Fatalf("CombinedProvider ApplyCompletion(skill:) = (%q, %d, %d), want (\"/skill:\", 0, 7)", lines[0], line, col)
	}
}
