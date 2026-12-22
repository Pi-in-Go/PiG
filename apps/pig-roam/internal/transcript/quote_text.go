package transcript

// A person's message's quotes, read from its text (a quote is written as a Markdown blockquote of its own
// paragraph, as the composer's Quote writes it), and quoted Markdown as the plain text a reference shows
// (apps/p4/plugins/transcript/quote-text.ts). A fence right after a quote opens the message's own code, and a code
// span keeps its words verbatim. Positions are UTF-16 code units, as upstream's string indices are.

import (
	"regexp"
	"slices"
	"strings"
)

// MessagePart is a message's text in its parts, in order: its own words (with where they start in the text: At), or
// what it quotes (Markdown, without `>`), with its lines as runs of the text.
type MessagePart struct {
	Kind  string // "text" | "quote"
	Text  string
	At    int          // text parts: where the words start in the message's text
	Lines []QuotedLine // quote parts
}

// QuotedLine is a quoted line's words (without its `>`) and where they start in the message's text.
type QuotedLine struct {
	Text string
	At   int
}

// Message part kinds.
const (
	PartText  = "text"
	PartQuote = "quote"
)

var (
	quoteFenceRE  = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})")
	quoteMarkerRE = regexp.MustCompile("^ {0,3}>")
	quoteStripRE  = regexp.MustCompile("^ {0,3}> ?")
)

// utf16Len is the length of s in UTF-16 code units (JavaScript's `length`).
func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// jsSpace reports whether r is whitespace in JavaScript's sense (`\s`, `trim`).
func jsSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}

func jsTrim(s string) string      { return strings.TrimFunc(s, jsSpace) }
func jsTrimStart(s string) string { return strings.TrimLeftFunc(s, jsSpace) }

// MessageParts is `text` in its parts: each run of lines that start with `>` is a quote; the rest is the message's
// own. A code fence of the message's own (an unquoted line opening with three or more backticks or tildes, also right
// after a quote) keeps everything up to its closing fence as the message's own code, `>` lines included; a fence left
// open runs to the end.
func MessageParts(text string) []MessagePart {
	parts := []MessagePart{}
	var lines []QuotedLine
	start, next := 0, 0
	var quoting *bool
	fence := ""
	closeRun := func() {
		texts := make([]string, len(lines))
		for i, l := range lines {
			texts[i] = l.Text
		}
		whole := strings.Join(texts, "\n")
		joined := jsTrim(whole)
		if quoting != nil && *quoting && joined != "" {
			parts = append(parts, MessagePart{Kind: PartQuote, Text: joined, Lines: lines})
		} else if quoting != nil && !*quoting && joined != "" {
			// The message's own lines are kept as written: the trimmed run starts after its leading whitespace.
			parts = append(parts, MessagePart{
				Kind: PartText, Text: joined,
				At: start + utf16Len(whole) - utf16Len(jsTrimStart(whole)),
			})
		}
		lines = nil
		start = next
	}
	for _, line := range strings.Split(text, "\n") {
		marker := ""
		if m := quoteFenceRE.FindStringSubmatch(line); m != nil {
			marker = m[1]
		}
		if fence == "" && marker != "" {
			fence = marker
		} else if fence != "" && marker != "" && fenceCloses(marker, fence, line) {
			fence = ""
		}
		quoted := fence == "" && marker == "" && quoteMarkerRE.MatchString(line)
		// A blank line after a quote ends it; inside the message's own words it is theirs.
		isQuoting := quoting != nil && *quoting
		if (quoting == nil || quoted != *quoting) && (jsTrim(line) != "" || isQuoting) {
			closeRun()
			q := quoted
			quoting = &q
		}
		words := line
		if quoted {
			words = quoteStripRE.ReplaceAllString(line, "")
		}
		lines = append(lines, QuotedLine{Text: words, At: next + utf16Len(line) - utf16Len(words)})
		next += utf16Len(line) + 1
	}
	closeRun()
	return parts
}

// fenceCloses: whether `marker` on `line` closes the fence opened with `opener`: the same character, as long,
// nothing after it.
func fenceCloses(marker, opener, line string) bool {
	return marker[0] == opener[0] && len(marker) >= len(opener) && jsTrim(line) == marker
}

var (
	plainHeadingRE = regexp.MustCompile(`^[\t\n\v\f\r \p{Zs}\x{feff}\x{2028}\x{2029}]{0,3}#{1,6}[\t\n\v\f\r \p{Zs}\x{feff}\x{2028}\x{2029}]+`)
	plainListRE    = regexp.MustCompile(`^[\t\n\v\f\r \p{Zs}\x{feff}\x{2028}\x{2029}]*(?:[-*+]|[0-9]+[.)])[\t\n\v\f\r \p{Zs}\x{feff}\x{2028}\x{2029}]+(?:\[[ xX]\][\t\n\v\f\r \p{Zs}\x{feff}\x{2028}\x{2029}]+)?`)
	plainQuoteRE   = regexp.MustCompile(`^[\t\n\v\f\r \p{Zs}\x{feff}\x{2028}\x{2029}]*(?:>[\t\n\v\f\r \p{Zs}\x{feff}\x{2028}\x{2029}]?)+`)
)

// PlainText is Markdown as plain text on one line, as a reference shows it: no markers of emphasis, links (a link
// shows its label), headings, lists, quotes (nested ones too) or fences, its lines joined by spaces. A code span keeps
// its words verbatim, only its backticks dropped (`__init__` stays `__init__`), also in a link's label; emphasis that
// spans a code span keeps its markers.
func PlainText(markdown string) string {
	var kept []string
	for _, line := range strings.Split(markdown, "\n") {
		if quoteFenceRE.MatchString(line) {
			continue
		}
		line = plainHeadingRE.ReplaceAllString(line, "")
		line = plainListRE.ReplaceAllString(line, "")
		line = plainQuoteRE.ReplaceAllString(line, "")
		kept = append(kept, line)
	}
	joined := []rune(strings.Join(kept, " "))
	// Links first, read past the code spans (a span in a label stays in it, a link written inside a span stays code),
	// then the line in code spans and text: only the text loses its emphasis.
	linked := replaceLinks(joined)
	spans := newCodeSpans(linked)
	var plain strings.Builder
	at := 0
	for i := 0; i < len(linked); {
		if linked[i] != '`' {
			i++
			continue
		}
		end, ok := spans[i]
		if !ok {
			i += backtickRun(linked, i)
			continue
		}
		n := backtickRun(linked, i)
		plain.WriteString(unemphasized(linked[at:i]))
		plain.WriteString(string(linked[i+n : end-n]))
		at = end
		i = end
	}
	plain.WriteString(unemphasized(linked[at:]))
	return jsTrim(collapseSpace(plain.String()))
}

func collapseSpace(s string) string {
	var b strings.Builder
	inSpace := false
	for _, r := range s {
		if jsSpace(r) {
			if !inSpace {
				b.WriteByte(' ')
			}
			inSpace = true
			continue
		}
		inSpace = false
		b.WriteRune(r)
	}
	return b.String()
}

func backtickRun(text []rune, i int) int {
	n := 0
	for i+n < len(text) && text[i+n] == '`' {
		n++
	}
	return n
}

// Index consecutive whole runs of equal length. A failed label and the
// outer scanner can then skip the same code span without searching twice.
type codeSpans map[int]int

func newCodeSpans(text []rune) codeSpans {
	var spans codeSpans
	var last map[int]int
	for i := 0; i < len(text); {
		if text[i] != '`' {
			i++
			continue
		}
		n := backtickRun(text, i)
		if last == nil {
			last = make(map[int]int)
			spans = make(codeSpans)
		}
		if start, ok := last[n]; ok {
			spans[start] = i + n
		}
		last[n] = i
		i += n
	}
	return spans
}

// replaceLinks replaces each link or image with its label, leaving code spans whole.
func replaceLinks(text []rune) []rune {
	if !slices.Contains(text, '[') {
		return text
	}
	lastParen := -1
	for i := len(text) - 1; i >= 0; i-- {
		if text[i] == ')' {
			lastParen = i
			break
		}
	}
	if lastParen < 0 {
		return text
	}
	spans := newCodeSpans(text)
	out := text[:0]
	at, failedUntil := 0, -1
	for i := 0; i < len(text); {
		if text[i] == '`' {
			if end, ok := spans[i]; ok {
				i = end
			} else {
				i += backtickRun(text, i)
			}
			continue
		}
		open := -1
		if text[i] == '[' {
			open = i
		} else if text[i] == '!' && i+1 < len(text) && text[i+1] == '[' {
			open = i + 1
		}
		if open < 0 || open < failedUntil {
			i++
			continue
		}
		labelEnd, end, until, ok := linkAt(text, open, spans, lastParen)
		if !ok {
			failedUntil = until
			i++
			continue
		}
		out = append(out, text[at:i]...)
		out = append(out, text[open+1:labelEnd]...)
		i, at = end, end
	}
	return append(out, text[at:]...)
}

func linkAt(text []rune, open int, spans codeSpans, lastParen int) (labelEnd, end, until int, ok bool) {
	for i := open + 1; i < len(text); {
		switch text[i] {
		case '`':
			spanEnd, found := spans[i]
			if !found {
				return 0, 0, i, false
			}
			i = spanEnd
		case ']':
			if i+1 >= len(text) || text[i+1] != '(' || lastParen < i+2 {
				return 0, 0, i, false
			}
			for q := i + 2; q < len(text); q++ {
				if text[q] == ')' {
					return i, q + 1, 0, true
				}
			}
		default:
			i++
		}
	}
	return 0, 0, len(text), false
}

func isLineTerminator(r rune) bool { return r == '\n' || r == '\r' || r == 0x2028 || r == 0x2029 }

func isWordRune(r rune) bool {
	return r == '_' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
}

// Both passes compact their input in place, never writing ahead of the scanner.
func unemphasized(text []rune) string {
	if !slices.ContainsFunc(text, func(r rune) bool { return r == '*' || r == '_' || r == '~' }) {
		return string(text)
	}
	return string(singleEmphasis(pairedEmphasis(text)))
}

// pairedEmphasis removes paired strong and strike markers, stopping at line ends.
func pairedEmphasis(text []rune) []rune {
	out := text[:0]
	for i := 0; i < len(text); {
		if i+1 < len(text) && text[i] == text[i+1] && (text[i] == '*' || text[i] == '_' || text[i] == '~') {
			m := text[i]
			for j := i + 3; j+1 < len(text); j++ {
				if isLineTerminator(text[j-1]) {
					break
				}
				if text[j] == m && text[j+1] == m {
					out = append(out, text[i+2:j]...)
					i = j + 2
					goto next
				}
			}
		}
		out = append(out, text[i])
		i++
	next:
	}
	return out
}

func singleEmphasis(text []rune) []rune {
	closer := make([]int, len(text)+1)
	closer[len(text)] = -1
	for i := len(text) - 1; i >= 0; i-- {
		closer[i] = -1
		if singleClose(text, i) {
			closer[i] = i
		} else if !isLineTerminator(text[i]) {
			closer[i] = closer[i+1]
		}
	}
	out := text[:0]
	at := 0
	for i := 0; i < len(text); {
		marker := -1
		if i == 0 && (text[0] == '*' || text[0] == '_') {
			marker = 0
		} else if !isWordRune(text[i]) && text[i] != '*' && i+1 < len(text) && (text[i+1] == '*' || text[i+1] == '_') {
			marker = i + 1
		}
		end := -1
		if marker >= 0 && marker+1 < len(text) && !jsSpace(text[marker+1]) {
			end = closer[marker+2]
		}
		if end < 0 {
			i++
			continue
		}
		out = append(out, text[at:marker]...)
		out = append(out, text[marker+1:end]...)
		i, at = end+1, end+1
	}
	return append(out, text[at:]...)
}

func singleClose(text []rune, k int) bool {
	if k == 0 || (text[k] != '*' && text[k] != '_') || jsSpace(text[k-1]) {
		return false
	}
	return k+1 == len(text) || !(isWordRune(text[k+1]) || text[k+1] == '*')
}
