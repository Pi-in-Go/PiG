package providers

import (
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

// SearchWords folds text with NFKD, drops combining marks, lowercases it, and
// splits into runs of Unicode letters and digits.
// Upstream: apps/p4/plugins/providers/search.ts:57-65.
func SearchWords(text string) []string {
	return things.WordsOf(text)
}

// StartsOne reports whether word prefixes at least one entry in words.
// Upstream: apps/p4/plugins/providers/search.ts:49-51.
func StartsOne(word string, words []string) bool {
	for _, each := range words {
		if strings.HasPrefix(each, word) {
			return true
		}
	}
	return false
}

// Matches reports whether every word in typed prefixes a word of provider, name, or id.
// Upstream: apps/p4/plugins/providers/search.ts:39-46.
func Matches(typed, provider, name, id []string) bool {
	for _, word := range typed {
		if !StartsOne(word, provider) && !StartsOne(word, name) && !StartsOne(word, id) {
			return false
		}
	}
	return true
}

// FilteredModels filters one provider's models by query (NFKD word-prefix).
// Upstream: apps/p4/plugins/providers/search.ts:24-33.
func FilteredModels(models []ModelInfo, providerName, query string) []ModelInfo {
	words := SearchWords(query)
	if len(words) == 0 {
		out := make([]ModelInfo, len(models))
		copy(out, models)
		return out
	}
	provider := SearchWords(providerName)
	var out []ModelInfo
	for _, model := range models {
		if Matches(words, provider, SearchWords(model.Name), SearchWords(string(model.Model))) {
			out = append(out, model)
		}
	}
	return out
}

// Filtered filters rows by query (each word a prefix of providerName, model name,
// or model id). Providers with no matching models are omitted; empty query returns all.
// Upstream: apps/p4/plugins/providers/search.ts:9-21.
func Filtered(rows []ProviderRows, query string) []ProviderRows {
	words := SearchWords(query)
	if len(words) == 0 {
		out := make([]ProviderRows, len(rows))
		copy(out, rows)
		return out
	}
	var result []ProviderRows
	for _, row := range rows {
		provider := SearchWords(row.ProviderName)
		var matched []ModelInfo
		for _, model := range row.Models {
			if Matches(words, provider, SearchWords(model.Name), SearchWords(string(model.Model))) {
				matched = append(matched, model)
			}
		}
		if len(matched) > 0 {
			result = append(result, ProviderRows{
				Provider:     row.Provider,
				ProviderName: row.ProviderName,
				Models:       matched,
			})
		}
	}
	return result
}
