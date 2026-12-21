package mcp

import (
	"regexp"
	"strings"
	"unicode"
)

// CommandWords holds a parsed stdio command and its arguments.
// Upstream: apps/p4/plugins/mcp/command-line.ts:8.
type CommandWords struct {
	Command string
	Args    []string
}

var needsQuotingPattern = regexp.MustCompile(`[\s'"\\]`)

// ParseCommandLine splits line into a program and its arguments using shell-like
// single quotes, double quotes (`\"` and `\\`), and unquoted backslash escapes.
// Returns (CommandWords{}, false) when empty, or when a quote is left open or
// a trailing backslash is present.
// Upstream: apps/p4/plugins/mcp/command-line.ts:11.
func ParseCommandLine(line string) (CommandWords, bool) {
	var words []string
	var word string
	hasWord := false
	var quote byte

	for at := 0; at < len(line); at++ {
		ch := line[at]
		switch quote {
		case '\'':
			if ch == '\'' {
				quote = 0
			} else {
				word += string(ch)
			}
		case '"':
			if ch == '"' {
				quote = 0
			} else if ch == '\\' && at+1 < len(line) && (line[at+1] == '"' || line[at+1] == '\\') {
				at++
				word += string(line[at])
			} else {
				word += string(ch)
			}
		default:
			if isASCIIOrUnicodeWhitespace(line, &at) {
				if hasWord {
					words = append(words, word)
				}
				word = ""
				hasWord = false
			} else if ch == '\'' || ch == '"' {
				quote = ch
				hasWord = true
			} else if ch == '\\' {
				if at+1 >= len(line) {
					return CommandWords{}, false
				}
				at++
				word += string(line[at])
				hasWord = true
			} else {
				// Copy full UTF-8 rune if multi-byte.
				r, size := decodeRuneAt(line, at)
				word += string(r)
				at += size - 1
				hasWord = true
			}
		}
	}
	if quote != 0 {
		return CommandWords{}, false
	}
	if hasWord {
		words = append(words, word)
	}
	if len(words) == 0 {
		return CommandWords{}, false
	}
	args := words[1:]
	if args == nil {
		args = []string{}
	}
	return CommandWords{Command: words[0], Args: args}, true
}

func isASCIIOrUnicodeWhitespace(s string, at *int) bool {
	r, size := decodeRuneAt(s, *at)
	if unicode.IsSpace(r) {
		*at += size - 1
		return true
	}
	return false
}

func decodeRuneAt(s string, at int) (rune, int) {
	b := s[at]
	if b < 0x80 {
		return rune(b), 1
	}
	for _, r := range s[at:] {
		return r, len(string(r))
	}
	return rune(b), 1
}

// FormatCommandLine formats words as a single command line that ParseCommandLine
// parses back identically.
// Upstream: apps/p4/plugins/mcp/command-line.ts:44.
func FormatCommandLine(words CommandWords) string {
	parts := make([]string, 0, 1+len(words.Args))
	parts = append(parts, quotedCommandWord(words.Command))
	for _, arg := range words.Args {
		parts = append(parts, quotedCommandWord(arg))
	}
	return strings.Join(parts, " ")
}

func quotedCommandWord(word string) string {
	if word != "" && !needsQuotingPattern.MatchString(word) {
		return word
	}
	return "'" + strings.ReplaceAll(word, "'", `'"'"'`) + "'"
}
