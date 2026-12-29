package roamproviders

import (
	"encoding/json"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/providers"
)

// ListedModel is a model listed in the model picker with pre-folded search words
// and a stable key across providers.
// Upstream: apps/p4/plugins/providers/model-list.ts:18-25.
type ListedModel struct {
	Key           int
	Provider      ProviderID
	ProviderLabel string
	Info          ModelInfo
	NameText      string
	IDText        string
}

// ModelGroup is one model provider's models as the picker lists them, sorted by name.
// Upstream: apps/p4/plugins/providers/model-list.ts:31-36.
type ModelGroup struct {
	Provider      ProviderID
	ProviderLabel string
	AccountText   string
	ProviderText  string
	Models        []ListedModel
}

// SearchWords folds text with NFKD, drops combining marks, lowercases, and splits
// into runs of Unicode letters and digits.
// Upstream: apps/p4/plugins/providers/search.ts:64-72.
func SearchWords(text string) []string {
	return providers.SearchWords(text)
}

// ProviderWords folds both the provider's own name and its pi-ai provider name,
// deduplicating words in order.
// Upstream: apps/p4/plugins/providers/search.ts:25-28.
func ProviderWords(name, providerName string) []string {
	if name == providerName {
		return SearchWords(name)
	}
	seen := make(map[string]bool)
	var out []string
	for _, w := range SearchWords(name) {
		if !seen[w] {
			seen[w] = true
			out = append(out, w)
		}
	}
	for _, w := range SearchWords(providerName) {
		if !seen[w] {
			seen[w] = true
			out = append(out, w)
		}
	}
	return out
}

// FilteredRows filters `rows` by `query` (NFKD word-prefix across provider names,
// model name, or model id), omitting providers with no matching models.
// Upstream: apps/p4/plugins/providers/search.ts:10-22.
func FilteredRows(rows []ProviderRows, query string) []ProviderRows {
	words := SearchWords(query)
	if len(words) == 0 {
		out := make([]ProviderRows, len(rows))
		copy(out, rows)
		return out
	}
	var result []ProviderRows
	for _, row := range rows {
		pWords := ProviderWords(row.Name, row.ProviderName)
		var matched []ModelInfo
		for _, m := range row.Models {
			if providers.Matches(words, pWords, SearchWords(m.Name), SearchWords(string(m.Model))) {
				matched = append(matched, m)
			}
		}
		if len(matched) > 0 {
			result = append(result, ProviderRows{
				Provider:     row.Provider,
				Name:         row.Name,
				ProviderName: row.ProviderName,
				Models:       matched,
			})
		}
	}
	return result
}

// ListedProviders converts `rows` (nearest last) into ModelGroups in rows' order,
// sorting each group's models by name (then id), pre-folding search words once,
// and omitting providers with no models.
// Upstream: apps/p4/plugins/providers/model-list.ts:43-63.
func ListedProviders(rows []ProviderRows) []ModelGroup {
	groups := make([]ModelGroup, 0, len(rows))
	key := 0
	for _, row := range rows {
		if len(row.Models) == 0 {
			continue
		}
		sorted := slices.Clone(row.Models)
		slices.SortStableFunc(sorted, func(a, b ModelInfo) int {
			la, lb := strings.ToLower(a.Name), strings.ToLower(b.Name)
			if la != lb {
				return strings.Compare(la, lb)
			}
			if a.Name != b.Name {
				return strings.Compare(a.Name, b.Name)
			}
			return strings.Compare(string(a.Model), string(b.Model))
		})
		models := make([]ListedModel, len(sorted))
		for i, info := range sorted {
			models[i] = ListedModel{
				Key:           key,
				Provider:      row.Provider,
				ProviderLabel: row.Name,
				Info:          info,
				NameText:      folded(info.Name),
				IDText:        folded(string(info.Model)),
			}
			key++
		}
		groups = append(groups, ModelGroup{
			Provider:      row.Provider,
			ProviderLabel: row.Name,
			AccountText:   folded(row.Name),
			ProviderText:  folded(row.ProviderName),
			Models:        models,
		})
	}
	return groups
}

// GroupedModels orders `listed` (which comes nearest last) with:
// 1. `current` (provider in use) first
// 2. recently chosen providers (most recent first)
// 3. unused providers nearest first (reversed `listed` order).
// Upstream: apps/p4/plugins/providers/model-list.ts:74-89.
func GroupedModels(listed []ModelGroup, recent map[ProviderID]float64, current ProviderID) []ModelGroup {
	out := make([]ModelGroup, len(listed))
	for i := range listed {
		out[i] = listed[len(listed)-1-i]
	}
	score := func(g ModelGroup) float64 {
		if current != "" && g.Provider == current {
			return math.Inf(1)
		}
		if ts, ok := recent[g.Provider]; ok {
			return ts
		}
		return math.Inf(-1)
	}
	slices.SortStableFunc(out, func(a, b ModelGroup) int {
		x, y := score(a), score(b)
		if x == y {
			return 0
		}
		if y > x {
			return 1
		}
		return -1
	})
	return out
}

// RankedModels returns models matching a picker query, ordered by fuzzy match quality.
// Equal scores preserve the groups' order, then each group's model order.
func RankedModels(groups []ModelGroup, query string) []ListedModel {
	var words []string
	for _, part := range strings.FieldsFunc(query, func(r rune) bool {
		return r == '/' || unicode.IsSpace(r)
	}) {
		if word := folded(part); word != "" {
			words = append(words, word)
		}
	}
	if len(words) == 0 {
		var out []ListedModel
		for _, group := range groups {
			out = append(out, group.Models...)
		}
		return out
	}

	phrase := strings.Join(words, " ")
	terms := make([]rankSearchTerm, len(words))
	for i, word := range words {
		forward := versionWord.FindStringSubmatch(word)
		parts := forward
		if parts == nil {
			parts = reverseVersionWord.FindStringSubmatch(word)
		}
		if parts == nil {
			terms[i].word.text = word
			continue
		}
		swapped := parts[2] + parts[1]
		if forward != nil {
			terms[i] = rankSearchTerm{
				word:    rankSearchWord{text: word, stem: parts[1]},
				swapped: &rankSearchWord{text: swapped},
			}
		} else {
			terms[i] = rankSearchTerm{
				word:    rankSearchWord{text: word},
				swapped: &rankSearchWord{text: swapped, stem: parts[2]},
			}
		}
	}

	type ranked struct {
		model ListedModel
		rank  int
		score float64
	}
	found := make([]ranked, 0)
	provider := make([]float64, len(terms))
	for _, group := range groups {
		for i, term := range terms {
			account := scoreOf(term.word, group.AccountText)
			provider[i] = account
			if group.AccountText != group.ProviderText {
				provider[i] = math.Min(account, scoreOf(term.word, group.ProviderText))
			}
		}
		named := false
		for _, word := range words {
			if word == group.AccountText || word == group.ProviderText {
				named = true
				break
			}
		}
		for _, model := range group.Models {
			score := float64(0)
			for i, term := range terms {
				best := math.Min(provider[i], math.Min(scoreOf(term.word, model.NameText), scoreOf(term.word, model.IDText)))
				if math.IsInf(best, 1) && term.swapped != nil {
					best = 5 + math.Min(scoreOf(*term.swapped, model.NameText), scoreOf(*term.swapped, model.IDText))
				}
				score += best
				if math.IsInf(score, 1) {
					break
				}
			}
			if math.IsInf(score, 1) {
				continue
			}
			rank := 1
			if strings.HasPrefix(model.NameText, phrase) || named {
				rank = 0
			}
			found = append(found, ranked{model: model, rank: rank, score: score})
		}
	}
	slices.SortStableFunc(found, func(a, b ranked) int {
		if a.rank != b.rank {
			return a.rank - b.rank
		}
		if a.score < b.score {
			return -1
		}
		if a.score > b.score {
			return 1
		}
		return 0
	})
	out := make([]ListedModel, len(found))
	for i, result := range found {
		out[i] = result.model
	}
	return out
}

type rankSearchWord struct {
	text string
	stem string
}

type rankSearchTerm struct {
	word    rankSearchWord
	swapped *rankSearchWord
}

var (
	versionWord        = regexp.MustCompile(`^([a-z]+)([0-9]+)$`)
	reverseVersionWord = regexp.MustCompile(`^([0-9]+)([a-z]+)$`)
)

// folded folds accents as the server does and joins words so punctuation and spaces share a separator.
func folded(text string) string {
	return strings.Join(SearchWords(text), " ")
}

// scoreOf adapts the TUI fuzzy scorer: lower is better, with literal and word-boundary matches preferred.
func scoreOf(word rankSearchWord, text string) float64 {
	if len(word.text) > len(text) {
		return math.Inf(1)
	}
	literal := strings.Index(text, word.text)
	if literal == -1 {
		greedy := scoreFrom(word.text, text, 0, 0)
		if word.stem == "" || math.IsInf(greedy, 1) {
			return greedy
		}
		start := strings.Index(text, word.stem)
		if start > 0 {
			return math.Min(greedy, scoreFrom(word.text, text, start, 0))
		}
		return greedy
	}
	from := literal
	if literal > 0 && text[literal-1] != ' ' {
		if boundary := strings.Index(text[literal:], " "+word.text); boundary >= 0 {
			from = literal + boundary + 1
		}
	}
	score := float64(-20)
	if text == word.text {
		score = -100
	}
	return scoreFrom(word.text, text, from, score)
}

func scoreFrom(word, text string, from int, score float64) float64 {
	// The browser scores positions in UTF-16 units. Keep byte offsets only
	// for slicing; a multibyte match can follow an ASCII character.
	at, previous, consecutive := 0, -1, 0
	start := 0
	for _, char := range word {
		offset := strings.IndexRune(text[from:], char)
		if offset < 0 {
			return math.Inf(1)
		}
		offset += from
		for _, skipped := range text[start:offset] {
			at += utf16.RuneLen(skipped)
		}
		if at == previous+1 {
			consecutive++
			score -= float64(consecutive * 5)
		} else {
			consecutive = 0
			if previous >= 0 {
				score += float64(at-previous-1) * 2
			}
		}
		if offset == 0 || text[offset-1] == ' ' {
			score -= 10
		}
		score += float64(at) * 0.1
		from = offset + utf8.RuneLen(char)
		start = from
		at += utf16.RuneLen(char)
		previous = at - 1
	}
	return score
}

// RecentStorageKey is the storage key for recent provider choices (`pi.providers.recent-providers`).
// Upstream: apps/p4/plugins/providers/model-list.ts:124.
var RecentStorageKey = PluginID("recent-providers")

// RecentStorage abstracts browser localStorage for recent provider tracking.
type RecentStorage interface {
	GetItem(key string) (string, bool)
	SetItem(key, value string) error
}

// RecentProviders reads when a model of each provider was last chosen on this device.
// Broken JSON or non-numeric entries are ignored.
// Upstream: apps/p4/plugins/providers/model-list.ts:136-151.
func RecentProviders(store RecentStorage) map[ProviderID]float64 {
	recent := make(map[ProviderID]float64)
	if store == nil {
		return recent
	}
	raw, ok := store.GetItem(RecentStorageKey)
	if !ok || raw == "" {
		return recent
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil || parsed == nil {
		return recent
	}
	for k, v := range parsed {
		if n, ok := v.(float64); ok && !math.IsNaN(n) && !math.IsInf(n, 0) {
			recent[ProviderID(k)] = n
		}
	}
	return recent
}

// UsedProvider records that a model of `provider` was chosen at `now()` (defaults to UnixMilli).
// Storage errors are ignored.
// Upstream: apps/p4/plugins/providers/model-list.ts:154-162.
func UsedProvider(store RecentStorage, provider ProviderID, now ...func() int64) {
	if store == nil {
		return
	}
	nowFn := func() int64 { return time.Now().UnixMilli() }
	if len(now) > 0 && now[0] != nil {
		nowFn = now[0]
	}
	recent := RecentProviders(store)
	recent[provider] = float64(nowFn())
	b, err := json.Marshal(recent)
	if err != nil {
		return
	}
	_ = store.SetItem(RecentStorageKey, string(b))
}
