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
		{Value: "skill:", Label: "skill:", Description: "30 skills", Icon: "✦"},
		{Value: "compact", Label: "compact", Description: "Compact: context 2% used", Icon: "🗜"},
		{Value: "session", Label: "session", Description: "Session management commands", Icon: "🆔"},
		{Value: "tree", Label: "tree", Description: "Navigate session tree (switch branches)", Icon: "🌳"},
		{Value: "context", Label: "context", Description: "Context: 2% (16,895/1,048,576)", Icon: "◫"},
		{Value: "settings", Label: "settings", Description: "Open settings menu", Icon: "🎛"},
		{Value: "resume", Label: "resume", Description: "Resume a different session", Icon: "🕘"},
		{Value: "model", Label: "model", Description: "Model: github-copilot/gemini-4-neon-1m", Icon: "⬢"},
		{Value: "goal", Label: "goal", Description: "Goal: off", Icon: "🎯"},
		{Value: "fork", Label: "fork", Description: "Fork this session, or open it in a multiplexer pane or window", Icon: "⑂"},
		{Value: "forget-approvals", Label: "forget-approvals", Description: "Forget every file and folder approval", Icon: "🗑"},
		{Value: "plan", Label: "plan", Description: "Toggle plan mode", Icon: "🗺"},
		{Value: "help", Label: "help", Description: "Show help", Icon: "?"},
		{Value: "clear", Label: "clear", Description: "Clear conversation", Icon: "↺"},
		{Value: "quit", Label: "quit", Description: "Exit session", Icon: "⏻"},
	}

	const (
		accentStart = "\x1b[38;2;0;180;255m"
		mutedStart  = "\x1b[38;2;156;163;176m"
		fgReset     = "\x1b[39m"
	)
	theme := SelectListTheme{
		SelectedPrefix: func(s string) string { return accentStart + s + fgReset },
		SelectedText:   func(s string) string { return accentStart + s + fgReset },
		Description:    func(s string) string { return mutedStart + s + fgReset },
		ScrollInfo:     func(s string) string { return mutedStart + s + fgReset },
	}

	list := NewSelectList(commands, 10, theme, SelectListLayoutOptions{
		Style:                 "modern",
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
		if strings.Contains(line, "\x1b[2m") {
			t.Fatalf("row %d must not use SGR 2 dim: %q", i, line)
		}
		plain := stripANSI(line)
		if strings.Contains(plain, "(1/") || strings.Contains(plain, "/15)") {
			t.Fatalf("row %d unexpectedly contains classic scroll footer: %q", i, plain)
		}
		if w := widthx.VisibleWidth(line); w != width {
			t.Fatalf("scrolling row %d should fill width %d for right-edge scrollbar, got %d: %q", i, width, w, plain)
		}
		if strings.HasSuffix(plain, "█") {
			thumbCount++
		} else if strings.HasSuffix(plain, "│") {
			trackCount++
		} else {
			t.Fatalf("row %d missing right-edge scrollbar glyph: %q", i, plain)
		}
	}
	if thumbCount == 0 || trackCount == 0 {
		t.Fatalf("expected both scrollbar thumb (█) and track (│), got thumb=%d track=%d", thumbCount, trackCount)
	}

	// Selected row: entire content is accent, prefix is "❯ ", icon is 2-cell + space.
	if !strings.HasPrefix(lines[0], accentStart+"❯ ✦  skill:") {
		t.Fatalf("row 0 expected whole-row accent with '❯ ✦  skill:', got %q", lines[0])
	}
	// Unselected row: icon is muted, name is default foreground, description is muted.
	if !strings.HasPrefix(lines[1], "  "+mutedStart+"🗜  "+fgReset+"compact"+mutedStart) {
		t.Fatalf("row 1 expected muted icon + default name + muted desc, got %q", lines[1])
	}
	if !strings.HasPrefix(lines[2], "  "+mutedStart+"🆔 "+fgReset+"session"+mutedStart) {
		t.Fatalf("row 2 expected 2-cell emoji + single space + default name, got %q", lines[2])
	}

	// Non-scrolling list omits the scrollbar altogether.
	shortList := NewSelectList(commands[:4], 10, theme, SelectListLayoutOptions{Style: "modern"})
	shortLines := shortList.Render(width)
	if len(shortLines) != 4 {
		t.Fatalf("expected 4 rows for non-scrolling list, got %d", len(shortLines))
	}
	for i, line := range shortLines {
		plain := stripANSI(line)
		if strings.Contains(plain, "█") || strings.Contains(plain, "│") {
			t.Fatalf("non-scrolling row %d should not render scrollbar: %q", i, plain)
		}
		if w := widthx.VisibleWidth(line); w > width {
			t.Fatalf("non-scrolling row %d width %d > %d", i, w, width)
		}
	}

	// List with no icons renders no icon column.
	noIconItems := []SelectItem{
		{Value: "src/main.go", Label: "src/main.go", Description: "file"},
		{Value: "README.md", Label: "README.md", Description: "docs"},
	}
	noIconList := NewSelectList(noIconItems, 10, theme, SelectListLayoutOptions{Style: "modern"})
	noIconLines := noIconList.Render(width)
	if got := stripANSI(noIconLines[0]); !strings.HasPrefix(got, "❯ src/main.go") {
		t.Fatalf("no-icon selected row should have no icon column, got %q", got)
	}
	if got := stripANSI(noIconLines[1]); !strings.HasPrefix(got, "  README.md") {
		t.Fatalf("no-icon unselected row should have no icon column, got %q", got)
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

func TestSelectListModernMatchesOmpSlashCapture(t *testing.T) {
	// Mirrors /tmp/omp-parity/cap/omp/slash.txt popup rows (width 120, 10 visible of 60+ items,
	// with an 16-char longest command like "forget-approvals" setting primaryColumnWidth = 18).
	items := []SelectItem{
		{Value: "skill:", Label: "skill:", Description: "30 skills", Icon: "✦"},
		{Value: "compact", Label: "compact", Description: "Compact: context 2% used", Icon: "🗜"},
		{Value: "session", Label: "session", Description: "Session management commands", Icon: "🆔"},
		{Value: "tree", Label: "tree", Description: "Navigate session tree (switch branches)", Icon: "🌳"},
		{Value: "context", Label: "context", Description: "Context: 2% (16,895/1,048,576)", Icon: "◫"},
		{Value: "settings", Label: "settings", Description: "Open settings menu", Icon: "🎛"},
		{Value: "resume", Label: "resume", Description: "Resume a different session", Icon: "🕘"},
		{Value: "model", Label: "model", Description: "Model: github-copilot/gemini-4-neon-1m", Icon: "⬢"},
		{Value: "goal", Label: "goal", Description: "Goal: off", Icon: "🎯"},
		{Value: "fork", Label: "fork", Description: "Fork this session, or open it in a multiplexer pane or window", Icon: "⑂"},
	}
	// Pad to 55 items including a 16-char name so primaryColumnWidth=18 and thumbSize=max(1, 100/55)=1.
	items = append(items, SelectItem{Value: "forget-approvals", Label: "forget-approvals", Description: "Forget approvals", Icon: "🗑"})
	for len(items) < 55 {
		name := fmt.Sprintf("cmd-%02d", len(items))
		items = append(items, SelectItem{Value: name, Label: name, Description: "Extra", Icon: "✎"})
	}

	want := []string{
		"❯ ✦  skill:            30 skills                                                                                       █",
		"  🗜  compact           Compact: context 2% used                                                                        │",
		"  🆔 session           Session management commands                                                                     │",
		"  🌳 tree              Navigate session tree (switch branches)                                                         │",
		"  ◫  context           Context: 2% (16,895/1,048,576)                                                                  │",
		"  🎛  settings          Open settings menu                                                                              │",
		"  🕘 resume            Resume a different session                                                                      │",
		"  ⬢  model             Model: github-copilot/gemini-4-neon-1m                                                          │",
		"  🎯 goal              Goal: off                                                                                       │",
		"  ⑂  fork              Fork this session, or open it in a multiplexer pane or window                                   │",
	}

	list := NewSelectList(items, 10, GetSelectListTheme(), SelectListLayoutOptions{
		Style:                 "modern",
		MinPrimaryColumnWidth: 12,
		MaxPrimaryColumnWidth: 32,
	})
	got := list.Render(120)
	if len(got) != len(want) {
		t.Fatalf("got %d rows, want %d", len(got), len(want))
	}
	for i := range want {
		plain := stripANSI(got[i])
		if plain != want[i] {
			t.Errorf("row %d mismatch:\ngot:  %q (w=%d)\nwant: %q (w=%d)", i, plain, widthx.VisibleWidth(plain), want[i], widthx.VisibleWidth(want[i]))
		}
	}

	// Selection at index 3 (tree): window stays at 0, thumb stays on row 0, prefix moves to row 3.
	list.SetSelectedIndex(3)
	gotDown3 := list.Render(120)
	if !strings.HasPrefix(stripANSI(gotDown3[0]), "  ✦  skill:") || !strings.HasSuffix(stripANSI(gotDown3[0]), "█") {
		t.Fatalf("down3 row 0 mismatch: %q", stripANSI(gotDown3[0]))
	}
	if !strings.HasPrefix(stripANSI(gotDown3[3]), "❯ 🌳 tree") || !strings.HasSuffix(stripANSI(gotDown3[3]), "│") {
		t.Fatalf("down3 row 3 mismatch: %q", stripANSI(gotDown3[3]))
	}

	// Selection at last item: thumb reaches bottom row.
	list.SetSelectedIndex(len(items) - 1)
	gotEnd := list.Render(120)
	if !strings.HasSuffix(stripANSI(gotEnd[9]), "█") || !strings.HasPrefix(stripANSI(gotEnd[9]), "❯ ") {
		t.Fatalf("end row 9 mismatch: %q", stripANSI(gotEnd[9]))
	}
	if !strings.HasSuffix(stripANSI(gotEnd[0]), "│") {
		t.Fatalf("end row 0 should be track │: %q", stripANSI(gotEnd[0]))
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
	if !strings.HasPrefix(firstPlain, "❯ ") {
		t.Fatalf("expected modern selected prefix '❯ ', got %q", firstPlain)
	}
	if !strings.HasSuffix(firstPlain, "█") && !strings.HasSuffix(firstPlain, "│") {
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
