package widthx

import (
	"fmt"
	"strings"
	"testing"
)

// .upstream/v0.99.2/packages/tui/test/visible-width.test.ts:5.
func TestUpstreamVisibleWidthStyledText(t *testing.T) {
	for _, group := range []struct {
		name  string
		cases []struct {
			input string
			want  int
		}
	}{
		// visible-width.test.ts:6.
		{"measures styled ASCII without counting escape sequences", []struct {
			input string
			want  int
		}{
			{"\x1b[38;5;4mhello\x1b[39m world", 11},
			{"\x1b]8;;https://example.com\x07link\x1b]8;;\x07", 4},
			{"\x1b]133;A\x1b\\prompt", 6},
			{"\x1b_pi:c\x07cursor", 6},
		}},
		// visible-width.test.ts:13.
		{"counts tabs as three columns in styled text", []struct {
			input string
			want  int
		}{{"\x1b[1ma\tb\x1b[22m", 5}}},
		// visible-width.test.ts:17.
		{"measures styled non-ASCII text", []struct {
			input string
			want  int
		}{
			{"\x1b[31m日本\x1b[39m ok", 7},
			{"\x1b[31m─→\x1b[39m", 2},
		}},
		// visible-width.test.ts:22.
		{"treats unterminated escape sequences as zero-width control characters", []struct {
			input string
			want  int
		}{
			{"\x1b[31", 3},
			{"a\x1b", 1},
		}},
	} {
		t.Run(group.name, func(t *testing.T) {
			for _, tc := range group.cases {
				if got := VisibleWidth(tc.input); got != tc.want {
					t.Errorf("VisibleWidth(%q) = %d, want %d", tc.input, got, tc.want)
				}
			}
		})
	}
}

// .upstream/v1.9.1/packages/tui/test/visible-width.test.ts:28 (#12883).
func TestUpstreamVisibleWidthFramedLines(t *testing.T) {
	t.Run("measures distinct framed rows on the fast path", func(t *testing.T) {
		for i := range 1024 {
			row := fmt.Sprintf("\x1b[31m│ row %04d │\x1b[0m", i)
			if got := VisibleWidth(row); got != 12 {
				t.Fatalf("VisibleWidth(%q) = %d, want 12", row, got)
			}
			if w, ok := simpleVisibleWidth(row); !ok || w != 12 {
				t.Fatalf("simpleVisibleWidth(%q) = %d, %v; want 12, true", row, w, ok)
			}
		}
	})

	t.Run("measures distinct rows with standalone non-ASCII text", func(t *testing.T) {
		for i := range 1024 {
			row := fmt.Sprintf("\x1b[31m│ café → 日本 %04d │\x1b[0m", i)
			if got := VisibleWidth(row); got != 20 {
				t.Fatalf("VisibleWidth(%q) = %d, want 20", row, got)
			}
		}
	})

	t.Run("counts every box drawing and block element as one column", func(t *testing.T) {
		var b strings.Builder
		for r := rune(0x2500); r <= 0x259f; r++ {
			b.WriteRune(r)
		}
		blocks := b.String()
		if got := VisibleWidth(blocks); got != 160 {
			t.Fatalf("VisibleWidth(U+2500..U+259F) = %d, want 160", got)
		}
		if w, ok := simpleVisibleWidth(blocks); !ok || w != 160 {
			t.Fatalf("simpleVisibleWidth(U+2500..U+259F) = %d, %v; want 160, true", w, ok)
		}
		if got := VisibleWidth("╭─╮\t█░"); got != 8 {
			t.Fatalf("VisibleWidth(╭─╮\\t█░) = %d, want 8", got)
		}
		if got := VisibleWidth("\x1b]8;;https://example.com\x07│link│\x1b]8;;\x07"); got != 6 {
			t.Fatalf("VisibleWidth(osc8 framed link) = %d, want 6", got)
		}
	})

	t.Run("keeps complex graphemes on the Unicode width path", func(t *testing.T) {
		for _, tc := range []struct {
			input string
			want  int
		}{
			{"│\u0301│", 2},
			{"─\u093e", 2},
			{"│日本│", 6},
			{"│👩‍💻│", 4},
			{"│❤️│", 4},
			{"café e\u0301 →", 8},
		} {
			if got := VisibleWidth(tc.input); got != tc.want {
				t.Errorf("VisibleWidth(%q) = %d, want %d", tc.input, got, tc.want)
			}
		}
	})
}
