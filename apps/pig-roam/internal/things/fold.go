package things

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Name folding and word-prefix search ported from apps/p4/plugins/things/fold.ts.

// FoldName decomposes text with NFKD, strips combining marks (\p{M}), and lowercases it
// (apps/p4/plugins/things/fold.ts:11).
func FoldName(text string) string {
	decomposed := norm.NFKD.String(text)
	var b strings.Builder
	b.Grow(len(decomposed))
	changed := false
	for _, r := range decomposed {
		if unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Mc, r) || unicode.Is(unicode.Me, r) {
			changed = true
			continue
		}
		lr := unicode.ToLower(r)
		if lr != r {
			changed = true
		}
		b.WriteRune(lr)
	}
	if !changed && b.String() == text {
		return text
	}
	return b.String()
}

// WordsOf extracts runs of letters and digits from FoldName(text)
// (apps/p4/plugins/things/fold.ts:17).
func WordsOf(text string) []string {
	folded := FoldName(text)
	var words []string
	start := -1
	for i, r := range folded {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			if start < 0 {
				start = i
			}
		} else if start >= 0 {
			words = append(words, folded[start:i])
			start = -1
		}
	}
	if start >= 0 {
		words = append(words, folded[start:])
	}
	return words
}

// Matches reports whether every word in words starts a word of name
// (apps/p4/plugins/things/fold.ts:22).
func Matches(name string, words []string) bool {
	if len(words) == 0 {
		return true
	}
	own := WordsOf(name)
	for _, w := range words {
		found := false
		for _, each := range own {
			if strings.HasPrefix(each, w) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// MatchesWords reports whether every folded word of query starts a word of name
// (apps/p4/plugins/things/fold.ts:86).
func MatchesWords(name, query string) bool {
	return Matches(name, WordsOf(query))
}

// CompareNames orders two named rows by FoldName(name), breaking ties by id
// (apps/p4/plugins/things/fold.ts:71).
func CompareNames(nameA, idA, nameB, idB string) int {
	x := FoldName(nameA)
	y := FoldName(nameB)
	if x != y {
		if x < y {
			return -1
		}
		return 1
	}
	if idA < idB {
		return -1
	}
	if idA > idB {
		return 1
	}
	return 0
}
