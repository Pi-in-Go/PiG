// Ports packages/tui/src/width.ts
package runecountwidth

import "unicode/utf8"

func badRuneCountString(s string) int {
	return utf8.RuneCountInString(s) // want `utf8.RuneCountInString counts runes, not terminal display width`
}

func badRuneCountBytes(b []byte) int {
	return utf8.RuneCount(b) // want `utf8.RuneCount counts runes, not terminal display width`
}

func goodNonWidth(s string) bool {
	return utf8.ValidString(s)
}

func goodAllowed(s string) int {
	//portlint:allow runecountwidth preallocating slice capacity by rune count, not display width
	return utf8.RuneCountInString(s)
}
