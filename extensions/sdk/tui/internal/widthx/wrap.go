// Code generated from tui/widthx/wrap.go by tui/sdk_tui_copy_test.go; DO NOT EDIT.

// Ports upstream pi-tui line wrapping with ANSI state preservation.
//
// Mirrors:
//   - splitIntoTokensWithAnsi   utils.ts:545
//   - wrapSingleLine            utils.ts:620
//   - breakLongWord             utils.ts:713
//   - wrapTextWithAnsi          utils.ts:596

package widthx

import (
	"strings"
	"unicode/utf8"
)

// WrapTextWithAnsi wraps text to `width` visible columns per line, preserving
// active ANSI SGR and OSC 8 hyperlink state across line breaks. Returns at
// least one line.
//
// Mirrors upstream `wrapTextWithAnsi`. ONLY does word wrapping: no padding,
// no background colors.
func WrapTextWithAnsi(text string, width int) []string {
	if text == "" {
		return []string{""}
	}
	if !strings.ContainsAny(text, "\r\n") {
		return wrapSingleLine(text, width)
	}
	inputLines := wrapInputLines(text)
	result := make([]string, 0, len(inputLines))
	var tr AnsiCodeTracker
	for _, line := range inputLines {
		prefix := ""
		if len(result) > 0 {
			prefix = tr.ActiveCodes()
		}
		result = append(result, wrapSingleLine(prefix+line, width)...)
		tr.UpdateFromText(line)
	}
	if len(result) == 0 {
		return []string{""}
	}
	return result
}

// wrapInputLines is the logical lines WrapTextWithAnsi wraps. It splits on CRLF, lone CR, and LF alike so text pasted or
// produced with non-LF line endings still wraps per logical line. Mirrors upstream wrapTextWithAnsi splitting on
// /\r\n|\r|\n/ (#6764).
func wrapInputLines(text string) []string {
	src := text
	if strings.ContainsRune(src, '\r') {
		src = strings.ReplaceAll(src, "\r\n", "\n")
		src = strings.ReplaceAll(src, "\r", "\n")
	}
	return strings.Split(src, "\n")
}

func wrapSingleLine(line string, width int) []string {
	if line == "" {
		return []string{""}
	}
	if VisibleWidth(line) <= width {
		return []string{line}
	}

	const maxEstLines = 1024
	estLines := 2
	if width > 0 {
		if q := len(line) / width; q >= maxEstLines-2 {
			estLines = maxEstLines
		} else if q+2 > estLines {
			estLines = q + 2
		}
	}
	wrapped := make([]string, 0, estLines)
	var tr AnsiCodeTracker

	// The line under construction grows by one token at a time; a stack buffer avoids heap churn for typical terminal widths.
	var currentBuf [512]byte
	current := currentBuf[:0]
	currentVisible := 0

	forEachTokenWithAnsi(line, func(token string) {
		// A token of printable ASCII holds no code: its width is its length, a token of spaces starts with one and the tracker has
		// nothing to read in it.
		plain := isPrintableASCII(token)
		var tokenWidth int
		var isWhitespace bool
		if plain {
			tokenWidth, isWhitespace = len(token), token[0] == ' '
		} else {
			tokenWidth, isWhitespace = VisibleWidth(token), isWhitespaceToken(token)
		}

		// Token alone is longer than width: break by graphemes.
		if tokenWidth > width && !isWhitespace {
			if len(current) > 0 {
				// Trim before adding the reset, which would otherwise block the final trim.
				current = trimEndJSBytes(current)
				current = tr.AppendLineEndReset(current)
				wrapped = append(wrapped, string(current))
			}
			broken := breakLongWord(token, width, &tr)
			if len(broken) > 1 {
				wrapped = append(wrapped, broken[:len(broken)-1]...)
			}
			current = append(current[:0], broken[len(broken)-1]...)
			currentVisible = VisibleWidth(broken[len(broken)-1])
			return
		}

		switch {
		case currentVisible+tokenWidth > width && currentVisible > 0:
			// Wrap. Trim trailing whitespace before wrapping.
			current = trimEndJSBytes(current)
			if isWhitespace {
				// The dropped space may carry codes (e.g. closing a styled word). Keep them on the wrapped line so the style ends
				// there and is not re-opened on the next line.
				current = appendAnsiCodes(current, token)
				tr.UpdateFromText(token)
			}
			current = tr.AppendLineEndReset(current)
			wrapped = append(wrapped, string(current))
			if isWhitespace {
				// Don't start a new line with whitespace.
				current = tr.AppendActiveCodes(current[:0])
				currentVisible = 0
				return
			}
			current = tr.AppendActiveCodes(current[:0])
			current = append(current, token...)
			currentVisible = tokenWidth
		case isWhitespace && currentVisible+tokenWidth > width && strings.Contains(token, "\x1b"):
			// Whitespace wider than an empty line. Plain spaces are removed by the final trim, but codes after them (e.g. a trailing
			// reset) would block that and leave the line wider than width. Keep only the codes.
			current = appendAnsiCodes(current, token)
		default:
			current = append(current, token...)
			currentVisible += tokenWidth
		}

		if !plain {
			tr.UpdateFromText(token)
		}
	})

	if len(current) > 0 {
		current = trimEndJSBytes(current)
		wrapped = append(wrapped, string(current))
	}
	if len(wrapped) == 0 {
		return []string{""}
	}
	// Trim trailing whitespace per upstream.
	for i := range wrapped {
		wrapped[i] = JSTrimEnd(wrapped[i])
	}
	return wrapped
}

// trimEndJSBytes trims trailing JavaScript whitespace (\s) from b in place.
func trimEndJSBytes(b []byte) []byte {
	for len(b) > 0 {
		c := b[len(b)-1]
		if c < utf8.RuneSelf {
			if c != ' ' && c != '\t' && c != '\n' && c != '\r' && c != '\f' && c != '\v' {
				break
			}
			b = b[:len(b)-1]
			continue
		}
		r, n := utf8.DecodeLastRune(b)
		if !IsJSSpace(r) {
			break
		}
		b = b[:len(b)-n]
	}
	return b
}

// forEachTokenWithAnsi yields the exact same tokens as splitIntoTokensWithAnsi without allocating a token slice.
// A one-token lookbehind (prevStart..prevEnd) lets trailing ANSI codes after a CJK break attach to the final token.
func forEachTokenWithAnsi(text string, yield func(string)) {
	const none = -1
	tokenStart, tokenEnd := none, 0 // the token under construction
	prevStart, prevEnd := none, 0   // one-token lookbehind so trailing ANSI can extend the last token
	pendingStart := none            // the codes seen since the last visible character
	currentKind := byte(0)
	emit := func(start, end int) {
		if prevStart != none {
			yield(text[prevStart:prevEnd])
		}
		prevStart, prevEnd = start, end
	}
	flushCurrent := func() {
		if tokenStart == none {
			return
		}
		emit(tokenStart, tokenEnd)
		tokenStart = none
		currentKind = 0
	}
	// visible takes the grapheme text[p:p+n] of the given kind.
	visible := func(p, n int, kind byte) {
		if tokenStart != none && currentKind != kind {
			flushCurrent()
		}
		if tokenStart == none {
			tokenStart = p
			if pendingStart != none {
				tokenStart = pendingStart
			}
		}
		pendingStart = none
		currentKind = kind
		tokenEnd = p + n
	}

	for i := 0; i < len(text); {
		if n := ExtractAnsi(text, i); n > 0 {
			if pendingStart == none {
				pendingStart = i
			}
			i += n
			continue
		}

		end, ascii := i, true
		for end < len(text) {
			c := text[end]
			if c == 0x1B && ExtractAnsi(text, end) > 0 {
				break
			}
			if c < 0x20 || c > 0x7E {
				ascii = false
			}
			end++
		}
		if ascii {
			// A stretch of spaces, or of other bytes, is one token's worth of one-byte graphemes.
			for p := i; p < end; {
				kind := byte(2)
				if text[p] == ' ' {
					kind = 1
				}
				q := p + 1
				for q < end && (text[q] == ' ') == (kind == 1) {
					q++
				}
				// visible(p, 1, kind), spelled out: this is the loop of every plain word.
				if tokenStart != none && currentKind != kind {
					if prevStart != none {
						yield(text[prevStart:prevEnd])
					}
					prevStart, prevEnd = tokenStart, tokenEnd
					tokenStart = none
				}
				if tokenStart == none {
					tokenStart = p
					if pendingStart != none {
						tokenStart = pendingStart
					}
				}
				pendingStart = none
				currentKind = kind
				tokenEnd = q
				p = q
			}
		} else {
			graphemes := newGraphemeIter(text[i:end])
			for p := i; graphemes.Next(); {
				segment := graphemes.Str()
				n := len(segment)
				isSpace := segment == " "
				switch {
				case !isSpace && isCJKBreak(segment):
					flushCurrent()
					start := p
					if pendingStart != none {
						start = pendingStart
						pendingStart = none
					}
					emit(start, p+n)
				case isSpace:
					visible(p, n, 1)
				default:
					visible(p, n, 2)
				}
				p += n
			}
		}
		i = end
	}
	if pendingStart != none {
		switch {
		case tokenStart != none:
			tokenEnd = len(text)
		case prevStart != none:
			prevEnd = len(text)
		default:
			emit(pendingStart, len(text))
		}
	}
	flushCurrent()
	if prevStart != none {
		yield(text[prevStart:prevEnd])
	}
}

// splitIntoTokensWithAnsi splits text into whitespace/non-whitespace tokens
// while keeping ANSI codes attached to the next visible character.
//
// A token is always a contiguous slice of text: the codes that precede a
// visible character are the bytes just before it, so the tokens partition text
// and need no copy. A cut falls where the kind (space or not) changes, around
// each CJK break character, and the codes that end text join the token before
// them. A run of printable ASCII between two escape sequences is split byte by
// byte (every such byte is its own grapheme); any other run goes through the
// grapheme iterator, which cannot see across an escape sequence either.
func splitIntoTokensWithAnsi(text string) []string {
	tokens := make([]string, 0, len(text)/4+1)
	forEachTokenWithAnsi(text, func(token string) {
		tokens = append(tokens, token)
	})
	return tokens
}

func isCJKBreak(segment string) bool { return IsCJKBreak(segment) }

// extractAnsiCodes is the concatenation of the escape sequences of str, in order (utils.ts extractAnsiCodes).
func extractAnsiCodes(str string) string {
	var stack [64]byte
	return string(appendAnsiCodes(stack[:0], str))
}

// appendAnsiCodes appends the escape sequences of str, in order, to dst (utils.ts extractAnsiCodes).
func appendAnsiCodes(dst []byte, str string) []byte {
	for i := 0; i < len(str); {
		if n := ExtractAnsi(str, i); n > 0 {
			dst = append(dst, str[i:i+n]...)
			i += n
			continue
		}
		i++
	}
	return dst
}

// isWhitespaceToken reports whether a token's visible text is only whitespace (utils.ts isWhitespaceToken). The codes that close a
// styled word attach to the following space, e.g. "\x1b[22m ", so they are skipped; a lone ESC is visible text.
func isWhitespaceToken(token string) bool {
	for i := 0; i < len(token); {
		if token[i] == 0x1b {
			n := ExtractAnsi(token, i)
			if n == 0 {
				return false
			}
			i += n
			continue
		}
		r, size := utf8.DecodeRuneInString(token[i:])
		if !IsJSSpace(r) {
			return false
		}
		i += size
	}
	return true
}

// breakLongWord breaks a single token that exceeds width into grapheme-level
// chunks, preserving ANSI state across breaks via the provided tracker.
func breakLongWord(word string, width int, tr *AnsiCodeTracker) []string {
	var lines []string
	currentLine := tr.ActiveCodes()
	currentWidth := 0

	type seg struct {
		ansi bool
		val  string
	}
	var segs []seg
	for i := 0; i < len(word); {
		if n := ExtractAnsi(word, i); n > 0 {
			segs = append(segs, seg{ansi: true, val: word[i : i+n]})
			i += n
			continue
		}
		// Non-ANSI run until next ANSI or end.
		end := i
		for end < len(word) {
			if ExtractAnsi(word, end) > 0 {
				break
			}
			end++
		}
		// Grapheme-segment the run.
		run := word[i:end]
		gs := newGraphemeIter(run)
		for gs.Next() {
			segs = append(segs, seg{ansi: false, val: gs.Str()})
		}
		i = end
	}

	for _, s := range segs {
		if s.ansi {
			currentLine += s.val
			tr.Process(s.val)
			continue
		}
		if s.val == "" {
			continue
		}
		gw := VisibleWidth(s.val)
		if currentWidth+gw > width {
			if r := tr.LineEndReset(); r != "" {
				currentLine += r
			}
			lines = append(lines, currentLine)
			currentLine = tr.ActiveCodes()
			currentWidth = 0
		}
		currentLine += s.val
		currentWidth += gw
	}
	if currentLine != "" {
		lines = append(lines, currentLine)
	}
	if len(lines) == 0 {
		return []string{""}
	}
	return lines
}
