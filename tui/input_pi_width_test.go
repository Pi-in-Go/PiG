package tui

import (
	"strings"
	"testing"
)

// Pi: packages/tui/src/components/input.ts:425,439-440,499-501 (pinned v1.12.0+8af3093b).
// Pinned Pi renders exactly these lines for the value U+119DF U+0301 while focused: the prompt's
// trailing space joins the leading spacing mark, so the assembled line is one column wider than
// the width, while the text after the prompt fits the available width Pi computes.
func TestTextInputRenderedLinesMatchPinnedPiForSpacingMarkValue(t *testing.T) {
	const value = "\U000119DF\u0301"
	const prefix = "> \U000119DF\u0301\x1b_pi:c\x07\x1b_pi:fc\x07 \x1b_pi:/fc\x07"
	want := map[int]string{
		12: prefix + strings.Repeat(" ", 9),
		14: prefix + strings.Repeat(" ", 11),
		46: prefix + strings.Repeat(" ", 43),
	}
	for _, width := range []int{12, 14, 46} {
		input := NewInput(InputOptions{})
		input.Focused = true
		input.HandleInput(value)
		got := input.Render(width)
		if len(got) != 1 || got[0] != want[width] {
			t.Fatalf("Render(%d) = %q, want pinned Pi line %q", width, got, want[width])
		}
	}
}
