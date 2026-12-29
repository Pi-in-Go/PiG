// Code generated from tui/fuzzy.go by tui/sdk_tui_copy_test.go; DO NOT EDIT.

package engine

// Ports packages/tui/src/fuzzy.ts.
// Lower scores reward consecutive and word-boundary matches; gaps and later UTF-16 positions add penalties.

import (
	"cmp"
	"slices"
	"strings"

	"github.com/Pi-in-Go/PiG/extensions/sdk/tui/internal/jsstring"
)

// FuzzyMatch is the result of matching a single query against a text.
// Matches=false means the query does not appear in text in order.
type FuzzyMatch struct {
	Matches bool
	Score   float64
}

// FuzzyMatchScore matches an ordered, case-insensitive UTF-16 subsequence and returns Pi's lower-is-better score.
func FuzzyMatchScore(query, text string) FuzzyMatch {
	return NewFuzzyText(text).Match(NewFuzzyQuery(query))
}

// FuzzyText is a text prepared for matching many queries: its lowercase UTF-16 units.
type FuzzyText struct{ units []uint16 }

// NewFuzzyText prepares text for Match.
func NewFuzzyText(text string) FuzzyText {
	return FuzzyText{units: jsstring.ToUTF16(jsstring.ToLower(text))}
}

// FuzzyQuery is a query prepared for matching many texts: its lowercase UTF-16 units and those of its letter/digit swap.
type FuzzyQuery struct {
	units, swapped []uint16
	hasSwap        bool
}

// NewFuzzyQuery prepares query for Match.
func NewFuzzyQuery(query string) FuzzyQuery {
	q := jsstring.ToLower(query)
	prepared := FuzzyQuery{units: jsstring.ToUTF16(q)}
	// Letter/digit half swap (e.g. user types "5opus" wanting "opus5").
	if swapped := swapAlphaDigit(q); swapped != "" {
		prepared.swapped, prepared.hasSwap = jsstring.ToUTF16(swapped), true
	}
	return prepared
}

// Match is FuzzyMatchScore of the query and the text.
func (t FuzzyText) Match(query FuzzyQuery) FuzzyMatch {
	primary := matchQuery(query.units, t.units)
	// Also try the swapped query when the query matches: in a long text it nearly always matches
	// somewhere, e.g. "55opus" takes 5, 5 from "sonnet-5-5" and o, p, u, s from the words after it.
	if !query.hasSwap {
		return primary
	}
	sw := matchQuery(query.swapped, t.units)
	if !sw.Matches {
		return primary
	}
	swappedScore := sw.Score + 5
	if primary.Matches && primary.Score <= swappedScore {
		return primary
	}
	return FuzzyMatch{Matches: true, Score: swappedScore}
}

// alignmentScore accumulates Pi's scorePositions one matched text index at a time, so the greedy alignment and each
// contiguous run share the arithmetic.
type alignmentScore struct {
	score       float64
	last        int
	consecutive int
}

func newAlignmentScore() alignmentScore { return alignmentScore{last: -1} }

func (a *alignmentScore) add(text []uint16, i int) {
	// Reward consecutive matches; penalize gaps.
	if a.last == i-1 {
		a.consecutive++
		a.score -= float64(float64(a.consecutive) * 5)
	} else {
		a.consecutive = 0
		if a.last >= 0 {
			a.score += float64(float64(i-a.last-1) * 2)
		}
	}
	// Reward word boundary matches.
	if i == 0 || isBoundaryChar(rune(text[i-1])) {
		a.score -= 10
	}
	// float64() forces the product to round before the add: arm64 fuses x*y+z into one FMA rounding, which JS never does.
	a.score += float64(float64(i) * 0.1)
	a.last = i
}

// alignFrom performs greedy alignment from start: each query code point (matching JS `for (const char of normalizedQuery)`)
// at its first UTF-16 occurrence after the previous one.
func alignFrom(query, text []uint16, start int) (score float64, firstPos int, ok bool) {
	a := newAlignmentScore()
	next := start
	first := true
	for idx := 0; idx < len(query); {
		var i int
		if idx+1 < len(query) && query[idx] >= 0xD800 && query[idx] <= 0xDBFF && query[idx+1] >= 0xDC00 && query[idx+1] <= 0xDFFF {
			i = indexUnitPair(text, query[idx], query[idx+1], next)
			idx += 2
		} else {
			i = indexUnit(text, query[idx], next)
			idx++
		}
		if i < 0 {
			return 0, 0, false
		}
		if first {
			firstPos = i
			first = false
		}
		a.add(text, i)
		next = i + 1
	}
	return a.score, firstPos, true
}

// fuzzyAnchor returns the query's leading run of at least two ASCII letters or digits, else the whole query.
func fuzzyAnchor(query []uint16) []uint16 {
	if len(query) < 2 {
		return query
	}
	if query[0] >= 'a' && query[0] <= 'z' {
		end := 1
		for end < len(query) && query[end] >= 'a' && query[end] <= 'z' {
			end++
		}
		if end >= 2 {
			return query[:end]
		}
		return query
	}
	if query[0] >= '0' && query[0] <= '9' {
		end := 1
		for end < len(query) && query[end] >= '0' && query[end] <= '9' {
			end++
		}
		if end >= 2 {
			return query[:end]
		}
	}
	return query
}

func matchQuery(query, text []uint16) FuzzyMatch {
	if len(query) == 0 {
		return FuzzyMatch{Matches: true, Score: 0}
	}
	if len(query) > len(text) {
		return FuzzyMatch{Matches: false}
	}

	score, firstPos, ok := alignFrom(query, text, 0)
	if !ok {
		return FuzzyMatch{Matches: false}
	}

	// The greedy alignment can scatter the query over an earlier, unrelated part of the text:
	// "opus" in "openrouter openrouter/anthropic/claude-opus" takes o, p, u from "openrouter", and
	// "opus55" in "anthropic anthropic/claude-opus-5-5" takes o, p from "anthropic" and u from "claude".
	// Also align from every occurrence of an anchor and keep the best score.
	anchor := fuzzyAnchor(query)
	for start := indexUnits(text, anchor, firstPos+1); start >= 0; start = indexUnits(text, anchor, start+1) {
		s, _, ok := alignFrom(query, text, start)
		if !ok {
			break
		}
		score = min(score, s)
	}

	if slices.Equal(query, text) {
		score -= 100
	}
	return FuzzyMatch{Matches: true, Score: score}
}

// indexUnit is String.prototype.indexOf for one UTF-16 unit from index from.
func indexUnit(text []uint16, unit uint16, from int) int {
	for i := from; i < len(text); i++ {
		if text[i] == unit {
			return i
		}
	}
	return -1
}

// indexUnitPair is String.prototype.indexOf for a UTF-16 surrogate pair from index from.
func indexUnitPair(text []uint16, hi, lo uint16, from int) int {
	for i := from; i+1 < len(text); i++ {
		if text[i] == hi && text[i+1] == lo {
			return i
		}
	}
	return -1
}

// indexUnits is String.prototype.indexOf for a UTF-16 query from index from.
func indexUnits(text, query []uint16, from int) int {
	for i := from; i+len(query) <= len(text); i++ {
		if slices.Equal(text[i:i+len(query)], query) {
			return i
		}
	}
	return -1
}

func isBoundaryChar(r rune) bool {
	switch r {
	case '-', '_', '.', '/', ':':
		return true
	}
	return jsstring.IsSpace(r)
}

// swapAlphaDigit handles the upstream convenience case: a query
// composed of letters-then-digits or digits-then-letters is retried
// with the halves swapped. Returns "" if the query doesn't match
// either pattern.
func swapAlphaDigit(q string) string {
	if q == "" {
		return ""
	}
	// letters+digits?
	splitAt := -1
	mode := 0 // 0=unknown, 1=letters-first, 2=digits-first
	for i, r := range q {
		switch mode {
		case 0:
			switch {
			case isASCIILetter(r):
				mode = 1
			case isASCIIDigit(r):
				mode = 2
			default:
				return ""
			}
		case 1:
			if isASCIIDigit(r) {
				splitAt = i
				mode = 3 // verifying tail is all digits
			} else if !isASCIILetter(r) {
				return ""
			}
		case 2:
			if isASCIILetter(r) {
				splitAt = i
				mode = 4 // verifying tail is all letters
			} else if !isASCIIDigit(r) {
				return ""
			}
		case 3:
			if !isASCIIDigit(r) {
				return ""
			}
		case 4:
			if !isASCIILetter(r) {
				return ""
			}
		}
	}
	if splitAt < 0 {
		return ""
	}
	return q[splitAt:] + q[:splitAt]
}

func isASCIILetter(r rune) bool { return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') }
func isASCIIDigit(r rune) bool  { return r >= '0' && r <= '9' }

// fuzzyRank is a matching item's index in the input and its summed score. FuzzyFilter sorts these instead of the items, so the sort is compiled once for all item types rather than once for each (each copy of package slices' stable sort is about 6 KB of machine code, and FuzzyFilter has a dozen item types).
type fuzzyRank struct {
	idx   int
	score float64
}

func fuzzyFilterRanks(n int, query string, getText func(int) string, getPenalty func(int) float64) ([]fuzzyRank, bool) {
	q := strings.TrimFunc(query, jsstring.IsSpace)
	if q == "" {
		return nil, false
	}
	tokens := strings.FieldsFunc(q, func(r rune) bool { return r == '/' || jsstring.IsSpace(r) })
	if len(tokens) == 0 {
		return nil, false
	}

	results := make([]fuzzyRank, 0, n)
	for i := range n {
		text := getText(i)
		total := 0.0
		ok := true
		for _, tok := range tokens {
			m := FuzzyMatchScore(tok, text)
			if !m.Matches {
				ok = false
				break
			}
			total += m.Score
		}
		if ok {
			if getPenalty != nil {
				total += getPenalty(i)
			}
			results = append(results, fuzzyRank{idx: i, score: total})
		}
	}
	slices.SortStableFunc(results, func(a, b fuzzyRank) int {
		if c := cmp.Compare(a.score, b.score); c != 0 {
			return c
		}
		return cmp.Compare(a.idx, b.idx)
	})
	return results, true
}

// FuzzyFilter sorts items best-match-first and drops non-matchers.
// Tokens (separated by whitespace or `/`, upstream `split(/[\s/]+/)`) AND
// together: each token must match, so "openai-codex/gpt-5.5" matches the
// reordered text "gpt-5.5 openai-codex". Empty/whitespace-only query returns
// items unchanged. Optional getPenalty adds to an item's match score (lower is
// better), demoting the item among similar matches without hiding it.
func FuzzyFilter[T any](items []T, query string, getText func(T) string, getPenalty ...func(T) float64) []T {
	var penalty func(int) float64
	if len(getPenalty) > 0 && getPenalty[0] != nil {
		p := getPenalty[0]
		penalty = func(i int) float64 { return p(items[i]) }
	}
	results, filtered := fuzzyFilterRanks(len(items), query, func(i int) string { return getText(items[i]) }, penalty)
	if !filtered {
		out := make([]T, len(items))
		copy(out, items)
		return out
	}
	out := make([]T, len(results))
	for i, r := range results {
		out[i] = items[r.idx]
	}
	return out
}
