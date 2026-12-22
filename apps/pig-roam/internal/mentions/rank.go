package mentions

import (
	"math"
	"strings"
	"unicode"
	"unicode/utf16"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"golang.org/x/text/collate"
	"golang.org/x/text/language"
)

// Ranking, sorting, deduplication, and formatting ported from apps/p4/plugins/mentions/rank.ts.

// SourceMax is the maximum number of items a mention source reports (rank.ts:50).
const SourceMax = 20

var labelCollator = collate.New(language.English)

// RankLabel scores how well label matches query, from 0 (no match) to 100 (exact);
// an empty or whitespace-only query returns 1 (rank.ts:14).
//
// Scale:
//   - exact: 100
//   - prefix: 80
//   - every query word starts a label word (only when query has a letter/digit): 60
//   - substring: 50
//   - in-order characters: 1..20 (closer together scores higher, measured in UTF-16 code units)
//   - no match: 0
func RankLabel(query, label string) int {
	wanted := things.FoldName(strings.TrimSpace(query))
	if wanted == "" {
		return 1
	}
	own := things.FoldName(label)
	// A query naming a path (holding '/') matches only labels that are paths.
	if strings.Contains(wanted, "/") && !strings.Contains(own, "/") {
		return 0
	}
	if own == wanted {
		return 100
	}
	if strings.HasPrefix(own, wanted) {
		return 80
	}
	if hasWordChar(wanted) && things.MatchesWords(label, query) {
		return 60
	}
	if strings.Contains(own, wanted) {
		return 50
	}
	return inOrderUTF16(wanted, own)
}

func hasWordChar(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			return true
		}
	}
	return false
}

// inOrderUTF16 returns 1..20 when wanted's runes appear in order in own, else 0.
// Distances and lengths are measured in UTF-16 code units matching JS string indexing (rank.ts:36).
func inOrderUTF16(wanted, own string) int {
	wantedUnits := utf16.Encode([]rune(wanted))
	ownUnits := utf16.Encode([]rune(own))
	if len(wantedUnits) == 0 {
		return 1
	}
	first := -1
	end := 0
	for _, r := range wanted {
		rUnits := utf16.Encode([]rune{r})
		at := indexUTF16(ownUnits, rUnits, end)
		if at < 0 {
			return 0
		}
		if first < 0 {
			first = at
		}
		end = at + len(rUnits)
	}
	span := end - first
	if span <= 0 {
		return 20
	}
	score := int(math.Round(float64(20*len(wantedUnits)) / float64(span)))
	if score < 1 {
		return 1
	}
	return score
}

func indexUTF16(haystack, needle []uint16, from int) int {
	if len(needle) == 0 {
		return from
	}
	limit := len(haystack) - len(needle)
	for i := from; i <= limit; i++ {
		match := true
		for j := range needle {
			if haystack[i+j] != needle[j] {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}

// CompareItemsByRank orders two SourceItems by higher score first, then locale-collated label (rank.ts:58).
func CompareItemsByRank(a, b SourceItem) int {
	if a.Score != b.Score {
		if b.Score > a.Score {
			return 1
		}
		return -1
	}
	return labelCollator.CompareString(a.Label, b.Label)
}

// SortByRank sorts items in place by higher score first, then label.
func SortByRank(items []SourceItem) {
	if len(items) < 2 {
		return
	}
	// Insertion/merge via slices-compatible stable sort.
	for i := 1; i < len(items); i++ {
		cur := items[i]
		j := i - 1
		for j >= 0 && CompareItemsByRank(items[j], cur) > 0 {
			items[j+1] = items[j]
			j--
		}
		items[j+1] = cur
	}
}

// TopItems returns up to SourceMax (20) items ordered by score descending, then label (rank.ts:53).
func TopItems(items []SourceItem) []SourceItem {
	sorted := make([]SourceItem, len(items))
	copy(sorted, items)
	SortByRank(sorted)
	if len(sorted) > SourceMax {
		sorted = sorted[:SourceMax]
	}
	return sorted
}

// DeduplicateItems removes duplicate items by Key while preserving order (first seen wins).
// Used when merging candidates across base and added mention scopes.
func DeduplicateItems(items []SourceItem) []SourceItem {
	if len(items) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(items))
	out := make([]SourceItem, 0, len(items))
	for _, item := range items {
		if _, exists := seen[item.Key]; exists {
			continue
		}
		seen[item.Key] = struct{}{}
		out = append(out, item)
	}
	return out
}

// ResolveAndRankCandidates filters candidates with RankLabel, deduplicates by Key (keeping the highest score),
// sorts by rank, and caps at limit (defaulting to SourceMax when limit <= 0).
func ResolveAndRankCandidates(query string, candidates []SourceItem, limit int) []SourceItem {
	if limit <= 0 {
		limit = SourceMax
	}
	bestByKey := make(map[string]SourceItem, len(candidates))
	order := make([]string, 0, len(candidates))
	for _, c := range candidates {
		score := c.Score
		if score <= 0 {
			score = float64(RankLabel(query, c.Label))
		} else if strings.TrimSpace(query) != "" {
			if r := RankLabel(query, c.Label); r <= 0 {
				continue
			}
		}
		if score <= 0 {
			continue
		}
		c.Score = score
		if prev, exists := bestByKey[c.Key]; exists {
			if c.Score > prev.Score {
				bestByKey[c.Key] = c
			}
			continue
		}
		bestByKey[c.Key] = c
		order = append(order, c.Key)
	}
	out := make([]SourceItem, 0, len(order))
	for _, k := range order {
		out = append(out, bestByKey[k])
	}
	SortByRank(out)
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

// FormatMentionText returns the said text representation of a mention label ("@<label>").
func FormatMentionText(label string) string {
	return "@" + label
}
