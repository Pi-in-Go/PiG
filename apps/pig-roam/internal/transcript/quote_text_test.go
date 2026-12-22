package transcript

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"unicode/utf16"
)

type partShape struct {
	Kind string
	Text string
	At   int
}

func shapesOf(parts []MessagePart) []partShape {
	out := make([]partShape, len(parts))
	for i, p := range parts {
		if p.Kind == PartQuote {
			out[i] = partShape{Kind: p.Kind, Text: p.Text}
		} else {
			out[i] = partShape{Kind: p.Kind, Text: p.Text, At: p.At}
		}
	}
	return out
}

func utf16Slice(s string, at, length int) string {
	units := utf16.Encode([]rune(s))
	return string(utf16.Decode(units[at : at+length]))
}

func TestMessageParts(t *testing.T) {
	t.Run("quotes and own words in order; blank line ends a quote", func(t *testing.T) {
		got := shapesOf(MessageParts("> first quote\n> its second line\n\nmy words\n\n> second quote\n\nmore words"))
		want := []partShape{
			{Kind: PartQuote, Text: "first quote\nits second line"},
			{Kind: PartText, Text: "my words", At: 33},
			{Kind: PartQuote, Text: "second quote"},
			{Kind: PartText, Text: "more words", At: 59},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("starts each run of own words where it is in text, past blank lines and indents", func(t *testing.T) {
		text := "> quoted\n\n   @Leo look\nhere\n> again\n\nlast"
		parts := MessageParts(text)
		var ats []int
		for _, p := range parts {
			if p.Kind == PartText {
				ats = append(ats, p.At)
				gotSlice := utf16Slice(text, p.At, utf16Len(p.Text))
				if gotSlice != p.Text {
					t.Fatalf("slice at %d len %d = %q, want %q", p.At, utf16Len(p.Text), gotSlice, p.Text)
				}
			}
		}
		wantAts := []int{13, 37}
		if !reflect.DeepEqual(ats, wantAts) {
			t.Fatalf("ats = %v, want %v", ats, wantAts)
		}
	})

	t.Run("gives each quote's lines as runs of text without >", func(t *testing.T) {
		text := "> @Plan first\n>   second\n\nmine"
		parts := MessageParts(text)
		quote := parts[0]
		if quote.Kind != PartQuote {
			t.Fatalf("kind = %q, want quote", quote.Kind)
		}
		wantLines := []QuotedLine{
			{Text: "@Plan first", At: 2},
			{Text: "  second", At: 16},
		}
		if !reflect.DeepEqual(quote.Lines, wantLines) {
			t.Fatalf("lines = %+v, want %+v", quote.Lines, wantLines)
		}
		for _, line := range quote.Lines {
			got := utf16Slice(text, line.At, utf16Len(line.Text))
			if got != line.Text {
				t.Fatalf("line slice = %q, want %q", got, line.Text)
			}
		}
	})

	t.Run("keeps > inside message's own fenced code as code", func(t *testing.T) {
		text := "look:\n```\n> not a quote\n```"
		got := shapesOf(MessageParts(text))
		want := []partShape{{Kind: PartText, Text: text, At: 0}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("whole text when nothing is quoted", func(t *testing.T) {
		text := "just words\n\nin two paragraphs"
		got := shapesOf(MessageParts(text))
		want := []partShape{{Kind: PartText, Text: text, At: 0}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("own code and quoted code", func(t *testing.T) {
		code := "```text\n> this is code, not a quotation\n```"
		got := shapesOf(MessageParts("> earlier\n" + code))
		want := []partShape{
			{Kind: PartQuote, Text: "earlier"},
			{Kind: PartText, Text: code, At: 10},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("fence after quote: got %+v, want %+v", got, want)
		}

		openText := "example\n```text\n> still code"
		if !reflect.DeepEqual(shapesOf(MessageParts(openText)), []partShape{{Kind: PartText, Text: openText, At: 0}}) {
			t.Fatalf("open fence failed")
		}

		fenced := "````\n```\n> code\n````"
		got2 := shapesOf(MessageParts(fenced + "\n> quoted"))
		want2 := []partShape{
			{Kind: PartText, Text: fenced, At: 0},
			{Kind: PartQuote, Text: "quoted"},
		}
		if !reflect.DeepEqual(got2, want2) {
			t.Fatalf("fence closing length: got %+v, want %+v", got2, want2)
		}
	})

	t.Run("nested quotes and emoji UTF-16 offsets", func(t *testing.T) {
		parts := MessageParts("reply 🚀\n\n> outer 👩🏽‍💻\n> > inner 🧪\n>")
		got := shapesOf(parts)
		want := []partShape{
			{Kind: PartText, Text: "reply 🚀", At: 0},
			{Kind: PartQuote, Text: "outer 👩🏽‍💻\n> inner 🧪"},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
		if p := PlainText(parts[1].Text); p != "outer 👩🏽‍💻 inner 🧪" {
			t.Fatalf("PlainText = %q", p)
		}
		deep := MessageParts("> outer\n> > inner\n> > > deepest")
		if p := PlainText(deep[0].Text); p != "outer inner deepest" {
			t.Fatalf("deep PlainText = %q", p)
		}
	})
}

func TestPlainText(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "headings, emphasis, code, links, lists",
			in:   "# Title\n- **bold** and _italic_\n- `code` and [a link](https://example.com)",
			want: "Title bold and italic code and a link",
		},
		{
			name: "fences dropped and code kept",
			in:   "```ts\nconst a = 1;\n```",
			want: "const a = 1;",
		},
		{
			name: "code span verbatim",
			in:   "Call `__init__` first, not __this__.",
			want: "Call __init__ first, not this.",
		},
		{
			name: "link with code span label",
			in:   "See [`readFile`](https://example.org/api).",
			want: "See readFile.",
		},
		{
			name: "link with dunder code span label",
			in:   "Call [`__init__` first](https://example.org).",
			want: "Call __init__ first.",
		},
		{
			name: "emphasis around link",
			in:   "**[the docs](https://example.org)** and `x_y` here",
			want: "the docs and x_y here",
		},
		{
			name: "link inside code span stays code",
			in:   "Write `[a](b)` for a link.",
			want: "Write [a](b) for a link.",
		},
		{
			name: "reserved FDD0-FDD1",
			in:   "Literal \uFDD0\uFDD1; see [`readFile`](doc).",
			want: "Literal \uFDD0\uFDD1; see readFile.",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := PlainText(tc.in); got != tc.want {
				t.Fatalf("PlainText(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}

	t.Run("more than thirty code spans", func(t *testing.T) {
		var words, fenced []string
		for i := 0; i < 40; i++ {
			w := fmt.Sprintf("w_%d_", i)
			words = append(words, w)
			fenced = append(fenced, "`"+w+"`")
		}
		if got, want := PlainText(strings.Join(fenced, " ")), strings.Join(words, " "); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("full U+FDD0..U+FDEF range", func(t *testing.T) {
		var b strings.Builder
		for i := 0; i < 32; i++ {
			b.WriteRune(rune(0xfdd0 + i))
		}
		r := b.String()
		if got, want := PlainText("Before "+r+" after"), "Before "+r+" after"; got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})
}

func TestPlainTextLinearTimeCases(t *testing.T) {
	t.Run("adversarial long input", func(t *testing.T) {
		words := strings.Repeat("a", 100_000)
		if got := PlainText("[" + strings.Repeat("`a", 100_000)); got != "["+words {
			t.Fatalf("unmatched code-span label changed")
		}
		ticks := "[" + strings.Repeat("``a`", 100_000)
		if got := PlainText(ticks); !strings.HasPrefix(got, "[``aaa") {
			t.Fatalf("unmatched mixed backticks = %.8q", got)
		}
		openers := strings.Repeat(" _a", 100_000)
		if got := PlainText(openers); got != strings.TrimSpace(openers) {
			t.Fatalf("unmatched emphasis changed")
		}
		brackets := strings.Repeat("[", 100_000) + "a](b"
		if got := PlainText(brackets); got != brackets {
			t.Fatalf("unmatched link labels changed")
		}
	})
}

func TestPlainTextEqualLengthBacktickRuns(t *testing.T) {
	cases := []struct{ input, want string }{
		{"a `` b", "a `` b"},
		{"`a``b`", "a``b"},
		{"``a ` b``", "a ` b"},
		{"[``x`](y)", "[``x`](y)"},
	}
	for _, tc := range cases {
		if got := PlainText(tc.input); got != tc.want {
			t.Errorf("PlainText(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}
