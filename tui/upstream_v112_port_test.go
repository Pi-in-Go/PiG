package tui

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/tui/widthx"
)

func TestFuzzyMatchAlignsWordFollowedByVersion(t *testing.T) {
	opus := "anthropic anthropic/claude-opus-5-5 anthropic claude-opus-5-5 Claude Opus 5.5"
	sonnet := "anthropic anthropic/claude-sonnet-5-5 anthropic claude-sonnet-5-5 Claude Sonnet 5.5"
	for _, query := range []string{"opus55", "opus5"} {
		opusMatch := FuzzyMatchScore(query, opus)
		sonnetMatch := FuzzyMatchScore(query, sonnet)
		if !opusMatch.Matches || opusMatch.Score >= sonnetMatch.Score {
			t.Fatalf("query %q: opus=%+v sonnet=%+v, want opus < sonnet", query, opusMatch, sonnetMatch)
		}
	}
}

func TestFuzzyMatchUsesSwappedQueryWhenBetter(t *testing.T) {
	opus := "anthropic anthropic/claude-opus-5-5 anthropic claude-opus-5-5 Claude Opus 5.5"
	sonnet := "anthropic anthropic/claude-sonnet-5-5 anthropic claude-sonnet-5-5 Claude Sonnet 5.5"
	swappedOpus := FuzzyMatchScore("55opus", opus)
	swappedSonnet := FuzzyMatchScore("55opus", sonnet)
	if !swappedOpus.Matches || swappedOpus.Score >= swappedSonnet.Score {
		t.Fatalf("55opus: opus=%+v sonnet=%+v, want opus < sonnet", swappedOpus, swappedSonnet)
	}
	want := FuzzyMatchScore("opus55", opus).Score + 5
	if swappedOpus.Score != want {
		t.Fatalf("55opus score = %v, want %v", swappedOpus.Score, want)
	}
}

func TestSpacerCachesSliceAndClampsNegative(t *testing.T) {
	for _, tc := range []struct {
		lines int
		want  int
	}{
		{0, 0},
		{-1, 0},
		{2, 2},
	} {
		if got := len(NewSpacer(tc.lines).Render(10)); got != tc.want {
			t.Fatalf("Spacer(%d) rows = %d, want %d", tc.lines, got, tc.want)
		}
	}
	sp := NewSpacer(2)
	r1 := sp.Render(10)
	r2 := sp.Render(20)
	if &r1[0] != &r2[0] {
		t.Fatalf("expected Spacer.Render to reuse backing slice across frames")
	}
	sp.SetLines(3)
	if got := len(sp.Render(10)); got != 3 {
		t.Fatalf("after SetLines(3) rows = %d, want 3", got)
	}
}

func TestBoxSkipsBgFnOnCacheHitAndInvalidatesOnSetBgFn(t *testing.T) {
	calls := 0
	box := NewPaddedBox(1, 0, func(text string) string {
		calls++
		return "[" + text + "]"
	})
	box.AddChild(NewText("boxed"))
	first := box.Render(20)
	callsAfterFirst := calls
	second := box.Render(20)
	if len(first) != len(second) || &first[0] != &second[0] {
		t.Fatalf("expected cached slice identity on second Render")
	}
	if calls != callsAfterFirst {
		t.Fatalf("BgFn called %d times on cache hit (before=%d)", calls, callsAfterFirst)
	}

	color := "red"
	bg := func(text string) string { return "<" + color + ">" + text }
	b2 := NewPaddedBox(0, 0, bg)
	b2.AddChild(NewText("x"))
	if !strings.HasPrefix(b2.Render(10)[0], "<red>") {
		t.Fatalf("initial render = %q", b2.Render(10)[0])
	}
	// Changing captured state without Invalidate keeps cached output.
	color = "blue"
	if !strings.HasPrefix(b2.Render(10)[0], "<red>") {
		t.Fatalf("render without invalidate = %q, want <red>", b2.Render(10)[0])
	}
	b2.Invalidate()
	if !strings.HasPrefix(b2.Render(10)[0], "<blue>") {
		t.Fatalf("render after Invalidate = %q, want <blue>", b2.Render(10)[0])
	}
	// Setting the same function again paints again.
	color = "yellow"
	b2.SetBgFn(bg)
	if !strings.HasPrefix(b2.Render(10)[0], "<yellow>") {
		t.Fatalf("render after SetBgFn(same) = %q, want <yellow>", b2.Render(10)[0])
	}
	b2.SetBgFn(func(text string) string { return "<green>" + text })
	if !strings.HasPrefix(b2.Render(10)[0], "<green>") {
		t.Fatalf("render after SetBgFn(new) = %q, want <green>", b2.Render(10)[0])
	}
}

func TestMarkdownLinkResolveAndShowLinkUrls(t *testing.T) {
	prev := GetCapabilities()
	defer SetCapabilities(prev)
	SetCapabilities(TerminalCapabilities{Hyperlinks: true})

	plainTheme := GetMarkdownTheme()
	plainTheme.Link = func(s string) string { return "<" + s + ">" }
	plainTheme.Underline = func(s string) string { return s }
	plainTheme.LinkUrl = func(s string) string { return s }

	md := NewMarkdownWithOptions("[notes](_trash/notes.md) and […](…)", 0, 0, &plainTheme, nil, nil)
	out := strings.Join(md.Render(80), "")
	if strings.Contains(out, "\x1b]8;;") {
		t.Fatalf("unopenable link should not emit OSC 8: %q", out)
	}
	if strings.Contains(out, "<") {
		t.Fatalf("unopenable link should not use Link styling: %q", out)
	}
	if got := strings.TrimRight(widthx.StripAnsi(out), " "); got != "notes (_trash/notes.md) and …" {
		t.Fatalf("unopenable link text = %q, want %q", got, "notes (_trash/notes.md) and …")
	}

	resolveTheme := plainTheme
	resolveTheme.ResolveLink = func(href string) (string, bool) { return "file:///repo/" + href, true }
	md2 := NewMarkdownWithOptions("[notes](notes.md)", 0, 0, &resolveTheme, nil, nil)
	out2 := strings.Join(md2.Render(80), "")
	if !strings.Contains(out2, "\x1b]8;;file:///repo/notes.md\x1b\\") {
		t.Fatalf("resolved link missing OSC 8 target: %q", out2)
	}
	if got := strings.TrimRight(widthx.StripAnsi(out2), " "); got != "<notes>" {
		t.Fatalf("resolved link text = %q, want <notes>", got)
	}

	showTheme := plainTheme
	showTheme.ShowLinkUrls = true
	md3 := NewMarkdownWithOptions("[Pi](https://pi.dev/) https://example.com", 0, 0, &showTheme, nil, nil)
	out3 := strings.Join(md3.Render(80), "")
	if !strings.Contains(out3, "\x1b]8;;https://pi.dev/\x1b\\") {
		t.Fatalf("ShowLinkUrls link missing OSC 8 target: %q", out3)
	}
	if got := strings.TrimRight(widthx.StripAnsi(out3), " "); got != "<Pi> (https://pi.dev/) <https://example.com>" {
		t.Fatalf("ShowLinkUrls text = %q", got)
	}
}

func scrollTopLine(sv *ScrollView, width int) string {
	frame := RenderLayoutFrame(sv, width, 4, func() {})
	if len(frame.Lines) == 0 {
		return ""
	}
	return strings.TrimRight(widthx.StripAnsi(frame.Lines[0]), " ")
}

func scrollRowOf(components []Component, width, index int) int {
	rows := 0
	for i := range index {
		rows += len(components[i].Render(width))
	}
	return rows
}

type ruledComponent struct {
	BaseComponent
	body *Text
}

func (r *ruledComponent) Render(width int) []string {
	return append([]string{strings.Repeat("─", width)}, r.body.Render(width)...)
}

type restyleContainer struct {
	*Container
}

func (r *restyleContainer) Render(width int) []string {
	src := r.Container.Render(width)
	out := make([]string, len(src))
	for i, line := range src {
		out[i] = "\x1b[1m" + line + "\x1b[22m"
	}
	return out
}

type headerContainer struct {
	*Container
}

func (h *headerContainer) Render(width int) []string {
	return append([]string{"header"}, h.Container.Render(width)...)
}

func TestScrollViewResizeAnchoring(t *testing.T) {
	const words = "one two three four five six seven eight nine ten"

	t.Run("keeps top message in view across width changes", func(t *testing.T) {
		messages := make([]Component, 10)
		for i := range messages {
			messages[i] = NewPaddedText("message "+string(rune('1'+i))+" "+words, 0, 0, nil)
		}
		messages[9] = NewPaddedText("message 10 "+words, 0, 0, nil)
		nested := NewContainer()
		for _, m := range messages[2:] {
			nested.Add(m)
		}
		doc := NewContainer()
		doc.Add(messages[0])
		doc.Add(messages[1])
		doc.Add(nested)
		sv := NewScrollView(doc, ScrollViewOptions{Follow: "end", Primary: true})

		scrollTopLine(sv, 30)
		sv.ScrollTo(scrollRowOf(messages, 30, 3))
		if got := scrollTopLine(sv, 30); got != "message 4 one two three four" {
			t.Fatalf("width 30 = %q", got)
		}
		if got := scrollTopLine(sv, 15); got != "message 4 one" {
			t.Fatalf("width 15 = %q", got)
		}
		if got := scrollTopLine(sv, 60); got != "message 4 one two three four five six seven eight nine ten" {
			t.Fatalf("width 60 = %q", got)
		}
		if sv.IsFollowingEnd() {
			t.Fatal("expected IsFollowingEnd false")
		}
	})

	t.Run("finds top row by text above and resets anchor on scroll", func(t *testing.T) {
		long := "alpha bravo charlie delta echo foxtrot golf hotel india juliet kilo lima mike"
		doc := NewContainer()
		doc.Add(NewPaddedText("a\nb\nc\n"+long, 0, 0, nil))
		for i := range 6 {
			doc.Add(NewPaddedText("message "+string(rune('2'+i))+" "+words, 0, 0, nil))
		}
		sv := NewScrollView(doc, ScrollViewOptions{Follow: "end", Primary: true})

		scrollTopLine(sv, 30)
		sv.ScrollTo(4)
		if got := scrollTopLine(sv, 30); got != "foxtrot golf hotel india" {
			t.Fatalf("width 30 = %q", got)
		}
		if got := scrollTopLine(sv, 15); got != "echo foxtrot" {
			t.Fatalf("width 15 = %q", got)
		}
		if got := scrollTopLine(sv, 30); got != "foxtrot golf hotel india" {
			t.Fatalf("resize back to 30 = %q", got)
		}
		// Scroll between resizes takes a new anchor even when returning to same row.
		scrollTopLine(sv, 15)
		sv.ScrollBy(1)
		sv.ScrollBy(-1)
		if got := scrollTopLine(sv, 30); got != "alpha bravo charlie delta echo" {
			t.Fatalf("after scrollBy+resize = %q", got)
		}
	})

	t.Run("ignores box-drawing rules as text", func(t *testing.T) {
		doc := NewContainer()
		doc.Add(&ruledComponent{body: NewPaddedText(words, 0, 0, nil)})
		for i := range 6 {
			doc.Add(NewPaddedText("message "+string(rune('2'+i))+" "+words, 0, 0, nil))
		}
		sv := NewScrollView(doc, ScrollViewOptions{Follow: "end", Primary: true})

		scrollTopLine(sv, 15)
		sv.ScrollTo(2)
		if got := scrollTopLine(sv, 15); got != "four five six" {
			t.Fatalf("width 15 = %q", got)
		}
		if got := scrollTopLine(sv, 30); got != "one two three four five six" {
			t.Fatalf("width 30 = %q", got)
		}
	})

	t.Run("keeps place among blank rows", func(t *testing.T) {
		messages := make([]Component, 0, 9)
		for i := range 8 {
			messages = append(messages, NewPaddedText("message "+string(rune('1'+i))+" "+words, 0, 0, nil))
		}
		messages = slices.Insert(messages, 3, Component(NewSpacer(3)))
		doc := NewContainer()
		for _, m := range messages {
			doc.Add(m)
		}
		sv := NewScrollView(doc, ScrollViewOptions{Follow: "end", Primary: true})

		scrollTopLine(sv, 30)
		sv.ScrollTo(scrollRowOf(messages, 30, 3) + 1)
		scrollTopLine(sv, 30)
		scrollTopLine(sv, 15)
		if want := scrollRowOf(messages, 15, 3) + 1; sv.ScrollTop() != want {
			t.Fatalf("ScrollTop = %d, want %d", sv.ScrollTop(), want)
		}
	})

	t.Run("does not follow end after resize reaches it", func(t *testing.T) {
		messages := make([]Component, 4)
		for i := range messages {
			messages[i] = NewPaddedText("message "+string(rune('1'+i))+" "+words, 0, 0, nil)
		}
		doc := NewContainer()
		for _, m := range messages {
			doc.Add(m)
		}
		sv := NewScrollView(doc, ScrollViewOptions{Follow: "end", Primary: true})

		scrollTopLine(sv, 15)
		sv.ScrollTo(scrollRowOf(messages, 15, 2))
		if got := scrollTopLine(sv, 15); got != "message 3 one" {
			t.Fatalf("width 15 = %q", got)
		}
		scrollTopLine(sv, 60)
		if sv.IsFollowingEnd() {
			t.Fatal("resize reaching end should not start following")
		}
		if got := scrollTopLine(sv, 15); got != "message 3 one" {
			t.Fatalf("resize back to 15 = %q", got)
		}
	})

	t.Run("anchors repeated component instance by path", func(t *testing.T) {
		sep := NewPaddedText("---", 0, 0, nil)
		doc := NewContainer()
		var children []Component
		for i := range 8 {
			doc.Add(sep)
			m := NewPaddedText("message "+string(rune('1'+i))+" "+words, 0, 0, nil)
			doc.Add(m)
			children = append(children, sep, m)
		}
		sv := NewScrollView(doc, ScrollViewOptions{Follow: "end", Primary: true})

		scrollTopLine(sv, 30)
		sv.ScrollTo(scrollRowOf(children, 30, 6))
		f30 := RenderLayoutFrame(sv, 30, 4, func() {}).Lines
		if got := strings.TrimRight(widthx.StripAnsi(f30[1]), " "); got != "message 4 one two three four" {
			t.Fatalf("width 30 line 1 = %q", got)
		}
		f15 := RenderLayoutFrame(sv, 15, 4, func() {}).Lines
		if got := strings.TrimRight(widthx.StripAnsi(f15[1]), " "); got != "message 4 one" {
			t.Fatalf("width 15 line 1 = %q", got)
		}
	})

	t.Run("restyle wrapper keeps anchoring; extra-row wrapper keeps row index", func(t *testing.T) {
		messages := make([]Component, 10)
		for i := range messages {
			messages[i] = NewPaddedText("message "+string(rune('1'+i))+" "+words, 0, 0, nil)
		}
		messages[9] = NewPaddedText("message 10 "+words, 0, 0, nil)
		doc := NewContainer()
		for _, m := range messages {
			doc.Add(m)
		}
		sv := NewScrollView(&restyleContainer{doc}, ScrollViewOptions{Follow: "end", Primary: true})
		scrollTopLine(sv, 30)
		sv.ScrollTo(scrollRowOf(messages, 30, 3))
		scrollTopLine(sv, 30)
		if got := scrollTopLine(sv, 15); got != "message 4 one" {
			t.Fatalf("restyle wrapper width 15 = %q", got)
		}

		sv2 := NewScrollView(&headerContainer{doc}, ScrollViewOptions{Follow: "end", Primary: true})
		scrollTopLine(sv2, 30)
		sv2.ScrollTo(5)
		scrollTopLine(sv2, 30)
		scrollTopLine(sv2, 15)
		if sv2.ScrollTop() != 5 {
			t.Fatalf("extra-row wrapper ScrollTop = %d, want 5", sv2.ScrollTop())
		}
	})
}

type fakeClockComponent struct {
	BaseComponent
	lines []string
	now   *time.Time
	cost  time.Duration
}

func (c *fakeClockComponent) Render(_ int) []string {
	*c.now = c.now.Add(c.cost)
	return c.lines
}

func TestTuiAdaptiveContentRenderInterval(t *testing.T) {
	setup := func(costs []time.Duration) (*TuiMainScreen, *fakeClockComponent, *time.Time, *time.Duration) {
		t.Setenv("COLUMNS", "40")
		t.Setenv("LINES", "10")
		now := time.Unix(1000, 0)
		var lastDelay time.Duration
		var out bytes.Buffer
		term := NewProcessTerminalWithOutput(nil, nil, &out)
		ui := NewTuiMainScreen(term, nil, "")
		ui.now = func() time.Time { return now }
		ui.afterFunc = func(d time.Duration, fn func()) stoppableTimer {
			lastDelay = d
			return noopTimer{}
		}
		comp := &fakeClockComponent{lines: []string{"initial"}, now: &now}
		ui.Add(comp)
		ui.Start()
		for _, c := range costs {
			comp.cost = c
			comp.Invalidate()
			ui.RenderNow()
		}
		comp.cost = 0
		return ui, comp, &now, &lastDelay
	}

	t.Run("spaces out content frames by twice median cost", func(t *testing.T) {
		ui, comp, _, lastDelay := setup([]time.Duration{
			30 * time.Millisecond,
			40 * time.Millisecond,
			80 * time.Millisecond,
			40 * time.Millisecond,
			2 * time.Millisecond,
		})
		defer ui.Stop()
		comp.lines = []string{"next"}
		ui.RequestRender()
		// Last frame started at t0 and took 2ms, so elapsed = 2ms; interval = 2*40ms = 80ms -> delay = 78ms.
		if *lastDelay != 78*time.Millisecond {
			t.Fatalf("delay = %v, want 78ms", *lastDelay)
		}
	})

	t.Run("does not space out frames after a single slow frame", func(t *testing.T) {
		ui, comp, _, lastDelay := setup([]time.Duration{
			160 * time.Millisecond,
			2 * time.Millisecond,
			2 * time.Millisecond,
			2 * time.Millisecond,
			2 * time.Millisecond,
		})
		defer ui.Stop()
		comp.lines = []string{"next"}
		ui.RequestRender()
		// Median is 2ms -> interval is 16ms; elapsed = 2ms -> delay = 14ms.
		if *lastDelay != 14*time.Millisecond {
			t.Fatalf("delay = %v, want 14ms", *lastDelay)
		}
	})

	t.Run("view change renders at min interval and preempts content timer", func(t *testing.T) {
		ui, comp, _, lastDelay := setup([]time.Duration{
			30 * time.Millisecond,
			40 * time.Millisecond,
			80 * time.Millisecond,
			40 * time.Millisecond,
			2 * time.Millisecond,
		})
		defer ui.Stop()
		comp.lines = []string{"next"}
		ui.RequestRender()
		if *lastDelay != 78*time.Millisecond {
			t.Fatalf("content delay = %v, want 78ms", *lastDelay)
		}
		ui.requestViewRender()
		if *lastDelay != 14*time.Millisecond {
			t.Fatalf("view change preempt delay = %v, want 14ms", *lastDelay)
		}
	})
}


func TestAutocompleteTriggerAndBangAndSlashQuoting(t *testing.T) {
	dir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(dir, "src"), 0o755)
	_ = os.MkdirAll(filepath.Join(dir, "!bin"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "src", "main.ts"), []byte("x"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "!date"), []byte("x"), 0o644)

	p := NewCombinedProvider(nil, dir, "")
	// Naked Tab completion has no trigger and does not rewrite `!date` to `./!date`.
	tab := p.GetSuggestions(context.Background(), []string{"!da"}, 0, 3, AutocompleteSuggestionOptions{Force: true})
	if tab == nil || len(tab.Items) != 1 || tab.Items[0].Value != "!date" || tab.Items[0].Trigger != "" {
		t.Fatalf("naked !da = %+v, want Value=!date Trigger=\"\"", tab)
	}
	// `@` completion values: `!` gets `./`, single-segment `/export` gets quoted.
	if got := buildCompletionValueForPrefix("!date", false, true, false); got != "@./!date" {
		t.Fatalf("buildCompletionValue(!date, @) = %q, want @./!date", got)
	}
	if got := buildCompletionValueForPrefix("!bin/", true, true, false); got != "@./!bin/" {
		t.Fatalf("buildCompletionValue(!bin/, @) = %q, want @./!bin/", got)
	}
	if got := buildCompletionValueForPrefix("/export", false, true, false); got != `@"/export"` {
		t.Fatalf(`buildCompletionValue(/export, @) = %q, want @"/export"`, got)
	}
	if got := buildCompletionValueForPrefix("/export", false, false, false); got != "/export" {
		t.Fatalf("buildCompletionValue(/export, naked) = %q, want /export", got)
	}
}

type funcAutocompleteProvider struct {
	getSuggestions func(lines []string, cursorLine, cursorCol int, opts AutocompleteSuggestionOptions) *AutocompleteSuggestions
	apply          func(lines []string, cursorLine, cursorCol int, item AutocompleteItem, prefix string) ([]string, int, int)
	shouldTrigger  func(lines []string, cursorLine, cursorCol int) bool
}

func (f *funcAutocompleteProvider) GetSuggestions(_ context.Context, lines []string, cursorLine, cursorCol int, opts AutocompleteSuggestionOptions) *AutocompleteSuggestions {
	return f.getSuggestions(lines, cursorLine, cursorCol, opts)
}

func (f *funcAutocompleteProvider) ApplyCompletion(lines []string, cursorLine, cursorCol int, item AutocompleteItem, prefix string) ([]string, int, int) {
	return f.apply(lines, cursorLine, cursorCol, item, prefix)
}

func (f *funcAutocompleteProvider) ShouldTriggerFileCompletion(lines []string, cursorLine, cursorCol int) bool {
	if f.shouldTrigger == nil {
		return true
	}
	return f.shouldTrigger(lines, cursorLine, cursorCol)
}

func TestEditorRemovesTriggerAndContinuesCompletion(t *testing.T) {
	base := NewCombinedProvider(nil, t.TempDir(), "")
	for _, tc := range []struct {
		initial, dir, file string
	}{
		{"@sr", "src/", "main.ts"},
		{"@ty", "@types/", "global.d.ts"},
	} {
		ed := NewEditor()
		var requests []string
		ed.SetAutocomplete(&funcAutocompleteProvider{
			getSuggestions: func(lines []string, row, col int, _ AutocompleteSuggestionOptions) *AutocompleteSuggestions {
				before := lines[row][:col]
				requests = append(requests, before)
				idx := strings.Index(before, "@")
				if idx < 0 {
					return nil
				}
				prefix := before[idx:]
				if prefix == tc.initial {
					return &AutocompleteSuggestions{Prefix: prefix, Items: []AutocompleteItem{{Value: "@" + tc.dir, Label: tc.dir, Trigger: "@"}}}
				}
				if prefix == "@"+tc.dir+tc.file[:1] {
					return &AutocompleteSuggestions{Prefix: prefix, Items: []AutocompleteItem{{Value: "@" + tc.dir + tc.file, Label: tc.file, Trigger: "@"}}}
				}
				return nil
			},
			apply: base.ApplyCompletion,
		})
		ed.SetText("see " + tc.initial)
		ed.HandleInput("\t")
		if got := ed.Text(); got != "see "+tc.dir {
			t.Fatalf("after Tab = %q, want %q", got, "see "+tc.dir)
		}
		ed.HandleInput(tc.file[:1])
		if len(requests) == 0 || requests[len(requests)-1] != "see @"+tc.dir+tc.file[:1] {
			t.Fatalf("provider requests = %v, want last %q", requests, "see @"+tc.dir+tc.file[:1])
		}
		if !ed.AutocompleteOpen() {
			t.Fatal("expected autocomplete open inside accepted directory")
		}
		ed.HandleInput("\r")
		if got := ed.Text(); got != "see "+tc.dir+tc.file+" " {
			t.Fatalf("after Enter = %q, want %q", got, "see "+tc.dir+tc.file+" ")
		}
		// Backspace back into the accepted file continues completion.
		ed.HandleInput("\x7f")
		if requests[len(requests)-1] != "see @"+tc.dir+tc.file {
			t.Fatalf("after Backspace last request = %q, want %q", requests[len(requests)-1], "see @"+tc.dir+tc.file)
		}
	}
}

func TestEditorRemovesRestoredTriggerOnPartialReplacement(t *testing.T) {
	base := NewCombinedProvider(nil, t.TempDir(), "")
	ed := NewEditor()
	ed.SetAutocomplete(&funcAutocompleteProvider{
		getSuggestions: func(lines []string, row, col int, _ AutocompleteSuggestionOptions) *AutocompleteSuggestions {
			before := lines[row][:col]
			if before == "see @sr" {
				return &AutocompleteSuggestions{Prefix: "@sr", Items: []AutocompleteItem{{Value: "@src/", Label: "src/", Trigger: "@"}}}
			}
			if strings.HasSuffix(before, "=ma") {
				return &AutocompleteSuggestions{Prefix: "ma", Items: []AutocompleteItem{{Value: "main.ts", Label: "main.ts"}}}
			}
			return nil
		},
		apply: base.ApplyCompletion,
	})
	ed.SetText("see @sr")
	ed.HandleInput("\t")
	if got := ed.Text(); got != "see src/" {
		t.Fatalf("after Tab = %q", got)
	}
	for _, ch := range "=ma" {
		ed.HandleInput(string(ch))
	}
	if !ed.AutocompleteOpen() {
		t.Fatal("expected autocomplete open for =ma")
	}
	ed.HandleInput("\r")
	if got := ed.Text(); got != "see src/=main.ts" {
		t.Fatalf("after partial replacement = %q, want %q", got, "see src/=main.ts")
	}
}

func TestEditorStaleListAndTriggerForget(t *testing.T) {
	base := NewCombinedProvider(nil, t.TempDir(), "")
	makeEditor := func() (*Editor, *[]string) {
		ed := NewEditor()
		var requests []string
		ed.SetAutocomplete(&funcAutocompleteProvider{
			getSuggestions: func(lines []string, row, col int, _ AutocompleteSuggestionOptions) *AutocompleteSuggestions {
				before := lines[row][:col]
				requests = append(requests, before)
				if before == "see @sr" {
					return &AutocompleteSuggestions{Prefix: "@sr", Items: []AutocompleteItem{{Value: "@src/", Label: "src/", Trigger: "@"}}}
				}
				if before == "see @src/m" {
					return &AutocompleteSuggestions{Prefix: "@src/m", Items: []AutocompleteItem{{Value: "@src/main.ts", Label: "main.ts", Trigger: "@"}}}
				}
				return nil
			},
			apply: base.ApplyCompletion,
		})
		return ed, &requests
	}

	// Cursor left token while list open: Enter closes without change or submit.
	ed, _ := makeEditor()
	var submitted []string
	ed.OnSubmit = func(s string) { submitted = append(submitted, s) }
	ed.SetText("see @sr")
	ed.HandleInput("\t")
	ed.HandleInput("m")
	if !ed.AutocompleteOpen() {
		t.Fatal("expected popup open")
	}
	// Move cursor to start of line without closing popup (simulate stale list by moving cursor then confirming).
	ed.cursor = [2]int{0, 0}
	ed.HandleInput("\r")
	if ed.Text() != "see src/m" || len(submitted) != 0 || ed.AutocompleteOpen() {
		t.Fatalf("stale Enter: text=%q submitted=%v open=%v", ed.Text(), submitted, ed.AutocompleteOpen())
	}

	// Forgets removed trigger on SetText, submit, undo, and edit before token.
	ed2, req2 := makeEditor()
	ed2.SetText("see @sr")
	ed2.HandleInput("\t")
	ed2.SetText("see src/")
	ed2.HandleInput("m")
	if !reflect.DeepEqual(*req2, []string{"see @sr"}) {
		t.Fatalf("SetText should forget removed trigger, got requests %v", *req2)
	}

	ed3, req3 := makeEditor()
	ed3.SetText("see @sr")
	ed3.HandleInput("\t")
	ed3.HandleInput("a")
	ed3.HandleInput("\x1f") // Undo back to "see src/"
	ed3.HandleInput("m")
	if !reflect.DeepEqual(*req3, []string{"see @sr", "see @src/a"}) {
		t.Fatalf("Undo should forget removed trigger, got requests %v", *req3)
	}
}

func TestEditorLayoutCacheAndCursorPastLineEnd(t *testing.T) {
	t.Run("moves cursor through large prompt quickly", func(t *testing.T) {
		ed := NewEditor()
		line := "The quick brown fox jumps over the lazy dog and keeps running across the field. "
		lines := make([]string, 2000)
		for i := range lines {
			lines[i] = line + line
		}
		ed.SetText(strings.Join(lines, "\n"))
		ed.Render(80)
		for range 100 {
			ed.HandleInput("\x1b[A")
			ed.Render(80)
		}
		if ed.cursor[0] >= 1999 {
			t.Fatalf("expected cursor to move up from end, got line %d", ed.cursor[0])
		}
	})

	t.Run("draws cursor past line end on that line", func(t *testing.T) {
		ed := NewEditor()
		ed.SetText("ab\nsecond\nthird")
		ed.SetAutocomplete(&funcAutocompleteProvider{
			getSuggestions: func(lines []string, row, col int, _ AutocompleteSuggestionOptions) *AutocompleteSuggestions {
				if lines[row][:col] == "ab" {
					return &AutocompleteSuggestions{Prefix: "ab", Items: []AutocompleteItem{{Value: "abc", Label: "abc"}}}
				}
				return nil
			},
			apply: func(lines []string, row, _ int, _ AutocompleteItem, _ string) ([]string, int, int) {
				out := slices.Clone(lines)
				out[row] = "abc"
				return out, row, 9
			},
		})
		ed.HandleInput("\x1b[A")
		ed.HandleInput("\x1b[A")
		ed.HandleInput("\x05")
		ed.HandleInput("\t")
		if ed.cursor != [2]int{0, 9} {
			t.Fatalf("cursor = %v, want [0 9]", ed.cursor)
		}
		rendered := ed.Render(40)
		// Border at index 0, lines 0..2 at indices 1..3.
		if !strings.Contains(rendered[1], widthx.FakeCursorStart) {
			t.Fatalf("expected fake cursor on line 0: %q", rendered[1])
		}
		if strings.Contains(rendered[3], widthx.FakeCursorStart) {
			t.Fatalf("unexpected fake cursor on last line: %q", rendered[3])
		}
	})
}
