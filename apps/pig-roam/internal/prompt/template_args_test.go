package prompt

import (
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"
)

// Mirrors apps/p4/plugins/prompt/test/template-args.test.ts.

func filledText(body, args string) string {
	return FillTemplate(body, args, nil).Text
}

func splitBracketed(args string) string {
	return strings.ReplaceAll(filledText("[$1][$2][$3][$4][$5]", args), "[]", "")
}

var reAtChip = regexp.MustCompile(`@\S+`)

func chipSpans(args string) []Span {
	locs := reAtChip.FindAllStringIndex(args, -1)
	spans := make([]Span, len(locs))
	for i, loc := range locs {
		spans[i] = Span{
			At:  utf16Len(args[:loc[0]]),
			End: utf16Len(args[:loc[1]]),
		}
	}
	return spans
}

func markedFill(t *testing.T, body, args string) string {
	t.Helper()
	spans := chipSpans(args)
	fill := FillTemplate(body, args, spans)
	units := utf16.Encode([]rune(fill.Text))
	type landedSpan struct {
		at     int
		length int
	}
	landed := make([]landedSpan, len(spans))
	for i, sp := range spans {
		landed[i] = landedSpan{at: fill.Spans[i], length: sp.End - sp.At}
	}
	slices.SortFunc(landed, func(a, b landedSpan) int {
		if a.at > b.at {
			return -1
		}
		if a.at < b.at {
			return 1
		}
		return 0
	})
	for _, l := range landed {
		if l.at < 0 || l.at >= len(units) || units[l.at] != '@' {
			t.Fatalf("chip did not land on '@': at=%d text=%q", l.at, string(utf16.Decode(units)))
		}
		next := make([]uint16, 0, len(units)+2)
		next = append(next, units[:l.at]...)
		next = append(next, '[')
		next = append(next, units[l.at:l.at+l.length]...)
		next = append(next, ']')
		next = append(next, units[l.at+l.length:]...)
		units = next
	}
	return string(utf16.Decode(units))
}

func TestFillTemplatePlaceholders(t *testing.T) {
	cases := []struct {
		name string
		body string
		args string
		want string
	}{
		{"positional", "Fix $1 in $2 ($3)", "bug parser", "Fix bug in parser ()"},
		{"all args", "$@ / $ARGUMENTS", "a  b\tc", "a b c / a b c"},
		{"no args", "<$1><$@><$ARGUMENTS><${@:2}>", "", "<><><><>"},
		{"$0 is empty", "<$0>", "a", "<>\na"},
		{"$10 is tenth arg", "<$10>", "1 2 3 4 5 6 7 8 9 ten", "<ten>\n1 2 3 4 5 6 7 8 9"},
		{"inside word and unknown names", "pre$@post $arguments $X", "a", "preapost $arguments $X"},
		{"default missing", "Focus on ${1:-correctness}.", "", "Focus on correctness."},
		{"default empty quoted", "Focus on ${1:-correctness}.", `""`, "Focus on correctness."},
		{"default provided", "Focus on ${1:-correctness}.", "concurrency", "Focus on concurrency."},
		{"default second unused first", "${2:-the rest, all of it}", "one", "the rest, all of it\none"},
		{"all default empty", "${@:-everything} ${ARGUMENTS:-all}", "", "everything all"},
		{"all default non-empty", "${@:-everything}", "a b", "a b"},
		{"slice from 2", "${@:2} $1", "a b c", "b c a"},
		{"slice from 0", "${@:0}", "a b c", "a b c"},
		{"slice out of range", "<${@:9}>", "a b c", "<>\na b c"},
		{"slice with length", "${@:2:2}", "a b c d", "b c\na d"},
		{"slice zero length", "<${@:2:0}>", "a b c", "<>\na b c"},
		{"slice clamp length", "${@:2:99} $1", "a b c", "b c a"},
		{"no re-expansion in arg", "$1 $2", "$2 x", "$2 x"},
		{"no re-expansion in default", "${1:-$ARGUMENTS}", "", "$ARGUMENTS"},
		{"no re-expansion in slice", "${@:1}", "${@:2} b", "${@:2} b"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := filledText(tc.body, tc.args); got != tc.want {
				t.Fatalf("filledText(%q, %q) = %q, want %q", tc.body, tc.args, got, tc.want)
			}
		})
	}
}

func TestFillTemplateSplitting(t *testing.T) {
	if got := splitBracketed("  a\n\n\tb  c  "); got != "[a][b][c]" {
		t.Fatalf("whitespace split = %q", got)
	}
	if got := splitBracketed(`"first arg" 'second arg' "line1` + "\n" + `line2"`); got != "[first arg][second arg][line1\nline2]" {
		t.Fatalf("quoted split = %q", got)
	}
	if got := filledText("[$1][$2][$3]", "a '' c"); got != "[a][][c]" {
		t.Fatalf("quoted empty = %q", got)
	}
	if got := splitBracketed("why doesn't the user's cache"); got != "[why][doesn't][the][user's][cache]" {
		t.Fatalf("apostrophes = %q", got)
	}
	if got := splitBracketed(`say "hello world`); got != `[say]["hello][world]` {
		t.Fatalf("unclosed double = %q", got)
	}
	if got := splitBracketed("'tis the"); got != "['tis][the]" {
		t.Fatalf("unclosed single = %q", got)
	}
	if got := splitBracketed(`"it's" 'x`); got != "[it's]['x]" {
		t.Fatalf("mixed unclosed = %q", got)
	}
	if got := splitBracketed(`"quoted \"text\"" 'it\'s here'`); got != `[quoted "text"][it's here]` {
		t.Fatalf("escaped quotes = %q", got)
	}
	if got := splitBracketed(`"C:\dir\file" 'a\"b'`); got != `[C:\dir\file][a\"b]` {
		t.Fatalf("non-matching backslashes = %q", got)
	}
	if got := splitBracketed(`say \"hi`); got != `[say][\"hi]` {
		t.Fatalf("unquoted backslash = %q", got)
	}
	if got := splitBracketed("日本語 🎉 $100 @user"); got != "[日本語][🎉][$100][@user]" {
		t.Fatalf("unicode = %q", got)
	}
}

func TestFillTemplateUnusedAndChips(t *testing.T) {
	if got := filledText("Review $2.", "and auth.ts be brief"); got != "Review auth.ts.\nand be brief" {
		t.Fatalf("unused = %q", got)
	}
	if got := filledText("Review $1 for ${2:-correctness}.", "auth.ts security"); got != "Review auth.ts for security." {
		t.Fatalf("all used = %q", got)
	}
	if got := filledText("Explain the build.", "in short"); got != "Explain the build.\nin short" {
		t.Fatalf("no placeholder = %q", got)
	}
	if got := filledText("${1:-x} ${@:2:1}", "a b c"); got != "a b\nc" {
		t.Fatalf("default+slice unused = %q", got)
	}
	if got := filledText("$ARGUMENTS", "a b"); got != "a b" {
		t.Fatalf("ARGUMENTS = %q", got)
	}
	if got := filledText("${@:-none}", "a b"); got != "a b" {
		t.Fatalf("all default = %q", got)
	}
	if got := filledText("Hi.", `'one two' three`); got != "Hi.\none two three" {
		t.Fatalf("unused quoted = %q", got)
	}

	if got := markedFill(t, "Review $1 for ${2:-correctness}.", "@auth.ts security"); got != "Review [@auth.ts] for security." {
		t.Fatalf("chip to placeholder = %q", got)
	}
	if got := markedFill(t, "Review $1 for ${2:-correctness}.", "@auth.ts security @notes.md"); got != "Review [@auth.ts] for security.\n[@notes.md]" {
		t.Fatalf("chip in unused = %q", got)
	}
	dupFill := FillTemplate("$1 and $1", "@a", []Span{{At: 0, End: 2}})
	if dupFill.Text != "@a and @a" || !reflect.DeepEqual(dupFill.Spans, []int{0}) {
		t.Fatalf("dup chip = %+v", dupFill)
	}
	if got := markedFill(t, "Fix: $1", `"see @a now"`); got != "Fix: see [@a] now" {
		t.Fatalf("chip inside quoted arg = %q", got)
	}
	if got := markedFill(t, "$2 $1", "x@a y"); got != "y x[@a]" {
		t.Fatalf("chip offset inside word = %q", got)
	}
	if got := markedFill(t, "[$@] [${@:2}]", "@a b @c"); got != "[[@a] b [@c]] [b @c]" {
		t.Fatalf("chips in $@ and slice = %q", got)
	}
	if got := markedFill(t, "${@:2}: $1", "@a b @c"); got != "b [@c]: [@a]" {
		t.Fatalf("chips reordered = %q", got)
	}
	chipQuoted := FillTemplate("[$1][$2]", "@Anna Smith's 'x", []Span{{At: 0, End: 13}})
	if chipQuoted.Text != "[@Anna Smith's]['x]" || !reflect.DeepEqual(chipQuoted.Spans, []int{1}) {
		t.Fatalf("chip with space/quote = %+v", chipQuoted)
	}
	unclosed := FillTemplate("[$1][$2]", `"@a b`, []Span{{At: 1, End: 3}})
	if unclosed.Text != `["@a][b]` || !reflect.DeepEqual(unclosed.Spans, []int{2}) {
		t.Fatalf("chip in unclosed quote = %+v", unclosed)
	}
	// Verify UTF-16 offset accuracy with non-BMP emoji before a chip.
	emojiArgs := "🎉 @file.go"
	if got := markedFill(t, "Check $1 $2", emojiArgs); got != "Check 🎉 [@file.go]" {
		t.Fatalf("emoji chip = %q", got)
	}
}
