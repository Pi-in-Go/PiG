package tui

import (
	"context"
	"strings"
	"testing"
)

func TestEditorAutocompleteTriggerLayoutPerTrigger(t *testing.T) {
	makeItems := func(n int) []AutocompleteItem {
		items := make([]AutocompleteItem, n)
		for i := range n {
			items[i] = AutocompleteItem{
				Value:       "short",
				Label:       "short",
				Description: "desc-text",
			}
		}
		return items
	}

	t.Run("custom @ trigger sets narrower column and custom row limit while / keeps default", func(t *testing.T) {
		ed := NewEditor()
		ed.SetAsyncAutocomplete(&AsyncAutocompleteProvider{
			TriggerCharacters: []string{"@"},
			TriggerLayouts: map[string]AutocompleteTriggerLayout{
				"@": {MinPrimaryColumnWidth: 8, MaxPrimaryColumnWidth: 12, MaxVisible: 3},
			},
			GetSuggestions: func(_ context.Context, _ []string, _, _ int, _ bool) (*AutocompleteSuggestions, error) {
				return &AutocompleteSuggestions{Items: makeItems(6), Prefix: "@"}, nil
			},
			ApplyCompletion: func(_ context.Context, lines []string, line, col int, _ AutocompleteItem, _ string) ([]string, int, int, error) {
				return lines, line, col, nil
			},
		}, context.Background(), func(fn func()) { fn() }, nil, nil)

		// Render with @ prefix: primary column should be min=8 (since "short" is 5 chars, padded to 8),
		// plus 2-col arrow prefix + 2-col gap -> "desc-text" starts at column 12, not column 36 (default 32).
		ed.autocompletePrefix = "@"
		ed.autocompleteItems = makeItems(6)
		ed.autocompleteCursor = 0
		atLines := ed.renderAutocomplete(80)
		// 3 visible items + 1 scroll-info row = 4 lines.
		if len(atLines) != 4 {
			t.Fatalf("@ popup line count = %d, want 4 (3 rows + scroll info); lines:\n%s", len(atLines), strings.Join(atLines, "\n"))
		}
		firstAt := stripANSI(atLines[0])
		descColAt := strings.Index(firstAt, "desc-text")
		if descColAt < 0 {
			t.Fatalf("missing description in @ row: %q", firstAt)
		}
		// Arrow prefix "→ " (2 cells) + primary col (8 cells) + gap (2 cells) = 12 cells.
		if descColAt != 12 {
			t.Errorf("@ description starts at col %d, want 12 (row: %q)", descColAt, firstAt)
		}

		// Render with # prefix (no custom layout): falls back to fixed 32-cell primary column and default 5 visible rows.
		ed.autocompletePrefix = "#"
		hashLines := ed.renderAutocomplete(80)
		// 5 visible items + 1 scroll-info row = 6 lines.
		if len(hashLines) != 6 {
			t.Fatalf("# popup line count = %d, want 6 (5 rows + scroll info)", len(hashLines))
		}
		firstHash := stripANSI(hashLines[0])
		descColHash := strings.Index(firstHash, "desc-text")
		if descColHash != 36 {
			t.Errorf("# description starts at col %d, want 36 (default 32-cell primary col; row: %q)", descColHash, firstHash)
		}
	})
}
