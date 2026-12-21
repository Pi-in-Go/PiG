package prompt

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
)

// Ported from apps/p4/plugins/prompt/template-args.ts.

// Span is a chip's UTF-16 code unit range [At, End) inside the arguments text (template-args.ts:12).
type Span struct {
	At  int
	End int
}

// Filled is the output of FillTemplate: the filled text and the UTF-16 starting offset where each
// input span landed (template-args.ts:15).
type Filled struct {
	Text  string
	Spans []int
}

type argSpan struct {
	index int
	at    int // UTF-16 offset within the argument's text
}

type parsedArg struct {
	text  string
	spans []argSpan
}

// rePlaceholder matches every template placeholder in one pass (template-args.ts:24).
var rePlaceholder = regexp.MustCompile(`\$\{(\d+|ARGUMENTS|@):-([^}]*)\}|\$\{@:(\d+)(?::(\d+))?\}|\$(ARGUMENTS|@|\d+)`)

// FillTemplate replaces placeholders in body from shell-split args (keeping chip spans intact),
// appends any unused arguments on a trailing line, and returns where each span landed (template-args.ts:30-81).
func FillTemplate(body, args string, spans []Span) Filled {
	split := splitArgs(args, spans)
	argTexts := make([]string, len(split))
	for i, a := range split {
		argTexts[i] = a.text
	}
	all := strings.Join(argTexts, " ")

	used := make(map[int]bool, len(split))
	firstAt := make([]int, len(split))
	hasFirstAt := make([]bool, len(split))

	var out strings.Builder
	outUTF16Len := 0
	writeStr := func(s string) {
		out.WriteString(s)
		outUTF16Len += utf16Len(s)
	}

	put := func(from, to int) {
		if from < 0 {
			from = 0
		}
		limit := to
		if limit > len(split) {
			limit = len(split)
		}
		for idx := from; idx < limit; idx++ {
			if idx > from {
				writeStr(" ")
			}
			if !hasFirstAt[idx] {
				firstAt[idx] = outUTF16Len
				hasFirstAt[idx] = true
			}
			used[idx] = true
			writeStr(split[idx].text)
		}
	}

	matches := rePlaceholder.FindAllStringSubmatchIndex(body, -1)
	last := 0
	for _, m := range matches {
		writeStr(body[last:m[0]])
		last = m[1]

		hasTarget := m[2] >= 0
		hasFrom := m[6] >= 0
		hasPlain := m[10] >= 0

		switch {
		case hasTarget:
			target := body[m[2]:m[3]]
			fallback := ""
			if m[4] >= 0 {
				fallback = body[m[4]:m[5]]
			}
			every := target == "@" || target == "ARGUMENTS"
			var val string
			var hasVal bool
			var first, end int
			if every {
				val = all
				hasVal = true
				first, end = 0, len(split)
			} else {
				n, _ := strconv.Atoi(target)
				first, end = n-1, n
				if first >= 0 && first < len(split) {
					val = split[first].text
					hasVal = true
				}
			}
			if !hasVal || val == "" {
				writeStr(fallback)
				startIdx := first
				if startIdx < 0 {
					startIdx = 0
				}
				limit := end
				if limit > len(split) {
					limit = len(split)
				}
				for idx := startIdx; idx < limit; idx++ {
					used[idx] = true
				}
			} else {
				put(first, end)
			}

		case hasFrom:
			fromNum, _ := strconv.Atoi(body[m[6]:m[7]])
			start := fromNum - 1
			if start < 0 {
				start = 0
			}
			if m[8] < 0 {
				put(start, len(split))
			} else {
				length, _ := strconv.Atoi(body[m[8]:m[9]])
				put(start, start+length)
			}

		case hasPlain:
			plain := body[m[10]:m[11]]
			if plain == "@" || plain == "ARGUMENTS" {
				put(0, len(split))
			} else if n, err := strconv.Atoi(plain); err == nil && n >= 1 {
				put(n-1, n)
			}
		}
	}
	writeStr(body[last:])

	unused := make([]int, 0)
	for idx := range split {
		if !used[idx] {
			unused = append(unused, idx)
		}
	}
	if len(unused) > 0 {
		writeStr("\n")
		for n, idx := range unused {
			if n > 0 {
				writeStr(" ")
			}
			firstAt[idx] = outUTF16Len
			hasFirstAt[idx] = true
			writeStr(split[idx].text)
		}
	}

	landed := make([]int, len(spans))
	for idx, arg := range split {
		for _, sp := range arg.spans {
			landed[sp.index] = firstAt[idx] + sp.at
		}
	}
	return Filled{
		Text:  out.String(),
		Spans: landed,
	}
}

// splitArgs splits args into shell-quoted arguments using UTF-16 indexing so chip spans match JS (template-args.ts:84-134).
func splitArgs(args string, spans []Span) []parsedArg {
	units := utf16.Encode([]rune(args))
	type spanInfo struct {
		index int
		end   int
	}
	spanAt := make(map[int]spanInfo, len(spans))
	for idx, sp := range spans {
		spanAt[sp.At] = spanInfo{index: idx, end: sp.End}
	}

	var split []parsedArg
	var current []uint16
	var inCurrent []argSpan
	started := false
	var quote uint16
	quoteAt := 0

	for i := 0; i < len(units); i++ {
		ch := units[i]
		if sp, ok := spanAt[i]; ok {
			end := sp.end
			if end > len(units) {
				end = len(units)
			}
			if end < i {
				end = i
			}
			inCurrent = append(inCurrent, argSpan{index: sp.index, at: len(current)})
			current = append(current, units[i:end]...)
			started = true
			i = end - 1
		} else if quote != 0 {
			if ch == '\\' && i+1 < len(units) && units[i+1] == quote {
				current = append(current, quote)
				i++
			} else if ch == quote {
				quote = 0
			} else {
				current = append(current, ch)
			}
		} else if (ch == '"' || ch == '\'') && !started {
			quote = ch
			quoteAt = i
			started = true
		} else if isUTF16Space(ch) {
			if started {
				split = append(split, parsedArg{
					text:  string(utf16.Decode(current)),
					spans: inCurrent,
				})
				current = nil
				inCurrent = nil
				started = false
			}
		} else {
			current = append(current, ch)
			started = true
		}

		if quote != 0 && i == len(units)-1 {
			// Unclosed quote: treat quote char as text and re-scan from quoteAt.
			quote = 0
			current = []uint16{units[quoteAt]}
			inCurrent = nil
			i = quoteAt
		}
	}

	if started {
		split = append(split, parsedArg{
			text:  string(utf16.Decode(current)),
			spans: inCurrent,
		})
	}
	return split
}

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

func isUTF16Space(u uint16) bool {
	if u < 0xD800 || u > 0xDFFF {
		return unicode.IsSpace(rune(u))
	}
	return false
}
