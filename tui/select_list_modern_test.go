package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/MichaelKinsy/PiG/tui/widthx"
)

func TestSelectListClassicStyleUnchanged(t *testing.T) {
	items := make([]SelectItem, 12)
	for i := range items {
		items[i] = SelectItem{
			Value:       fmt.Sprintf("cmd-%02d", i+1),
			Label:       fmt.Sprintf("cmd-%02d", i+1),
			Description: fmt.Sprintf("Description for command %02d", i+1),
		}
	}
	theme := SelectListTheme{
		SelectedPrefix: func(s string) string { return "<P>" + s + "</P>" },
		SelectedText:   func(s string) string { return "<S>" + s + "</S>" },
		Description:    func(s string) string { return "<D>" + s + "</D>" },
		ScrollInfo:     func(s string) string { return "<I>" + s + "</I>" },
	}
	defaultList := NewSelectList(items, 5, theme)
	classicList := NewSelectList(items, 5, theme, SelectListLayoutOptions{Style: "classic"})

	defaultLines := defaultList.Render(60)
	classicLines := classicList.Render(60)
	if len(defaultLines) != 6 || len(classicLines) != 6 {
		t.Fatalf("expected 5 rows + 1 scroll info line, got default=%d classic=%d", len(defaultLines), len(classicLines))
	}
	for i := range defaultLines {
		if defaultLines[i] != classicLines[i] {
			t.Fatalf("row %d differs: default=%q classic=%q", i, defaultLines[i], classicLines[i])
		}
	}
	if !strings.HasPrefix(defaultLines[0], "<S>→ cmd-01") {
		t.Fatalf("expected classic selected prefix '→ ', got %q", defaultLines[0])
	}
	if defaultLines[5] != "<I>  (1/12)</I>" {
		t.Fatalf("expected classic (1/12) scroll line, got %q", defaultLines[5])
	}
}

func TestSelectListModernStyleRendering(t *testing.T) {
	commands := []SelectItem{
		{Value: "skill:brainstorm", Label: "skill:brainstorm", Description: "Brainstorm ideas"},
		{Value: "compact", Label: "compact", Description: "Compact conversation history"},
		{Value: "session", Label: "session", Description: "Session info"},
		{Value: "tree", Label: "tree", Description: "Navigate session tree"},
		{Value: "context", Label: "context", Description: "Inspect context usage"},
		{Value: "settings", Label: "settings", Description: "Open settings"},
		{Value: "resume", Label: "resume", Description: "Resume a previous session"},
		{Value: "model", Label: "model", Description: "Switch model"},
		{Value: "goal", Label: "goal", Description: "Set session goal"},
		{Value: "fork", Label: "fork", Description: "Fork session"},
		{Value: "plan", Label: "plan", Description: "Toggle plan mode"},
		{Value: "dropin", Label: "dropin", Description: "Drop-in replacement"},
		{Value: "help", Label: "help", Description: "Show help"},
		{Value: "changelog", Label: "changelog", Description: "Show changelog"},
		{Value: "clear", Label: "clear", Description: "Clear conversation"},
		{Value: "quit", Label: "quit", Description: "Exit session"},
		{Value: "custom", Label: "custom", Description: "Custom command"},
	}

	const (
		accentStart = "\x1b[36m"
		selStart    = "\x1b[1;36m"
		descStart   = "\x1b[90m"
		reset       = "\x1b[0m"
	)
	theme := SelectListTheme{
		SelectedPrefix: func(s string) string { return accentStart + s + reset },
		SelectedText:   func(s string) string { return selStart + s + reset },
		Description:    func(s string) string { return descStart + s + reset },
		ScrollInfo:     func(s string) string { return descStart + s + reset },
	}

	list := NewSelectList(commands, 10, theme, SelectListLayoutOptions{
		Style:                 "modern",
		SlashIcons:            true,
		MinPrimaryColumnWidth: 12,
		MaxPrimaryColumnWidth: 32,
	})

	const width = 64
	lines := list.Render(width)
	if len(lines) != 10 {
		t.Fatalf("expected exactly 10 visible rows with no (1/N) footer, got %d: %q", len(lines), lines)
	}

	var thumbCount, trackCount int
	for i, line := range lines {
		plain := stripANSI(line)
		if strings.Contains(plain, "(1/") || strings.Contains(plain, "/17)") {
			t.Fatalf("row %d unexpectedly contains classic scroll footer: %q", i, plain)
		}
		if w := widthx.VisibleWidth(line); w > width {
			t.Fatalf("row %d visible width %d exceeds %d: %q", i, w, width, plain)
		}
		if strings.HasSuffix(plain, "┃") {
			thumbCount++
		} else if strings.HasSuffix(plain, "│") {
			trackCount++
		} else {
			t.Fatalf("row %d missing right-edge scrollbar glyph: %q", i, plain)
		}
		if w := widthx.VisibleWidth(line); w != width {
			t.Fatalf("scrolling row %d should fill width %d for right-edge scrollbar, got %d: %q", i, width, w, plain)
		}
	}
	if thumbCount == 0 || trackCount == 0 {
		t.Fatalf("expected both scrollbar thumb (┃) and track (│), got thumb=%d track=%d", thumbCount, trackCount)
	}

	if !strings.HasPrefix(lines[0], accentStart+"› ✦ "+reset+selStart+"skill:brainstorm") {
		t.Fatalf("row 0 expected modern selected prefix and skill icon, got %q", lines[0])
	}
	if !strings.Contains(lines[1], "  "+descStart+"🗜"+reset+"compact") && !strings.Contains(lines[1], "  "+descStart+"🗜 "+reset+"compact") {
		t.Fatalf("row 1 expected unselected prefix and compact icon, got %q", lines[1])
	}
	if !strings.Contains(lines[2], "  "+descStart+"◫ "+reset+"session") {
		t.Fatalf("row 2 expected session icon, got %q", lines[2])
	}
	if !strings.Contains(lines[7], "  "+descStart+"● "+reset+"model") {
		t.Fatalf("row 7 expected model icon, got %q", lines[7])
	}

	// Non-scrolling list omits the scrollbar altogether.
	shortList := NewSelectList(commands[:4], 10, theme, SelectListLayoutOptions{
		Style:      "modern",
		SlashIcons: true,
	})
	shortLines := shortList.Render(width)
	if len(shortLines) != 4 {
		t.Fatalf("expected 4 rows for non-scrolling list, got %d", len(shortLines))
	}
	for i, line := range shortLines {
		plain := stripANSI(line)
		if strings.Contains(plain, "┃") || strings.Contains(plain, "│") {
			t.Fatalf("non-scrolling row %d should not render scrollbar: %q", i, plain)
		}
		if w := widthx.VisibleWidth(line); w > width {
			t.Fatalf("non-scrolling row %d width %d > %d", i, w, width)
		}
	}

	// Narrow widths never exceed width bounds.
	for _, narrow := range []int{1, 2, 4, 10, 20, 40} {
		narrowLines := list.Render(narrow)
		for i, line := range narrowLines {
			if w := widthx.VisibleWidth(line); w > narrow {
				t.Fatalf("narrow width %d row %d exceeded bound: got %d (%q)", narrow, i, w, stripANSI(line))
			}
		}
	}
}

func TestEditorAutocompleteModernStyle(t *testing.T) {
	cmds := make([]SlashCommand, 0, 15)
	names := []string{
		"skill:review", "compact", "session", "tree", "context",
		"settings", "resume", "model", "goal", "fork",
		"plan", "dropin", "help", "clear", "quit",
	}
	for _, name := range names {
		cmds = append(cmds, SlashCommand{Name: name, Description: "Run " + name})
	}

	e := NewEditor()
	e.SetAutocomplete(NewSlashOnlyProvider(cmds))
	e.SetAutocompleteStyle("modern")
	if got := e.AutocompleteStyle(); got != "modern" {
		t.Fatalf("AutocompleteStyle() = %q, want modern", got)
	}
	if got := e.AutocompleteMaxVisible(); got != 10 {
		t.Fatalf("modern default AutocompleteMaxVisible() = %d, want 10", got)
	}

	e.HandleInput("/")
	if !e.AutocompleteOpen() {
		t.Fatal("expected autocomplete popup to open on '/'")
	}
	popup := e.renderAutocomplete(72)
	if len(popup) != 10 {
		t.Fatalf("expected 10 modern popup rows, got %d", len(popup))
	}
	firstPlain := stripANSI(popup[0])
	if !strings.HasPrefix(firstPlain, "› ") {
		t.Fatalf("expected modern selected prefix '› ', got %q", firstPlain)
	}
	if !strings.HasSuffix(firstPlain, "┃") && !strings.HasSuffix(firstPlain, "│") {
		t.Fatalf("expected right-edge scrollbar on popup row 0, got %q", firstPlain)
	}
	for i, row := range popup {
		if strings.Contains(stripANSI(row), "(1/") {
			t.Fatalf("modern popup row %d must not show (1/N) footer: %q", i, stripANSI(row))
		}
		if w := widthx.VisibleWidth(row); w > 72 {
			t.Fatalf("popup row %d width %d > 72", i, w)
		}
	}

	// Explicit SetAutocompleteMaxVisible overrides the modern default of 10.
	e.SetAutocompleteMaxVisible(6)
	e.RefreshAutocomplete()
	popup6 := e.renderAutocomplete(72)
	if len(popup6) != 6 {
		t.Fatalf("expected explicit SetAutocompleteMaxVisible(6) to show 6 rows, got %d", len(popup6))
	}
}
