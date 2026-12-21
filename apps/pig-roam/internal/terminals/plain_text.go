package terminals

// Terminal output as the agents read it: plain text, line by line as a terminal
// would show it, without escape sequences. A carriage return starts the line over
// (a progress bar keeps its final state), a backspace steps back, erase-in-line
// clears; tabs and line feeds stay, other control characters go.
// Ports apps/p4/plugins/terminals/plain-text.ts.

import (
	"strings"
	"unicode"
)

const (
	escRune = '\x1b'
	belRune = '\x07'
	stRune  = '\x9c'
)

// c1Introducers maps C1 control runes that introduce a sequence to their 7-bit character after ESC.
var c1Introducers = map[rune]rune{
	155: '[',
	157: ']',
	144: 'P',
	152: 'X',
	158: '^',
	159: '_',
}

// PlainText converts raw terminal output into plain text: escape sequences
// removed (CSI, OSC, DCS, SOS, PM, APC, two- and three-byte escapes, C1 controls),
// each line as it ends up on screen; trailing spaces of finished lines trimmed
// (the last line, where the cursor is, keeps them: a prompt).
func PlainText(input string) string {
	chars := []rune(input)
	var lines []string
	var line []rune
	column := 0

	eraseInLine := func(params string) {
		switch params {
		case "", "0":
			if column < len(line) {
				line = line[:column]
			}
		case "1":
			for at := 0; at < column && at < len(line); at++ {
				line[at] = ' '
			}
		case "2":
			line = make([]rune, column)
			for i := range line {
				line[i] = ' '
			}
		}
	}
	onCSI := func(final rune, params string) {
		if final == 'K' {
			eraseInLine(params)
		}
	}

	for index := 0; index < len(chars); index++ {
		ch := chars[index]
		switch {
		case ch == escRune:
			index = skipEscape(chars, index, onCSI)
		case ch == '\n':
			lines = append(lines, strings.TrimRightFunc(string(line), unicode.IsSpace))
			line = line[:0]
			column = 0
		case ch == '\r':
			column = 0
		case ch == '\b':
			if column > 0 {
				column--
			}
		case ch == '\t' || (ch >= 0x20 && ch != 0x7f && (ch < 0x80 || ch >= 0xa0)):
			for len(line) < column {
				line = append(line, ' ')
			}
			if column == len(line) {
				line = append(line, ch)
			} else {
				line[column] = ch
			}
			column++
		default:
			if kind, ok := c1Introducers[ch]; ok {
				index = skipSequence(chars, index, kind, onCSI)
			}
		}
	}
	lines = append(lines, string(line))
	return strings.Join(lines, "\n")
}

func skipEscape(chars []rune, index int, onCSI func(final rune, params string)) int {
	if index+1 >= len(chars) {
		return index
	}
	kind := chars[index+1]
	switch kind {
	case '[', ']', 'P', 'X', '^', '_':
		return skipSequence(chars, index+1, kind, onCSI)
	}
	at := index + 1
	for at < len(chars) {
		code := chars[at]
		if code < 0x20 || code > 0x2f {
			break
		}
		at++
	}
	if at >= len(chars) {
		return len(chars) - 1
	}
	return at
}

func skipSequence(chars []rune, index int, kind rune, onCSI func(final rune, params string)) int {
	if kind == '[' {
		var params strings.Builder
		for at := index + 1; at < len(chars); at++ {
			ch := chars[at]
			if ch >= 0x40 && ch <= 0x7e {
				onCSI(ch, params.String())
				return at
			}
			params.WriteRune(ch)
		}
		return len(chars) - 1
	}
	for at := index + 1; at < len(chars); at++ {
		ch := chars[at]
		if ch == stRune || (kind == ']' && ch == belRune) {
			return at
		}
		if ch == escRune && at+1 < len(chars) && chars[at+1] == '\\' {
			return at + 1
		}
	}
	return len(chars) - 1
}
