package daemon

//go:generate go run ./testdata/searchunicode

import (
	"runtime"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/rivo/uniseg"
)

type atomKind uint8

const (
	atomFuzzy atomKind = iota
	atomSubstring
	atomPrefix
	atomPostfix
	atomExact
)

type charClass uint8

const (
	charClassWhitespace charClass = iota
	charClassNonWord
	charClassDelimiter
	charClassLower
	charClassUpper
	charClassLetter
	charClassNumber
)

type searchAtom struct {
	plain     bool
	needle    string
	kind      atomKind
	negative  bool
	normalize bool
	ascii     bool
	runes     []rune
}

type searchPattern struct {
	atoms   []searchAtom
	scratch scoreScratch
}

// parseSearchPattern parses a nucleo-compatible search query using CaseMatching::Ignore and Normalization::Smart.
func parseSearchPattern(text string) *searchPattern {
	var atoms []searchAtom
	for raw := range splitPatternAtoms(text) {
		atom, ok := parseSearchAtom(raw)
		if ok {
			atoms = append(atoms, atom)
		}
	}
	return &searchPattern{atoms: atoms}
}

func (p *searchPattern) score(text string) (uint32, bool) {
	if len(p.atoms) == 0 {
		return 0, true
	}
	var total uint32
	for i := range p.atoms {
		s, ok := p.scoreAtom(&p.atoms[i], text, nil)
		if !ok {
			return 0, false
		}
		total += uint32(s)
	}
	return total, true
}

func (p *searchPattern) indices(text string) []int {
	if len(p.atoms) == 0 {
		return nil
	}
	var out []int
	for i := range p.atoms {
		if _, ok := p.scoreAtom(&p.atoms[i], text, &out); !ok {
			break
		}
	}
	if len(p.atoms) > 1 && len(out) > 1 {
		slices.Sort(out)
		out = slices.Compact(out)
	}
	return out
}

// splitPatternAtoms yields space-delimited raw atoms, keeping spaces escaped with a preceding backslash.
func splitPatternAtoms(pattern string) func(yield func(string) bool) {
	return func(yield func(string) bool) {
		start := 0
		sawBackslash := false
		for i := range len(pattern) {
			b := pattern[i]
			if b == ' ' && !sawBackslash {
				if !yield(pattern[start:i]) {
					return
				}
				start = i + 1
				sawBackslash = false
				continue
			}
			sawBackslash = b == '\\'
		}
		yield(pattern[start:])
	}
}

func parseSearchAtom(raw string) (searchAtom, bool) {
	atom := raw
	invert := false
	switch {
	case strings.HasPrefix(atom, "!"):
		atom = atom[1:]
		invert = true
	case strings.HasPrefix(atom, `\!`):
		atom = atom[1:]
	}

	kind := atomFuzzy
	switch {
	case strings.HasPrefix(atom, "^"):
		atom = atom[1:]
		kind = atomPrefix
	case strings.HasPrefix(atom, "'"):
		atom = atom[1:]
		kind = atomSubstring
	case strings.HasPrefix(atom, `\^`), strings.HasPrefix(atom, `\'`):
		atom = atom[1:]
	}

	appendDollar := false
	switch {
	case strings.HasSuffix(atom, `\$`):
		appendDollar = true
		atom = atom[:len(atom)-2]
	case strings.HasSuffix(atom, "$"):
		if kind == atomFuzzy {
			kind = atomPostfix
		} else {
			kind = atomExact
		}
		atom = atom[:len(atom)-1]
	}

	if invert && kind == atomFuzzy {
		kind = atomSubstring
	}

	if isASCII(atom) {
		unescaped := strings.ReplaceAll(atom, `\ `, " ")
		var b strings.Builder
		n := len(unescaped)
		if appendDollar {
			n++
		}
		if n == 0 {
			return searchAtom{}, false
		}
		b.Grow(n)
		for i := range len(unescaped) {
			b.WriteByte(asciiLower(unescaped[i]))
		}
		if appendDollar {
			b.WriteByte('$')
		}
		return searchAtom{
			plain:     !invert && kind == atomFuzzy,
			needle:    b.String(),
			kind:      kind,
			negative:  invert,
			normalize: true,
			ascii:     true,
		}, true
	}

	// nucleo-matcher 0.3.1 pattern.rs:170 iterates grapheme heads and retains a backslash before an escaped space on its Unicode path.
	runes := make([]rune, 0, len(atom)+1)
	smartNormalize := true
	backslash := false
	for _, r := range searchGraphemes(nil, atom) {
		if backslash && r != ' ' {
			runes = append(runes, '\\')
		}
		backslash = r == '\\'
		r = foldLower(r)
		if smartNormalize && normalizeRune(r) != r {
			smartNormalize = false
		}
		runes = append(runes, r)
	}
	if appendDollar {
		runes = append(runes, '$')
	}
	if len(runes) == 0 {
		return searchAtom{}, false
	}
	// A Unicode atom stays Unicode even if all grapheme heads happen to be ASCII (pattern.rs:223).
	return searchAtom{
		plain:     !invert && kind == atomFuzzy,
		needle:    string(runes),
		kind:      kind,
		negative:  invert,
		normalize: smartNormalize,
		ascii:     false,
		runes:     runes,
	}, true
}

func isASCII(s string) bool {
	for i := range len(s) {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

func isASCIIWhitespace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\f' || b == '\r'
}

func isDelimiterASCII(b byte) bool {
	if runtime.GOOS == "windows" {
		return b == '/' || b == '\\'
	}
	return b == '/'
}

func asciiLower(b byte) byte {
	if b >= 'A' && b <= 'Z' {
		return b + ('a' - 'A')
	}
	return b
}

// The matcher ranks one code point per grapheme but computes marks against the original character sequence.
func searchGraphemes(dst []rune, text string) []rune {
	state := -1
	for len(text) > 0 {
		part, rest, _, next := uniseg.FirstGraphemeClusterInString(text, state)
		r, _ := utf8.DecodeRuneInString(part)
		dst = append(dst, r)
		text, state = rest, next
	}
	return dst
}

func charClassASCII(b byte) charClass {
	if b >= 'a' && b <= 'z' {
		return charClassLower
	}
	if b >= 'A' && b <= 'Z' {
		return charClassUpper
	}
	if b >= '0' && b <= '9' {
		return charClassNumber
	}
	if isASCIIWhitespace(b) {
		return charClassWhitespace
	}
	if isDelimiterASCII(b) {
		return charClassDelimiter
	}
	return charClassNonWord
}

func charClassRune(r rune) charClass {
	if r < utf8.RuneSelf {
		return charClassASCII(byte(r))
	}
	if unicode.IsLower(r) {
		return charClassLower
	}
	if foldLower(r) != r {
		return charClassUpper
	}
	if unicode.IsNumber(r) {
		return charClassNumber
	}
	if unicode.IsLetter(r) {
		return charClassLetter
	}
	if unicode.IsSpace(r) {
		return charClassWhitespace
	}
	return charClassNonWord
}

func charClassAndNormalizeASCII(b byte) (byte, charClass) {
	class := charClassASCII(b)
	if class == charClassUpper {
		b += 'a' - 'A'
	}
	return b, class
}

func charClassAndNormalizeRune(r rune, normalize bool) (rune, charClass) {
	if r < utf8.RuneSelf {
		b, class := charClassAndNormalizeASCII(byte(r))
		return rune(b), class
	}
	class := charClassRune(r)
	caseFold := class == charClassUpper
	if normalize {
		r = normalizeRune(r)
		caseFold = true
	}
	if caseFold {
		r = foldLower(r)
	}
	return r, class
}

func normalizeAndFoldRune(r rune, normalize bool) rune {
	if r < utf8.RuneSelf {
		return rune(asciiLower(byte(r)))
	}
	if normalize {
		r = normalizeRune(r)
	}
	return foldLower(r)
}
